package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotatingFileWriterRollsAtLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vela.log")
	w, err := newRotatingFileWriter(path, 1024)
	if err != nil {
		t.Fatal(err)
	}
	// Fill past the limit: the first file becomes .1 and a fresh one starts.
	for i := 0; i < 40; i++ {
		if _, err := w.Write([]byte(strings.Repeat("x", 50) + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(path)
	if st == nil || st.Size() > 1024 {
		t.Fatalf("current log not bounded: %v", st)
	}
	prev, err := os.Stat(path + ".1")
	if err != nil || prev.Size() > 1024 {
		t.Fatalf("rotated generation missing or oversized: %v %v", prev, err)
	}
}

func TestReadTailLinesDropsPartialHead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vela.log")
	var b strings.Builder
	for i := 0; i < 100; i++ {
		b.WriteString(strings.Repeat("0123456789", 8)) // 80 bytes a line
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	// Window of 1000 bytes: the head is cut mid-line and must be dropped.
	got, err := readTailLines(path, 2000, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || len(got) > 12 {
		t.Fatalf("expected ≤12 whole lines from a 1000-byte window, got %d", len(got))
	}
	for _, l := range got {
		if len(l) != 80 {
			t.Fatalf("partial line leaked: %q", l[:10])
		}
	}
	// Line cap applies.
	got, _ = readTailLines(path, 3, 1<<20)
	if len(got) != 3 || !strings.HasPrefix(got[2], "0123456789") {
		t.Fatalf("line cap not honoured: %d", len(got))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
