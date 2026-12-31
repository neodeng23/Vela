package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// settingDef whitelists the settings editable from the admin UI.
type settingDef struct {
	Key         string
	Label       string
	Description string
	Secret      bool
	// HelpURL is where the operator gets the value (opened from the UI).
	HelpURL string
}

var settingsWhitelist = []settingDef{
	{"tmdb.api_key", "TMDB API Key", "TMDB v3 API key；留空用内置默认 key", true, "https://www.themoviedb.org/settings/api"},
	{"javbus.cookie", "JavBus Cookie", "JavBus 站点 Cookie（过年龄门，如 age=verified）", true, "https://www.javbus.com/"},
	{"javdb.cookie", "JavDB Cookie", "JavDB 站点 Cookie（登录后复制；手动单部/链接刮削用，批量刮削仍匿名）", true, "https://javdb.com/"},
	{"gfriends.index_path", "Gfriends 索引路径", "本地 gfriends-filetree.json 路径；留空用 <dataDir>/gfriends/gfriends-filetree.json", false, "https://github.com/gfriends/gfriends"},
}

func (s *server) handleListSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	items := make([]map[string]any, 0, len(settingsWhitelist))
	for _, d := range settingsWhitelist {
		v, err := s.q.GetSetting(ctx, d.Key)
		if err != nil {
			v = ""
		}
		item := map[string]any{
			"key": d.Key, "label": d.Label, "description": d.Description,
			"secret": d.Secret, "is_set": strings.TrimSpace(v) != "",
			"help_url": d.HelpURL,
		}
		if !d.Secret {
			item["value"] = v
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handlePutSetting writes one whitelisted setting; an empty value clears it.
func (s *server) handlePutSetting(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if _, ok := settingDefByKey(req.Key); !ok {
		writeError(w, http.StatusBadRequest, "unknown setting key")
		return
	}
	value := strings.TrimSpace(req.Value)
	if err := s.q.SetSetting(r.Context(), model.SetSettingParams{Key: req.Key, Value: value, UpdatedAt: model.Now()}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": req.Key, "is_set": value != ""})
}

func settingDefByKey(key string) (settingDef, bool) {
	for _, d := range settingsWhitelist {
		if d.Key == key {
			return d, true
		}
	}
	return settingDef{}, false
}

// handleTestSetting checks whether a candidate value (what the operator just
// typed; falling back to the stored value) actually works, without saving it.
func (s *server) handleTestSetting(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if _, ok := settingDefByKey(req.Key); !ok {
		writeError(w, http.StatusBadRequest, "unknown setting key")
		return
	}
	value := strings.TrimSpace(req.Value)
	if value == "" {
		v, err := s.q.GetSetting(r.Context(), req.Key)
		if err == nil {
			value = strings.TrimSpace(v)
		}
	}
	if value == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": "还没有可测试的值"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	ok, detail := probeSetting(ctx, req.Key, value)
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "detail": detail})
}

// Probe endpoints are variables so tests can point them at httptest servers.
var (
	probeTMDBConfigURL   = "https://api.themoviedb.org/3/configuration"
	probeJavbusURL       = "https://www.javbus.com/"
	probeJavdbProfileURL = "https://javdb.com/users/profile"
)

var settingsProbeHTTP = &http.Client{Timeout: 15 * time.Second}

const probeBrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"

// probeSetting does one real request against the relevant service to tell
// whether the setting value works (valid TMDB key / cookie passes the gate /
// javdb session logged in / gfriends index readable).
func probeSetting(ctx context.Context, key, value string) (bool, string) {
	switch key {
	case "tmdb.api_key":
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeTMDBConfigURL+"?api_key="+url.QueryEscape(value), nil)
		if err != nil {
			return false, err.Error()
		}
		resp, err := settingsProbeHTTP.Do(req)
		if err != nil {
			return false, "请求 TMDB 失败：" + err.Error()
		}
		defer resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK:
			return true, "TMDB API key 有效"
		case http.StatusUnauthorized:
			return false, "TMDB 返回 401：API key 无效"
		default:
			return false, fmt.Sprintf("TMDB 返回 HTTP %d", resp.StatusCode)
		}
	case "javbus.cookie":
		body, status, err := probeGet(ctx, probeJavbusURL, value)
		if err != nil {
			return false, "请求 JavBus 失败：" + err.Error()
		}
		if status != http.StatusOK {
			return false, fmt.Sprintf("JavBus 返回 HTTP %d", status)
		}
		if strings.Contains(body, "Age Verification") || strings.Contains(body, "/doc/driver-verify") {
			return false, "仍被年龄门挡住：Cookie 缺少 age=verified 之类的字段"
		}
		return true, "JavBus Cookie 有效（已通过年龄门）"
	case "javdb.cookie":
		body, status, err := probeGet(ctx, probeJavdbProfileURL, value)
		if err != nil {
			return false, "请求 JavDB 失败：" + err.Error()
		}
		if strings.Contains(body, "Just a moment") || strings.Contains(body, "cf-challenge") {
			return false, "被 JavDB 的 Cloudflare 校验挡住，稍后再试"
		}
		switch status {
		case http.StatusOK:
			return true, "JavDB Cookie 有效（已登录）"
		case http.StatusUnauthorized, http.StatusForbidden:
			return false, fmt.Sprintf("JavDB Cookie 无效或已过期（个人页返回 HTTP %d）", status)
		default:
			return false, fmt.Sprintf("JavDB 返回 HTTP %d", status)
		}
	case "gfriends.index_path":
		raw, err := os.ReadFile(value)
		if err != nil {
			return false, "读不到文件：" + err.Error()
		}
		var doc struct {
			Content map[string]map[string]string `json:"Content"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return false, "不是有效的 gfriends Filetree.json：" + err.Error()
		}
		if len(doc.Content) == 0 {
			return false, "Filetree.json 里没有 Content 数据"
		}
		return true, fmt.Sprintf("索引可读：%d 个分类", len(doc.Content))
	}
	return false, "这个设置不支持测试"
}

func probeGet(ctx context.Context, target, cookie string) (string, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", probeBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := settingsProbeHTTP.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", resp.StatusCode, err
	}
	return string(raw), resp.StatusCode, nil
}
