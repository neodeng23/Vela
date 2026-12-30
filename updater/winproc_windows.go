//go:build windows

package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	processQueryLimitedInformation = 0x1000
	processTerminate               = 0x0001
	synchronizeAccess              = 0x00100000
	stillActive                    = 259
)

func platformAcquireMutex(appDir string) (func(), bool, error) {
	name, err := mutexName(appDir)
	if err != nil {
		return nil, false, err
	}
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateMutex(nil, false, namePtr)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) && h != 0 {
			_ = windows.CloseHandle(h)
			return func() {}, true, nil
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return nil, false, fmt.Errorf("创建更新互斥量失败：%w", err)
	}
	return func() { _ = windows.CloseHandle(h) }, false, nil
}

type winProc struct {
	pid      uint32
	ppid     uint32
	exe      string
	image    string
	hasImage bool
}

func listProcesses() ([]winProc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("枚举进程失败：%w", err)
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return nil, nil
		}
		return nil, fmt.Errorf("枚举进程失败：%w", err)
	}
	var out []winProc
	for {
		p := winProc{
			pid:  pe.ProcessID,
			ppid: pe.ParentProcessID,
			exe:  syscall.UTF16ToString(pe.ExeFile[:]),
		}
		if p.pid != 0 && p.pid != 4 {
			if image, ok := processImagePath(p.pid); ok {
				p.image = image
				p.hasImage = true
			}
			out = append(out, p)
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				break
			}
			return nil, fmt.Errorf("枚举进程失败：%w", err)
		}
	}
	return out, nil
}

func processImagePath(pid uint32) (string, bool) {
	h, err := windows.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", false
	}
	return syscall.UTF16ToString(buf[:size]), true
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// descendants returns all descendant PIDs of roots using the snapshot's
// parent links.
func descendants(procs []winProc, roots map[uint32]struct{}) map[uint32]struct{} {
	children := make(map[uint32][]uint32)
	for _, p := range procs {
		children[p.ppid] = append(children[p.ppid], p.pid)
	}
	out := make(map[uint32]struct{}, len(roots))
	queue := make([]uint32, 0, len(roots))
	for pid := range roots {
		out[pid] = struct{}{}
		queue = append(queue, pid)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range children[cur] {
			if _, seen := out[c]; seen {
				continue
			}
			out[c] = struct{}{}
			queue = append(queue, c)
		}
	}
	return out
}

func collectTargets(appDir string, includeVela bool) ([]uint32, error) {
	procs, err := listProcesses()
	if err != nil {
		return nil, err
	}
	roots := make(map[uint32]struct{})
	localImages := map[string]struct{}{
		strings.ToLower(filepath.Clean(filepath.Join(appDir, serverExeName))): {},
		strings.ToLower(filepath.Clean(filepath.Join(appDir, "ffmpeg.exe"))):  {},
		strings.ToLower(filepath.Clean(filepath.Join(appDir, "ffprobe.exe"))): {},
	}
	if includeVela {
		localImages[strings.ToLower(filepath.Clean(filepath.Join(appDir, appExeName)))] = struct{}{}
	}
	for _, p := range procs {
		if !p.hasImage {
			continue
		}
		if _, ok := localImages[strings.ToLower(filepath.Clean(p.image))]; ok {
			roots[p.pid] = struct{}{}
		}
	}
	// Direct descendants of local roots (including PATH-launched ffmpeg/ffprobe)
	// are included as well.
	all := descendants(procs, roots)
	out := make([]uint32, 0, len(all))
	for pid := range all {
		if pid != uint32(windows.GetCurrentProcessId()) {
			out = append(out, pid)
		}
	}
	return out, nil
}

func terminatePIDs(pids []uint32, timeout time.Duration) error {
	type opened struct {
		pid uint32
		h   windows.Handle
	}
	var handles []opened
	var firstErr error
	for _, pid := range pids {
		h, err := windows.OpenProcess(processTerminate|synchronizeAccess|processQueryLimitedInformation, false, pid)
		if err != nil {
			if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
				continue // already exited
			}
			// If it exited between snapshot and open, treat as done.
			if code, ok := err.(syscall.Errno); ok && (code == 87 || code == 1168) {
				continue
			}
			if firstErr == nil {
				firstErr = fmt.Errorf("打开进程 %d 失败：%w", pid, err)
			}
			continue
		}
		if err := windows.TerminateProcess(h, 1); err != nil {
			// ERROR_ACCESS_DENIED or already terminated; check exit below.
			if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				_ = windows.CloseHandle(h)
				continue
			}
		}
		handles = append(handles, opened{pid: pid, h: h})
	}
	deadline := time.Now().Add(timeout)
	for _, o := range handles {
		remain := time.Until(deadline)
		ms := uint32(0)
		if remain > 0 {
			ms = uint32(remain / time.Millisecond)
		}
		ev, err := windows.WaitForSingleObject(o.h, ms)
		_ = windows.CloseHandle(o.h)
		if err == nil && ev == uint32(windows.WAIT_TIMEOUT) {
			if firstErr == nil {
				firstErr = fmt.Errorf("进程 %d 未在 %s 内退出", o.pid, timeout)
			}
		}
	}
	return firstErr
}

// killAppProcesses terminates every vela.exe/vela-server.exe/ffmpeg.exe/
// ffprobe.exe belonging to this install, plus descendants of those roots.
func platformKillAppProcesses(appDir string) error {
	return killLocalLoop(appDir, true)
}

func platformKillInstallProcesses(appDir string) error {
	return killLocalLoop(appDir, false)
}

func killLocalLoop(appDir string, includeVela bool) error {
	const maxRounds = 5
	for round := 0; round < maxRounds; round++ {
		pids, err := collectTargets(appDir, includeVela)
		if err != nil {
			return err
		}
		if len(pids) == 0 {
			return nil
		}
		if err := terminatePIDs(pids, 10*time.Second); err != nil {
			return err
		}
		// Rescan to catch a child spawned just before its parent died.
		time.Sleep(150 * time.Millisecond)
	}
	pids, err := collectTargets(appDir, includeVela)
	if err != nil {
		return err
	}
	if len(pids) != 0 {
		return fmt.Errorf("仍有本安装目录的进程未退出：%v", pids)
	}
	return nil
}

// Used by platformWaitParentExit; overridable in tests to simulate a failed
// QueryFullProcessImageName.
var processImagePathForExitWait = processImagePathFromHandle

func platformWaitParentExit(appDir string, parentPID int, timeout time.Duration) (bool, string) {
	h, err := windows.OpenProcess(synchronizeAccess|processQueryLimitedInformation, false, uint32(parentPID))
	if err != nil {
		// ERROR_INVALID_PARAMETER means there is no process with this PID
		// (already exited, or the PID never existed). Any other error (for
		// example access denied) does not prove the client exited: keep the
		// conservative "still running" answer and do not replace files.
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return true, ""
		}
		return false, fmt.Sprintf("无法打开父进程 PID %d（%v），按仍在运行处理", parentPID, err)
	}
	defer windows.CloseHandle(h)
	image, imageOK := processImagePathForExitWait(h)
	if imageOK && !samePath(image, filepath.Join(appDir, appExeName)) {
		// PID was reused by an unrelated process: the client itself exited.
		return true, ""
	}
	// A just-exited process whose kernel object is not released yet can still
	// be opened by PID, but QueryFullProcessImageName fails on it (for example
	// Win32 error 31). Do not treat that as "still running" immediately: wait
	// on the handle we already hold (it is bound to that process object, so
	// PID reuse cannot confuse it). Signaled = exited; timeout = cannot confirm
	// the image is still running, stay conservative and do not replace files.
	ms := uint32(timeout / time.Millisecond)
	if ms > 0x7fffffff {
		ms = 0x7fffffff
	}
	ev, err := windows.WaitForSingleObject(h, ms)
	if err != nil {
		return false, fmt.Sprintf("等待父进程退出失败（%v），按仍在运行处理", err)
	}
	if ev == uint32(windows.WAIT_OBJECT_0) {
		return true, ""
	}
	if ev == uint32(windows.WAIT_TIMEOUT) {
		if !imageOK {
			return false, "无法读取父进程镜像路径，等待其退出超时，无法确认它是本安装目录的 vela.exe，按仍在运行处理"
		}
		return false, "等待父进程退出超时"
	}
	return false, fmt.Sprintf("等待父进程退出返回未知状态 %d", ev)
}

func processImagePathFromHandle(h windows.Handle) (string, bool) {
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", false
	}
	return syscall.UTF16ToString(buf[:size]), true
}

func platformOtherVelaPIDs(appDir string, excludePID int) ([]int, error) {
	procs, err := listProcesses()
	if err != nil {
		return nil, err
	}
	want := filepath.Join(appDir, appExeName)
	var out []int
	for _, p := range procs {
		if int(p.pid) == excludePID {
			continue
		}
		if p.hasImage {
			if samePath(p.image, want) {
				out = append(out, int(p.pid))
			}
			continue
		}
		// Fall back to the base name when the image path cannot be queried;
		// the caller treats this as another instance, never kills it.
		if strings.EqualFold(p.exe, appExeName) {
			out = append(out, int(p.pid))
		}
	}
	return out, nil
}

func platformCheckPortFree() error {
	ln, err := net.Listen("tcp", "127.0.0.1:7788")
	if err != nil {
		return fmt.Errorf("127.0.0.1:7788 被占用（可能由其他 Vela 安装或程序占用）：%w", err)
	}
	return ln.Close()
}

func platformDiskFreeBytes(path string) (int64, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return 0, err
	}
	// Use the nearest existing ancestor so a not-yet-created staging dir still
	// reports the right volume.
	existing := abs
	for {
		if _, err := os.Stat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	p, err := windows.UTF16PtrFromString(existing)
	if err != nil {
		return 0, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0, fmt.Errorf("读取磁盘可用空间失败：%w", err)
	}
	if free > uint64(1<<62) {
		return 1 << 62, nil
	}
	return int64(free), nil
}
