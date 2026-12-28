package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testOldVersion = "1.0.0"
	testOldBuild   = 10
	testNewVersion = "2.0.0"
	testNewBuild   = 20
	testToken      = "0123456789abcdef0123456789abcdef"
	testOldToken   = "fedcba9876543210fedcba9876543210"
)

var (
	fullLibmpvOnce sync.Once
	fullLibmpvData []byte
)

// fullLibmpvBytes returns a buffer just larger than trimmedLibmpvSize so the
// payload passes the "not the trimmed build" check.
func fullLibmpvBytes() []byte {
	fullLibmpvOnce.Do(func() {
		fullLibmpvData = make([]byte, trimmedLibmpvSize+1)
		copy(fullLibmpvData, "FULL-LIBMPV-")
	})
	return fullLibmpvData
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mustWriteString(t *testing.T, path, data string) {
	t.Helper()
	mustWrite(t, path, []byte(data))
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func mustReadString(t *testing.T, path string) string {
	t.Helper()
	return string(mustRead(t, path))
}

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("expected %s to exist: %v", path, err)
	}
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to exist, got err=%v", path, err)
	}
}

func mustEqual[T comparable](t *testing.T, got, want T, label string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %v, want %v", label, got, want)
	}
}

func mustContain(t *testing.T, haystack, needle, label string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Errorf("%s: expected %q to contain %q", label, haystack, needle)
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sortedKeys[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// manifestFromFiles builds a valid package-manifest.json for files.
func manifestFromFiles(t *testing.T, version string, build int, files map[string][]byte) []byte {
	t.Helper()
	m := PackageManifest{SchemaVersion: schemaVersion, Version: version, Build: build}
	for _, name := range sortedKeys(files) {
		data := files[name]
		m.Files = append(m.Files, PackageFile{Path: name, Size: int64(len(data)), SHA256: sha256Hex(data)})
		m.InstalledSize += int64(len(data))
	}
	return marshalManifest(t, &m)
}

func marshalManifest(t *testing.T, m *PackageManifest) []byte {
	t.Helper()
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	return data
}

func readResultFile(t *testing.T, appDir string) *Result {
	t.Helper()
	var r Result
	if err := readJSONFile(resultPath(appDir), &r); err != nil {
		t.Fatalf("read result.json: %v", err)
	}
	return &r
}

func readTxFile(t *testing.T, appDir string) *Transaction {
	t.Helper()
	var tx Transaction
	if err := readJSONFile(txPath(appDir), &tx); err != nil {
		t.Fatalf("read transaction.json: %v", err)
	}
	return &tx
}

// oldProgramFiles is the standard installed old program (top-level entries plus
// data/app.so).
func oldProgramFiles() map[string][]byte {
	return map[string][]byte{
		"vela.exe":         []byte("OLD-VELA"),
		"vela-server.exe":  []byte("OLD-SERVER"),
		"vela-updater.exe": []byte("OLD-UPDATER"),
		"data/app.so":      []byte("OLD-APP-SO"),
		"libmpv-2.dll":     []byte("OLD-LIBMPV"),
		"old-only.dll":     []byte("OLD-ONLY"),
	}
}

// newProgramFiles is the standard new program payload. libmpv is passed in so
// recover tests can stay small while apply tests use the full-size build.
func newProgramFiles(libmpv []byte) map[string][]byte {
	return map[string][]byte{
		"vela.exe":         []byte("NEW-VELA"),
		"vela-server.exe":  []byte("NEW-SERVER"),
		"vela-updater.exe": []byte("NEW-UPDATER"),
		"data/app.so":      []byte("NEW-APP-SO"),
		"libmpv-2.dll":     libmpv,
		"new-only.dll":     []byte("NEW-ONLY"),
		"newdir/extra.txt": []byte("NEW-EXTRA"),
	}
}

// writeOldApp lays down a complete installed old version: old program, old
// manifest, DB files, protected entries and unknown user files.
func writeOldApp(t *testing.T, appDir string) []byte {
	t.Helper()
	oldFiles := oldProgramFiles()
	for _, rel := range sortedKeys(oldFiles) {
		mustWrite(t, filepath.Join(appDir, filepath.FromSlash(rel)), oldFiles[rel])
	}
	oldManifest := manifestFromFiles(t, testOldVersion, testOldBuild, oldFiles)
	mustWrite(t, filepath.Join(appDir, manifestName), oldManifest)

	// Database files (never moved by backup, only snapshotted).
	mustWriteString(t, filepath.Join(appDir, "vela-data", "vela.db"), "OLD-DB-CONTENT")
	mustWriteString(t, filepath.Join(appDir, "vela-data", "vela.db-wal"), "OLD-WAL")
	mustWriteString(t, filepath.Join(appDir, "vela-data", "vela.db-shm"), "OLD-SHM")
	// Protected entries.
	mustWriteString(t, filepath.Join(appDir, "ffmpeg.exe"), "FFMPEG")
	mustWriteString(t, filepath.Join(appDir, "ffprobe.exe"), "FFPROBE")
	mustWriteString(t, filepath.Join(appDir, "bin", "tool.exe"), "TOOL")
	// Unknown user files.
	mustWriteString(t, filepath.Join(appDir, "user-notes.txt"), "USER-NOTE")
	mustWriteString(t, filepath.Join(appDir, "user-dir", "keep.txt"), "USER-KEEP")
	return oldManifest
}

type zipSpec struct {
	name string
	data []byte
	mode os.FileMode
}

func writeZipFile(t *testing.T, zipPath string, entries []zipSpec) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(zipPath), err)
	}
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip %s: %v", zipPath, err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr.SetMode(mode)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip create %q: %v", e.name, err)
		}
		if _, err := w.Write(e.data); err != nil {
			t.Fatalf("zip write %q: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close zip file: %v", err)
	}
}

func zipTopDir(version string) string {
	return "Vela-" + version + "-windows-x64"
}

// zipPayloadEntries builds the zip entries for a payload: optional top-level
// dir entry, all files, then package-manifest.json (when manifest != nil).
func zipPayloadEntries(version string, files map[string][]byte, manifest []byte, withTopDirEntry bool) []zipSpec {
	top := zipTopDir(version)
	var out []zipSpec
	if withTopDirEntry {
		out = append(out, zipSpec{name: top + "/", mode: os.ModeDir | 0o755})
	}
	for _, rel := range sortedKeys(files) {
		out = append(out, zipSpec{name: top + "/" + rel, data: files[rel]})
	}
	if manifest != nil {
		out = append(out, zipSpec{name: top + "/" + manifestName, data: manifest})
	}
	return out
}

// fakeOS installs fakes for every injectable OS boundary in the updater and
// restores the production functions when the test finishes.
type fakeOS struct {
	parentExit          bool
	parentExitCalls     []int
	otherPIDs           []int
	findErr             error
	cleanupInstallErr   error
	cleanupInstallCalls []string
	cleanupAppErr       error
	cleanupAppCalls     []string
	portErr             error
	portCalls           int
	diskFree            int64
	diskErr             error
	diskFreeFn          func(call int, path string) (int64, error)
	diskCalls           int
	startOldCalls       []string
	startOldErr         error
	startLaunched       func(exe, appDir, launchValue string) (*launchedProcess, error)
	startLaunchedCalls  int
	mutexExists         bool
	mutexErr            error
	mutexCalls          int
	mutexReleases       int
}

func newFakeOS(t *testing.T) *fakeOS {
	t.Helper()
	f := &fakeOS{parentExit: true, diskFree: 10 << 30}
	origAcquire := acquireUpdaterMutex
	origParent := waitForParentExit
	origFind := findOtherVelaPIDs
	origCleanupInstall := cleanupInstallProcesses
	origCleanupApp := cleanupAppProcesses
	origPort := checkStandalonePort
	origDisk := diskFreeBytes
	origStartOld := startOldApp
	origStartLaunched := startLaunchedApp
	t.Cleanup(func() {
		acquireUpdaterMutex = origAcquire
		waitForParentExit = origParent
		findOtherVelaPIDs = origFind
		cleanupInstallProcesses = origCleanupInstall
		cleanupAppProcesses = origCleanupApp
		checkStandalonePort = origPort
		diskFreeBytes = origDisk
		startOldApp = origStartOld
		startLaunchedApp = origStartLaunched
	})

	acquireUpdaterMutex = func(appDir string) (func(), bool, error) {
		f.mutexCalls++
		if f.mutexErr != nil {
			return nil, false, f.mutexErr
		}
		if f.mutexExists {
			return func() {}, true, nil
		}
		return func() { f.mutexReleases++ }, false, nil
	}
	waitForParentExit = func(appDir string, parentPID int, timeout time.Duration) (bool, string) {
		f.parentExitCalls = append(f.parentExitCalls, parentPID)
		if f.parentExit {
			return true, ""
		}
		return false, "等待父进程退出超时"
	}
	findOtherVelaPIDs = func(appDir string, excludePID int) ([]int, error) {
		return f.otherPIDs, f.findErr
	}
	cleanupInstallProcesses = func(appDir string) error {
		f.cleanupInstallCalls = append(f.cleanupInstallCalls, appDir)
		return f.cleanupInstallErr
	}
	cleanupAppProcesses = func(appDir string) error {
		f.cleanupAppCalls = append(f.cleanupAppCalls, appDir)
		return f.cleanupAppErr
	}
	checkStandalonePort = func() error {
		f.portCalls++
		return f.portErr
	}
	diskFreeBytes = func(path string) (int64, error) {
		f.diskCalls++
		if f.diskFreeFn != nil {
			return f.diskFreeFn(f.diskCalls, path)
		}
		if f.diskErr != nil {
			return 0, f.diskErr
		}
		return f.diskFree, nil
	}
	startOldApp = func(appDir string) error {
		f.startOldCalls = append(f.startOldCalls, appDir)
		return f.startOldErr
	}
	startLaunchedApp = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		f.startLaunchedCalls++
		if f.startLaunched == nil {
			return nil, fmt.Errorf("test fake: startLaunchedApp not configured")
		}
		return f.startLaunched(exe, appDir, launchValue)
	}
	return f
}

// fakeExitErr implements exitCoder so tests can simulate a process exiting
// with a non-zero exit code without spawning anything.
type fakeExitErr int

func (e fakeExitErr) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e fakeExitErr) ExitCode() int { return int(e) }

// shortRenameRetries shrinks the backup/restore retry window for the duration
// of the test so injected failures return quickly.
func shortRenameRetries(t *testing.T) {
	t.Helper()
	origTimeout := renameRetryTimeout
	origInterval := renameRetryInterval
	renameRetryTimeout = 60 * time.Millisecond
	renameRetryInterval = 5 * time.Millisecond
	t.Cleanup(func() {
		renameRetryTimeout = origTimeout
		renameRetryInterval = origInterval
	})
}

// writeReadyErr writes a ready.json handshake file. It is safe to call from a
// helper goroutine because it never calls t.Fatal.
func writeReadyErr(appDir, token, version string, build, pid int) error {
	ready := Ready{SchemaVersion: schemaVersion, Token: token, Version: version, Build: build, PID: pid, At: nowRFC3339()}
	return writeJSONAtomic(readyPath(appDir), &ready)
}

// writeReadyFile writes a ready.json handshake file.
func writeReadyFile(t *testing.T, appDir, token, version string, build, pid int) {
	t.Helper()
	if err := writeReadyErr(appDir, token, version, build, pid); err != nil {
		t.Fatalf("write ready.json: %v", err)
	}
}

// writeStartupFailedErr writes a startup-failed.json handshake file and is safe
// to call from a helper goroutine.
func writeStartupFailedErr(appDir, token, message string) error {
	sf := StartupFailed{SchemaVersion: schemaVersion, Token: token, Message: message, At: nowRFC3339()}
	return writeJSONAtomic(startupFailedPath(appDir), &sf)
}

func writeStartupFailedFile(t *testing.T, appDir, token, message string) {
	t.Helper()
	if err := writeStartupFailedErr(appDir, token, message); err != nil {
		t.Fatalf("write startup-failed.json: %v", err)
	}
}
