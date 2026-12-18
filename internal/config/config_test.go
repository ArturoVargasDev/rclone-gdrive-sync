package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAndValidate(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	conf := filepath.Join(dir, "config.conf")

	content := `# comment
LOCAL_DIR="$HOME/Cloud"
REMOTE="gdrive:Work"
TRASH_RETENTION_DAYS=14
DRIVE_EXPORT_FORMATS=""
DRIVE_CHUNK_SIZE=""
ENABLE_NOTIFICATIONS=false
GDRIVE_SYNC_LANG="es"
`
	if err := os.WriteFile(conf, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := Default(home, filepath.Join(home, ".config"), "")
	if err := Load(conf, cfg); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.LocalDir != filepath.Join(home, "Cloud") {
		t.Fatalf("unexpected LocalDir: %s", cfg.LocalDir)
	}
	if cfg.DriveExportFormats != "" || cfg.DriveChunkSize != "" {
		t.Fatalf("expected empty drive options, got %q / %q", cfg.DriveExportFormats, cfg.DriveChunkSize)
	}
	if cfg.EnableNotifications {
		t.Fatalf("expected EnableNotifications=false")
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}
	if got := cfg.RemoteJoinPath("RCLONE_TEST"); got != "gdrive:Work/RCLONE_TEST" {
		t.Fatalf("unexpected RemoteJoinPath: %s", got)
	}
}

func TestValidateRejectsInvalid(t *testing.T) {
	cfg := Default("/home/user", "", "")
	cfg.Remote = "gdrive"
	if err := cfg.Validate(); err == nil {
		t.Fatalf("expected error for REMOTE without ':'")
	}

	cfg = Default("/home/user", "", "")
	cfg.TrashBase = "/"
	if err := cfg.Validate(); err == nil {
		t.Fatalf("expected error for TRASH_BASE=/")
	}

	cfg = Default("/home/user", "", "")
	cfg.TrashBase = "/home/user/"
	if err := cfg.Validate(); err == nil {
		t.Fatalf("expected error for TRASH_BASE=$HOME")
	}
}

func TestSetKey(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "config.conf")
	if err := os.WriteFile(conf, []byte("# header\nLOCAL_DIR=\"/old\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(conf, "LOCAL_DIR", "/new/dir"); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(conf, "REMOTE", "gdrive:"); err != nil {
		t.Fatal(err)
	}
	cfg := Default("/home/user", "", "")
	if err := Load(conf, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.LocalDir != "/new/dir" || cfg.Remote != "gdrive:" {
		t.Fatalf("unexpected values after SetKey: %+v", cfg)
	}
}
