//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestBackupManagedProgramMidFailureRestoresMovedEntries makes the backup fail
// after some old entries were already moved (by holding package-manifest.json
// open without delete sharing), then checks that restoreMoved puts every moved
// entry back, leaves protected/user files alone, and removes backup\previous.
func TestBackupManagedProgramMidFailureRestoresMovedEntries(t *testing.T) {
	oldTimeout, oldInterval := renameRetryTimeout, renameRetryInterval
	renameRetryTimeout, renameRetryInterval = 500*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() {
		renameRetryTimeout, renameRetryInterval = oldTimeout, oldInterval
	})

	appDir := t.TempDir()
	oldManifest := writeOldApp(t, appDir)

	locked := filepath.Join(appDir, manifestName)
	h, err := windows.CreateFile(
		windows.StringToUTF16Ptr(locked),
		windows.GENERIC_READ,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		t.Fatalf("lock %s: %v", locked, err)
	}
	managed := map[string]struct{}{
		"data":             {},
		"libmpv-2.dll":     {},
		"new-only.dll":     {},
		"newdir":           {},
		"old-only.dll":     {},
		manifestName:       {},
		"vela-server.exe":  {},
		"vela-updater.exe": {},
		"vela.exe":         {},
	}
	moved, restoreFailed, err := backupManagedProgram(appDir, managed, testToken)
	if closeErr := windows.CloseHandle(h); closeErr != nil {
		t.Fatalf("unlock %s: %v", locked, closeErr)
	}
	if err == nil {
		t.Fatal("backupManagedProgram succeeded despite locked manifest, want error")
	}
	if restoreFailed {
		t.Fatalf("restoreFailed=true, err=%v; moved=%v", err, moved)
	}
	if len(moved) == 0 {
		t.Fatalf("expected entries to be moved before the failure, moved=%v", moved)
	}

	// Every old entry (including the ones moved before the failure) must be
	// back in appDir with its original content.
	oldFiles := oldProgramFiles()
	for rel, want := range oldFiles {
		mustEqual(t, mustReadString(t, filepath.Join(appDir, filepath.FromSlash(rel))), string(want), "restored "+rel)
	}
	mustEqual(t, mustReadString(t, filepath.Join(appDir, manifestName)), string(oldManifest), "restored old manifest")
	// Protected and unknown user entries were never moved and must be intact.
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "ffmpeg.exe")), "FFMPEG", "ffmpeg.exe untouched")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "bin", "tool.exe")), "TOOL", "bin/tool.exe untouched")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-notes.txt")), "USER-NOTE", "user-notes.txt untouched")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "user-dir", "keep.txt")), "USER-KEEP", "user-dir/keep.txt untouched")
	mustEqual(t, mustReadString(t, filepath.Join(appDir, "vela-data", "vela.db")), "OLD-DB-CONTENT", "vela.db untouched")
	if _, err := os.Stat(backupPreviousDir(appDir)); !os.IsNotExist(err) {
		t.Errorf("backup\\previous still exists after fully restored backup failure: %v", err)
	}
}
