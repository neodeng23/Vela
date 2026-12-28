package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// recoverOldFiles is the old installation after the conflict/user fixtures used
// by mid-transaction tests.
func recoverOldFiles() map[string][]byte {
	files := oldProgramFiles()
	files["conflict.dll"] = []byte("USER-CONFLICT")
	files["data/user-extra.txt"] = []byte("USER-DATA-EXTRA")
	return files
}

// recoverNewFiles is the new payload installed by mid-transaction tests.
func recoverNewFiles() map[string][]byte {
	files := newProgramFiles([]byte("NEW-LIBMPV"))
	files["conflict.dll"] = []byte("NEW-CONFLICT")
	return files
}

type recoverEnv struct {
	t           *testing.T
	appDir      string
	oldManifest []byte
	newManifest []byte
	tx          *Transaction
	fake        *fakeOS
}

// setupMidTransaction builds an installation that has been backed up and
// swapped to the new version, with transaction.json in the given phase and
// leftover staging/pending/handshake/download files.
func setupMidTransaction(t *testing.T, phase string) *recoverEnv {
	t.Helper()
	fake := newFakeOS(t)
	appDir := t.TempDir()
	oldManifest := writeOldApp(t, appDir)
	mustWriteString(t, filepath.Join(appDir, "conflict.dll"), "USER-CONFLICT")
	mustWriteString(t, filepath.Join(appDir, "data", "user-extra.txt"), "USER-DATA-EXTRA")

	newFiles := recoverNewFiles()
	newManifest := manifestFromFiles(t, testNewVersion, testNewBuild, newFiles)
	oldTop := manifestTopLevels(mustParseManifest(t, oldManifest))
	newTop := manifestTopLevels(mustParseManifest(t, newManifest))
	managed := unionTop(oldTop, newTop)
	managedSet := make(map[string]struct{}, len(managed))
	for _, n := range managed {
		managedSet[strings.ToLower(n)] = struct{}{}
	}
	payloadDir := filepath.Join(t.TempDir(), "payload")
	writePayloadDir(t, payloadDir, newFiles)
	if _, _, err := backupManagedProgram(appDir, managedSet, testToken); err != nil {
		t.Fatalf("backupManagedProgram: %v", err)
	}
	if err := swapPayload(payloadDir, appDir, newTop); err != nil {
		t.Fatalf("swapPayload: %v", err)
	}

	tx := &Transaction{
		SchemaVersion:      schemaVersion,
		Phase:              phase,
		AppDir:             appDir,
		Mode:               "standalone",
		FromVersion:        testOldVersion,
		ToVersion:          testNewVersion,
		FromBuild:          testOldBuild,
		ToBuild:            testNewBuild,
		LaunchToken:        testToken,
		StagingDir:         stagingVersionDir(appDir, testNewVersion),
		BackupProgramDir:   backupProgramDir(appDir),
		BackupDBDir:        backupDBDir(appDir),
		ManagedTop:         managed,
		NewTop:             newTop,
		OldManifestExisted: true,
		StartedAt:          nowRFC3339(),
		UpdatedAt:          nowRFC3339(),
	}
	if err := writeJSONAtomic(txPath(appDir), tx); err != nil {
		t.Fatalf("write transaction.json: %v", err)
	}

	// Leftovers that recovery must clean (or keep, depending on the phase).
	mustWriteString(t, filepath.Join(stagingVersionDir(appDir, testNewVersion), "junk.txt"), "STAGING-JUNK")
	mustWriteString(t, filepath.Join(downloadsDir(appDir), "stale.part"), "PART")
	if err := writeJSONAtomic(pendingPath(appDir), &Pending{SchemaVersion: schemaVersion, AppDir: appDir, ToVersion: testNewVersion}); err != nil {
		t.Fatalf("write pending.json: %v", err)
	}
	writeReadyFile(t, appDir, testToken, testNewVersion, testNewBuild, 4242)
	writeStartupFailedFile(t, appDir, testToken, "leftover failure")

	return &recoverEnv{t: t, appDir: appDir, oldManifest: oldManifest, newManifest: newManifest, tx: tx, fake: fake}
}

func (e *recoverEnv) newState(tx *Transaction) *runState {
	s := &runState{appDir: e.appDir, log: newUpdaterLog(e.appDir), tx: tx, startedAt: nowRFC3339()}
	e.t.Cleanup(s.log.close)
	return s
}

// assertNewProgramInstalled checks the new program, manifest and DB state of a
// mid-transaction installation.
func assertNewProgramInstalled(t *testing.T, appDir string, newManifest []byte) {
	t.Helper()
	assertAppFiles(t, appDir, recoverNewFiles())
	mustEqual(t, mustReadString(t, filepath.Join(appDir, manifestName)), string(newManifest), "new manifest")
	assertFilesAbsent(t, appDir, "old-only.dll", "data/user-extra.txt")
	assertDBFiles(t, appDir, "OLD-DB-CONTENT")
	assertProtectedAndUserFiles(t, appDir)
}

// assertOldProgramRestored checks the old program, manifest, user files and DB
// after a recover/rollback restore.
func assertOldProgramRestored(t *testing.T, appDir string, oldManifest []byte) {
	t.Helper()
	assertAppFiles(t, appDir, recoverOldFiles())
	mustEqual(t, mustReadString(t, filepath.Join(appDir, manifestName)), string(oldManifest), "old manifest")
	assertFilesAbsent(t, appDir, "new-only.dll", "newdir")
	assertDBFiles(t, appDir, "OLD-DB-CONTENT")
	assertProtectedAndUserFiles(t, appDir)
}

// assertBackupKept checks the backup of the old program, old manifest and DB
// snapshot is still intact.
func assertBackupKept(t *testing.T, appDir string, oldManifest []byte) {
	t.Helper()
	assertAppFiles(t, backupProgramDir(appDir), recoverOldFiles())
	mustEqual(t, mustReadString(t, filepath.Join(backupProgramDir(appDir), manifestName)), string(oldManifest), "backup old manifest")
	mustEqual(t, mustReadString(t, filepath.Join(backupDBDir(appDir), "vela.db")), "OLD-DB-CONTENT", "backup vela.db")
}

func assertRecoverLeftoversCleaned(t *testing.T, appDir string) {
	t.Helper()
	mustNotExist(t, stagingRootDir(appDir))
	mustNotExist(t, pendingPath(appDir))
	mustNotExist(t, readyPath(appDir))
	mustNotExist(t, startupFailedPath(appDir))
}

func TestRunRecoverRollbackPhases(t *testing.T) {
	for _, phase := range []string{phaseBackedUp, phaseSwapped} {
		t.Run(phase, func(t *testing.T) {
			env := setupMidTransaction(t, phase)
			tx, err := loadTransaction(env.appDir)
			if err != nil {
				t.Fatalf("loadTransaction: %v", err)
			}
			if tx == nil {
				t.Fatal("loadTransaction returned nil")
			}
			state := env.newState(tx)
			rc := runRecover(state, tx)
			mustEqual(t, rc, 0, "runRecover exit code")

			assertOldProgramRestored(t, env.appDir, env.oldManifest)
			assertBackupKept(t, env.appDir, env.oldManifest)
			assertRecoverLeftoversCleaned(t, env.appDir)
			// Downloads are not touched by a rollback recovery.
			mustEqual(t, mustReadString(t, filepath.Join(downloadsDir(env.appDir), "stale.part")), "PART", "downloads untouched")

			diskTx := readTxFile(t, env.appDir)
			mustEqual(t, diskTx.Phase, phaseRolledBack, "tx phase")
			mustEqual(t, diskTx.Message, "recover 恢复旧程序", "tx message")

			res := readResultFile(t, env.appDir)
			mustEqual(t, res.Status, statusNotApplied, "result status")
			mustContain(t, res.Message, "已恢复旧程序文件与旧清单", "result message")
			if res.FinishedAt == "" {
				t.Error("result finished_at is empty")
			}

			if len(env.fake.cleanupAppCalls) != 1 || env.fake.cleanupAppCalls[0] != env.appDir {
				t.Errorf("cleanupAppProcesses calls = %v, want [%s]", env.fake.cleanupAppCalls, env.appDir)
			}
			if len(env.fake.startOldCalls) != 1 || env.fake.startOldCalls[0] != env.appDir {
				t.Errorf("startOldApp calls = %v, want [%s]", env.fake.startOldCalls, env.appDir)
			}
			mustEqual(t, env.fake.startLaunchedCalls, 0, "startLaunchedApp calls")
		})
	}
}

// setupPreparedPartial builds the realistic prepared-phase crash state: the
// transaction was recorded and backup started, but only a subset of the old
// managed entries were moved to backup before the helper died. No new payload
// was swapped in.
func setupPreparedPartial(t *testing.T) *recoverEnv {
	t.Helper()
	fake := newFakeOS(t)
	appDir := t.TempDir()
	oldManifest := writeOldApp(t, appDir)
	mustWriteString(t, filepath.Join(appDir, "conflict.dll"), "USER-CONFLICT")
	mustWriteString(t, filepath.Join(appDir, "data", "user-extra.txt"), "USER-DATA-EXTRA")

	oldTop := manifestTopLevels(mustParseManifest(t, oldManifest))
	newFiles := recoverNewFiles()
	newManifest := manifestFromFiles(t, testNewVersion, testNewBuild, newFiles)
	newTop := manifestTopLevels(mustParseManifest(t, newManifest))
	managed := unionTop(oldTop, newTop)

	prev := backupPreviousDir(appDir)
	if err := os.MkdirAll(backupProgramDir(appDir), 0o755); err != nil {
		t.Fatalf("mkdir backup program: %v", err)
	}
	if err := os.MkdirAll(backupDBDir(appDir), 0o755); err != nil {
		t.Fatalf("mkdir backup db: %v", err)
	}
	if err := writeBackupMarker(prev, testToken); err != nil {
		t.Fatalf("write backup marker: %v", err)
	}
	for _, name := range []string{"vela.exe", "data"} {
		if err := os.Rename(filepath.Join(appDir, name), filepath.Join(backupProgramDir(appDir), name)); err != nil {
			t.Fatalf("move %s to backup: %v", name, err)
		}
	}

	tx := &Transaction{
		SchemaVersion:      schemaVersion,
		Phase:              phasePrepared,
		AppDir:             appDir,
		Mode:               "standalone",
		FromVersion:        testOldVersion,
		ToVersion:          testNewVersion,
		FromBuild:          testOldBuild,
		ToBuild:            testNewBuild,
		LaunchToken:        testToken,
		StagingDir:         stagingVersionDir(appDir, testNewVersion),
		BackupProgramDir:   backupProgramDir(appDir),
		BackupDBDir:        backupDBDir(appDir),
		ManagedTop:         managed,
		NewTop:             newTop,
		OldManifestExisted: true,
		StartedAt:          nowRFC3339(),
		UpdatedAt:          nowRFC3339(),
	}
	if err := writeJSONAtomic(txPath(appDir), tx); err != nil {
		t.Fatalf("write transaction.json: %v", err)
	}
	// Leftovers that recovery must clean (or keep, depending on the function).
	mustWriteString(t, filepath.Join(stagingVersionDir(appDir, testNewVersion), "junk.txt"), "STAGING-JUNK")
	mustWriteString(t, filepath.Join(downloadsDir(appDir), "stale.part"), "PART")
	if err := writeJSONAtomic(pendingPath(appDir), &Pending{SchemaVersion: schemaVersion, AppDir: appDir, ToVersion: testNewVersion}); err != nil {
		t.Fatalf("write pending.json: %v", err)
	}
	writeReadyFile(t, appDir, testToken, testNewVersion, testNewBuild, 4242)
	writeStartupFailedFile(t, appDir, testToken, "leftover failure")

	return &recoverEnv{t: t, appDir: appDir, oldManifest: oldManifest, newManifest: newManifest, tx: tx, fake: fake}
}

func TestRunRecoverPreparedPartialBackup(t *testing.T) {
	env := setupPreparedPartial(t)
	tx, err := loadTransaction(env.appDir)
	if err != nil || tx == nil {
		t.Fatalf("loadTransaction: tx=%v err=%v", tx, err)
	}
	// Only these two entries were moved; the old server and old manifest were
	// never backed up and still live in appDir.
	mustNotExist(t, filepath.Join(env.appDir, "vela.exe"))
	mustNotExist(t, filepath.Join(env.appDir, "data", "app.so"))
	mustExist(t, filepath.Join(env.appDir, "vela-server.exe"))
	mustExist(t, filepath.Join(env.appDir, manifestName))

	state := env.newState(tx)
	rc := runRecover(state, tx)
	mustEqual(t, rc, 0, "runRecover exit code")

	// All old files are back. The unbacked old server, manifest, user conflict
	// file and user extras were never deleted.
	assertOldProgramRestored(t, env.appDir, env.oldManifest)
	mustEqual(t, mustReadString(t, filepath.Join(env.appDir, "conflict.dll")), "USER-CONFLICT", "user conflict file kept")
	mustEqual(t, mustReadString(t, filepath.Join(env.appDir, "data", "user-extra.txt")), "USER-DATA-EXTRA", "user extra file kept")
	// Backup entries are copied back, not moved out of backup.
	mustEqual(t, mustReadString(t, filepath.Join(backupProgramDir(env.appDir), "vela.exe")), "OLD-VELA", "backup vela.exe kept")
	mustEqual(t, mustReadString(t, filepath.Join(backupProgramDir(env.appDir), "data", "app.so")), "OLD-APP-SO", "backup data kept")
	mustExist(t, filepath.Join(backupPreviousDir(env.appDir), backupMarkerFileName))
	mustNotExist(t, filepath.Join(backupProgramDir(env.appDir), "vela-server.exe"))

	assertRecoverLeftoversCleaned(t, env.appDir)
	mustEqual(t, mustReadString(t, filepath.Join(downloadsDir(env.appDir), "stale.part")), "PART", "downloads untouched")

	diskTx := readTxFile(t, env.appDir)
	mustEqual(t, diskTx.Phase, phaseRolledBack, "tx phase")
	mustEqual(t, diskTx.Message, "recover 恢复旧程序", "tx message")
	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusNotApplied, "result status")
	mustContain(t, res.Message, "已把备份中的 2 个旧程序条目恢复到安装目录", "result message")
	if len(env.fake.cleanupAppCalls) != 1 || len(env.fake.startOldCalls) != 1 {
		t.Errorf("process calls: cleanupApp=%v startOld=%v, want one each", env.fake.cleanupAppCalls, env.fake.startOldCalls)
	}
}

func TestRunRecoverPreparedEmptyOrStaleBackup(t *testing.T) {
	t.Run("no backup yet keeps all old files", func(t *testing.T) {
		fake := newFakeOS(t)
		appDir := t.TempDir()
		oldManifest := writeOldApp(t, appDir)
		oldTop := manifestTopLevels(mustParseManifest(t, oldManifest))
		newManifest := manifestFromFiles(t, testNewVersion, testNewBuild, recoverNewFiles())
		newTop := manifestTopLevels(mustParseManifest(t, newManifest))
		tx := &Transaction{
			SchemaVersion: schemaVersion, Phase: phasePrepared, AppDir: appDir, Mode: "standalone",
			FromVersion: testOldVersion, ToVersion: testNewVersion, FromBuild: testOldBuild, ToBuild: testNewBuild,
			LaunchToken: testToken, StagingDir: stagingVersionDir(appDir, testNewVersion),
			BackupProgramDir: backupProgramDir(appDir), BackupDBDir: backupDBDir(appDir),
			ManagedTop: unionTop(oldTop, newTop), NewTop: newTop, OldManifestExisted: true,
			StartedAt: nowRFC3339(), UpdatedAt: nowRFC3339(),
		}
		if err := writeJSONAtomic(txPath(appDir), tx); err != nil {
			t.Fatalf("write tx: %v", err)
		}
		state := &runState{appDir: appDir, log: newUpdaterLog(appDir), tx: tx, startedAt: nowRFC3339()}
		t.Cleanup(state.log.close)
		rc := runRecover(state, tx)
		mustEqual(t, rc, 0, "runRecover exit code")
		assertOldProgram(t, appDir, oldManifest)
		assertDBFiles(t, appDir, "OLD-DB-CONTENT")
		assertProtectedAndUserFiles(t, appDir)
		res := readResultFile(t, appDir)
		mustEqual(t, res.Status, statusNotApplied, "result status")
		mustContain(t, res.Message, "备份中没有属于本次事务的旧条目", "result message")
		mustEqual(t, readTxFile(t, appDir).Phase, phaseRolledBack, "tx phase")
		if len(fake.startOldCalls) != 1 {
			t.Errorf("startOldApp calls = %v, want 1", fake.startOldCalls)
		}
	})

	t.Run("stale backup from earlier transaction is not copied", func(t *testing.T) {
		fake := newFakeOS(t)
		appDir := t.TempDir()
		oldManifest := writeOldApp(t, appDir)
		// The previous update's backup remains in backup/previous and has a
		// different launch token. It must never overwrite the current program.
		stale := backupProgramDir(appDir)
		if err := os.MkdirAll(stale, 0o755); err != nil {
			t.Fatalf("mkdir stale backup: %v", err)
		}
		mustWriteString(t, filepath.Join(stale, "vela.exe"), "STALE-GENERATION-VELA")
		mustWriteString(t, filepath.Join(stale, "vela-server.exe"), "STALE-GENERATION-SERVER")
		if err := writeBackupMarker(backupPreviousDir(appDir), strings.Repeat("a", 32)); err != nil {
			t.Fatalf("write stale marker: %v", err)
		}
		oldTop := manifestTopLevels(mustParseManifest(t, oldManifest))
		newManifest := manifestFromFiles(t, testNewVersion, testNewBuild, recoverNewFiles())
		newTop := manifestTopLevels(mustParseManifest(t, newManifest))
		tx := &Transaction{
			SchemaVersion: schemaVersion, Phase: phasePrepared, AppDir: appDir, Mode: "standalone",
			FromVersion: testOldVersion, ToVersion: testNewVersion, FromBuild: testOldBuild, ToBuild: testNewBuild,
			LaunchToken: testToken, StagingDir: stagingVersionDir(appDir, testNewVersion),
			BackupProgramDir: stale, BackupDBDir: backupDBDir(appDir),
			ManagedTop: unionTop(oldTop, newTop), NewTop: newTop, OldManifestExisted: true,
			StartedAt: nowRFC3339(), UpdatedAt: nowRFC3339(),
		}
		if err := writeJSONAtomic(txPath(appDir), tx); err != nil {
			t.Fatalf("write tx: %v", err)
		}
		state := &runState{appDir: appDir, log: newUpdaterLog(appDir), tx: tx, startedAt: nowRFC3339()}
		t.Cleanup(state.log.close)
		rc := runRecover(state, tx)
		mustEqual(t, rc, 0, "runRecover exit code")
		// Current program is untouched, not replaced by the stale backup.
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela.exe")), "OLD-VELA", "current vela.exe kept")
		assertOldProgram(t, appDir, oldManifest)
		mustEqual(t, mustReadString(t, filepath.Join(stale, "vela.exe")), "STALE-GENERATION-VELA", "stale backup kept")
		res := readResultFile(t, appDir)
		mustEqual(t, res.Status, statusNotApplied, "result status")
		mustContain(t, res.Message, "备份中没有属于本次事务的旧条目", "result message")
		mustEqual(t, readTxFile(t, appDir).Phase, phaseRolledBack, "tx phase")
		if len(fake.startOldCalls) != 1 {
			t.Errorf("startOldApp calls = %v, want 1", fake.startOldCalls)
		}
	})
}

func TestRunRecoverPreparedPartialRestoreFailureKeepsPhase(t *testing.T) {
	shortRenameRetries(t)
	env := setupPreparedPartial(t)
	// Block restoring one backup entry: a regular file sits where a later
	// backup entry has a directory. Entries sorting before it (data, vela.exe)
	// are restored; the transaction must stay prepared for a later retry, and
	// no old file may be deleted.
	mustWriteString(t, filepath.Join(backupProgramDir(env.appDir), "zzz-blocked", "inner.txt"), "INNER")
	mustWriteString(t, filepath.Join(env.appDir, "zzz-blocked"), "FILE-BLOCKING-DIRECTORY")
	tx, err := loadTransaction(env.appDir)
	if err != nil || tx == nil {
		t.Fatalf("loadTransaction: tx=%v err=%v", tx, err)
	}
	state := env.newState(tx)
	rc := runRecover(state, tx)
	mustEqual(t, rc, 1, "runRecover exit code")
	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusFailed, "result status")
	mustContain(t, res.Message, "恢复备份中的旧程序条目失败", "result message")
	mustEqual(t, readTxFile(t, env.appDir).Phase, phasePrepared, "tx phase must stay prepared")
	// The unbacked old files still in appDir are all kept; the blocking file is
	// not deleted either.
	mustEqual(t, mustReadString(t, filepath.Join(env.appDir, "vela-server.exe")), "OLD-SERVER", "unbacked server kept")
	mustEqual(t, mustReadString(t, filepath.Join(env.appDir, "data", "app.so")), "OLD-APP-SO", "backup data restored before failure")
	mustEqual(t, mustReadString(t, filepath.Join(env.appDir, "zzz-blocked")), "FILE-BLOCKING-DIRECTORY", "blocking file kept")
	mustEqual(t, mustReadString(t, filepath.Join(env.appDir, "vela.exe")), "OLD-VELA", "backup vela.exe restored before failure")
	if len(env.fake.startOldCalls) != 0 {
		t.Errorf("startOldApp calls = %v, want none after failed restore", env.fake.startOldCalls)
	}

	// Once the blocker is removed a second --recover completes the restore.
	if err := os.Remove(filepath.Join(env.appDir, "zzz-blocked")); err != nil {
		t.Fatalf("remove blocker: %v", err)
	}
	tx2, err := loadTransaction(env.appDir)
	if err != nil || tx2 == nil {
		t.Fatalf("reload transaction: tx=%v err=%v", tx2, err)
	}
	state2 := env.newState(tx2)
	rc = runRecover(state2, tx2)
	mustEqual(t, rc, 0, "retry runRecover exit code")
	assertOldProgramRestored(t, env.appDir, env.oldManifest)
	mustEqual(t, readTxFile(t, env.appDir).Phase, phaseRolledBack, "tx phase after retry")
	if len(env.fake.startOldCalls) != 1 {
		t.Errorf("startOldApp calls after retry = %v, want 1", env.fake.startOldCalls)
	}
}

func TestRunRecoverForwardPhases(t *testing.T) {
	cases := []struct {
		phase       string
		wantResult  string
		wantTxPhase string
	}{
		{phaseLaunched, statusFailed, phaseFailed},
		{phaseReady, statusOK, phaseCommitted},
		{phaseCommitted, statusOK, phaseCommitted},
	}
	for _, tc := range cases {
		t.Run(tc.phase, func(t *testing.T) {
			env := setupMidTransaction(t, tc.phase)
			tx, err := loadTransaction(env.appDir)
			if err != nil {
				t.Fatalf("loadTransaction: %v", err)
			}
			state := env.newState(tx)
			rc := runRecover(state, tx)
			mustEqual(t, rc, 0, "runRecover exit code")

			// Forward recovery keeps the new program, backup and DB.
			assertNewProgramInstalled(t, env.appDir, env.newManifest)
			assertBackupKept(t, env.appDir, env.oldManifest)
			assertRecoverLeftoversCleaned(t, env.appDir)
			// Forward recovery clears downloads.
			entries, err := os.ReadDir(downloadsDir(env.appDir))
			if err != nil {
				t.Fatalf("read downloads dir: %v", err)
			}
			if len(entries) != 0 {
				t.Errorf("downloads dir not empty after forward recovery: %v", entries)
			}

			diskTx := readTxFile(t, env.appDir)
			mustEqual(t, diskTx.Phase, tc.wantTxPhase, "tx phase")

			res := readResultFile(t, env.appDir)
			mustEqual(t, res.Status, tc.wantResult, "result status")
			mustContain(t, res.Message, "恢复（--recover）", "result message")
			if tc.phase == phaseLaunched {
				mustContain(t, res.Message, "在确认新版本就绪前中断", "result message")
			} else {
				mustContain(t, res.Message, "保留新程序与数据", "result message")
			}

			if len(env.fake.cleanupAppCalls) != 0 {
				t.Errorf("cleanupAppProcesses calls = %v, want none for forward recovery", env.fake.cleanupAppCalls)
			}
			if len(env.fake.startOldCalls) != 0 {
				t.Errorf("startOldApp calls = %v, want none for forward recovery", env.fake.startOldCalls)
			}
		})
	}
}

func TestRunRecoverForwardKeepsExistingTerminalResult(t *testing.T) {
	for _, phase := range []string{phaseLaunched, phaseReady, phaseCommitted} {
		t.Run(phase, func(t *testing.T) {
			env := setupMidTransaction(t, phase)
			// An existing terminal result (e.g. timeout written before a crash)
			// must not be overwritten by forward recovery.
			if err := writeJSONAtomic(resultPath(env.appDir), &Result{
				SchemaVersion: schemaVersion, Status: statusTimeout, FromVersion: testOldVersion, ToVersion: testNewVersion,
				Message: "existing terminal result", StartedAt: nowRFC3339(), FinishedAt: nowRFC3339(),
			}); err != nil {
				t.Fatalf("write existing result: %v", err)
			}
			tx, err := loadTransaction(env.appDir)
			if err != nil {
				t.Fatalf("loadTransaction: %v", err)
			}
			state := env.newState(tx)
			rc := runRecover(state, tx)
			mustEqual(t, rc, 0, "runRecover exit code")

			res := readResultFile(t, env.appDir)
			mustEqual(t, res.Status, statusTimeout, "existing result status kept")
			mustEqual(t, res.Message, "existing terminal result", "existing result message kept")

			diskTx := readTxFile(t, env.appDir)
			mustEqual(t, diskTx.Phase, phase, "tx phase unchanged when terminal result exists")
			assertNewProgramInstalled(t, env.appDir, env.newManifest)
			assertRecoverLeftoversCleaned(t, env.appDir)
		})
	}
}

func TestRunRecoverCleanupOnlyPhases(t *testing.T) {
	t.Run("rolled_back", func(t *testing.T) {
		env := setupMidTransaction(t, phaseRolledBack)
		tx, err := loadTransaction(env.appDir)
		if err != nil {
			t.Fatalf("loadTransaction: %v", err)
		}
		state := env.newState(tx)
		rc := runRecover(state, tx)
		mustEqual(t, rc, 0, "runRecover exit code")

		// Only leftovers are cleaned; no program/result/tx changes.
		assertNewProgramInstalled(t, env.appDir, env.newManifest)
		assertBackupKept(t, env.appDir, env.oldManifest)
		assertRecoverLeftoversCleaned(t, env.appDir)
		mustNotExist(t, resultPath(env.appDir))
		mustEqual(t, mustReadString(t, filepath.Join(downloadsDir(env.appDir), "stale.part")), "PART", "downloads untouched")
		diskTx := readTxFile(t, env.appDir)
		mustEqual(t, diskTx.Phase, phaseRolledBack, "tx phase unchanged")
		if len(env.fake.cleanupAppCalls) != 0 || len(env.fake.startOldCalls) != 0 {
			t.Errorf("unexpected process calls: cleanupApp=%v startOld=%v", env.fake.cleanupAppCalls, env.fake.startOldCalls)
		}
	})

	t.Run("failed without terminal result", func(t *testing.T) {
		env := setupMidTransaction(t, phaseFailed)
		tx, err := loadTransaction(env.appDir)
		if err != nil {
			t.Fatalf("loadTransaction: %v", err)
		}
		state := env.newState(tx)
		rc := runRecover(state, tx)
		mustEqual(t, rc, 1, "runRecover exit code")

		assertNewProgramInstalled(t, env.appDir, env.newManifest)
		assertBackupKept(t, env.appDir, env.oldManifest)
		assertRecoverLeftoversCleaned(t, env.appDir)
		mustEqual(t, mustReadString(t, filepath.Join(downloadsDir(env.appDir), "stale.part")), "PART", "downloads untouched")

		res := readResultFile(t, env.appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "事务处于 failed 阶段且没有终态结果", "result message")
		diskTx := readTxFile(t, env.appDir)
		mustEqual(t, diskTx.Phase, phaseFailed, "tx phase unchanged")
	})

	t.Run("failed with terminal result keeps it", func(t *testing.T) {
		env := setupMidTransaction(t, phaseFailed)
		if err := writeJSONAtomic(resultPath(env.appDir), &Result{
			SchemaVersion: schemaVersion, Status: statusRolledBack, Message: "earlier rollback", StartedAt: nowRFC3339(), FinishedAt: nowRFC3339(),
		}); err != nil {
			t.Fatalf("write existing result: %v", err)
		}
		tx, err := loadTransaction(env.appDir)
		if err != nil {
			t.Fatalf("loadTransaction: %v", err)
		}
		state := env.newState(tx)
		rc := runRecover(state, tx)
		mustEqual(t, rc, 1, "runRecover exit code")
		res := readResultFile(t, env.appDir)
		mustEqual(t, res.Status, statusRolledBack, "existing result status kept")
		mustEqual(t, res.Message, "earlier rollback", "existing result message kept")
		assertRecoverLeftoversCleaned(t, env.appDir)
	})
}

func TestRunRecoverNoTransaction(t *testing.T) {
	t.Run("no terminal result writes not_applied", func(t *testing.T) {
		fake := newFakeOS(t)
		appDir := t.TempDir()
		oldManifest := writeOldApp(t, appDir)
		mustWriteString(t, filepath.Join(stagingRootDir(appDir), "junk.txt"), "STAGING-JUNK")
		mustWriteString(t, filepath.Join(downloadsDir(appDir), "stale.part"), "PART")
		if err := writeJSONAtomic(pendingPath(appDir), &Pending{SchemaVersion: schemaVersion}); err != nil {
			t.Fatalf("write pending: %v", err)
		}
		writeReadyFile(t, appDir, testOldToken, testOldVersion, testOldBuild, 1)
		writeStartupFailedFile(t, appDir, testOldToken, "stale")

		state := &runState{appDir: appDir, log: newUpdaterLog(appDir), startedAt: nowRFC3339()}
		t.Cleanup(state.log.close)
		rc := runRecover(state, nil)
		mustEqual(t, rc, 0, "runRecover exit code")

		assertOldProgram(t, appDir, oldManifest)
		assertDBFiles(t, appDir, "OLD-DB-CONTENT")
		assertProtectedAndUserFiles(t, appDir)
		assertRecoverLeftoversCleaned(t, appDir)
		mustNotExist(t, txPath(appDir))
		mustEqual(t, mustReadString(t, filepath.Join(downloadsDir(appDir), "stale.part")), "PART", "downloads untouched")

		res := readResultFile(t, appDir)
		mustEqual(t, res.Status, statusNotApplied, "result status")
		mustContain(t, res.Message, "未找到事务日志", "result message")
		if len(fake.cleanupAppCalls) != 0 || len(fake.startOldCalls) != 0 {
			t.Errorf("unexpected process calls: cleanupApp=%v startOld=%v", fake.cleanupAppCalls, fake.startOldCalls)
		}
	})

	t.Run("existing terminal result kept", func(t *testing.T) {
		_ = newFakeOS(t)
		appDir := t.TempDir()
		oldManifest := writeOldApp(t, appDir)
		if err := writeJSONAtomic(resultPath(appDir), &Result{
			SchemaVersion: schemaVersion, Status: statusOK, Message: "done earlier", StartedAt: nowRFC3339(), FinishedAt: nowRFC3339(),
		}); err != nil {
			t.Fatalf("write result: %v", err)
		}
		state := &runState{appDir: appDir, log: newUpdaterLog(appDir), startedAt: nowRFC3339()}
		t.Cleanup(state.log.close)
		rc := runRecover(state, nil)
		mustEqual(t, rc, 0, "runRecover exit code")
		res := readResultFile(t, appDir)
		mustEqual(t, res.Status, statusOK, "existing result kept")
		mustEqual(t, res.Message, "done earlier", "existing message kept")
		assertOldProgram(t, appDir, oldManifest)
	})
}

func TestRunRecoverUnknownPhase(t *testing.T) {
	env := setupMidTransaction(t, "weird_phase")
	tx, err := loadTransaction(env.appDir)
	if err != nil {
		t.Fatalf("loadTransaction: %v", err)
	}
	state := env.newState(tx)
	rc := runRecover(state, tx)
	mustEqual(t, rc, 1, "runRecover exit code")

	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusFailed, "result status")
	mustContain(t, res.Message, "未知事务阶段", "result message")
	diskTx := readTxFile(t, env.appDir)
	mustEqual(t, diskTx.Phase, phaseFailed, "tx phase")
	assertNewProgramInstalled(t, env.appDir, env.newManifest)
	mustNotExist(t, pendingPath(env.appDir))
	if len(env.fake.cleanupAppCalls) != 0 || len(env.fake.startOldCalls) != 0 {
		t.Errorf("unexpected process calls: cleanupApp=%v startOld=%v", env.fake.cleanupAppCalls, env.fake.startOldCalls)
	}
}

func TestRunRecoverRollbackPhaseFailures(t *testing.T) {
	t.Run("cleanup app processes fails", func(t *testing.T) {
		env := setupMidTransaction(t, phaseSwapped)
		env.fake.cleanupAppErr = errors.New("cannot kill new version")
		tx, err := loadTransaction(env.appDir)
		if err != nil {
			t.Fatalf("loadTransaction: %v", err)
		}
		state := env.newState(tx)
		rc := runRecover(state, tx)
		mustEqual(t, rc, 1, "runRecover exit code")

		res := readResultFile(t, env.appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "无法结束残留的 Vela 进程", "result message")
		diskTx := readTxFile(t, env.appDir)
		mustEqual(t, diskTx.Phase, phaseFailed, "tx phase")
		// Nothing restored; backup and new program intact.
		assertNewProgramInstalled(t, env.appDir, env.newManifest)
		assertBackupKept(t, env.appDir, env.oldManifest)
		mustNotExist(t, pendingPath(env.appDir))
		if len(env.fake.startOldCalls) != 0 {
			t.Errorf("startOldApp calls = %v, want none", env.fake.startOldCalls)
		}
	})

	t.Run("restore fails", func(t *testing.T) {
		env := setupMidTransaction(t, phaseBackedUp)
		if err := os.RemoveAll(backupProgramDir(env.appDir)); err != nil {
			t.Fatalf("remove backup: %v", err)
		}
		tx, err := loadTransaction(env.appDir)
		if err != nil {
			t.Fatalf("loadTransaction: %v", err)
		}
		state := env.newState(tx)
		rc := runRecover(state, tx)
		mustEqual(t, rc, 1, "runRecover exit code")

		res := readResultFile(t, env.appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "恢复旧程序失败", "result message")
		diskTx := readTxFile(t, env.appDir)
		mustEqual(t, diskTx.Phase, phaseFailed, "tx phase")
		assertNewProgramInstalled(t, env.appDir, env.newManifest)
		mustNotExist(t, pendingPath(env.appDir))
		if len(env.fake.startOldCalls) != 0 {
			t.Errorf("startOldApp calls = %v, want none", env.fake.startOldCalls)
		}
	})
}

func TestRunRollbackPreparedPartialBackup(t *testing.T) {
	env := setupPreparedPartial(t)
	tx, err := loadTransaction(env.appDir)
	if err != nil || tx == nil {
		t.Fatalf("loadTransaction: tx=%v err=%v", tx, err)
	}
	state := env.newState(tx)
	rc := runRollback(state, tx)
	mustEqual(t, rc, 0, "runRollback exit code")

	assertOldProgramRestored(t, env.appDir, env.oldManifest)
	mustEqual(t, mustReadString(t, filepath.Join(env.appDir, "conflict.dll")), "USER-CONFLICT", "user conflict file kept")
	mustEqual(t, mustReadString(t, filepath.Join(backupProgramDir(env.appDir), "vela.exe")), "OLD-VELA", "backup kept")
	assertRecoverLeftoversCleaned(t, env.appDir)
	mustEqual(t, mustReadString(t, filepath.Join(downloadsDir(env.appDir), "stale.part")), "PART", "downloads untouched")

	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusRolledBack, "result status")
	mustContain(t, res.Message, "已按 --rollback 把备份中的 2 个旧程序条目恢复到安装目录", "result message")
	diskTx := readTxFile(t, env.appDir)
	mustEqual(t, diskTx.Phase, phaseRolledBack, "tx phase")
	mustContain(t, diskTx.Message, "替换前", "tx message")
	if len(env.fake.cleanupAppCalls) != 1 || len(env.fake.startOldCalls) != 1 {
		t.Errorf("process calls: cleanupApp=%v startOld=%v, want one each", env.fake.cleanupAppCalls, env.fake.startOldCalls)
	}
}

func TestRunRollbackPreparedWithoutBackup(t *testing.T) {
	fake := newFakeOS(t)
	appDir := t.TempDir()
	oldManifest := writeOldApp(t, appDir)
	oldTop := manifestTopLevels(mustParseManifest(t, oldManifest))
	newManifest := manifestFromFiles(t, testNewVersion, testNewBuild, recoverNewFiles())
	newTop := manifestTopLevels(mustParseManifest(t, newManifest))
	tx := &Transaction{
		SchemaVersion: schemaVersion, Phase: phasePrepared, AppDir: appDir, Mode: "standalone",
		FromVersion: testOldVersion, ToVersion: testNewVersion, FromBuild: testOldBuild, ToBuild: testNewBuild,
		LaunchToken: testToken, StagingDir: stagingVersionDir(appDir, testNewVersion),
		BackupProgramDir: backupProgramDir(appDir), BackupDBDir: backupDBDir(appDir),
		ManagedTop: unionTop(oldTop, newTop), NewTop: newTop, OldManifestExisted: true,
		StartedAt: nowRFC3339(), UpdatedAt: nowRFC3339(),
	}
	if err := writeJSONAtomic(txPath(appDir), tx); err != nil {
		t.Fatalf("write tx: %v", err)
	}
	if err := writeJSONAtomic(pendingPath(appDir), &Pending{SchemaVersion: schemaVersion, AppDir: appDir}); err != nil {
		t.Fatalf("write pending: %v", err)
	}
	state := &runState{appDir: appDir, log: newUpdaterLog(appDir), tx: tx, startedAt: nowRFC3339()}
	t.Cleanup(state.log.close)
	rc := runRollback(state, tx)
	mustEqual(t, rc, 0, "runRollback exit code")
	assertOldProgram(t, appDir, oldManifest)
	assertDBFiles(t, appDir, "OLD-DB-CONTENT")
	assertProtectedAndUserFiles(t, appDir)
	mustNotExist(t, pendingPath(appDir))
	res := readResultFile(t, appDir)
	mustEqual(t, res.Status, statusNotApplied, "result status")
	mustContain(t, res.Message, "旧程序尚未被替换", "result message")
	mustEqual(t, readTxFile(t, appDir).Phase, phaseRolledBack, "tx phase")
	if len(fake.startOldCalls) != 1 {
		t.Errorf("startOldApp calls = %v, want 1", fake.startOldCalls)
	}
}

func TestRunRollback(t *testing.T) {
	env := setupMidTransaction(t, phaseSwapped)
	tx, err := loadTransaction(env.appDir)
	if err != nil {
		t.Fatalf("loadTransaction: %v", err)
	}

	for attempt := 1; attempt <= 2; attempt++ {
		state := env.newState(tx)
		rc := runRollback(state, tx)
		mustEqual(t, rc, 0, "runRollback exit code")

		assertOldProgramRestored(t, env.appDir, env.oldManifest)
		assertBackupKept(t, env.appDir, env.oldManifest)
		mustNotExist(t, stagingRootDir(env.appDir))
		mustNotExist(t, pendingPath(env.appDir))
		// Downloads are left alone by --rollback.
		mustEqual(t, mustReadString(t, filepath.Join(downloadsDir(env.appDir), "stale.part")), "PART", "downloads untouched")

		res := readResultFile(t, env.appDir)
		mustEqual(t, res.Status, statusRolledBack, "result status")
		mustContain(t, res.Message, "已按 --rollback 回滚程序文件与旧清单", "result message")
		if res.FinishedAt == "" {
			t.Error("result finished_at is empty")
		}

		diskTx := readTxFile(t, env.appDir)
		mustEqual(t, diskTx.Phase, phaseRolledBack, "tx phase")
		mustEqual(t, diskTx.Message, "显式 --rollback", "tx message")

		if len(env.fake.startOldCalls) != attempt {
			t.Errorf("startOldApp calls after attempt %d = %v", attempt, env.fake.startOldCalls)
		}
		if len(env.fake.cleanupAppCalls) != attempt {
			t.Errorf("cleanupAppProcesses calls after attempt %d = %v", attempt, env.fake.cleanupAppCalls)
		}
	}
}

func TestRunRollbackWithoutTransactionUsesCurrentManifest(t *testing.T) {
	env := setupMidTransaction(t, phaseLaunched)
	if err := os.Remove(txPath(env.appDir)); err != nil {
		t.Fatalf("remove transaction.json: %v", err)
	}
	state := env.newState(nil)
	rc := runRollback(state, nil)
	mustEqual(t, rc, 0, "runRollback exit code")

	assertOldProgramRestored(t, env.appDir, env.oldManifest)
	assertBackupKept(t, env.appDir, env.oldManifest)
	mustNotExist(t, txPath(env.appDir))
	mustNotExist(t, pendingPath(env.appDir))
	mustNotExist(t, stagingRootDir(env.appDir))
	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusRolledBack, "result status")
	if len(env.fake.startOldCalls) != 1 || env.fake.startOldCalls[0] != env.appDir {
		t.Errorf("startOldApp calls = %v, want [%s]", env.fake.startOldCalls, env.appDir)
	}
}

func TestRunRollbackErrors(t *testing.T) {
	t.Run("no backup", func(t *testing.T) {
		fake := newFakeOS(t)
		appDir := t.TempDir()
		oldManifest := writeOldApp(t, appDir)
		if err := writeJSONAtomic(pendingPath(appDir), &Pending{SchemaVersion: schemaVersion}); err != nil {
			t.Fatalf("write pending: %v", err)
		}
		state := &runState{appDir: appDir, log: newUpdaterLog(appDir), startedAt: nowRFC3339()}
		t.Cleanup(state.log.close)
		rc := runRollback(state, nil)
		mustEqual(t, rc, 1, "runRollback exit code")
		res := readResultFile(t, appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "找不到可用的旧程序备份", "result message")
		assertOldProgram(t, appDir, oldManifest)
		assertDBFiles(t, appDir, "OLD-DB-CONTENT")
		mustNotExist(t, pendingPath(appDir))
		if len(fake.cleanupAppCalls) != 0 || len(fake.startOldCalls) != 0 {
			t.Errorf("unexpected process calls: cleanupApp=%v startOld=%v", fake.cleanupAppCalls, fake.startOldCalls)
		}
	})

	t.Run("empty backup", func(t *testing.T) {
		_ = newFakeOS(t)
		appDir := t.TempDir()
		oldManifest := writeOldApp(t, appDir)
		if err := os.MkdirAll(backupProgramDir(appDir), 0o755); err != nil {
			t.Fatalf("mkdir backup: %v", err)
		}
		state := &runState{appDir: appDir, log: newUpdaterLog(appDir), startedAt: nowRFC3339()}
		t.Cleanup(state.log.close)
		rc := runRollback(state, nil)
		mustEqual(t, rc, 1, "runRollback exit code")
		res := readResultFile(t, appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "找不到可用的旧程序备份", "result message")
		assertOldProgram(t, appDir, oldManifest)
	})

	t.Run("no tx and no current manifest", func(t *testing.T) {
		fake := newFakeOS(t)
		appDir := t.TempDir()
		// Backup exists so we get past the backup check.
		mustWriteString(t, filepath.Join(backupProgramDir(appDir), "vela.exe"), "OLD-VELA")
		mustWriteString(t, filepath.Join(appDir, "vela.exe"), "NEW-VELA")
		state := &runState{appDir: appDir, log: newUpdaterLog(appDir), startedAt: nowRFC3339()}
		t.Cleanup(state.log.close)
		rc := runRollback(state, nil)
		mustEqual(t, rc, 1, "runRollback exit code")
		res := readResultFile(t, appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "无法确定当前新版本的文件清单", "result message")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela.exe")), "NEW-VELA", "program untouched")
		if len(fake.cleanupAppCalls) != 0 || len(fake.startOldCalls) != 0 {
			t.Errorf("unexpected process calls: cleanupApp=%v startOld=%v", fake.cleanupAppCalls, fake.startOldCalls)
		}
	})

	t.Run("cleanup app processes fails", func(t *testing.T) {
		env := setupMidTransaction(t, phaseSwapped)
		env.fake.cleanupAppErr = errors.New("still running")
		tx, err := loadTransaction(env.appDir)
		if err != nil {
			t.Fatalf("loadTransaction: %v", err)
		}
		state := env.newState(tx)
		rc := runRollback(state, tx)
		mustEqual(t, rc, 1, "runRollback exit code")
		res := readResultFile(t, env.appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "结束正在运行的新版本进程失败", "result message")
		assertNewProgramInstalled(t, env.appDir, env.newManifest)
		assertBackupKept(t, env.appDir, env.oldManifest)
		mustNotExist(t, pendingPath(env.appDir))
		if len(env.fake.startOldCalls) != 0 {
			t.Errorf("startOldApp calls = %v, want none", env.fake.startOldCalls)
		}
	})

	t.Run("restore fails", func(t *testing.T) {
		shortRenameRetries(t)
		env := setupMidTransaction(t, phaseSwapped)
		// The backup exists (so the pre-check passes), but restoring one of its
		// entries fails because a regular file blocks the destination directory.
		// The blocked entry sorts after the program files, so they are restored
		// before the failure.
		mustWriteString(t, filepath.Join(env.appDir, "zzz-blocked"), "FILE-IN-THE-WAY")
		mustWriteString(t, filepath.Join(backupProgramDir(env.appDir), "zzz-blocked", "inner.txt"), "INNER")
		tx, err := loadTransaction(env.appDir)
		if err != nil {
			t.Fatalf("loadTransaction: %v", err)
		}
		state := env.newState(tx)
		rc := runRollback(state, tx)
		mustEqual(t, rc, 1, "runRollback exit code")
		res := readResultFile(t, env.appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "按备份恢复旧程序失败", "result message")
		// Program files were restored before the blocked entry failed; the new
		// entries are gone and the backup is kept for manual recovery.
		assertOldProgramRestored(t, env.appDir, env.oldManifest)
		assertBackupKept(t, env.appDir, env.oldManifest)
		mustNotExist(t, pendingPath(env.appDir))
		if len(env.fake.startOldCalls) != 0 {
			t.Errorf("startOldApp calls = %v, want none", env.fake.startOldCalls)
		}
	})
}

func TestLoadTransaction(t *testing.T) {
	appDir := t.TempDir()
	tx, err := loadTransaction(appDir)
	if err != nil || tx != nil {
		t.Fatalf("missing transaction: tx=%v err=%v, want nil/nil", tx, err)
	}

	want := &Transaction{SchemaVersion: schemaVersion, Phase: phaseSwapped, AppDir: appDir, FromVersion: testOldVersion, ToVersion: testNewVersion}
	if err := writeJSONAtomic(txPath(appDir), want); err != nil {
		t.Fatalf("write tx: %v", err)
	}
	got, err := loadTransaction(appDir)
	if err != nil {
		t.Fatalf("loadTransaction: %v", err)
	}
	if got == nil || got.Phase != phaseSwapped || got.AppDir != appDir {
		t.Errorf("loadTransaction = %+v, want %+v", got, want)
	}

	badSchema := &Transaction{SchemaVersion: 9, Phase: phaseSwapped}
	if err := writeJSONAtomic(txPath(appDir), badSchema); err != nil {
		t.Fatalf("write bad tx: %v", err)
	}
	if _, err := loadTransaction(appDir); err == nil || !strings.Contains(err.Error(), "schema_version") {
		t.Errorf("bad schema err=%v, want schema_version error", err)
	}

	mustWriteString(t, txPath(appDir), "{broken")
	if _, err := loadTransaction(appDir); err == nil {
		t.Error("corrupt transaction succeeded, want error")
	}

	mustWrite(t, txPath(appDir), append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"schema_version":1}`)...))
	if _, err := loadTransaction(appDir); err == nil || !strings.Contains(err.Error(), "BOM") {
		t.Errorf("BOM transaction err=%v, want BOM error", err)
	}
}

func TestReadTerminalResult(t *testing.T) {
	appDir := t.TempDir()
	if got := readTerminalResult(appDir); got != nil {
		t.Errorf("missing result: got %+v, want nil", got)
	}
	if terminalResultExists(appDir) {
		t.Error("terminalResultExists(missing) = true, want false")
	}

	if err := writeJSONAtomic(resultPath(appDir), &Result{SchemaVersion: schemaVersion, Status: statusStarting, Message: "starting"}); err != nil {
		t.Fatalf("write starting result: %v", err)
	}
	if got := readTerminalResult(appDir); got != nil {
		t.Errorf("starting result treated as terminal: %+v", got)
	}

	if err := writeJSONAtomic(resultPath(appDir), &Result{SchemaVersion: schemaVersion, Status: statusOK, Message: "ok"}); err != nil {
		t.Fatalf("write ok result: %v", err)
	}
	got := readTerminalResult(appDir)
	if got == nil || got.Status != statusOK || got.Message != "ok" {
		t.Errorf("readTerminalResult = %+v, want ok result", got)
	}
	if !terminalResultExists(appDir) {
		t.Error("terminalResultExists(ok) = false, want true")
	}

	if err := writeJSONAtomic(resultPath(appDir), &Result{SchemaVersion: 9, Status: statusOK}); err != nil {
		t.Fatalf("write bad-schema result: %v", err)
	}
	if got := readTerminalResult(appDir); got != nil {
		t.Errorf("bad-schema result treated as terminal: %+v", got)
	}

	mustWriteString(t, resultPath(appDir), "{broken")
	if got := readTerminalResult(appDir); got != nil {
		t.Errorf("corrupt result treated as terminal: %+v", got)
	}
}

func TestRunMaintenanceCommandRecover(t *testing.T) {
	env := setupMidTransaction(t, phaseSwapped)
	helper := filepath.Join(env.appDir, "vela-data", "updates", "run", "vela-updater.exe")
	// appDirArg is derived from the helper path.
	rc := runMaintenanceCommand(helper, "", false)
	mustEqual(t, rc, 0, "runMaintenanceCommand(--recover) exit code")

	assertOldProgramRestored(t, env.appDir, env.oldManifest)
	assertRecoverLeftoversCleaned(t, env.appDir)
	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusNotApplied, "result status")
	mustEqual(t, env.fake.mutexCalls, 1, "mutex acquire calls")
	mustEqual(t, env.fake.mutexReleases, 1, "mutex release calls")
	mustEqual(t, len(env.fake.startOldCalls), 1, "startOldApp calls")
	logText := mustReadString(t, logPath(env.appDir))
	mustContain(t, logText, "--recover", "updater.log")
	mustContain(t, logText, "[recover]", "updater.log")
}

func TestRunMaintenanceCommandRollback(t *testing.T) {
	env := setupMidTransaction(t, phaseSwapped)
	helper := filepath.Join(env.appDir, "vela-data", "updates", "run", "vela-updater.exe")
	// Explicit --app-dir argument.
	rc := runMaintenanceCommand(helper, env.appDir, true)
	mustEqual(t, rc, 0, "runMaintenanceCommand(--rollback) exit code")

	assertOldProgramRestored(t, env.appDir, env.oldManifest)
	assertBackupKept(t, env.appDir, env.oldManifest)
	mustNotExist(t, pendingPath(env.appDir))
	res := readResultFile(t, env.appDir)
	mustEqual(t, res.Status, statusRolledBack, "result status")
	mustEqual(t, env.fake.mutexCalls, 1, "mutex acquire calls")
	mustEqual(t, env.fake.mutexReleases, 1, "mutex release calls")
	mustEqual(t, len(env.fake.startOldCalls), 1, "startOldApp calls")
	logText := mustReadString(t, logPath(env.appDir))
	mustContain(t, logText, "--rollback", "updater.log")
}

func TestRunMaintenanceCommandMutexHeld(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		name := "--recover"
		if rollback {
			name = "--rollback"
		}
		t.Run(name, func(t *testing.T) {
			env := setupMidTransaction(t, phaseSwapped)
			env.fake.mutexExists = true
			rc := runMaintenanceCommand(filepath.Join(env.appDir, "vela-data", "updates", "run", "vela-updater.exe"), env.appDir, rollback)
			mustEqual(t, rc, 0, "exit code when mutex already held")
			mustEqual(t, env.fake.mutexCalls, 1, "mutex acquire calls")
			// Nothing touched: no result, new program still installed, pending
			// and staging leftovers remain.
			mustNotExist(t, resultPath(env.appDir))
			assertNewProgramInstalled(t, env.appDir, env.newManifest)
			mustExist(t, pendingPath(env.appDir))
			mustExist(t, stagingRootDir(env.appDir))
			if len(env.fake.cleanupAppCalls) != 0 || len(env.fake.startOldCalls) != 0 {
				t.Errorf("unexpected process calls: cleanupApp=%v startOld=%v", env.fake.cleanupAppCalls, env.fake.startOldCalls)
			}
		})
	}
}

func TestRunMaintenanceCommandErrors(t *testing.T) {
	t.Run("missing app dir", func(t *testing.T) {
		_ = newFakeOS(t)
		missing := filepath.Join(t.TempDir(), "nope")
		rc := runMaintenanceCommand(filepath.Join(missing, "vela-data", "updates", "run", "vela-updater.exe"), missing, false)
		mustEqual(t, rc, 1, "exit code for missing app dir")
	})

	t.Run("bad helper path", func(t *testing.T) {
		_ = newFakeOS(t)
		rc := runMaintenanceCommand(filepath.Join(t.TempDir(), "vela.exe"), "", false)
		mustEqual(t, rc, 1, "exit code for bad helper path")
	})

	t.Run("mutex error", func(t *testing.T) {
		env := setupMidTransaction(t, phaseSwapped)
		env.fake.mutexErr = errors.New("mutex unavailable")
		rc := runMaintenanceCommand(filepath.Join(env.appDir, "vela-data", "updates", "run", "vela-updater.exe"), env.appDir, false)
		mustEqual(t, rc, 1, "exit code on mutex error")
		mustNotExist(t, resultPath(env.appDir))
		assertNewProgramInstalled(t, env.appDir, env.newManifest)
	})

	t.Run("corrupt transaction recover", func(t *testing.T) {
		env := setupMidTransaction(t, phaseSwapped)
		mustWriteString(t, txPath(env.appDir), "{broken")
		rc := runMaintenanceCommand(filepath.Join(env.appDir, "vela-data", "updates", "run", "vela-updater.exe"), env.appDir, false)
		mustEqual(t, rc, 1, "exit code for corrupt transaction")
		res := readResultFile(t, env.appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "事务日志损坏", "result message")
		mustContain(t, res.Message, "未自动恢复", "result message")
		// Program untouched, backup kept, pending removed.
		assertNewProgramInstalled(t, env.appDir, env.newManifest)
		assertBackupKept(t, env.appDir, env.oldManifest)
		mustNotExist(t, pendingPath(env.appDir))
		mustEqual(t, env.fake.mutexReleases, 1, "mutex release calls")
		if len(env.fake.cleanupAppCalls) != 0 || len(env.fake.startOldCalls) != 0 {
			t.Errorf("unexpected process calls: cleanupApp=%v startOld=%v", env.fake.cleanupAppCalls, env.fake.startOldCalls)
		}
	})

	t.Run("corrupt transaction rollback", func(t *testing.T) {
		env := setupMidTransaction(t, phaseSwapped)
		mustWriteString(t, txPath(env.appDir), "{broken")
		rc := runMaintenanceCommand(filepath.Join(env.appDir, "vela-data", "updates", "run", "vela-updater.exe"), env.appDir, true)
		mustEqual(t, rc, 1, "exit code for corrupt transaction")
		res := readResultFile(t, env.appDir)
		mustEqual(t, res.Status, statusFailed, "result status")
		mustContain(t, res.Message, "事务日志损坏，无法可靠确定本次更新文件", "result message")
		assertNewProgramInstalled(t, env.appDir, env.newManifest)
		assertBackupKept(t, env.appDir, env.oldManifest)
		mustNotExist(t, pendingPath(env.appDir))
		if len(env.fake.cleanupAppCalls) != 0 || len(env.fake.startOldCalls) != 0 {
			t.Errorf("unexpected process calls: cleanupApp=%v startOld=%v", env.fake.cleanupAppCalls, env.fake.startOldCalls)
		}
	})
}

func TestRunPlanCommandPendingLoadFailure(t *testing.T) {
	fake := newFakeOS(t)
	appDir := t.TempDir()
	writeOldApp(t, appDir)
	helper := filepath.Join(appDir, "vela-data", "updates", "run", "vela-updater.exe")
	missingPending := filepath.Join(appDir, "vela-data", "updates", "pending.json")
	rc := runPlanCommand(helper, missingPending)
	mustEqual(t, rc, 1, "exit code for missing pending")
	mustEqual(t, fake.mutexCalls, 1, "mutex must be acquired before reading pending")
	mustEqual(t, fake.mutexReleases, 1, "mutex must be released")

	res := readResultFile(t, appDir)
	mustEqual(t, res.Status, statusNotApplied, "result status")
	mustContain(t, res.Message, "读取更新计划失败", "result message")
	mustContain(t, res.Message, "读取 pending 失败", "result message")
	mustNotExist(t, pendingPath(appDir))
}

func TestRunPlanCommandMutexHeldWithUnreadablePending(t *testing.T) {
	fake := newFakeOS(t)
	fake.mutexExists = true
	appDir := t.TempDir()
	writeOldApp(t, appDir)
	helper := filepath.Join(appDir, "vela-data", "updates", "run", "vela-updater.exe")
	// Even a corrupt/missing pending plan must not make a second helper write
	// result.json, delete pending.json, or otherwise touch the active helper's
	// files: the mutex is checked first.
	if err := os.MkdirAll(filepath.Dir(pendingPath(appDir)), 0o755); err != nil {
		t.Fatalf("mkdir updates: %v", err)
	}
	mustWriteString(t, pendingPath(appDir), "{not valid json")
	rc := runPlanCommand(helper, pendingPath(appDir))
	mustEqual(t, rc, 0, "exit code when another helper holds the mutex")
	mustEqual(t, fake.mutexCalls, 1, "mutex acquire calls")
	mustNotExist(t, resultPath(appDir))
	mustEqual(t, mustReadString(t, pendingPath(appDir)), "{not valid json", "pending must be untouched")
	mustEqual(t, fake.startLaunchedCalls, 0, "startLaunchedApp calls")
	if len(fake.parentExitCalls) != 0 {
		t.Errorf("waitForParentExit calls = %v, want none", fake.parentExitCalls)
	}
}

func TestRunPlanCommandMutexHeld(t *testing.T) {
	fake := newFakeOS(t)
	fake.mutexExists = true
	appDir := t.TempDir()
	writeOldApp(t, appDir)
	helper := filepath.Join(appDir, "vela-data", "updates", "run", "vela-updater.exe")
	// A loadable pending is required to reach the mutex acquisition.
	if err := writeJSONAtomic(pendingPath(appDir), &Pending{SchemaVersion: schemaVersion, AppDir: appDir}); err != nil {
		t.Fatalf("write pending: %v", err)
	}
	rc := runPlanCommand(helper, pendingPath(appDir))
	mustEqual(t, rc, 0, "exit code when mutex already held")
	mustEqual(t, fake.mutexCalls, 1, "mutex acquire calls")
	// No result written, no files touched, pending kept for the active helper.
	mustNotExist(t, resultPath(appDir))
	mustExist(t, pendingPath(appDir))
	mustEqual(t, fake.startLaunchedCalls, 0, "startLaunchedApp calls")
	if len(fake.parentExitCalls) != 0 {
		t.Errorf("waitForParentExit calls = %v, want none", fake.parentExitCalls)
	}
}

func TestRunPlanCommandErrors(t *testing.T) {
	t.Run("bad helper path", func(t *testing.T) {
		_ = newFakeOS(t)
		rc := runPlanCommand(filepath.Join(t.TempDir(), "vela.exe"), filepath.Join(t.TempDir(), "pending.json"))
		mustEqual(t, rc, 1, "exit code for bad helper path")
	})

	t.Run("mutex error", func(t *testing.T) {
		fake := newFakeOS(t)
		fake.mutexErr = errors.New("mutex unavailable")
		appDir := t.TempDir()
		writeOldApp(t, appDir)
		helper := filepath.Join(appDir, "vela-data", "updates", "run", "vela-updater.exe")
		if err := writeJSONAtomic(pendingPath(appDir), &Pending{SchemaVersion: schemaVersion, AppDir: appDir}); err != nil {
			t.Fatalf("write pending: %v", err)
		}
		rc := runPlanCommand(helper, pendingPath(appDir))
		mustEqual(t, rc, 1, "exit code on mutex error")
		mustNotExist(t, resultPath(appDir))
		mustExist(t, pendingPath(appDir))
	})
}

func TestRunArgs(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want int
	}{
		{"no action", nil, 2},
		{"two actions", []string{"--recover", "--rollback"}, 2},
		{"unknown flag", []string{"--bogus"}, 2},
		{"extra positional", []string{"--recover", "extra"}, 2},
		{"plan with app-dir", []string{"--plan", "p.json", "--app-dir", "x"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := run(tc.args); got != tc.want {
				t.Errorf("run(%v) = %d, want %d", tc.args, got, tc.want)
			}
		})
	}
}
