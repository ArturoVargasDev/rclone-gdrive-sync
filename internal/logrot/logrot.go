package logrot

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Logger struct {
	mu       sync.Mutex
	Path     string
	MaxBytes int64
	Stderr   io.Writer // optional: mirrors Log() messages when non-nil
}

func (l *Logger) Log(level, msg string) {
	line := fmt.Sprintf("%s %-5s : %s", time.Now().Format("2006/01/02 15:04:05"), level, msg)
	l.WriteRawLine(line)
	if l.Stderr != nil {
		_, _ = fmt.Fprintln(l.Stderr, line)
	}
}

func (l *Logger) WriteRawLine(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	_ = os.MkdirAll(filepath.Dir(l.Path), 0o755)
	f, err := os.OpenFile(l.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(f, line)
	_ = f.Close()
}

func (l *Logger) RotateIfNeeded() (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	info, err := os.Stat(l.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if l.MaxBytes <= 0 || info.Size() <= l.MaxBytes {
		return false, nil
	}

	data, err := os.ReadFile(l.Path)
	if err != nil {
		return false, err
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) > 500 {
		lines = lines[len(lines)-500:]
	}
	tmp := fmt.Sprintf("%s.tmp.%d", l.Path, os.Getpid())
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, l.Path); err != nil {
		return false, err
	}
	return true, nil
}

// PruneTrash deletes top-level subdirectories under trashBase older than retentionDays.
func PruneTrash(trashBase string, retentionDays int) error {
	entries, err := os.ReadDir(trashBase)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	cutoff := time.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(trashBase, e.Name()))
		}
	}
	return nil
}
