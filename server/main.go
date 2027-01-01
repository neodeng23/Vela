package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/neodeng23/Vela/core/c115"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "c115" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := prepareRuntimeDirs(defaultDataDir()); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		if err := runC115(ctx, args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "scrape" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := prepareRuntimeDirs(defaultDataDir()); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		if err := runScrape(ctx, args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}

	fs := flag.NewFlagSet("vela-server", flag.ContinueOnError)
	showVersion := fs.Bool("version", false, "print version and exit")
	port := fs.Int("port", 7788, "HTTP listen port")
	host := fs.String("host", "", "HTTP/HTTPS listen host (default: all interfaces; use 127.0.0.1 for loopback-only)")
	data := fs.String("data", defaultDataDir(), "data directory")
	loginApp := fs.String("115-login-app", c115.DefaultQRLoginApp, "115 QR login channel (app) for this instance; 115 keeps one session per channel")
	fs.Usage = usage
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println("vela-server", version)
		return
	}

	// Put the server (and every ffmpeg/ffprobe child it spawns) in a
	// KILL_ON_JOB_CLOSE job so the updater can stop the server without
	// leaving media child processes behind. See server/job_windows.go.
	closeJob := setupProcessJob()
	defer closeJob()

	if err := setupLogFile(*data); err != nil {
		fmt.Fprintln(os.Stderr, "log file:", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runServe(ctx, *port, *data, *loginApp, *host); err != nil {
		slog.Error("vela-server stopped", "err", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: vela-server [--port 7788] [--host HOST] [--data DIR] [--115-login-app APP]")
	fmt.Fprintln(os.Stderr, "       vela-server --version")
	fmt.Fprintln(os.Stderr, "       vela-server c115 login | ls <path|cid> | read <pickcode> <offset> <len>")
	fmt.Fprintln(os.Stderr, "       vela-server scrape work <id>... | scrape url <id> <url> | scrape lib <library_id> [--kind K] [--limit N]")
}

// setupLogFile tees slog output to <dataDir>/logs/vela.log (append) while
// keeping stderr, so the admin 日志 tab / archive download has a file to read.
func setupLogFile(dataDir string) error {
	dir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Bounded: past logMaxBytes the file becomes vela.log.1 (one
	// generation) and a fresh one starts, checked on every write so a
	// resident server never grows it unbounded.
	w, err := newRotatingFileWriter(filepath.Join(dir, "vela.log"), logMaxBytes)
	if err != nil {
		return err
	}
	// Keep slog's default text handler format (time level msg attrs).
	slog.SetDefault(slog.New(slog.NewTextHandler(io.MultiWriter(os.Stderr, w), nil)))
	return nil
}

// logMaxBytes caps logs/vela.log before it rotates to vela.log.1.
const logMaxBytes = 16 << 20
