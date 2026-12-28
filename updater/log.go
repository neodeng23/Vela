package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxLogBytes = 2 * 1024 * 1024

type updaterLog struct {
	mu   sync.Mutex
	file *os.File
	path string
}

func newUpdaterLog(appDir string) *updaterLog {
	l := &updaterLog{path: logPath(appDir)}
	dir := filepath.Dir(l.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return l
	}
	if st, err := os.Stat(l.path); err == nil && st.Size() > maxLogBytes {
		old := l.path + ".1"
		_ = os.Remove(old)
		_ = os.Rename(l.path, old)
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		l.file = f
	}
	return l
}

func (l *updaterLog) logf(stage, format string, args ...any) {
	if l == nil {
		return
	}
	line := fmt.Sprintf("%s [%s] pid=%d %s\n", time.Now().UTC().Format(time.RFC3339Nano), stage, os.Getpid(), fmt.Sprintf(format, args...))
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_, _ = l.file.WriteString(line)
	}
}

func (l *updaterLog) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Sync()
		_ = l.file.Close()
		l.file = nil
	}
}

// runState carries everything needed while applying/recovering a plan.
type runState struct {
	appDir string
	log    *updaterLog
	plan   *Pending
	tx     *Transaction
	// startedAt is the helper run's start time used for result.json.
	startedAt string
	// lockRelease releases the per-app mutex; never nil in production.
	lockRelease func()
}

func (s *runState) releaseLock() {
	if s.lockRelease != nil {
		s.lockRelease()
		s.lockRelease = nil
	}
}

func (s *runState) writeResult(status, message string, finished bool) error {
	from, to := "", ""
	if s.plan != nil {
		from, to = s.plan.FromVersion, s.plan.ToVersion
	} else if s.tx != nil {
		from, to = s.tx.FromVersion, s.tx.ToVersion
	}
	r := Result{
		SchemaVersion: schemaVersion,
		Status:        status,
		FromVersion:   from,
		ToVersion:     to,
		Message:       message,
		LogPath:       logPath(s.appDir),
		StartedAt:     s.startedAt,
		Acknowledged:  false,
	}
	if finished {
		r.FinishedAt = nowRFC3339()
	}
	if err := writeJSONAtomic(resultPath(s.appDir), &r); err != nil {
		s.log.logf("result", "写 result.json 失败：%v", err)
		return err
	}
	s.log.logf("result", "status=%s message=%s", status, message)
	return nil
}

func (s *runState) writeTx(tx *Transaction) error {
	tx.UpdatedAt = nowRFC3339()
	if err := writeJSONAtomic(txPath(s.appDir), tx); err != nil {
		s.log.logf("transaction", "写 transaction.json 失败：%v", err)
		return err
	}
	s.tx = tx
	return nil
}

// removePending deletes pending.json; helper always deletes it last after a
// terminal result is written.
func (s *runState) removePending() {
	if err := os.Remove(pendingPath(s.appDir)); err != nil && !os.IsNotExist(err) {
		s.log.logf("cleanup", "删除 pending.json 失败：%v", err)
	}
}

func (s *runState) removeHandshakeFiles() {
	for _, p := range []string{readyPath(s.appDir), startupFailedPath(s.appDir)} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			s.log.logf("handshake", "删除旧握手文件失败 %s：%v", p, err)
		}
	}
}

func (s *runState) cleanStaging() {
	if err := os.RemoveAll(stagingRootDir(s.appDir)); err != nil {
		s.log.logf("cleanup", "清理 staging 失败：%v", err)
	}
}

func (s *runState) cleanAllDownloads() {
	dir := downloadsDir(s.appDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			s.log.logf("cleanup", "读取 downloads 失败：%v", err)
		}
		return
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			s.log.logf("cleanup", "清理 downloads 失败 %s：%v", e.Name(), err)
		}
	}
}

func (s *runState) removeZipFile(zipPath string) {
	if zipPath == "" {
		return
	}
	for _, p := range []string{zipPath, zipPath + ".part"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			s.log.logf("cleanup", "删除更新包失败 %s：%v", p, err)
		}
	}
}
