package logrot

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRotateAndPrune(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "sync.log")
	l := &Logger{Path: logPath, MaxBytes: 1024}

	for i := 0; i < 600; i++ {
		l.WriteRawLine(fmt.Sprintf("line %03d", i))
	}
	rotated, err := l.RotateIfNeeded()
	if err != nil || !rotated {
		t.Fatalf("expected rotation, rotated=%v err=%v", rotated, err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 500 || lines[0] != "line 100" {
		t.Fatalf("unexpected rotated content: len=%d first=%q", len(lines), lines[0])
	}

	trash := filepath.Join(dir, "trash")
	oldDir := filepath.Join(trash, "2020-01-01")
	newDir := filepath.Join(trash, "2026-12-18")
	_ = os.MkdirAll(oldDir, 0o755)
	_ = os.MkdirAll(newDir, 0o755)
	oldTime := time.Now().Add(-40 * 24 * time.Hour)
	_ = os.Chtimes(oldDir, oldTime, oldTime)

	if err := PruneTrash(trash, 30); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("expected old trash dir to be pruned")
	}
	if _, err := os.Stat(newDir); err != nil {
		t.Fatalf("expected recent trash dir to remain")
	}
}
