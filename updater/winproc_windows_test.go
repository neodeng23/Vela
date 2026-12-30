//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestDescendants(t *testing.T) {
	// 1 -> 2, 3; 2 -> 4; 3 -> 5; 6 is unrelated.
	procs := []winProc{
		{pid: 1, ppid: 0},
		{pid: 2, ppid: 1},
		{pid: 3, ppid: 1},
		{pid: 4, ppid: 2},
		{pid: 5, ppid: 3},
		{pid: 6, ppid: 0},
	}
	roots := map[uint32]struct{}{1: {}}
	got := descendants(procs, roots)
	want := map[uint32]struct{}{1: {}, 2: {}, 3: {}, 4: {}, 5: {}}
	if len(got) != len(want) {
		t.Fatalf("descendants = %v, want %v", got, want)
	}
	for pid := range want {
		if _, ok := got[pid]; !ok {
			t.Errorf("descendants missing pid %d (got %v)", pid, got)
		}
	}
	if _, ok := got[6]; ok {
		t.Errorf("descendants included unrelated pid 6")
	}

	// Multiple roots.
	got = descendants(procs, map[uint32]struct{}{2: {}, 3: {}})
	want = map[uint32]struct{}{2: {}, 3: {}, 4: {}, 5: {}}
	if len(got) != len(want) {
		t.Fatalf("descendants(multi-root) = %v, want %v", got, want)
	}
	for pid := range want {
		if _, ok := got[pid]; !ok {
			t.Errorf("descendants(multi-root) missing pid %d", pid)
		}
	}
	if _, ok := got[1]; ok {
		t.Errorf("descendants(multi-root) included root's parent 1")
	}

	// No roots yields nothing.
	if got := descendants(procs, map[uint32]struct{}{}); len(got) != 0 {
		t.Errorf("descendants(no roots) = %v, want empty", got)
	}

	// Cycles do not loop forever.
	cyclic := []winProc{
		{pid: 7, ppid: 8},
		{pid: 8, ppid: 7},
		{pid: 9, ppid: 8},
	}
	got = descendants(cyclic, map[uint32]struct{}{7: {}})
	for _, pid := range []uint32{7, 8, 9} {
		if _, ok := got[pid]; !ok {
			t.Errorf("descendants(cyclic) missing pid %d (got %v)", pid, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("descendants(cyclic) = %v, want 3 entries", got)
	}
}

func TestSamePath(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{`C:\Vela\vela.exe`, `c:\vela\VELA.EXE`, true},
		{`C:\Vela\vela.exe`, `C:\Vela\.\vela.exe`, true},
		{`C:\Vela\vela.exe`, `C:\Vela2\vela.exe`, false},
		{`C:\Vela\vela.exe`, `C:\Vela\vela-server.exe`, false},
	}
	for _, tc := range cases {
		if got := samePath(tc.a, tc.b); got != tc.want {
			t.Errorf("samePath(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestPlatformDiskFreeBytesReal(t *testing.T) {
	dir := t.TempDir()
	free, err := platformDiskFreeBytes(dir)
	if err != nil {
		t.Fatalf("platformDiskFreeBytes(%q): %v", dir, err)
	}
	if free <= 0 {
		t.Errorf("free bytes = %d, want > 0", free)
	}

	// A not-yet-created nested path resolves to its nearest existing ancestor.
	nested := filepath.Join(dir, "not", "created", "yet")
	free2, err := platformDiskFreeBytes(nested)
	if err != nil {
		t.Fatalf("platformDiskFreeBytes(nested): %v", err)
	}
	if free2 <= 0 {
		t.Errorf("free bytes for nested path = %d, want > 0", free2)
	}
}

func TestPlatformOtherVelaPIDsExcludesSelf(t *testing.T) {
	// Read-only process enumeration: the plain test process is not vela.exe, so
	// it must never be reported as another Vela instance of this app dir.
	appDir := t.TempDir()
	pids, err := platformOtherVelaPIDs(appDir, 0)
	if err != nil {
		t.Skipf("process enumeration unavailable: %v", err)
	}
	for _, pid := range pids {
		if pid == os.Getpid() {
			t.Errorf("platformOtherVelaPIDs included the test process %d", pid)
		}
	}
	if len(pids) != 0 {
		// A real vela.exe running from a different path is matched by base name
		// only when its image path cannot be queried; do not fail on that.
		t.Logf("platformOtherVelaPIDs reported unrelated pids %v for empty temp app dir", pids)
	}
}

// TestHelperProcess is not a real test: it is the body of the copied
// appDir\vela.exe helper process used by the process-level tests below. It
// blocks until the parent test kills it.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("VELA_TEST_HELPER_PROCESS") != "1" {
		return
	}
	time.Sleep(10 * time.Minute)
}

// startTestVelaProcess copies the test binary to appDir\vela.exe and starts it
// as a blocking child, so the Windows process APIs see a real vela.exe image at
// the expected path. The process is killed during test cleanup.
func startTestVelaProcess(t *testing.T, appDir string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatalf("read test binary: %v", err)
	}
	target := filepath.Join(appDir, appExeName)
	if err := os.WriteFile(target, data, 0o755); err != nil {
		t.Fatalf("write helper vela.exe: %v", err)
	}
	cmd := exec.Command(target, "-test.run=^TestHelperProcess$")
	cmd.Dir = appDir
	cmd.Env = append(os.Environ(), "VELA_TEST_HELPER_PROCESS=1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper vela.exe: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	})
	// Wait until process enumeration can see the child at the expected image
	// path (normally immediate, but allow a moment for process startup).
	deadline := time.Now().Add(3 * time.Second)
	for {
		pids, err := platformOtherVelaPIDs(appDir, 0)
		if err == nil {
			for _, pid := range pids {
				if pid == cmd.Process.Pid {
					return cmd
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper vela.exe pid %d not visible to platformOtherVelaPIDs: pids=%v err=%v", cmd.Process.Pid, pids, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestPlatformOtherVelaPIDsFindsAndExcludesSameDirProcess(t *testing.T) {
	appDir := t.TempDir()
	helper := startTestVelaProcess(t, appDir)
	pid := helper.Process.Pid

	pids, err := platformOtherVelaPIDs(appDir, 0)
	if err != nil {
		t.Fatalf("platformOtherVelaPIDs: %v", err)
	}
	found := false
	for _, p := range pids {
		if p == pid {
			found = true
		}
	}
	if !found {
		t.Errorf("platformOtherVelaPIDs(appDir, 0) = %v, want helper pid %d", pids, pid)
	}
	pids, err = platformOtherVelaPIDs(appDir, pid)
	if err != nil {
		t.Fatalf("platformOtherVelaPIDs(exclude): %v", err)
	}
	for _, p := range pids {
		if p == pid {
			t.Errorf("platformOtherVelaPIDs(appDir, %d) included excluded helper pid", pid)
		}
	}
}

func TestPlatformWaitParentExitTimeoutThenExit(t *testing.T) {
	appDir := t.TempDir()
	helper := startTestVelaProcess(t, appDir)
	pid := helper.Process.Pid

	start := time.Now()
	exited, reason := platformWaitParentExit(appDir, pid, 250*time.Millisecond)
	elapsed := time.Since(start)
	if exited {
		t.Fatalf("platformWaitParentExit = exited, want still running (reason %q)", reason)
	}
	if elapsed < 200*time.Millisecond {
		t.Errorf("platformWaitParentExit returned after %s, expected to wait for the timeout", elapsed)
	}
	if reason == "" {
		t.Error("platformWaitParentExit timeout reason is empty")
	}
	if !strings.Contains(reason, "超时") {
		t.Errorf("platformWaitParentExit timeout reason = %q, want timeout detail", reason)
	}

	if err := helper.Process.Kill(); err != nil {
		t.Fatalf("kill helper: %v", err)
	}
	_, _ = helper.Process.Wait()
	deadline := time.Now().Add(3 * time.Second)
	for {
		exited, reason = platformWaitParentExit(appDir, pid, 200*time.Millisecond)
		if exited {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("platformWaitParentExit after kill = exited=false reason=%q", reason)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestPlatformWaitParentExitImageQueryFailureWaitsThenExit(t *testing.T) {
	orig := processImagePathForExitWait
	processImagePathForExitWait = func(windows.Handle) (string, bool) { return "", false }
	t.Cleanup(func() { processImagePathForExitWait = orig })

	appDir := t.TempDir()
	helper := startTestVelaProcess(t, appDir)
	pid := helper.Process.Pid

	// 镜像路径读不到但进程还活着：必须等到超时并按「仍在运行」保守返回，
	// 不能像旧逻辑那样立刻放弃（旧逻辑会在几毫秒内返回）。
	start := time.Now()
	exited, reason := platformWaitParentExit(appDir, pid, 250*time.Millisecond)
	if exited {
		t.Fatalf("platformWaitParentExit = exited, want still running (reason %q)", reason)
	}
	if elapsed := time.Since(start); elapsed < 200*time.Millisecond {
		t.Errorf("platformWaitParentExit returned after %s, expected to wait for the timeout", elapsed)
	}
	if !strings.Contains(reason, "超时") || !strings.Contains(reason, "镜像") {
		t.Errorf("platformWaitParentExit reason = %q, want image/timeout detail", reason)
	}

	// 镜像路径读不到但进程随后退出：句柄收到信号即判定已退出。
	timer := time.AfterFunc(100*time.Millisecond, func() { _ = helper.Process.Kill() })
	defer timer.Stop()
	start = time.Now()
	exited, reason = platformWaitParentExit(appDir, pid, 3*time.Second)
	if !exited {
		t.Fatalf("platformWaitParentExit after image-query failure + exit = exited=false reason=%q", reason)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("platformWaitParentExit took %s after process exit, want prompt signaled return", elapsed)
	}
}

func TestPlatformWaitParentExitImageQueryFailureZombieCountsExited(t *testing.T) {
	orig := processImagePathForExitWait
	processImagePathForExitWait = func(windows.Handle) (string, bool) { return "", false }
	t.Cleanup(func() { processImagePathForExitWait = orig })

	appDir := t.TempDir()
	helper := startTestVelaProcess(t, appDir)
	pid := helper.Process.Pid
	if err := helper.Process.Kill(); err != nil {
		t.Fatalf("kill helper: %v", err)
	}
	// Intentionally do NOT reap with Wait(): on Windows the process object stays
	// around briefly after exit, which is the window where OpenProcess still
	// succeeds but QueryFullProcessImageName fails. Even if the object has
	// already been released (OpenProcess -> ERROR_INVALID_PARAMETER) the answer
	// is still "exited", so this test is deterministic either way.
	exited, reason := platformWaitParentExit(appDir, pid, 2*time.Second)
	if !exited {
		t.Fatalf("platformWaitParentExit after kill + image-query failure = exited=false reason=%q", reason)
	}
	_, _ = helper.Process.Wait()
}

func TestPlatformWaitParentExitNonexistentPID(t *testing.T) {
	exited, reason := platformWaitParentExit(t.TempDir(), 1<<30, 100*time.Millisecond)
	if !exited {
		t.Errorf("platformWaitParentExit(nonexistent) = exited=false reason=%q, want true", reason)
	}
}

func TestPlatformWaitParentExitDifferentImage(t *testing.T) {
	// The current test process exists but is not appDir\vela.exe; its PID being
	// reused by an unrelated image counts as "parent exited".
	exited, reason := platformWaitParentExit(t.TempDir(), os.Getpid(), 100*time.Millisecond)
	if !exited {
		t.Errorf("platformWaitParentExit(self with different image) = exited=false reason=%q, want true", reason)
	}
}
