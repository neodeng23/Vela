package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("vela-updater", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	planPath := fs.String("plan", "", "pending.json written by the client")
	recoverMode := fs.Bool("recover", false, "recover an interrupted transaction (program only; DB is never restored)")
	rollbackMode := fs.Bool("rollback", false, "explicitly roll back to the previous program (DB is never restored)")
	appDir := fs.String("app-dir", "", "application directory (default: derived from the helper copy location)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "vela-updater: 不支持的参数：", fs.Args())
		return 2
	}
	actions := 0
	if *planPath != "" {
		actions++
	}
	if *recoverMode {
		actions++
	}
	if *rollbackMode {
		actions++
	}
	if actions != 1 {
		fmt.Fprintln(os.Stderr, "vela-updater: 必须且只能指定 --plan、--recover、--rollback 之一")
		return 2
	}
	exePath, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "vela-updater: 无法定位自身路径：", err)
		return 1
	}
	if *planPath != "" {
		if *appDir != "" {
			fmt.Fprintln(os.Stderr, "vela-updater: --plan 的 app_dir 由 helper 副本位置与 pending.json 决定，不接受 --app-dir")
			return 2
		}
		return runPlanCommand(exePath, *planPath)
	}
	return runMaintenanceCommand(exePath, *appDir, *rollbackMode)
}
