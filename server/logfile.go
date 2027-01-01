package main

import (
	"io"
	"os"
	"strings"
	"sync"
)

// newRotatingFileWriter returns a writer that appends to path and, once the
// file exceeds maxBytes, renames it to path+".1" (replacing the previous
// ".1") and reopens a fresh file. The rotation happens on the write path
// so a long-running server's log stays bounded; ".1" is the only
// generation kept.
func newRotatingFileWriter(path string, maxBytes int64) (*rotatingFileWriter, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &rotatingFileWriter{path: path, max: maxBytes, f: f}, nil
}

type rotatingFileWriter struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

func (w *rotatingFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.size == 0 {
		if st, err := w.f.Stat(); err == nil {
			w.size = st.Size()
		}
	}
	if w.size+int64(len(p)) > w.max {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rotatingFileWriter) rotateLocked() error {
	old := w.path + ".1"
	_ = os.Remove(old)
	if err := w.f.Close(); err != nil {
		return err
	}
	if err := os.Rename(w.path, old); err != nil {
		return err
	}
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	w.f = f
	w.size = 0
	return nil
}

func (w *rotatingFileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// readTailLines reads at most the last maxBytes of path and returns its
// trailing complete lines (up to `lines`). Reads from the end so a large
// log is not loaded whole on every poll.
func readTailLines(path string, lines int, maxBytes int64) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var start int64
	if st.Size() > maxBytes {
		start = st.Size() - maxBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return nil, err
	}
	s := string(data)
	if start > 0 {
		// The first line is almost certainly partial; drop it.
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		} else {
			s = ""
		}
	}
	all := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	if len(all) == 1 && all[0] == "" {
		all = []string{}
	}
	return all, nil
}
