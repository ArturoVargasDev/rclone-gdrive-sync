package tui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestToggleFilter(t *testing.T) {
	p := filepath.Join(t.TempDir(), "filter.txt")
	if err := os.WriteFile(p, []byte("- *.tmp\n- .DS_Store\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if HasFilter(p, "**/node_modules/**") {
		t.Fatalf("expected node_modules filter to be absent initially")
	}

	enabled, err := ToggleFilter(p, "**/node_modules/**")
	if err != nil || !enabled || !HasFilter(p, "**/node_modules/**") {
		t.Fatalf("expected node_modules filter to be enabled, enabled=%v err=%v", enabled, err)
	}

	enabled, err = ToggleFilter(p, "**/node_modules/**")
	if err != nil || enabled || HasFilter(p, "**/node_modules/**") {
		t.Fatalf("expected node_modules filter to be disabled, enabled=%v err=%v", enabled, err)
	}

	if !HasFilter(p, "*.tmp") {
		t.Fatalf("expected existing rules to be preserved")
	}
}
