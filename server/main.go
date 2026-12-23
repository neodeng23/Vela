package main

import (
	"flag"
	"fmt"
	"os"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("vela-server", version)
		return
	}

	fmt.Fprintln(os.Stderr, "usage: vela-server --version")
	os.Exit(2)
}
