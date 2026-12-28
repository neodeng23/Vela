//go:build !windows

package main

import "time"

// The updater only performs real process control on Windows. These stubs keep
// the module buildable and the pure file/manifest logic testable elsewhere.

func platformAcquireMutex(appDir string) (func(), bool, error) {
	return func() {}, false, nil
}

func platformKillAppProcesses(appDir string) error {
	return nil
}

func platformKillInstallProcesses(appDir string) error {
	return nil
}

func platformWaitParentExit(appDir string, parentPID int, timeout time.Duration) (bool, string) {
	return true, ""
}

func platformOtherVelaPIDs(appDir string, excludePID int) ([]int, error) {
	return nil, nil
}

func platformCheckPortFree() error {
	return nil
}

func platformDiskFreeBytes(path string) (int64, error) {
	return 1 << 40, nil
}
