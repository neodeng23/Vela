package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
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
	data := fs.String("data", defaultDataDir(), "data directory")
	fs.Usage = usage
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println("vela-server", version)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runServe(ctx, *port, *data); err != nil {
		slog.Error("vela-server stopped", "err", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: vela-server [--port 7788] [--data DIR]")
	fmt.Fprintln(os.Stderr, "       vela-server --version")
	fmt.Fprintln(os.Stderr, "       vela-server c115 login | ls <path|cid> | read <pickcode> <offset> <len>")
	fmt.Fprintln(os.Stderr, "       vela-server scrape work <id>... | scrape url <id> <url> | scrape lib <library_id> [--kind K] [--limit N]")
}
