package main

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
)

// c115LibraryCIDs maps the known 115 library paths (see project docs 07) to cids.
var c115LibraryCIDs = map[string]string{
	"影视":    "3369003599168275557",
	"P":     "3368579459487631118",
	"P/vr":  "3376032232290387539",
	"P/xz":  "3371936560536618925",
	"P/new": "3371210812741911845",
	"P/FC2": "3369146779528332655",
	"P/G":   "3368614958482851670",
	"P/J":   "3368614887171294840",
	"P/E":   "3368579503477491595",
}

func runC115(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: vela-server c115 login | ls <path|cid> | read <pickcode> <offset> <length>")
	}
	switch args[0] {
	case "login":
		return c115Login(ctx)
	case "ls":
		return c115LS(ctx, args[1:])
	case "read":
		return c115Read(ctx, args[1:])
	}
	return fmt.Errorf("unknown c115 subcommand %q", args[0])
}

func defaultDataDir() string {
	if v := os.Getenv("VELA_DATA_DIR"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "vela-data"
	}
	return filepath.Join(home, "code", "vela-data")
}

func openModel() (*sql.DB, *model.Queries, error) {
	dir := defaultDataDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	return model.Open(filepath.Join(dir, "vela.db"))
}

func loadCookie(ctx context.Context) (string, error) {
	if v := os.Getenv("VELA_115_COOKIE"); v != "" {
		return v, nil
	}
	db, q, err := openModel()
	if err != nil {
		return "", err
	}
	defer db.Close()
	cookie, err := q.GetSetting(ctx, setting115Cookie)
	if errors.Is(err, sql.ErrNoRows) || cookie == "" {
		return "", fmt.Errorf("no 115 cookie saved; run `vela-server c115 login` first")
	}
	if err != nil {
		return "", err
	}
	return cookie, nil
}

func saveCookie(ctx context.Context, cookie string) error {
	db, q, err := openModel()
	if err != nil {
		return err
	}
	defer db.Close()
	return q.SetSetting(ctx, model.SetSettingParams{Key: setting115Cookie, Value: cookie, UpdatedAt: model.Now()})
}

func newClient(ctx context.Context) (*c115.Client, error) {
	cookie, err := loadCookie(ctx)
	if err != nil {
		return nil, err
	}
	return c115.New(cookie)
}

func c115Login(ctx context.Context) error {
	q := c115.NewQRLogin()
	s, err := q.Start(ctx)
	if err != nil {
		return err
	}
	png, err := q.ImagePNG(ctx, s)
	if err != nil {
		return err
	}
	dir := defaultDataDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	qrPath := filepath.Join(dir, "115-qr.png")
	if err := os.WriteFile(qrPath, png, 0o644); err != nil {
		return err
	}
	fmt.Printf("请用 115 App 扫描二维码: %s\n", qrPath)

	deadline := time.Now().Add(5 * time.Minute)
	for {
		if time.Now().After(deadline) {
			return fmt.Errorf("二维码登录超时（5 分钟）")
		}
		// 115's /get/status/ answers immediately (not a long poll), so pace
		// the polling instead of hammering the endpoint.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
		st, msg, err := q.Poll(ctx, s)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		switch st {
		case c115.QRAllowed:
			cookie, err := q.Login(ctx, s)
			if err != nil {
				return err
			}
			if err := saveCookie(ctx, cookie); err != nil {
				return err
			}
			fmt.Printf("登录成功，cookie 已保存到 %s\n", filepath.Join(dir, "vela.db"))
			return nil
		case c115.QRExpired, c115.QRCanceled:
			return fmt.Errorf("二维码已失效: %s", msg)
		}
	}
}

func resolveC115Path(p string) (string, error) {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		return "", fmt.Errorf("empty 115 path")
	}
	if cid, ok := c115LibraryCIDs[p]; ok {
		return cid, nil
	}
	for name, cid := range c115LibraryCIDs {
		if strings.EqualFold(name, p) {
			return cid, nil
		}
	}
	if isDigits(p) {
		return p, nil
	}
	return "", fmt.Errorf("unknown 115 library path %q (pass a cid instead)", p)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func c115LS(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: vela-server c115 ls <path|cid>")
	}
	cid, err := resolveC115Path(args[0])
	if err != nil {
		return err
	}
	c, err := newClient(ctx)
	if err != nil {
		return err
	}
	entries, err := c.ListAllDir(ctx, cid)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir {
			fmt.Printf("[D] %s\t%s\n", e.ID, e.Name)
		} else {
			fmt.Printf("[F] %s\t%d\t%s\n", e.Pickcode, e.Size, e.Name)
		}
	}
	return nil
}

func c115Read(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("usage: vela-server c115 read <pickcode> <offset> <length>")
	}
	pickcode := args[0]
	offset, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || offset < 0 {
		return fmt.Errorf("invalid offset %q", args[1])
	}
	length, err := strconv.ParseInt(args[2], 10, 64)
	if err != nil || length <= 0 || length > 64<<20 {
		return fmt.Errorf("invalid length %q", args[2])
	}
	c, err := newClient(ctx)
	if err != nil {
		return err
	}
	r, err := c.NewRangeReader(ctx, pickcode)
	if err != nil {
		return err
	}
	buf := make([]byte, length)
	start := time.Now()
	n, err := r.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	sum := sha1.Sum(buf[:n])
	fmt.Printf("read %d bytes at offset %d in %s sha1=%s\n", n, offset, time.Since(start).Round(time.Millisecond), hex.EncodeToString(sum[:]))
	return nil
}
