package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Injectable OS boundaries. Tests replace these with fakes; production uses
// the platform implementations.
var (
	acquireUpdaterMutex     = platformAcquireMutex
	waitForParentExit       = platformWaitParentExit
	findOtherVelaPIDs       = platformOtherVelaPIDs
	cleanupInstallProcesses = platformKillInstallProcesses
	cleanupAppProcesses     = platformKillAppProcesses
	checkStandalonePort     = platformCheckPortFree
	startLaunchedApp        = defaultStartLaunchedApp
	startOldApp             = defaultStartOldApp
	startDetached           = defaultStartDetached
)

type launchedProcess struct {
	pid  int
	done chan error
}

// exited reports whether the process has exited and returns its Wait error.
// It consumes the done channel, so callers should only rely on the first true
// result.
func (p *launchedProcess) exited() (bool, error) {
	select {
	case err := <-p.done:
		return true, err
	default:
		return false, nil
	}
}

func setEnv(env []string, key, value string) []string {
	prefix := strings.ToUpper(key) + "="
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if strings.HasPrefix(strings.ToUpper(e), prefix) {
			continue
		}
		out = append(out, e)
	}
	return append(out, key+"="+value)
}

func defaultStartLaunchedApp(exe, appDir, launchValue string) (*launchedProcess, error) {
	cmd := exec.Command(exe)
	cmd.Dir = appDir
	cmd.Env = setEnv(os.Environ(), launchEnv, launchValue)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &launchedProcess{pid: cmd.Process.Pid, done: make(chan error, 1)}
	go func() {
		p.done <- cmd.Wait()
	}()
	return p, nil
}

func defaultStartDetached(exe, appDir, launchValue string) error {
	cmd := exec.Command(exe)
	cmd.Dir = appDir
	cmd.Env = setEnv(os.Environ(), launchEnv, launchValue)
	return cmd.Start()
}

func defaultStartOldApp(appDir string) error {
	exe := filepath.Join(appDir, appExeName)
	return startDetached(exe, appDir, "rollback")
}
