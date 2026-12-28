package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writePayloadDir writes files plus a matching package-manifest.json into dir
// and returns the manifest bytes.
func writePayloadDir(t *testing.T, dir string, files map[string][]byte) []byte {
	t.Helper()
	manifest := manifestFromFiles(t, testNewVersion, testNewBuild, files)
	for _, rel := range sortedKeys(files) {
		mustWrite(t, filepath.Join(dir, filepath.FromSlash(rel)), files[rel])
	}
	mustWrite(t, filepath.Join(dir, manifestName), manifest)
	return manifest
}

func TestUnionTop(t *testing.T) {
	got := unionTop([]string{"vela.exe", "data", "old-only.dll"}, []string{"VELA.EXE", "new-only.dll", "data", "package-manifest.json"})
	want := []string{"data", "new-only.dll", "old-only.dll", "package-manifest.json", "vela.exe"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("unionTop = %v, want %v", got, want)
	}
	if got := unionTop(nil, nil); strings.Join(got, ",") != manifestName {
		t.Errorf("unionTop(nil, nil) = %v, want [%s]", got, manifestName)
	}
}

func TestBackupManagedProgram(t *testing.T) {
	appDir := t.TempDir()
	oldManifest := writeOldApp(t, appDir)

	// User-created entries that collide with new payload names.
	mustWriteString(t, filepath.Join(appDir, "conflict.dll"), "USER-CONFLICT")
	mustWriteString(t, filepath.Join(appDir, "data", "user-extra.txt"), "USER-DATA-EXTRA")
	// Stale backup from an earlier update must be cleared.
	mustWriteString(t, filepath.Join(backupPreviousDir(appDir), "junk.txt"), "OLD-BACKUP-JUNK")

	oldTop := manifestTopLevels(mustParseManifest(t, oldManifest))
	newFiles := newProgramFiles([]byte("NEW-LIBMPV"))
	newFiles["conflict.dll"] = []byte("NEW-CONFLICT")
	newManifest := manifestFromFiles(t, testNewVersion, testNewBuild, newFiles)
	newTop := manifestTopLevels(mustParseManifest(t, newManifest))
	managed := unionTop(oldTop, newTop)
	managedSet := make(map[string]struct{}, len(managed)+4)
	for _, n := range managed {
		managedSet[strings.ToLower(n)] = struct{}{}
	}
	// Protected entries must be skipped even if a caller passes them in.
	for _, protected := range []string{"vela-data", "ffmpeg.exe", "ffprobe.exe", "bin"} {
		managedSet[protected] = struct{}{}
	}

	moved, restoreFailed, err := backupManagedProgram(appDir, managedSet, testToken)
	if err != nil {
		t.Fatalf("backupManagedProgram: %v", err)
	}
	if restoreFailed {
		t.Error("restoreFailed = true, want false")
	}

	movedSet := map[string]bool{}
	for _, name := range moved {
		movedSet[strings.ToLower(name)] = true
	}
	for _, want := range []string{"vela.exe", "vela-server.exe", "vela-updater.exe", "data", "libmpv-2.dll", "old-only.dll", "package-manifest.json", "conflict.dll"} {
		if !movedSet[want] {
			t.Errorf("moved = %v, missing %q", moved, want)
		}
	}
	for _, mustNot := range []string{"vela-data", "ffmpeg.exe", "ffprobe.exe", "bin", "user-notes.txt", "user-dir"} {
		if movedSet[mustNot] {
			t.Errorf("moved = %v, must not include %q", moved, mustNot)
		}
	}

	// Old-only files, old manifest and conflicting user entries are in backup.
	backupProgram := backupProgramDir(appDir)
	backupChecks := map[string]string{
		"vela.exe":              "OLD-VELA",
		"vela-server.exe":       "OLD-SERVER",
		"vela-updater.exe":      "OLD-UPDATER",
		"data/app.so":           "OLD-APP-SO",
		"data/user-extra.txt":   "USER-DATA-EXTRA",
		"libmpv-2.dll":          "OLD-LIBMPV",
		"old-only.dll":          "OLD-ONLY",
		"conflict.dll":          "USER-CONFLICT",
		"package-manifest.json": string(oldManifest),
	}
	for rel, want := range backupChecks {
		got := mustReadString(t, filepath.Join(backupProgram, filepath.FromSlash(rel)))
		mustEqual(t, got, want, "backup/program/"+rel)
	}
	// DB snapshot is copied, not moved.
	backupDB := backupDBDir(appDir)
	for name, want := range map[string]string{"vela.db": "OLD-DB-CONTENT", "vela.db-wal": "OLD-WAL", "vela.db-shm": "OLD-SHM"} {
		got := mustReadString(t, filepath.Join(backupDB, name))
		mustEqual(t, got, want, "backup/db/"+name)
	}
	mustNotExist(t, filepath.Join(backupPreviousDir(appDir), "junk.txt"))

	// Moved entries are gone from appDir; unknown and protected entries stay.
	for _, gone := range []string{"vela.exe", "vela-server.exe", "vela-updater.exe", "data", "libmpv-2.dll", "old-only.dll", "package-manifest.json", "conflict.dll"} {
		mustNotExist(t, filepath.Join(appDir, gone))
	}
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-notes.txt")), "USER-NOTE", "user-notes.txt")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-dir", "keep.txt")), "USER-KEEP", "user-dir/keep.txt")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "ffmpeg.exe")), "FFMPEG", "ffmpeg.exe")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "ffprobe.exe")), "FFPROBE", "ffprobe.exe")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "bin", "tool.exe")), "TOOL", "bin/tool.exe")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela-data", "vela.db")), "OLD-DB-CONTENT", "db kept in appDir")
}

func TestBackupManagedProgramNothingToMove(t *testing.T) {
	appDir := t.TempDir()
	mustWriteString(t, filepath.Join(appDir, "user-notes.txt"), "USER")
	moved, restoreFailed, err := backupManagedProgram(appDir, map[string]struct{}{"vela.exe": {}, manifestName: {}}, testToken)
	if err != nil {
		t.Fatalf("backupManagedProgram: %v", err)
	}
	if len(moved) != 0 || restoreFailed {
		t.Errorf("moved=%v restoreFailed=%v, want no moves", moved, restoreFailed)
	}
	if st, err := os.Stat(backupProgramDir(appDir)); err != nil || !st.IsDir() {
		t.Errorf("backup program dir not created: %v", err)
	}
	if st, err := os.Stat(backupDBDir(appDir)); err != nil || !st.IsDir() {
		t.Errorf("backup db dir not created: %v", err)
	}
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-notes.txt")), "USER", "user file untouched")
}

func TestBackupManagedProgramErrorWhenBackupDirBlocked(t *testing.T) {
	appDir := t.TempDir()
	writeOldApp(t, appDir)
	// Make vela-data/updates/backup a regular file so creating the backup
	// directories below it fails.
	mustWriteString(t, backupRootDir(appDir), "not a directory")
	moved, restoreFailed, err := backupManagedProgram(appDir, map[string]struct{}{"vela.exe": {}, manifestName: {}}, testToken)
	if err == nil {
		t.Fatal("backupManagedProgram succeeded, want error")
	}
	if len(moved) != 0 || restoreFailed {
		t.Errorf("moved=%v restoreFailed=%v, want none/false", moved, restoreFailed)
	}
	// Nothing may have been moved out of appDir.
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela.exe")), "OLD-VELA", "vela.exe still in appDir")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "old-only.dll")), "OLD-ONLY", "old-only.dll still in appDir")
}

func mustParseManifest(t *testing.T, data []byte) *PackageManifest {
	t.Helper()
	m, err := parsePackageManifestBytes(data)
	if err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	return m
}

// setupSwappedApp performs a real backup + swap of the standard new payload on
// top of an old installation, returning old/new manifests and top-level lists.
func setupSwappedApp(t *testing.T, appDir string) (oldManifest, newManifest []byte, oldTop, newTop []string) {
	t.Helper()
	oldManifest = writeOldApp(t, appDir)
	mustWriteString(t, filepath.Join(appDir, "conflict.dll"), "USER-CONFLICT")
	mustWriteString(t, filepath.Join(appDir, "data", "user-extra.txt"), "USER-DATA-EXTRA")

	newFiles := newProgramFiles([]byte("NEW-LIBMPV"))
	newFiles["conflict.dll"] = []byte("NEW-CONFLICT")
	payloadDir := filepath.Join(t.TempDir(), "payload")
	newManifest = writePayloadDir(t, payloadDir, newFiles)

	oldTop = manifestTopLevels(mustParseManifest(t, oldManifest))
	newTop = manifestTopLevels(mustParseManifest(t, newManifest))
	managed := unionTop(oldTop, newTop)
	managedSet := make(map[string]struct{}, len(managed))
	for _, n := range managed {
		managedSet[strings.ToLower(n)] = struct{}{}
	}
	if _, _, err := backupManagedProgram(appDir, managedSet, testToken); err != nil {
		t.Fatalf("backupManagedProgram: %v", err)
	}
	if err := swapPayload(payloadDir, appDir, newTop); err != nil {
		t.Fatalf("swapPayload: %v", err)
	}
	return oldManifest, newManifest, oldTop, newTop
}

func TestRestoreProgramFromBackup(t *testing.T) {
	appDir := t.TempDir()
	oldManifest, newManifest, _, newTop := setupSwappedApp(t, appDir)

	// Sanity: the new program is installed before restoring.
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela.exe")), "NEW-VELA", "new vela.exe installed")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, manifestName)), string(newManifest), "new manifest installed")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "new-only.dll")), "NEW-ONLY", "new-only.dll installed")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "newdir", "extra.txt")), "NEW-EXTRA", "newdir/extra.txt installed")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "data", "app.so")), "NEW-APP-SO", "new data/app.so installed")
	mustNotExist(t, filepath.Join(appDir, "old-only.dll"))

	// Simulate the new version migrating the DB in place; restore must not
	// touch it.
	mustWriteString(t, filepath.Join(appDir, "vela-data", "vela.db"), "NEW-DB-CONTENT")

	for attempt := 1; attempt <= 2; attempt++ {
		if err := restoreProgramFromBackup(appDir, newTop); err != nil {
			t.Fatalf("restoreProgramFromBackup attempt %d: %v", attempt, err)
		}
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela.exe")), "OLD-VELA", "restored vela.exe")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela-server.exe")), "OLD-SERVER", "restored vela-server.exe")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela-updater.exe")), "OLD-UPDATER", "restored vela-updater.exe")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "data", "app.so")), "OLD-APP-SO", "restored data/app.so")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "libmpv-2.dll")), "OLD-LIBMPV", "restored libmpv-2.dll")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "old-only.dll")), "OLD-ONLY", "restored old-only.dll")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "conflict.dll")), "USER-CONFLICT", "restored conflicting user file")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "data", "user-extra.txt")), "USER-DATA-EXTRA", "restored user file under data")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, manifestName)), string(oldManifest), "restored old manifest")

		// New-only entries are removed.
		mustNotExist(t, filepath.Join(appDir, "new-only.dll"))
		mustNotExist(t, filepath.Join(appDir, "newdir"))

		// DB keeps the new content; the snapshot stays untouched in backup.
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela-data", "vela.db")), "NEW-DB-CONTENT", "db not restored")
		mustEqual(t, mustReadString(t, filepath.Join(backupDBDir(appDir), "vela.db")), "OLD-DB-CONTENT", "db snapshot kept")

		// Backup is retained for repeat recovery.
		mustEqual(t, mustReadString(t, filepath.Join(backupProgramDir(appDir), "vela.exe")), "OLD-VELA", "backup/program/vela.exe kept")
		mustEqual(t, mustReadString(t, filepath.Join(backupProgramDir(appDir), manifestName)), string(oldManifest), "backup manifest kept")

		// Unknown and protected entries are untouched.
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-notes.txt")), "USER-NOTE", "user-notes.txt")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-dir", "keep.txt")), "USER-KEEP", "user-dir/keep.txt")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "ffmpeg.exe")), "FFMPEG", "ffmpeg.exe")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "ffprobe.exe")), "FFPROBE", "ffprobe.exe")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "bin", "tool.exe")), "TOOL", "bin/tool.exe")
	}
}

func TestRestoreProgramFromBackupWithoutOldManifest(t *testing.T) {
	appDir := t.TempDir()
	oldFiles := oldProgramFiles()
	for _, rel := range sortedKeys(oldFiles) {
		mustWrite(t, filepath.Join(appDir, filepath.FromSlash(rel)), oldFiles[rel])
	}
	// No package-manifest.json in the old installation.
	newFiles := newProgramFiles([]byte("NEW-LIBMPV"))
	payloadDir := filepath.Join(t.TempDir(), "payload")
	newManifest := writePayloadDir(t, payloadDir, newFiles)
	newTop := manifestTopLevels(mustParseManifest(t, newManifest))

	// readOldManifest degrades to old = new when the old manifest is missing.
	oldTop, existed, err := readOldManifest(appDir, newTop)
	if err != nil {
		t.Fatalf("readOldManifest: %v", err)
	}
	if existed {
		t.Error("existed = true, want false")
	}
	managed := unionTop(oldTop, newTop)
	managedSet := make(map[string]struct{}, len(managed))
	for _, n := range managed {
		managedSet[strings.ToLower(n)] = struct{}{}
	}
	if _, _, err := backupManagedProgram(appDir, managedSet, testToken); err != nil {
		t.Fatalf("backupManagedProgram: %v", err)
	}
	mustNotExist(t, filepath.Join(backupProgramDir(appDir), manifestName))
	if err := swapPayload(payloadDir, appDir, newTop); err != nil {
		t.Fatalf("swapPayload: %v", err)
	}
	if err := restoreProgramFromBackup(appDir, newTop); err != nil {
		t.Fatalf("restoreProgramFromBackup: %v", err)
	}
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela.exe")), "OLD-VELA", "restored vela.exe")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "old-only.dll")), "OLD-ONLY", "restored old-only.dll")
	mustNotExist(t, filepath.Join(appDir, "new-only.dll"))
	mustNotExist(t, filepath.Join(appDir, "newdir"))
	// The old installation had no manifest, so none is restored.
	mustNotExist(t, filepath.Join(appDir, manifestName))
}

func TestRestoreProgramFromBackupErrors(t *testing.T) {
	t.Run("backup missing", func(t *testing.T) {
		appDir := t.TempDir()
		mustWriteString(t, filepath.Join(appDir, "vela.exe"), "CURRENT")
		err := restoreProgramFromBackup(appDir, []string{"vela.exe"})
		if err == nil {
			t.Fatal("restoreProgramFromBackup succeeded without backup, want error")
		}
		mustContain(t, err.Error(), "旧程序备份不存在", "error")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela.exe")), "CURRENT", "app files untouched")
	})

	t.Run("backup empty", func(t *testing.T) {
		appDir := t.TempDir()
		if err := os.MkdirAll(backupProgramDir(appDir), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		mustWriteString(t, filepath.Join(appDir, "vela.exe"), "CURRENT")
		err := restoreProgramFromBackup(appDir, []string{"vela.exe"})
		if err == nil {
			t.Fatal("restoreProgramFromBackup succeeded with empty backup, want error")
		}
		mustContain(t, err.Error(), "旧程序备份为空", "error")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela.exe")), "CURRENT", "app files untouched")
	})
}

func TestSwapPayload(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		appDir := t.TempDir()
		writeOldApp(t, appDir)
		// Old managed files are expected to be backed up already.
		for _, rel := range []string{"vela.exe", "vela-server.exe", "vela-updater.exe", "data", "libmpv-2.dll", "old-only.dll", manifestName} {
			if err := os.RemoveAll(filepath.Join(appDir, filepath.FromSlash(rel))); err != nil {
				t.Fatalf("remove %s: %v", rel, err)
			}
		}
		newFiles := newProgramFiles([]byte("NEW-LIBMPV"))
		payloadDir := filepath.Join(t.TempDir(), "payload")
		newManifest := writePayloadDir(t, payloadDir, newFiles)
		newTop := manifestTopLevels(mustParseManifest(t, newManifest))

		if err := swapPayload(payloadDir, appDir, newTop); err != nil {
			t.Fatalf("swapPayload: %v", err)
		}
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela.exe")), "NEW-VELA", "vela.exe")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "data", "app.so")), "NEW-APP-SO", "data/app.so")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "newdir", "extra.txt")), "NEW-EXTRA", "newdir/extra.txt")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, manifestName)), string(newManifest), "manifest")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-notes.txt")), "USER-NOTE", "user file untouched")
		mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela-data", "vela.db")), "OLD-DB-CONTENT", "db untouched")
		// Payload root has been emptied by the move.
		entries, err := os.ReadDir(payloadDir)
		if err != nil {
			t.Fatalf("read payload dir: %v", err)
		}
		if len(entries) != 0 {
			t.Errorf("payload dir not empty after swap: %v", entries)
		}
	})

	t.Run("extra top-level entry rejected", func(t *testing.T) {
		appDir := t.TempDir()
		newFiles := newProgramFiles([]byte("NEW-LIBMPV"))
		payloadDir := filepath.Join(t.TempDir(), "payload")
		newManifest := writePayloadDir(t, payloadDir, newFiles)
		mustWriteString(t, filepath.Join(payloadDir, "zzz-extra.dll"), "EXTRA")
		newTop := manifestTopLevels(mustParseManifest(t, newManifest))
		err := swapPayload(payloadDir, appDir, newTop)
		if err == nil {
			t.Fatal("swapPayload succeeded with extra staging entry, want error")
		}
		mustContain(t, err.Error(), "清单外的顶层条目：zzz-extra.dll", "error")
	})

	t.Run("missing manifest", func(t *testing.T) {
		appDir := t.TempDir()
		newFiles := newProgramFiles([]byte("NEW-LIBMPV"))
		payloadDir := filepath.Join(t.TempDir(), "payload")
		newManifest := writePayloadDir(t, payloadDir, newFiles)
		if err := os.Remove(filepath.Join(payloadDir, manifestName)); err != nil {
			t.Fatalf("remove manifest: %v", err)
		}
		newTop := manifestTopLevels(mustParseManifest(t, newManifest))
		err := swapPayload(payloadDir, appDir, newTop)
		if err == nil {
			t.Fatal("swapPayload succeeded without manifest, want error")
		}
		mustContain(t, err.Error(), "staging 缺少 package-manifest.json", "error")
	})
}

func TestDBSnapshotHelpers(t *testing.T) {
	appDir := t.TempDir()
	// No vela-data yet.
	mustEqual(t, dbSnapshotSize(appDir), int64(0), "empty dbSnapshotSize")
	dbDir := filepath.Join(t.TempDir(), "db")
	if err := backupDBFiles(appDir, dbDir); err != nil {
		t.Fatalf("backupDBFiles on empty appDir: %v", err)
	}
	entries, err := os.ReadDir(dbDir)
	if err != nil {
		t.Fatalf("read db backup dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("db backup dir not empty: %v", entries)
	}

	mustWriteString(t, filepath.Join(appDir, "vela-data", "vela.db"), "DB-12345")
	mustWriteString(t, filepath.Join(appDir, "vela-data", "vela.db-wal"), "WAL")
	// vela.db-shm is a directory: skipped by both helpers.
	if err := os.MkdirAll(filepath.Join(appDir, "vela-data", "vela.db-shm"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	mustEqual(t, dbSnapshotSize(appDir), int64(3+8), "dbSnapshotSize")
	if err := backupDBFiles(appDir, dbDir); err != nil {
		t.Fatalf("backupDBFiles: %v", err)
	}
	mustEqual(t, mustReadString(t, filepath.Join(dbDir, "vela.db")), "DB-12345", "backup vela.db")
	mustEqual(t, mustReadString(t, filepath.Join(dbDir, "vela.db-wal")), "WAL", "backup vela.db-wal")
	mustNotExist(t, filepath.Join(dbDir, "vela.db-shm"))
}

func TestRetryHelpers(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dst := filepath.Join(dir, "sub", "dst.txt")
	mustWriteString(t, src, "DATA")

	if err := retryCopyFile(src, dst, 50*time.Millisecond); err != nil {
		t.Fatalf("retryCopyFile: %v", err)
	}
	mustEqual(t, mustReadString(t, dst), "DATA", "copied file")

	renamed := filepath.Join(dir, "renamed.txt")
	if err := retryRename(dst, renamed, 50*time.Millisecond); err != nil {
		t.Fatalf("retryRename: %v", err)
	}
	mustNotExist(t, dst)
	mustEqual(t, mustReadString(t, renamed), "DATA", "renamed file")

	if err := retryRemoveAll(filepath.Join(dir, "sub"), 50*time.Millisecond); err != nil {
		t.Fatalf("retryRemoveAll: %v", err)
	}
	mustNotExist(t, filepath.Join(dir, "sub"))

	// Failure paths must return quickly (no 200ms sleep once the deadline passed).
	start := time.Now()
	if err := retryCopyFile(filepath.Join(dir, "missing.txt"), filepath.Join(dir, "out.txt"), 20*time.Millisecond); err == nil {
		t.Error("retryCopyFile(missing) succeeded, want error")
	}
	if err := retryRename(filepath.Join(dir, "missing.txt"), filepath.Join(dir, "out2.txt"), 20*time.Millisecond); err == nil {
		t.Error("retryRename(missing) succeeded, want error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("retry failure paths took too long: %s", elapsed)
	}
}

func TestCopyDirContents(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "copy")
	mustWriteString(t, filepath.Join(src, "a.txt"), "A")
	mustWriteString(t, filepath.Join(src, "sub", "b.txt"), "B")
	if err := copyDirContents(src, dst); err != nil {
		t.Fatalf("copyDirContents: %v", err)
	}
	mustEqual(t, mustReadString(t, filepath.Join(dst, "a.txt")), "A", "a.txt")
	mustEqual(t, mustReadString(t, filepath.Join(dst, "sub", "b.txt")), "B", "sub/b.txt")

	if err := copyFile(filepath.Join(src, "missing.txt"), filepath.Join(dst, "x.txt")); err == nil {
		t.Error("copyFile(missing) succeeded, want error")
	}
}
