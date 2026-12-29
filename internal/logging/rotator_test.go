package logging

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotatingFileWriterRotateReadAndClear(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	w, err := NewRotatingFileWriter(path, 200)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	for i := 0; i < 20; i++ {
		line := fmt.Sprintf("line-%02d: payload-bytes-12345\n", i)
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("expected rotated backup file %s.1: %v", path, err)
	}
	total := TotalLogBytes(dir)
	if total <= 0 || total > 500 {
		t.Fatalf("expected bounded total log bytes, got %d", total)
	}

	lines, _, err := ReadTailLines(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) < 6 {
		t.Fatalf("expected at least 6 tail lines across rotated files, got %d", len(lines))
	}
	if !strings.Contains(lines[len(lines)-1], "line-19") {
		t.Fatalf("expected newest line at tail, got %q", lines[len(lines)-1])
	}

	// Lower limit live and force immediate rotation.
	w.SetMaxBytes(80)
	if fi, err := os.Stat(path); err == nil && fi.Size() > 80 {
		t.Fatalf("expected live rotation below 80 bytes, got %d", fi.Size())
	}

	if err := w.Clear(); err != nil {
		t.Fatal(err)
	}
	if TotalLogBytes(dir) != 0 {
		t.Fatalf("expected 0 bytes after Clear, got %d", TotalLogBytes(dir))
	}
}

func TestReadAllAndCompactLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "romm-sync.log")
	bakPath := path + ".1"

	var bakBuf, curBuf strings.Builder
	for i := 0; i < 60; i++ {
		bakBuf.WriteString(fmt.Sprintf("2026/12/28 08:00:%02d old-entry-%02d\n", i%60, i))
	}
	for i := 0; i < 80; i++ {
		curBuf.WriteString(fmt.Sprintf("2026/12/28 08:01:%02d key-entry-%02d\n", i%60, i))
		curBuf.WriteString(fmt.Sprintf("2026/12/28 08:01:%02d mirror save: noisy-%02d\n", i%60, i))
		curBuf.WriteString(fmt.Sprintf("2026/12/28 08:01:%02d mirror state: noisy-%02d\n", i%60, i))
	}
	if err := os.WriteFile(bakPath, []byte(bakBuf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(curBuf.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	all, totalSz, err := ReadAllLines(path)
	if err != nil {
		t.Fatal(err)
	}
	expectedTotal := 60 + 80*3
	if len(all) != expectedTotal {
		t.Fatalf("expected %d total lines across .1 and current, got %d", expectedTotal, len(all))
	}
	if totalSz <= 0 {
		t.Fatalf("expected positive total size, got %d", totalSz)
	}
	if !strings.Contains(all[0], "old-entry-00") || !strings.Contains(all[len(all)-1], "mirror state: noisy-79") {
		t.Fatalf("unexpected ReadAllLines bounds: first=%q last=%q", all[0], all[len(all)-1])
	}

	compact, _, rawCount, err := ReadCompactLines(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	if rawCount != expectedTotal {
		t.Fatalf("expected rawCount=%d, got %d", expectedTotal, rawCount)
	}
	if len(compact) != 100 {
		t.Fatalf("expected 100 compact lines, got %d", len(compact))
	}
	for _, line := range compact {
		if strings.Contains(line, "mirror save:") || strings.Contains(line, "mirror state:") {
			t.Fatalf("expected mirror noise filtered out, got %q", line)
		}
	}
	if !strings.Contains(compact[len(compact)-1], "key-entry-79") {
		t.Fatalf("expected newest key entry at end of compact log, got %q", compact[len(compact)-1])
	}
}
