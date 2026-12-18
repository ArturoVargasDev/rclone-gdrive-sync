package trash

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListAndRestore(t *testing.T) {
	dir := t.TempDir()
	trashBase := filepath.Join(dir, "trash")
	localDir := filepath.Join(dir, "GoogleDrive")
	_ = os.MkdirAll(localDir, 0o755)

	items, err := List(trashBase)
	if err != nil || len(items) != 0 {
		t.Fatalf("expected empty list for missing trash dir, got %v err=%v", items, err)
	}

	src := filepath.Join(trashBase, "2026-12-01", "docs", "nota.txt")
	_ = os.MkdirAll(filepath.Dir(src), 0o755)
	_ = os.WriteFile(src, []byte("contenido"), 0o644)

	items, err = List(trashBase)
	if err != nil || len(items) != 1 || items[0] != "2026-12-01/docs/nota.txt" {
		t.Fatalf("unexpected list: %v err=%v", items, err)
	}

	dest, err := Restore(trashBase, localDir, "2026-12-01/docs/nota.txt", false)
	if err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	data, _ := os.ReadFile(dest)
	if string(data) != "contenido" {
		t.Fatalf("unexpected restored data: %q", string(data))
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("expected source file to be moved")
	}

	// Refuse overwrite without --force, allow with --force
	_ = os.WriteFile(src, []byte("nuevo"), 0o644)
	_ = os.WriteFile(dest, []byte("local"), 0o644)
	if _, err := Restore(trashBase, localDir, "2026-12-01/docs/nota.txt", false); err == nil {
		t.Fatalf("expected error without --force")
	}
	if _, err := Restore(trashBase, localDir, "2026-12-01/docs/nota.txt", true); err != nil {
		t.Fatalf("expected --force to succeed: %v", err)
	}
	data, _ = os.ReadFile(dest)
	if string(data) != "nuevo" {
		t.Fatalf("expected --force to overwrite, got %q", string(data))
	}

	// Path traversal & invalid formats
	for _, bad := range []string{"", "../evil", "2026-12-01/../../evil", "/etc/passwd", "2026-12-01/docs/../../x", "nota.txt", "2026-12-01"} {
		if _, err := Restore(trashBase, localDir, bad, true); err == nil {
			t.Fatalf("expected error for invalid path %q", bad)
		}
	}

	// Reject symlinks
	link := filepath.Join(trashBase, "2026-12-01", "sym.txt")
	_ = os.Symlink("/etc/hosts", link)
	if _, err := Restore(trashBase, localDir, "2026-12-01/sym.txt", true); err == nil {
		t.Fatalf("expected symlink restore to be rejected")
	}
}
