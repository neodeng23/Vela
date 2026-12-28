package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Injectable retry timing. Production uses the defaults; tests shorten them so
// failure paths do not wait 15 seconds.
var (
	renameRetryTimeout  = 15 * time.Second
	renameRetryInterval = 200 * time.Millisecond
)

func retryRename(src, dst string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		err := os.Rename(src, dst)
		if err == nil {
			return nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return lastErr
		}
		time.Sleep(renameRetryInterval)
	}
}

func retryRemoveAll(path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		err := os.RemoveAll(path)
		if err == nil {
			return nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return lastErr
		}
		time.Sleep(renameRetryInterval)
	}
}

func retryCopyFile(src, dst string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		err := copyFile(src, dst)
		if err == nil {
			return nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return lastErr
		}
		time.Sleep(renameRetryInterval)
	}
}

// backupMarkerFileName records which transaction created backup\previous.
// A prepared-phase transaction whose marker is missing or belongs to another
// launch must not copy from backup: it may be the previous update's backup,
// or a backup that had already been cleared before any old file was moved.
const backupMarkerFileName = "active-token"

func writeBackupMarker(prev, launchToken string) error {
	f, err := os.OpenFile(filepath.Join(prev, backupMarkerFileName), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(launchToken); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func backupMarkerMatches(prev, launchToken string) bool {
	data, err := os.ReadFile(filepath.Join(prev, backupMarkerFileName))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(data)) == launchToken && launchToken != ""
}

// removeTopEntries removes appDir top-level entries whose lower-case name is
// in lowerSet. It scans the directory so the actual on-disk casing is used.
func removeTopEntries(appDir string, lowerSet map[string]struct{}) error {
	entries, err := os.ReadDir(appDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if _, ok := lowerSet[strings.ToLower(e.Name())]; !ok {
			continue
		}
		if isProtectedTop(e.Name()) {
			continue
		}
		if err := retryRemoveAll(filepath.Join(appDir, e.Name()), renameRetryTimeout); err != nil {
			return fmt.Errorf("移除新版本条目 %s 失败：%w", e.Name(), err)
		}
	}
	return nil
}

// restoreProgramFromBackup removes the new managed top-level entries and
// copies the old program and old manifest back from backup\previous\program.
// It never touches vela-data and leaves the backup intact for repeat/idempotent
// recovery.
func restoreProgramFromBackup(appDir string, newTop []string) error {
	backupProgram := backupProgramDir(appDir)
	info, err := os.Stat(backupProgram)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("旧程序备份不存在：%s", backupProgram)
	}
	entries, err := os.ReadDir(backupProgram)
	if err != nil {
		return fmt.Errorf("读取旧程序备份失败：%w", err)
	}
	if len(entries) == 0 {
		return fmt.Errorf("旧程序备份为空：%s", backupProgram)
	}
	lower := make(map[string]struct{}, len(newTop)+1)
	for _, n := range newTop {
		lower[strings.ToLower(n)] = struct{}{}
	}
	lower[manifestName] = struct{}{}
	if err := removeTopEntries(appDir, lower); err != nil {
		return err
	}
	for _, e := range entries {
		src := filepath.Join(backupProgram, e.Name())
		dst := filepath.Join(appDir, e.Name())
		info, err := os.Lstat(src)
		if err != nil {
			return err
		}
		if info.IsDir() {
			if err := copyDirRetry(src, dst, renameRetryTimeout); err != nil {
				return fmt.Errorf("恢复旧目录 %s 失败：%w", e.Name(), err)
			}
		} else if info.Mode().IsRegular() {
			if err := retryCopyFile(src, dst, renameRetryTimeout); err != nil {
				return fmt.Errorf("恢复旧文件 %s 失败：%w", e.Name(), err)
			}
		}
	}
	return nil
}

// restoreProgramFromPartialBackup restores a prepared-phase transaction that
// may have stopped halfway through backupManagedProgram. It only copies
// entries already present in backup\previous\program back into appDir and
// never removes anything from appDir: old files that were never moved are
// still in place and must be kept. A missing/mismatched marker means backup
// does not belong to this transaction, so nothing is touched (restored=0).
func restoreProgramFromPartialBackup(appDir, launchToken string) (int, error) {
	prev := backupPreviousDir(appDir)
	if !backupMarkerMatches(prev, launchToken) {
		return 0, nil
	}
	backupProgram := backupProgramDir(appDir)
	entries, err := os.ReadDir(backupProgram)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("读取旧程序备份失败：%w", err)
	}
	restored := 0
	for _, e := range entries {
		src := filepath.Join(backupProgram, e.Name())
		dst := filepath.Join(appDir, e.Name())
		info, err := os.Lstat(src)
		if err != nil {
			return restored, err
		}
		if info.IsDir() {
			if err := copyDirRetry(src, dst, renameRetryTimeout); err != nil {
				return restored, fmt.Errorf("恢复旧目录 %s 失败：%w", e.Name(), err)
			}
		} else if info.Mode().IsRegular() {
			if err := retryCopyFile(src, dst, renameRetryTimeout); err != nil {
				return restored, fmt.Errorf("恢复旧文件 %s 失败：%w", e.Name(), err)
			}
		} else {
			return restored, fmt.Errorf("备份中包含不支持的文件类型：%s", e.Name())
		}
		restored++
	}
	return restored, nil
}

func copyDirRetry(src, dst string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		err := copyDirContents(src, dst)
		if err == nil {
			return nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return lastErr
		}
		time.Sleep(renameRetryInterval)
	}
}

// backupManagedProgram moves every existing managed top-level entry from
// appDir into backup\previous\program, then copies the DB files into
// backup\previous\db. On failure the already-moved entries are moved back.
// moved lists the names actually moved (on-disk casing). restoreFailed is
// true when moving entries back to the app dir failed, in which case backup
// was kept.
func backupManagedProgram(appDir string, managed map[string]struct{}, launchToken string) (moved []string, restoreFailed bool, err error) {
	prev := backupPreviousDir(appDir)
	if err := retryRemoveAll(prev, renameRetryTimeout); err != nil {
		return nil, false, fmt.Errorf("清空上一次备份失败：%w", err)
	}
	programDir := backupProgramDir(appDir)
	dbDir := backupDBDir(appDir)
	if err := os.MkdirAll(programDir, 0o755); err != nil {
		return nil, false, fmt.Errorf("创建备份目录失败：%w", err)
	}
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		return nil, false, fmt.Errorf("创建备份目录失败：%w", err)
	}
	if err := writeBackupMarker(prev, launchToken); err != nil {
		return nil, false, fmt.Errorf("写备份事务标记失败：%w", err)
	}
	restoreMoved := func() error {
		var firstErr error
		for i := len(moved) - 1; i >= 0; i-- {
			name := moved[i]
			src := filepath.Join(programDir, name)
			dst := filepath.Join(appDir, name)
			if err := retryRename(src, dst, renameRetryTimeout); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("恢复旧条目 %s 失败：%w", name, err)
			}
		}
		if firstErr == nil {
			_ = os.RemoveAll(prev)
		}
		return firstErr
	}

	entries, err := os.ReadDir(appDir)
	if err != nil {
		return nil, false, fmt.Errorf("读取安装目录失败：%w", err)
	}
	for _, e := range entries {
		lower := strings.ToLower(e.Name())
		if _, ok := managed[lower]; !ok {
			continue
		}
		if isProtectedTop(e.Name()) {
			continue
		}
		src := filepath.Join(appDir, e.Name())
		dst := filepath.Join(programDir, e.Name())
		if err := retryRename(src, dst, renameRetryTimeout); err != nil {
			restoreErr := restoreMoved()
			if restoreErr != nil {
				return moved, true, fmt.Errorf("备份 %s 失败：%v；恢复旧文件也失败：%v", e.Name(), err, restoreErr)
			}
			return moved, false, fmt.Errorf("备份 %s 失败（文件被占用？）：%w", e.Name(), err)
		}
		moved = append(moved, e.Name())
	}
	if err := backupDBFiles(appDir, dbDir); err != nil {
		restoreErr := restoreMoved()
		if restoreErr != nil {
			return moved, true, fmt.Errorf("备份数据库快照失败：%v；恢复旧文件也失败：%v", err, restoreErr)
		}
		return moved, false, fmt.Errorf("备份数据库快照失败：%w", err)
	}
	return moved, false, nil
}

func dbSnapshotSize(appDir string) int64 {
	var total int64
	for _, name := range []string{"vela.db", "vela.db-wal", "vela.db-shm"} {
		if st, err := os.Stat(filepath.Join(appDir, "vela-data", name)); err == nil && st.Mode().IsRegular() {
			total += st.Size()
		}
	}
	return total
}

func backupDBFiles(appDir, dbDir string) error {
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{"vela.db", "vela.db-wal", "vela.db-shm"} {
		src := filepath.Join(appDir, "vela-data", name)
		st, err := os.Stat(src)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if !st.Mode().IsRegular() {
			continue
		}
		if err := retryCopyFile(src, filepath.Join(dbDir, name), renameRetryTimeout); err != nil {
			return err
		}
	}
	return nil
}

// swapPayload moves every top-level entry from the extracted payload into
// appDir. package-manifest.json is moved last. On error the caller restores
// from backup.
func swapPayload(payloadRoot, appDir string, newTop []string) error {
	newSet := make(map[string]struct{}, len(newTop))
	for _, n := range newTop {
		newSet[strings.ToLower(n)] = struct{}{}
	}
	entries, err := os.ReadDir(payloadRoot)
	if err != nil {
		return fmt.Errorf("读取 staging 失败：%w", err)
	}
	var manifestSrc string
	for _, e := range entries {
		src := filepath.Join(payloadRoot, e.Name())
		if strings.EqualFold(e.Name(), manifestName) {
			manifestSrc = src
			continue
		}
		if _, ok := newSet[strings.ToLower(e.Name())]; !ok {
			return fmt.Errorf("staging 中出现清单外的顶层条目：%s", e.Name())
		}
		if err := retryRename(src, filepath.Join(appDir, e.Name()), renameRetryTimeout); err != nil {
			return fmt.Errorf("交换 %s 失败：%w", e.Name(), err)
		}
	}
	if manifestSrc == "" {
		return fmt.Errorf("staging 缺少 %s", manifestName)
	}
	if err := retryRename(manifestSrc, filepath.Join(appDir, manifestName), renameRetryTimeout); err != nil {
		return fmt.Errorf("交换 %s 失败：%w", manifestName, err)
	}
	return nil
}
