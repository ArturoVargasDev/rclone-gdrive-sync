package lock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAcquireAndBusy(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "sync.lock")

	l1, err := Acquire(p, false)
	if err != nil {
		t.Fatalf("unexpected error acquiring first lock: %v", err)
	}
	defer func() { _ = l1.Release() }()

	if _, err := Acquire(p, false); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected ErrBusy for second non-blocking acquire, got %v", err)
	}

	if err := l1.Release(); err != nil {
		t.Fatalf("release error: %v", err)
	}

	l2, err := Acquire(p, false)
	if err != nil {
		t.Fatalf("expected acquire after release to succeed, got %v", err)
	}
	_ = l2.Release()
}
