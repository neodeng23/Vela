package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// applyEnv is a complete temporary installation plus a valid update package
// and plan for exercising applyLocked.
type applyEnv struct {
	t           *testing.T
	appDir      string
	zipPath     string
	plan        *Pending
	state       *runState
	oldManifest []byte
	newManifest []byte
	oldFiles    map[string][]byte
	newFiles    map[string][]byte
	fake        *fakeOS
}

func fastApplyOptions() applyOptions {
	return applyOptions{
		ParentTimeout: 10 * time.Millisecond,
		ReadyTimeout:  150 * time.Millisecond,
		PollInterval:  5 * time.Millisecond,
	}
}

func newApplyEnv(t *testing.T) *applyEnv {
	t.Helper()
	fake := newFakeOS(t)
	appDir := t.TempDir()
	oldFiles := oldProgramFiles()
	oldManifest := writeOldApp(t, appDir)

	// Stale state from previous runs that the helper must clean up / ignore.
	if err := writeJSONAtomic(resultPath(appDir), &Result{
		SchemaVersion: schemaVersion, Status: statusOK, FromVersion: "0.9.0", ToVersion: testOldVersion,
		Message: "stale result", StartedAt: nowRFC3339(), FinishedAt: nowRFC3339(), Acknowledged: true,
	}); err != nil {
		t.Fatalf("write stale result: %v", err)
	}
	writeReadyFile(t, appDir, testOldToken, testOldVersion, testOldBuild, 1)
	writeStartupFailedFile(t, appDir, testOldToken, "stale failure")
	mustWriteString(t, filepath.Join(stagingVersionDir(appDir, testNewVersion), "junk.txt"), "STAGING-JUNK")
	mustWriteString(t, filepath.Join(downloadsDir(appDir), "stale.part"), "PART")
	mustWriteString(t, filepath.Join(backupPreviousDir(appDir), "junk.txt"), "BACKUP-JUNK")

	newFiles := newProgramFiles(fullLibmpvBytes())
	newManifest := manifestFromFiles(t, testNewVersion, testNewBuild, newFiles)
	newM := mustParseManifest(t, newManifest)
	zipPath := filepath.Join(downloadsDir(appDir), zipFileName(testNewVersion))
	plan := &Pending{
		SchemaVersion: schemaVersion,
		AppDir:        appDir,
		Mode:          "standalone",
		FromVersion:   testOldVersion,
		FromBuild:     testOldBuild,
		ToVersion:     testNewVersion,
		ToBuild:       testNewBuild,
		ZipPath:       zipPath,
		InstalledSize: newM.InstalledSize,
		LaunchToken:   testToken,
		ParentPID:     4242,
		CreatedAt:     nowRFC3339(),
	}
	env := &applyEnv{
		t:           t,
		appDir:      appDir,
		zipPath:     zipPath,
		plan:        plan,
		oldManifest: oldManifest,
		newManifest: newManifest,
		oldFiles:    oldFiles,
		newFiles:    newFiles,
		fake:        fake,
	}
	env.installZip(t, nil, nil)
	env.state = &runState{appDir: appDir, log: newUpdaterLog(appDir), plan: plan, startedAt: nowRFC3339()}
	t.Cleanup(env.state.log.close)
	return env
}

// installZip (re)builds the update zip and rewrites pending.json so its
// size/hash match. manifestOverride replaces the embedded manifest when non-nil;
// mutate may edit the zip entries before writing.
func (e *applyEnv) installZip(t *testing.T, manifestOverride []byte, mutate func([]zipSpec) []zipSpec) {
	t.Helper()
	manifest := e.newManifest
	if manifestOverride != nil {
		manifest = manifestOverride
	}
	entries := zipPayloadEntries(testNewVersion, e.newFiles, manifest, true)
	if mutate != nil {
		entries = mutate(entries)
	}
	writeZipFile(t, e.zipPath, entries)
	zipData := mustRead(t, e.zipPath)
	e.plan.ZipSize = int64(len(zipData))
	e.plan.ZipSHA256 = sha256Hex(zipData)
	if err := writeJSONAtomic(pendingPath(e.appDir), e.plan); err != nil {
		t.Fatalf("write pending.json: %v", err)
	}
}

func (e *applyEnv) run(opts applyOptions) int {
	return applyLocked(e.state, e.plan, opts)
}

// assertAppFiles checks that every file in want exists with exactly its
// content.
func assertAppFiles(t *testing.T, appDir string, want map[string][]byte) {
	t.Helper()
	for _, rel := range sortedKeys(want) {
		path := filepath.Join(appDir, filepath.FromSlash(rel))
		got, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("expected %s: %v", rel, err)
			continue
		}
		if !bytes.Equal(got, want[rel]) {
			t.Errorf("%s content mismatch: got %d bytes, want %d bytes", rel, len(got), len(want[rel]))
		}
	}
}

func assertFilesAbsent(t *testing.T, appDir string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		if _, err := os.Lstat(filepath.Join(appDir, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("expected %s to be absent, err=%v", rel, err)
		}
	}
}

func assertDBFiles(t *testing.T, appDir, wantDB string) {
	t.Helper()
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela-data", "vela.db")), wantDB, "vela-data/vela.db")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela-data", "vela.db-wal")), "OLD-WAL", "vela-data/vela.db-wal")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela-data", "vela.db-shm")), "OLD-SHM", "vela-data/vela.db-shm")
}

func assertProtectedAndUserFiles(t *testing.T, appDir string) {
	t.Helper()
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-notes.txt")), "USER-NOTE", "user-notes.txt")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-dir", "keep.txt")), "USER-KEEP", "user-dir/keep.txt")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "ffmpeg.exe")), "FFMPEG", "ffmpeg.exe")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "ffprobe.exe")), "FFPROBE", "ffprobe.exe")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "bin", "tool.exe")), "TOOL", "bin/tool.exe")
}

// assertOldProgram checks that the old program and old manifest are installed.
func assertOldProgram(t *testing.T, appDir string, oldManifest []byte) {
	t.Helper()
	assertAppFiles(t, appDir, oldProgramFiles())
	mustEqual(t, mustReadString(t, filepath.Join(appDir, manifestName)), string(oldManifest), "old manifest")
	assertFilesAbsent(t, appDir, "new-only.dll", "newdir")
}

// assertNewProgram checks that the full new program and new manifest are
// installed.
func assertNewProgram(t *testing.T, appDir string, newFiles map[string][]byte, newManifest []byte) {
	t.Helper()
	assertAppFiles(t, appDir, newFiles)
	mustEqual(t, mustReadString(t, filepath.Join(appDir, manifestName)), string(newManifest), "new manifest")
	assertFilesAbsent(t, appDir, "old-only.dll")
}

// assertBackupIntact checks that the old program, old manifest and DB snapshot
// are kept in backup/previous.
func assertBackupIntact(t *testing.T, appDir string, oldManifest []byte) {
	t.Helper()
	assertAppFiles(t, backupProgramDir(appDir), oldProgramFiles())
	mustEqual(t, mustReadString(t, filepath.Join(backupProgramDir(appDir), manifestName)), string(oldManifest), "backup old manifest")
	mustEqual(t, mustReadString(t, filepath.Join(backupDBDir(appDir), "vela.db")), "OLD-DB-CONTENT", "backup vela.db")
	mustEqual(t, mustReadString(t, filepath.Join(backupDBDir(appDir), "vela.db-wal")), "OLD-WAL", "backup vela.db-wal")
	mustEqual(t, mustReadString(t, filepath.Join(backupDBDir(appDir), "vela.db-shm")), "OLD-SHM", "backup vela.db-shm")
	mustNotExist(t, filepath.Join(backupPreviousDir(appDir), "junk.txt"))
}

func TestFormatMiB(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0.0 MiB"},
		{-5, "0.0 MiB"},
		{1024 * 1024, "1.0 MiB"},
		{3 * 1024 * 1024 / 2, "1.5 MiB"},
		{128 * 1024 * 1024, "128.0 MiB"},
	}
	for _, tc := range cases {
		if got := formatMiB(tc.in); got != tc.want {
			t.Errorf("formatMiB(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestApplyLockedSuccess(t *testing.T) {
	env := newApplyEnv(t)
	f := env.fake
	var gotExe, gotDir, gotLaunch string
	f.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		gotExe, gotDir, gotLaunch = exe, appDir, launchValue
		// The result must already be "starting" and the transaction "launched"
		// before the new process is started, so a client polling early does not
		// mistake the update for finished and a crash has a recoverable phase.
		if tx := readTxFile(t, appDir); tx.Phase != phaseLaunched {
			t.Errorf("tx phase at startLaunchedApp = %q, want %q", tx.Phase, phaseLaunched)
		}
		if res := readResultFile(t, appDir); res.Status != statusStarting {
			t.Errorf("result status at startLaunchedApp = %q, want %q", res.Status, statusStarting)
		}
		writeReadyFile(t, appDir, testToken, testNewVersion, testNewBuild, 4242)
		return &launchedProcess{pid: 4242, done: make(chan error, 1)}, nil
	}

	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 0, "applyLocked exit code")

	mustEqual(t, gotExe, filepath.Join(env.appDir, appExeName), "launched exe")
	mustEqual(t, gotDir, env.appDir, "launched working dir")
	mustEqual(t, gotLaunch, "new:"+testToken, "VELA_UPDATE_LAUNCH value")
	mustEqual(t, f.startLaunchedCalls, 1, "startLaunchedApp calls")

	res := readResultFile(t, env.appDir)
	mustEqual(t, res.SchemaVersion, schemaVersion, "result schema")
	mustEqual(t, res.Status, statusOK, "result status")
	mustEqual(t, res.FromVersion, testOldVersion, "result from_version")
	mustEqual(t, res.ToVersion, testNewVersion, "result to_version")
	mustContain(t, res.Message, "已更新到 v2.0.0", "result message")
	if res.FinishedAt == "" {
		t.Error("result finished_at is empty")
	}
	// The helper never acknowledges its own result; the client does that.
	if res.Acknowledged {
		t.Error("result acknowledged = true, want false (acknowledged by the client)")
	}
	if res.StartedAt == "" {
		t.Error("result started_at is empty")
	}

	tx := readTxFile(t, env.appDir)
	mustEqual(t, tx.Phase, phaseCommitted, "tx phase")
	mustEqual(t, tx.NewPID, 4242, "tx new_pid")
	mustEqual(t, tx.LaunchToken, testToken, "tx launch_token")
	mustEqual(t, tx.FromVersion, testOldVersion, "tx from_version")
	mustEqual(t, tx.ToVersion, testNewVersion, "tx to_version")
	mustEqual(t, tx.Mode, "standalone", "tx mode")
	if !tx.OldManifestExisted {
		t.Error("tx old_manifest_existed = false, want true")
	}
	for _, want := range []string{"vela.exe", "vela-server.exe", "data", "old-only.dll", "new-only.dll", "package-manifest.json"} {
		found := false
		for _, n := range tx.ManagedTop {
			if strings.EqualFold(n, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("tx managed_top = %v, missing %q", tx.ManagedTop, want)
		}
	}

	assertNewProgram(t, env.appDir, env.newFiles, env.newManifest)
	assertBackupIntact(t, env.appDir, env.oldManifest)
	assertDBFiles(t, env.appDir, "OLD-DB-CONTENT")
	assertProtectedAndUserFiles(t, env.appDir)

	// staging, downloads and pending are cleaned up.
	mustNotExist(t, stagingRootDir(env.appDir))
	mustNotExist(t, pendingPath(env.appDir))
	mustNotExist(t, startupFailedPath(env.appDir))
	mustNotExist(t, env.zipPath)
	entries, err := os.ReadDir(downloadsDir(env.appDir))
	if err != nil {
		t.Fatalf("read downloads dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("downloads dir not empty after success: %v", entries)
	}

	// OS boundaries: parent wait, install cleanup, standalone port check, two
	// disk checks; no rollback helpers.
	if len(f.parentExitCalls) != 1 || f.parentExitCalls[0] != 4242 {
		t.Errorf("waitForParentExit calls = %v, want [4242]", f.parentExitCalls)
	}
	if len(f.cleanupInstallCalls) != 1 || f.cleanupInstallCalls[0] != env.appDir {
		t.Errorf("cleanupInstallProcesses calls = %v, want [%s]", f.cleanupInstallCalls, env.appDir)
	}
	mustEqual(t, f.portCalls, 1, "checkStandalonePort calls")
	mustEqual(t, f.diskCalls, 2, "diskFreeBytes calls")
	if len(f.cleanupAppCalls) != 0 {
		t.Errorf("cleanupAppProcesses calls = %v, want none", f.cleanupAppCalls)
	}
	if len(f.startOldCalls) != 0 {
		t.Errorf("startOldApp calls = %v, want none", f.startOldCalls)
	}

	logText := mustReadString(t, logPath(env.appDir))
	for _, want := range []string{"[plan]", "[parent]", "[cleanup]", "[port]", "[disk]", "[extract]", "[managed]", "[backup]", "[swap]", "[launch]", "[handshake]", "status=ok"} {
		mustContain(t, logText, want, "updater.log")
	}
}

func TestApplyLockedStartupFailedRollsBack(t *testing.T) {
	env := newApplyEnv(t)
	f := env.fake
	f.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		writeStartupFailedFile(t, appDir, testToken, "boom: renderer init failed")
		return &launchedProcess{pid: 5151, done: make(chan error, 1)}, nil
	}

	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 0, "applyLocked exit code after rollback")

	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusRolledBack, "result status")
	mustContain(t, res.Message, "boom: renderer init failed", "result message")
	if res.FinishedAt == "" {
		t.Error("result finished_at is empty")
	}

	tx := readTxFile(t, env.appDir)
	mustEqual(t, tx.Phase, phaseRolledBack, "tx phase")
	mustContain(t, tx.Message, "boom: renderer init failed", "tx message")

	assertOldProgram(t, env.appDir, env.oldManifest)
	assertBackupIntact(t, env.appDir, env.oldManifest)
	assertDBFiles(t, env.appDir, "OLD-DB-CONTENT")
	assertProtectedAndUserFiles(t, env.appDir)
	mustNotExist(t, stagingRootDir(env.appDir))
	mustNotExist(t, pendingPath(env.appDir))
	mustNotExist(t, env.zipPath)

	if len(f.cleanupAppCalls) != 1 || f.cleanupAppCalls[0] != env.appDir {
		t.Errorf("cleanupAppProcesses calls = %v, want [%s]", f.cleanupAppCalls, env.appDir)
	}
	if len(f.startOldCalls) != 1 || f.startOldCalls[0] != env.appDir {
		t.Errorf("startOldApp calls = %v, want [%s]", f.startOldCalls, env.appDir)
	}
	logText := mustReadString(t, logPath(env.appDir))
	mustContain(t, logText, "已回滚程序文件", "updater.log")
}

func TestApplyLockedExitBeforeReadyRollsBack(t *testing.T) {
	for _, exitCode := range []int{0, 1} {
		t.Run(fmt.Sprintf("exit %d", exitCode), func(t *testing.T) {
			env := newApplyEnv(t)
			f := env.fake
			f.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
				done := make(chan error, 1)
				go func() {
					time.Sleep(15 * time.Millisecond)
					if exitCode == 0 {
						done <- nil
					} else {
						done <- fakeExitErr(exitCode)
					}
				}()
				return &launchedProcess{pid: 6262, done: done}, nil
			}

			rc := env.run(fastApplyOptions())
			mustEqual(t, rc, 0, "applyLocked exit code after rollback")

			res := readResultFile(t, env.appDir)
			mustEqual(t, res.Status, statusRolledBack, "result status")
			mustContain(t, res.Message, fmt.Sprintf("退出码 %d", exitCode), "result message")

			tx := readTxFile(t, env.appDir)
			mustEqual(t, tx.Phase, phaseRolledBack, "tx phase")

			assertOldProgram(t, env.appDir, env.oldManifest)
			assertBackupIntact(t, env.appDir, env.oldManifest)
			assertDBFiles(t, env.appDir, "OLD-DB-CONTENT")
			assertProtectedAndUserFiles(t, env.appDir)
			mustNotExist(t, stagingRootDir(env.appDir))
			mustNotExist(t, pendingPath(env.appDir))
			mustNotExist(t, env.zipPath)
			if len(f.startOldCalls) != 1 {
				t.Errorf("startOldApp calls = %v, want 1", f.startOldCalls)
			}
			if len(f.cleanupAppCalls) != 1 {
				t.Errorf("cleanupAppProcesses calls = %v, want 1", f.cleanupAppCalls)
			}
		})
	}
}

func TestApplyLockedReadyThenExitIsOK(t *testing.T) {
	env := newApplyEnv(t)
	f := env.fake
	f.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		// The new version becomes ready and then exits immediately: the ready
		// signal must win over the exit.
		writeReadyFile(t, appDir, testToken, testNewVersion, testNewBuild, 7373)
		done := make(chan error, 1)
		done <- nil
		return &launchedProcess{pid: 7373, done: done}, nil
	}

	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 0, "applyLocked exit code")
	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusOK, "result status")
	tx := readTxFile(t, env.appDir)
	mustEqual(t, tx.Phase, phaseCommitted, "tx phase")
	assertNewProgram(t, env.appDir, env.newFiles, env.newManifest)
	assertBackupIntact(t, env.appDir, env.oldManifest)
	if len(f.startOldCalls) != 0 || len(f.cleanupAppCalls) != 0 {
		t.Errorf("unexpected rollback: startOld=%v cleanupApp=%v", f.startOldCalls, f.cleanupAppCalls)
	}
}

func TestApplyLockedTimeoutDoesNotRollback(t *testing.T) {
	env := newApplyEnv(t)
	f := env.fake
	f.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		// Still running, no handshake files ever appear.
		return &launchedProcess{pid: 8484, done: make(chan error, 1)}, nil
	}
	opts := fastApplyOptions()
	opts.ReadyTimeout = 60 * time.Millisecond

	start := time.Now()
	rc := env.run(opts)
	elapsed := time.Since(start)
	mustEqual(t, rc, 1, "applyLocked exit code on timeout")
	if elapsed < 50*time.Millisecond {
		t.Errorf("applyLocked returned after %s, expected to wait for ReadyTimeout", elapsed)
	}

	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusTimeout, "result status")
	mustContain(t, res.Message, "未回滚", "result message")

	tx := readTxFile(t, env.appDir)
	mustEqual(t, tx.Phase, phaseLaunched, "tx phase must stay launched")
	mustContain(t, tx.Message, "超时", "tx message")

	// New program stays installed; backup and zip are kept; DB untouched.
	assertNewProgram(t, env.appDir, env.newFiles, env.newManifest)
	assertBackupIntact(t, env.appDir, env.oldManifest)
	assertDBFiles(t, env.appDir, "OLD-DB-CONTENT")
	assertProtectedAndUserFiles(t, env.appDir)
	mustExist(t, env.zipPath)
	mustNotExist(t, stagingRootDir(env.appDir))
	mustNotExist(t, pendingPath(env.appDir))
	if len(f.startOldCalls) != 0 {
		t.Errorf("startOldApp calls = %v, want none", f.startOldCalls)
	}
	if len(f.cleanupAppCalls) != 0 {
		t.Errorf("cleanupAppProcesses calls = %v, want none", f.cleanupAppCalls)
	}
	logText := mustReadString(t, logPath(env.appDir))
	mustContain(t, logText, "status=timeout", "updater.log")
}

func TestApplyLockedIgnoresOldTokenHandshake(t *testing.T) {
	t.Run("old ready ignored until matching ready", func(t *testing.T) {
		env := newApplyEnv(t)
		env.fake.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
			// Stale ready + startup-failed with the previous token must be
			// ignored; the matching ready arrives later.
			if err := writeReadyErr(appDir, testOldToken, testNewVersion, testNewBuild, 9191); err != nil {
				t.Errorf("write old ready: %v", err)
			}
			if err := writeStartupFailedErr(appDir, testOldToken, "stale failure"); err != nil {
				t.Errorf("write old startup-failed: %v", err)
			}
			go func() {
				time.Sleep(25 * time.Millisecond)
				if err := writeReadyErr(appDir, testToken, testNewVersion, testNewBuild, 9191); err != nil {
					t.Errorf("write matching ready: %v", err)
				}
			}()
			return &launchedProcess{pid: 9191, done: make(chan error, 1)}, nil
		}

		rc := env.run(fastApplyOptions())
		mustEqual(t, rc, 0, "applyLocked exit code")
		mustEqual(t, readResultFile(t, env.appDir).Status, statusOK, "result status")
		mustEqual(t, readTxFile(t, env.appDir).Phase, phaseCommitted, "tx phase")
		assertNewProgram(t, env.appDir, env.newFiles, env.newManifest)
		logText := mustReadString(t, logPath(env.appDir))
		mustContain(t, logText, "忽略尚未匹配的就绪信号", "updater.log")
		mustContain(t, logText, "旧 token", "updater.log")
	})

	t.Run("old ready only times out without rollback", func(t *testing.T) {
		env := newApplyEnv(t)
		env.fake.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
			if err := writeReadyErr(appDir, testOldToken, testNewVersion, testNewBuild, 9292); err != nil {
				t.Errorf("write old ready: %v", err)
			}
			return &launchedProcess{pid: 9292, done: make(chan error, 1)}, nil
		}
		opts := fastApplyOptions()
		opts.ReadyTimeout = 60 * time.Millisecond

		rc := env.run(opts)
		mustEqual(t, rc, 1, "applyLocked exit code")
		mustEqual(t, readResultFile(t, env.appDir).Status, statusTimeout, "result status")
		mustEqual(t, readTxFile(t, env.appDir).Phase, phaseLaunched, "tx phase")
		assertNewProgram(t, env.appDir, env.newFiles, env.newManifest)
		logText := mustReadString(t, logPath(env.appDir))
		mustContain(t, logText, "旧 token", "updater.log")
	})

	t.Run("old startup-failed only times out without rollback", func(t *testing.T) {
		env := newApplyEnv(t)
		env.fake.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
			if err := writeStartupFailedErr(appDir, testOldToken, "stale failure"); err != nil {
				t.Errorf("write old startup-failed: %v", err)
			}
			return &launchedProcess{pid: 9393, done: make(chan error, 1)}, nil
		}
		opts := fastApplyOptions()
		opts.ReadyTimeout = 60 * time.Millisecond

		rc := env.run(opts)
		mustEqual(t, rc, 1, "applyLocked exit code")
		mustEqual(t, readResultFile(t, env.appDir).Status, statusTimeout, "result status")
		mustEqual(t, readTxFile(t, env.appDir).Phase, phaseLaunched, "tx phase")
		logText := mustReadString(t, logPath(env.appDir))
		mustContain(t, logText, "忽略旧 token 的 startup-failed.json", "updater.log")
	})

	t.Run("matching token but wrong fields times out", func(t *testing.T) {
		env := newApplyEnv(t)
		env.fake.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
			if err := writeReadyErr(appDir, testToken, "9.9.9", testNewBuild+1, 9494); err != nil {
				t.Errorf("write mismatched ready: %v", err)
			}
			return &launchedProcess{pid: 9494, done: make(chan error, 1)}, nil
		}
		opts := fastApplyOptions()
		opts.ReadyTimeout = 60 * time.Millisecond

		rc := env.run(opts)
		mustEqual(t, rc, 1, "applyLocked exit code")
		mustEqual(t, readResultFile(t, env.appDir).Status, statusTimeout, "result status")
		assertNewProgram(t, env.appDir, env.newFiles, env.newManifest)
		logText := mustReadString(t, logPath(env.appDir))
		mustContain(t, logText, "version/build/pid 不符", "updater.log")
	})
}

func TestApplyLockedNotApplied(t *testing.T) {
	cases := []struct {
		name        string
		setup       func(t *testing.T, env *applyEnv)
		wantMsg     string
		wantRestart bool
		check       func(t *testing.T, env *applyEnv)
		// oldManifest overrides the expected appDir manifest when the test
		// intentionally corrupts it.
		oldManifest []byte
	}{
		{
			name: "parent exit timeout",
			setup: func(t *testing.T, env *applyEnv) {
				env.fake.parentExit = false
			},
			wantMsg: "等待客户端退出超时",
			check: func(t *testing.T, env *applyEnv) {
				mustEqual(t, env.fake.diskCalls, 0, "diskFreeBytes calls")
			},
		},
		{
			name: "other instance running",
			setup: func(t *testing.T, env *applyEnv) {
				env.fake.otherPIDs = []int{777, 778}
			},
			wantMsg: "其他 Vela 实例",
			check: func(t *testing.T, env *applyEnv) {
				mustContain(t, readResultFile(t, env.appDir).Message, "777", "result message")
				if len(env.fake.cleanupInstallCalls) != 0 {
					t.Errorf("cleanupInstallProcesses calls = %v, want none", env.fake.cleanupInstallCalls)
				}
			},
		},
		{
			name: "enumerate processes error",
			setup: func(t *testing.T, env *applyEnv) {
				env.fake.findErr = errors.New("snapshot failed")
			},
			wantMsg: "枚举 Vela 进程失败",
		},
		{
			name: "cleanup install processes error",
			setup: func(t *testing.T, env *applyEnv) {
				env.fake.cleanupInstallErr = errors.New("server busy")
			},
			wantMsg: "清理本安装目录的服务/媒体进程失败",
		},
		{
			name: "standalone port busy",
			setup: func(t *testing.T, env *applyEnv) {
				env.fake.portErr = errors.New("address already in use")
			},
			wantMsg: "127.0.0.1:7788",
			check: func(t *testing.T, env *applyEnv) {
				mustEqual(t, env.fake.portCalls, 1, "checkStandalonePort calls")
			},
		},
		{
			name: "disk free error before extract",
			setup: func(t *testing.T, env *applyEnv) {
				env.fake.diskErr = errors.New("no volume info")
			},
			wantMsg:     "无法读取磁盘可用空间",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustEqual(t, env.fake.diskCalls, 1, "diskFreeBytes calls")
			},
		},
		{
			name: "disk insufficient before extract",
			setup: func(t *testing.T, env *applyEnv) {
				dbSize := dbSnapshotSize(env.appDir)
				need := env.plan.InstalledSize + dbSize + freeSpaceMargin
				env.fake.diskFreeFn = func(call int, path string) (int64, error) {
					return need - 1, nil
				}
			},
			wantMsg:     "磁盘空闲空间不足",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustContain(t, readResultFile(t, env.appDir).Message, "解压前至少需要", "result message")
				mustEqual(t, env.fake.diskCalls, 1, "diskFreeBytes calls")
				// Extraction never started; zip is kept.
				mustExist(t, env.zipPath)
				mustNotExist(t, backupProgramDir(env.appDir))
			},
		},
		{
			name: "disk insufficient after extract",
			setup: func(t *testing.T, env *applyEnv) {
				dbSize := dbSnapshotSize(env.appDir)
				env.fake.diskFreeFn = func(call int, path string) (int64, error) {
					if call == 1 {
						return 10 << 30, nil
					}
					return dbSize + freeSpaceMargin - 1, nil
				}
			},
			wantMsg:     "备份数据库快照与余量",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustEqual(t, env.fake.diskCalls, 2, "diskFreeBytes calls")
				mustExist(t, env.zipPath)
				mustNotExist(t, stagingRootDir(env.appDir))
				mustNotExist(t, backupProgramDir(env.appDir))
			},
		},
		{
			name: "disk free error after extract",
			setup: func(t *testing.T, env *applyEnv) {
				env.fake.diskFreeFn = func(call int, path string) (int64, error) {
					if call == 1 {
						return 10 << 30, nil
					}
					return 0, errors.New("volume vanished")
				}
			},
			wantMsg:     "无法读取磁盘可用空间",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustEqual(t, env.fake.diskCalls, 2, "diskFreeBytes calls")
				mustExist(t, env.zipPath)
				mustNotExist(t, stagingRootDir(env.appDir))
				mustNotExist(t, backupProgramDir(env.appDir))
			},
		},
		{
			name: "zip hash mismatch deletes zip",
			setup: func(t *testing.T, env *applyEnv) {
				env.plan.ZipSHA256 = strings.Repeat("f", 64)
			},
			wantMsg:     "SHA-256 不符",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustNotExist(t, env.zipPath)
				mustNotExist(t, backupProgramDir(env.appDir))
			},
		},
		{
			name: "zip size mismatch deletes zip",
			setup: func(t *testing.T, env *applyEnv) {
				env.plan.ZipSize++
			},
			wantMsg:     "大小不符",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustNotExist(t, env.zipPath)
				mustNotExist(t, backupProgramDir(env.appDir))
			},
		},
		{
			name: "corrupt payload manifest",
			setup: func(t *testing.T, env *applyEnv) {
				env.installZip(t, []byte(`{"schema_version": 1, "version": "2.0.0"`), nil)
			},
			wantMsg:     "更新包内容校验失败",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustContain(t, readResultFile(t, env.appDir).Message, "解析 package-manifest.json 失败", "result message")
				mustNotExist(t, env.zipPath)
				mustNotExist(t, stagingRootDir(env.appDir))
				mustNotExist(t, backupProgramDir(env.appDir))
			},
		},
		{
			name: "payload manifest installed_size mismatch",
			setup: func(t *testing.T, env *applyEnv) {
				env.plan.InstalledSize++
			},
			wantMsg:     "更新包内容校验失败",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustContain(t, readResultFile(t, env.appDir).Message, "installed_size", "result message")
				mustNotExist(t, env.zipPath)
				mustNotExist(t, stagingRootDir(env.appDir))
			},
		},
		{
			name: "payload file hash mismatch",
			setup: func(t *testing.T, env *applyEnv) {
				env.installZip(t, nil, func(entries []zipSpec) []zipSpec {
					for i := range entries {
						if strings.HasSuffix(entries[i].name, "/vela.exe") {
							entries[i].data = []byte("XEW-VELA")
						}
					}
					return entries
				})
			},
			wantMsg:     "更新包内容校验失败",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustContain(t, readResultFile(t, env.appDir).Message, "SHA-256 不符", "result message")
				mustNotExist(t, env.zipPath)
				mustNotExist(t, stagingRootDir(env.appDir))
			},
		},
		{
			name: "payload missing required file",
			setup: func(t *testing.T, env *applyEnv) {
				env.installZip(t, nil, func(entries []zipSpec) []zipSpec {
					out := entries[:0]
					for _, e := range entries {
						if strings.HasSuffix(e.name, "/data/app.so") {
							continue
						}
						out = append(out, e)
					}
					return out
				})
			},
			wantMsg:     "更新包内容校验失败",
			wantRestart: true,
			check: func(t *testing.T, env *applyEnv) {
				mustContain(t, readResultFile(t, env.appDir).Message, "缺少清单文件：data/app.so", "result message")
				mustNotExist(t, env.zipPath)
				mustNotExist(t, stagingRootDir(env.appDir))
			},
		},
		{
			name: "corrupt old manifest",
			setup: func(t *testing.T, env *applyEnv) {
				mustWriteString(t, filepath.Join(env.appDir, manifestName), `{"schema_version": 1, "files": [`)
			},
			wantMsg:     "旧 package-manifest.json 校验失败",
			wantRestart: true,
			oldManifest: []byte(`{"schema_version": 1, "files": [`),
			check: func(t *testing.T, env *applyEnv) {
				mustContain(t, readResultFile(t, env.appDir).Message, "旧 package-manifest.json 非法", "result message")
				mustExist(t, env.zipPath)
				mustNotExist(t, stagingRootDir(env.appDir))
				mustNotExist(t, backupProgramDir(env.appDir))
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newApplyEnv(t)
			tc.setup(t, env)
			rc := env.run(fastApplyOptions())
			mustEqual(t, rc, 1, "applyLocked exit code")

			res := readResultFile(t, env.appDir)
			mustEqual(t, res.Status, statusNotApplied, "result status")
			mustContain(t, res.Message, tc.wantMsg, "result message")
			if res.FinishedAt == "" {
				t.Error("result finished_at is empty")
			}
			if res.FromVersion != testOldVersion || res.ToVersion != testNewVersion {
				t.Errorf("result versions = %s -> %s, want %s -> %s", res.FromVersion, res.ToVersion, testOldVersion, testNewVersion)
			}

			// Old program and DB are untouched; no backup/swap happened.
			expectedOldManifest := env.oldManifest
			if tc.oldManifest != nil {
				expectedOldManifest = tc.oldManifest
			}
			assertOldProgram(t, env.appDir, expectedOldManifest)
			assertDBFiles(t, env.appDir, "OLD-DB-CONTENT")
			assertProtectedAndUserFiles(t, env.appDir)
			mustNotExist(t, pendingPath(env.appDir))
			if tc.wantRestart {
				if len(env.fake.startOldCalls) != 1 || env.fake.startOldCalls[0] != env.appDir {
					t.Errorf("startOldApp calls = %v, want [%s] for a pre-replacement failure after parent exit", env.fake.startOldCalls, env.appDir)
				}
			} else if len(env.fake.startOldCalls) != 0 {
				t.Errorf("startOldApp calls = %v, want none for %s", env.fake.startOldCalls, tc.name)
			}
			if len(env.fake.cleanupAppCalls) != 0 {
				t.Errorf("cleanupAppProcesses calls = %v, want none for not_applied", env.fake.cleanupAppCalls)
			}
			mustEqual(t, env.fake.startLaunchedCalls, 0, "startLaunchedApp calls")
			if tc.check != nil {
				tc.check(t, env)
			}
		})
	}
}

func TestApplyLockedConnectModeSkipsPortCheck(t *testing.T) {
	env := newApplyEnv(t)
	env.plan.Mode = "connect"
	env.fake.portErr = errors.New("port busy, but connect mode must not care")
	env.fake.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		writeReadyFile(t, appDir, testToken, testNewVersion, testNewBuild, 3131)
		return &launchedProcess{pid: 3131, done: make(chan error, 1)}, nil
	}
	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 0, "applyLocked exit code")
	mustEqual(t, readResultFile(t, env.appDir).Status, statusOK, "result status")
	mustEqual(t, env.fake.portCalls, 0, "checkStandalonePort calls in connect mode")
	assertNewProgram(t, env.appDir, env.newFiles, env.newManifest)
}

func TestApplyLockedInvalidPlanDoesNotRestartOld(t *testing.T) {
	env := newApplyEnv(t)
	env.plan.ParentPID = 0
	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 1, "applyLocked exit code")
	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusNotApplied, "result status")
	mustContain(t, res.Message, "parent_pid", "result message")
	// Without a valid parent PID the helper cannot know whether the old client
	// is still running, so it must neither wait nor start another instance.
	if len(env.fake.parentExitCalls) != 0 {
		t.Errorf("waitForParentExit calls = %v, want none", env.fake.parentExitCalls)
	}
	if len(env.fake.startOldCalls) != 0 {
		t.Errorf("startOldApp calls = %v, want none", env.fake.startOldCalls)
	}
	mustExist(t, env.zipPath)
	assertOldProgram(t, env.appDir, env.oldManifest)
}

func TestApplyLockedBadZipPackageDeletesZipAndRestartsOld(t *testing.T) {
	env := newApplyEnv(t)
	env.installZip(t, nil, func(entries []zipSpec) []zipSpec {
		// A protected top-level entry inside the zip is an invalid package, not
		// an environment error. The zip was already hash-verified against the
		// plan, so it is the package itself that must be deleted.
		return append(entries, zipSpec{name: zipTopDir(testNewVersion) + "/bin/evil.exe", data: []byte("EVIL")})
	})
	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 1, "applyLocked exit code")
	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusNotApplied, "result status")
	mustContain(t, res.Message, "已删除损坏/不安全的 zip", "result message")
	mustNotExist(t, env.zipPath)
	mustNotExist(t, stagingRootDir(env.appDir))
	assertOldProgram(t, env.appDir, env.oldManifest)
	if len(env.fake.startOldCalls) != 1 || env.fake.startOldCalls[0] != env.appDir {
		t.Errorf("startOldApp calls = %v, want [%s]", env.fake.startOldCalls, env.appDir)
	}
}

func TestApplyLockedLaunchErrorRollsBack(t *testing.T) {
	env := newApplyEnv(t)
	f := env.fake
	f.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		return nil, errors.New("cannot start process")
	}
	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 0, "applyLocked exit code")

	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusNotApplied, "result status")
	mustContain(t, res.Message, "启动新版本失败", "result message")
	mustContain(t, res.Message, "cannot start process", "result message")

	tx := readTxFile(t, env.appDir)
	mustEqual(t, tx.Phase, phaseRolledBack, "tx phase")

	assertOldProgram(t, env.appDir, env.oldManifest)
	assertBackupIntact(t, env.appDir, env.oldManifest)
	assertDBFiles(t, env.appDir, "OLD-DB-CONTENT")
	mustNotExist(t, stagingRootDir(env.appDir))
	mustNotExist(t, pendingPath(env.appDir))
	mustNotExist(t, env.zipPath)
	if len(f.cleanupAppCalls) != 1 || f.cleanupAppCalls[0] != env.appDir {
		t.Errorf("cleanupAppProcesses calls = %v, want [%s]", f.cleanupAppCalls, env.appDir)
	}
	if len(f.startOldCalls) != 1 || f.startOldCalls[0] != env.appDir {
		t.Errorf("startOldApp calls = %v, want [%s]", f.startOldCalls, env.appDir)
	}
}

func TestApplyLockedRollbackCleanupFailure(t *testing.T) {
	env := newApplyEnv(t)
	f := env.fake
	f.cleanupAppErr = errors.New("cannot terminate new version")
	f.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		writeStartupFailedFile(t, appDir, testToken, "new version failed")
		return &launchedProcess{pid: 1212, done: make(chan error, 1)}, nil
	}
	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 1, "applyLocked exit code")

	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusFailed, "result status")
	mustContain(t, res.Message, "无法结束新版本进程", "result message")

	tx := readTxFile(t, env.appDir)
	mustEqual(t, tx.Phase, phaseFailed, "tx phase")

	// No rollback happened: the new program is still installed.
	assertNewProgram(t, env.appDir, env.newFiles, env.newManifest)
	assertBackupIntact(t, env.appDir, env.oldManifest)
	assertDBFiles(t, env.appDir, "OLD-DB-CONTENT")
	mustNotExist(t, pendingPath(env.appDir))
	mustNotExist(t, stagingRootDir(env.appDir))
	if len(f.startOldCalls) != 0 {
		t.Errorf("startOldApp calls = %v, want none when rollback aborted", f.startOldCalls)
	}
}

func TestApplyLockedRollbackRestoreFailure(t *testing.T) {
	env := newApplyEnv(t)
	f := env.fake
	f.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		// Simulate the backup vanishing while the new version starts up.
		if err := os.RemoveAll(backupProgramDir(appDir)); err != nil {
			t.Errorf("remove backup: %v", err)
		}
		writeStartupFailedFile(t, appDir, testToken, "new version failed")
		return &launchedProcess{pid: 1313, done: make(chan error, 1)}, nil
	}
	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 1, "applyLocked exit code")

	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusFailed, "result status")
	mustContain(t, res.Message, "自动回滚旧程序失败", "result message")

	tx := readTxFile(t, env.appDir)
	mustEqual(t, tx.Phase, phaseFailed, "tx phase")

	// New program remains because the restore failed.
	assertNewProgram(t, env.appDir, env.newFiles, env.newManifest)
	mustNotExist(t, backupProgramDir(env.appDir))
	mustNotExist(t, pendingPath(env.appDir))
	mustNotExist(t, stagingRootDir(env.appDir))
	if len(f.startOldCalls) != 0 {
		t.Errorf("startOldApp calls = %v, want none when restore failed", f.startOldCalls)
	}
}

func TestApplyLockedDBChangedByNewVersionSurvivesRollback(t *testing.T) {
	env := newApplyEnv(t)
	env.fake.startLaunched = func(exe, appDir, launchValue string) (*launchedProcess, error) {
		// The new version migrates the DB in place before failing.
		mustWriteString(t, filepath.Join(appDir, "vela-data", "vela.db"), "NEW-DB-CONTENT")
		writeStartupFailedFile(t, appDir, testToken, "migration then failure")
		return &launchedProcess{pid: 1414, done: make(chan error, 1)}, nil
	}
	rc := env.run(fastApplyOptions())
	mustEqual(t, rc, 0, "applyLocked exit code")

	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusRolledBack, "result status")

	// Program files roll back, but the DB is never restored from the snapshot.
	assertOldProgram(t, env.appDir, env.oldManifest)
	mustEqual(t, mustReadString(t, filepath.Join(env.appDir, "vela-data", "vela.db")), "NEW-DB-CONTENT", "db keeps new content")
	mustEqual(t, mustReadString(t, filepath.Join(backupDBDir(env.appDir), "vela.db")), "OLD-DB-CONTENT", "db snapshot keeps old content")
	mustEqual(t, mustReadString(t, filepath.Join(env.appDir, "vela-data", "vela.db-wal")), "OLD-WAL", "wal untouched")
}

func TestReadReadyMatch(t *testing.T) {
	env := newApplyEnv(t)
	plan := env.plan

	t.Run("matching", func(t *testing.T) {
		writeReadyFile(t, env.appDir, testToken, testNewVersion, testNewBuild, 4242)
		ok, present, mismatch := readReadyMatch(env.appDir, plan, 4242)
		if !ok || !present || mismatch != "" {
			t.Errorf("ok=%v present=%v mismatch=%q, want true/true/empty", ok, present, mismatch)
		}
	})
	t.Run("missing", func(t *testing.T) {
		if err := os.Remove(readyPath(env.appDir)); err != nil && !os.IsNotExist(err) {
			t.Fatalf("remove ready.json: %v", err)
		}
		mustNotExist(t, readyPath(env.appDir))
		ok, present, mismatch := readReadyMatch(env.appDir, plan, 4242)
		if ok || present || mismatch != "" {
			t.Errorf("ok=%v present=%v mismatch=%q, want false/false/empty", ok, present, mismatch)
		}
	})
	t.Run("invalid json", func(t *testing.T) {
		mustWriteString(t, readyPath(env.appDir), "{not json")
		ok, present, mismatch := readReadyMatch(env.appDir, plan, 4242)
		if ok || present || mismatch != "" {
			t.Errorf("ok=%v present=%v mismatch=%q, want false/false/empty", ok, present, mismatch)
		}
	})
	t.Run("bad schema", func(t *testing.T) {
		if err := writeJSONAtomic(readyPath(env.appDir), &Ready{SchemaVersion: 9, Token: testToken, Version: testNewVersion, Build: testNewBuild, PID: 4242}); err != nil {
			t.Fatalf("write ready: %v", err)
		}
		ok, present, mismatch := readReadyMatch(env.appDir, plan, 4242)
		if ok || !present || !strings.Contains(mismatch, "schema") {
			t.Errorf("ok=%v present=%v mismatch=%q, want false/true/schema", ok, present, mismatch)
		}
	})
	t.Run("old token", func(t *testing.T) {
		writeReadyFile(t, env.appDir, testOldToken, testNewVersion, testNewBuild, 4242)
		ok, present, mismatch := readReadyMatch(env.appDir, plan, 4242)
		if ok || !present || mismatch != "旧 token" {
			t.Errorf("ok=%v present=%v mismatch=%q, want false/true/旧 token", ok, present, mismatch)
		}
	})
	t.Run("wrong version build pid", func(t *testing.T) {
		writeReadyFile(t, env.appDir, testToken, "9.9.9", testNewBuild+1, 1111)
		ok, present, mismatch := readReadyMatch(env.appDir, plan, 4242)
		if ok || !present || !strings.Contains(mismatch, "version/build/pid 不符") {
			t.Errorf("ok=%v present=%v mismatch=%q, want false/true/version mismatch", ok, present, mismatch)
		}
	})
}

func TestReadStartupFailedMatch(t *testing.T) {
	env := newApplyEnv(t)
	plan := env.plan

	writeStartupFailedFile(t, env.appDir, testToken, "renderer failed")
	ok, msg, present := readStartupFailedMatch(env.appDir, plan)
	if !ok || !present || msg != "renderer failed" {
		t.Errorf("ok=%v msg=%q present=%v, want true/renderer failed/true", ok, msg, present)
	}

	writeStartupFailedFile(t, env.appDir, testOldToken, "stale")
	ok, msg, present = readStartupFailedMatch(env.appDir, plan)
	if ok || msg != "" || !present {
		t.Errorf("old token: ok=%v msg=%q present=%v, want false/empty/true", ok, msg, present)
	}

	if err := writeJSONAtomic(startupFailedPath(env.appDir), &StartupFailed{SchemaVersion: 9, Token: testToken, Message: "x"}); err != nil {
		t.Fatalf("write startup-failed: %v", err)
	}
	ok, msg, present = readStartupFailedMatch(env.appDir, plan)
	if ok || msg != "" || !present {
		t.Errorf("bad schema: ok=%v msg=%q present=%v, want false/empty/true", ok, msg, present)
	}

	mustWriteString(t, startupFailedPath(env.appDir), "{bad")
	ok, msg, present = readStartupFailedMatch(env.appDir, plan)
	if ok || msg != "" || present {
		t.Errorf("invalid json: ok=%v msg=%q present=%v, want false/empty/false", ok, msg, present)
	}

	if err := os.Remove(startupFailedPath(env.appDir)); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove startup-failed.json: %v", err)
	}
	mustNotExist(t, startupFailedPath(env.appDir))
	ok, msg, present = readStartupFailedMatch(env.appDir, plan)
	if ok || msg != "" || present {
		t.Errorf("missing: ok=%v msg=%q present=%v, want false/empty/false", ok, msg, present)
	}
}

func TestLaunchedProcessExited(t *testing.T) {
	p := &launchedProcess{pid: 1, done: make(chan error, 1)}
	if exited, err := p.exited(); exited || err != nil {
		t.Fatalf("before exit: exited=%v err=%v, want false/nil", exited, err)
	}
	p.done <- fakeExitErr(3)
	exited, err := p.exited()
	if !exited {
		t.Fatal("exited = false, want true")
	}
	var ee exitCoder
	if !errors.As(err, &ee) || ee.ExitCode() != 3 {
		t.Errorf("err = %v, want exit code 3", err)
	}
	// The done channel is consumed; a second call reports not exited.
	if exited, err := p.exited(); exited || err != nil {
		t.Errorf("after drain: exited=%v err=%v, want false/nil", exited, err)
	}
}
