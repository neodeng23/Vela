package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// errBrowserUnavailable means no local Chrome/Edge could be found or started.
var errBrowserUnavailable = errors.New("browser: no local Chrome/Edge found")

// errBrowserChallenge means the browser never got past the Cloudflare check.
var errBrowserChallenge = errors.New("browser: cloudflare challenge not passed")

// cfChallengeTitles are the document.title values Cloudflare serves with
// its "Just a moment…" / Chinese equivalents. Real pages carry scripts that
// mention "challenge-platform", so the raw HTML is never good enough.
var cfChallengeTitles = []string{
	"just a moment", "请稍候", "請稍候", "稍候…", "checking your browser",
	"attention required", "正在进行安全验证",
}

// cfChallengeText are the visible lines of the challenge body (used when the
// browser reports document.body.innerText).
var cfChallengeText = []string{
	"正在进行安全验证", "请验证您是真人", "verify you are human",
	"verify you are a human", "checking your browser before accessing",
	"本网站使用安全服务防护恶意自动程序",
}

var htmlTitleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func isChallengeTitle(title string) bool {
	t := strings.ToLower(strings.TrimSpace(title))
	if t == "" {
		return false
	}
	for _, mark := range cfChallengeTitles {
		if strings.Contains(t, mark) {
			return true
		}
	}
	return false
}

func isChallengeBodyText(text string) bool {
	for _, mark := range cfChallengeText {
		if strings.Contains(text, mark) {
			return true
		}
	}
	return false
}

// cloudflareChallengeHTML reports whether an HTTP response body is a
// Cloudflare "Just a moment…" / Turnstile challenge rather than a real page.
func cloudflareChallengeHTML(body string) bool {
	if m := htmlTitleRe.FindStringSubmatch(body); m != nil {
		return isChallengeTitle(m[1])
	}
	return isChallengeBodyText(body)
}

// browserSession drives a locally installed Chrome (or Edge) over the
// Chrome DevTools Protocol to load pages that plain HTTP clients cannot get
// past Cloudflare's JS challenge (Peach's browser_transport, simplified):
// one process per scrape call, one tab per page, a dedicated profile dir so
// the cf_clearance cookie survives between calls.
type browserSession struct {
	DataDir string

	cmd    *exec.Cmd
	port   int
	client *http.Client
	lock   *os.File
}

// lockProfile serialises browser use across goroutines and processes (the
// profile dir cannot be opened by two Chrome instances at once).
func (b *browserSession) lockProfile() error {
	if b.lock != nil || b.DataDir == "" {
		return nil
	}
	lockPath := filepath.Join(b.DataDir, "state", "browser.lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	if err := lockSlotFile(f); err != nil {
		f.Close()
		return err
	}
	b.lock = f
	return nil
}

func (b *browserSession) releaseLock() {
	if b.lock != nil {
		_ = unlockSlotFile(b.lock)
		_ = b.lock.Close()
		b.lock = nil
	}
}

// browserExe finds a Chrome/Edge binary on this machine.
func browserExe() string {
	if p := strings.TrimSpace(os.Getenv("VELA_BROWSER")); p != "" {
		return p
	}
	switch runtime.GOOS {
	case "darwin":
		for _, p := range []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		} {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	case "windows":
		roots := []string{
			os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData"),
		}
		for _, root := range roots {
			if root == "" {
				continue
			}
			for _, rel := range []string{
				`Google\Chrome\Application\chrome.exe`,
				`Microsoft\Edge\Application\msedge.exe`,
			} {
				p := filepath.Join(root, rel)
				if st, err := os.Stat(p); err == nil && !st.IsDir() {
					return p
				}
			}
		}
	default:
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge"} {
			if p, err := exec.LookPath(name); err == nil {
				return p
			}
		}
	}
	return ""
}

// browserPinned reports whether this source is pinned to the local browser
// on this machine (a previous browser fetch succeeded past Cloudflare).
func browserPinned(dataDir, source string) bool {
	raw, err := os.ReadFile(filepath.Join(dataDir, "state", "browser-sources.json"))
	if err != nil {
		return false
	}
	var names []string
	if json.Unmarshal(raw, &names) != nil {
		return false
	}
	for _, n := range names {
		if n == source {
			return true
		}
	}
	return false
}

// pinBrowserSource remembers that the source's pages are only reachable
// through the local browser on this machine.
func pinBrowserSource(dataDir, source string) {
	path := filepath.Join(dataDir, "state", "browser-sources.json")
	var names []string
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &names)
	}
	for _, n := range names {
		if n == source {
			return
		}
	}
	names = append(names, source)
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	b, _ := json.Marshal(names)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

// ensure starts the browser on first use. The profile lives under the data
// directory (never %APPDATA%/C: on Windows standalone the data dir is the
// tool directory).
func (b *browserSession) ensure(ctx context.Context) error {
	if b.cmd != nil {
		return nil
	}
	exe := browserExe()
	if exe == "" {
		return errBrowserUnavailable
	}
	if err := b.lockProfile(); err != nil {
		return err
	}
	profile := filepath.Join(b.DataDir, "browser", "profile")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		b.releaseLock()
		return err
	}
	portFile := filepath.Join(profile, "DevToolsActivePort")
	_ = os.Remove(portFile)
	args := []string{
		"--user-data-dir=" + profile,
		"--remote-debugging-port=0",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-features=Translate",
		"--window-size=1000,800",
		"--window-position=-32000,-32000",
		"about:blank",
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		b.releaseLock()
		return err
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		if raw, err := os.ReadFile(portFile); err == nil {
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if port, perr := strconv.Atoi(strings.TrimSpace(lines[0])); perr == nil && port > 0 {
				b.cmd = cmd
				b.port = port
				b.client = &http.Client{Timeout: 20 * time.Second}
				return nil
			}
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
			b.releaseLock()
			return fmt.Errorf("browser: Chrome did not expose a debugging port")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Close kills the browser started by this session (no-op when unused).
func (b *browserSession) Close() {
	if b.cmd != nil {
		_ = b.cmd.Process.Kill()
		_, _ = b.cmd.Process.Wait()
		b.cmd = nil
	}
	b.releaseLock()
}

// cdpTarget is the /json/new response for a fresh tab.
type cdpTarget struct {
	ID                   string `json:"id"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

// page opens pageURL in a new tab and waits until the document is past any
// Cloudflare challenge, returning the final URL and the document HTML.
func (b *browserSession) page(ctx context.Context, pageURL string) (string, string, error) {
	if err := b.ensure(ctx); err != nil {
		return "", "", err
	}
	newReq, err := http.NewRequestWithContext(ctx, http.MethodPut,
		fmt.Sprintf("http://127.0.0.1:%d/json/new?%s", b.port, pageURL), nil)
	if err != nil {
		return "", "", err
	}
	resp, err := b.client.Do(newReq)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	var tgt cdpTarget
	if err := json.NewDecoder(resp.Body).Decode(&tgt); err != nil || tgt.WebSocketDebuggerURL == "" {
		return "", "", fmt.Errorf("browser: /json/new: %v", err)
	}
	defer func() {
		closeReq, _ := http.NewRequest(http.MethodGet,
			fmt.Sprintf("http://127.0.0.1:%d/json/close/%s", b.port, tgt.ID), nil)
		if closeReq != nil {
			if r, e := b.client.Do(closeReq); e == nil {
				r.Body.Close()
			}
		}
	}()

	dialCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(dialCtx, tgt.WebSocketDebuggerURL, nil)
	if err != nil {
		return "", "", err
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	conn.SetReadLimit(64 << 20)

	cctx, ccancel := context.WithTimeout(ctx, 70*time.Second)
	defer ccancel()
	cdp := &cdpConn{conn: conn, ctx: cctx}
	_ = cdp.call("Page.bringToFront", nil, nil)

	deadline := time.Now().Add(30 * time.Second)
	interactiveSeen := false
	for {
		status, err := cdp.eval(`JSON.stringify({t:document.title,u:location.href,r:document.readyState,b:(document.body?document.body.innerText:'').slice(0,400)})`)
		if err != nil {
			return "", "", err
		}
		var st struct {
			T string `json:"t"`
			U string `json:"u"`
			R string `json:"r"`
			B string `json:"b"`
		}
		_ = json.Unmarshal([]byte(status), &st)
		if !interactiveSeen && strings.Contains(st.B, "请验证您是真人") {
			// A Turnstile widget that wants a human click: don't sit on it
			// for the full timeout, wait a short while then give up.
			interactiveSeen = true
			if d := time.Now().Add(12 * time.Second); d.Before(deadline) {
				deadline = d
			}
		}
		if st.R == "complete" && st.B != "" && !isChallengeTitle(st.T) && !isChallengeBodyText(st.B) {
			break
		}
		if time.Now().After(deadline) {
			return "", "", errBrowserChallenge
		}
		select {
		case <-cctx.Done():
			return "", "", cctx.Err()
		case <-time.After(1 * time.Second):
		}
	}
	raw, err := cdp.eval(`JSON.stringify({u:location.href,h:document.documentElement.outerHTML})`)
	if err != nil {
		return "", "", err
	}
	var out struct {
		U string `json:"u"`
		H string `json:"h"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return "", "", err
	}
	return out.U, out.H, nil
}

// cdpConn is a tiny CDP client: a single WebSocket connection, one command
// in flight, responses matched by id.
type cdpConn struct {
	conn *websocket.Conn
	ctx  context.Context
	id   int
}

func (c *cdpConn) call(method string, params any, out any) error {
	c.id++
	id := c.id
	msg := map[string]any{"id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if err := c.conn.Write(c.ctx, websocket.MessageText, b); err != nil {
		return err
	}
	for {
		_, data, err := c.conn.Read(c.ctx)
		if err != nil {
			return err
		}
		var env struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &env) != nil || env.ID != id {
			continue
		}
		if env.Error != nil {
			return errors.New(env.Error.Message)
		}
		if out != nil {
			return json.Unmarshal(env.Result, out)
		}
		return nil
	}
}

// eval runs a JS expression in the page (Chrome DevTools Runtime.evaluate —
// the expression is always a fixed internal string, never page/DB input) and
// returns its string value.
func (c *cdpConn) eval(expr string) (string, error) {
	var res struct {
		Result struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := c.call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true}, &res); err != nil {
		return "", err
	}
	if res.ExceptionDetails != nil {
		return "", fmt.Errorf("browser: eval: %s", res.ExceptionDetails.Text)
	}
	return res.Result.Value, nil
}
