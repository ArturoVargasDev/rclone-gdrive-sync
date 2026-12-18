package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/i18n"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/rclone"
)

type fakeRclone struct {
	version    string
	runErr     error
	noRemote   bool
	noClientID bool
	aboutErr   error
	noSentinel bool
}

func (f fakeRclone) LookPath() (string, error) { return "/usr/bin/rclone", nil }
func (f fakeRclone) RunStream(context.Context, []string, func(rclone.LogEvent)) error {
	return nil
}
func (f fakeRclone) RunInteractive(context.Context, []string, io.Reader, io.Writer, io.Writer) error {
	return nil
}
func (f fakeRclone) Run(_ context.Context, args []string) (string, string, error) {
	if f.runErr != nil {
		return "", "", f.runErr
	}
	if len(args) == 0 {
		return "", "", nil
	}
	switch args[0] {
	case "version":
		v := f.version
		if v == "" {
			v = "1.76.1"
		}
		return "rclone v" + v + "\n", "", nil
	case "listremotes":
		if f.noRemote {
			return "", "", nil
		}
		return "gdrive:\n", "", nil
	case "config":
		if len(args) > 1 && args[1] == "show" {
			cid := "client_id = custom.apps.googleusercontent.com\n"
			if f.noClientID {
				cid = ""
			}
			return "[gdrive]\ntype = drive\n" + cid + "client_secret = s3cr3t-value\ntoken = {\"access_token\":\"tok3n-value\"}\n", "", nil
		}
	case "about":
		return "", "", f.aboutErr
	case "lsf":
		if f.noSentinel {
			return "", "", errors.New("not found")
		}
		return "RCLONE_TEST\n", "", nil
	}
	return "", "", nil
}

type fakeSysd struct{ active bool }

func (f fakeSysd) IsActive(string) bool              { return f.active }
func (f fakeSysd) Start(string) error                { return nil }
func (f fakeSysd) Stop(string) error                 { return nil }
func (f fakeSysd) EnableNow(string) error            { return nil }
func (f fakeSysd) StatusText(string) string          { return "" }
func (f fakeSysd) DaemonReload() error { return nil }
func (f fakeSysd) LingerEnabled(string) (bool, bool) { return true, true }

func setupHealthyDoctor(t *testing.T, fr fakeRclone) *Doctor {
	t.Helper()
	i18n.Set(i18n.EN)
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	xdg := filepath.Join(home, ".config")
	t.Setenv("XDG_CONFIG_HOME", xdg)

	cfg := config.Default(home, xdg, filepath.Join(dir, "run"))
	_ = os.MkdirAll(filepath.Dir(cfg.ConfigFile), 0o755)
	_ = os.MkdirAll(cfg.LocalDir, 0o755)
	_ = os.MkdirAll(filepath.Join(xdg, "systemd", "user"), 0o755)
	_ = os.WriteFile(cfg.ConfigFile, []byte("REMOTE=\"gdrive:\"\n"), 0o644)
	_ = os.WriteFile(cfg.FilterFile, []byte("- *.tmp\n"), 0o644)
	_ = os.WriteFile(filepath.Join(cfg.LocalDir, "RCLONE_TEST"), []byte("ok\n"), 0o644)
	_ = os.WriteFile(filepath.Join(xdg, "systemd", "user", "gdrive-sync.service"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(xdg, "systemd", "user", "gdrive-sync.timer"), nil, 0o644)

	return &Doctor{
		Cfg:        cfg,
		Rclone:     fr,
		Systemd:    fakeSysd{active: true},
		LookPathFn: func(string) (string, error) { return "/usr/bin/ok", nil },
		PathEnv:    filepath.Join(home, ".local", "bin") + ":/usr/bin",
		Version:    "2.0.0-dev",
	}
}

func TestDoctorHealthyAndNoSecretLeak(t *testing.T) {
	d := setupHealthyDoctor(t, fakeRclone{})
	rep := d.Run(context.Background())
	if rep.Failures != 0 || rep.Warnings != 0 {
		t.Fatalf("expected 0 failures/warnings, got %d/%d", rep.Failures, rep.Warnings)
	}

	var txt, js bytes.Buffer
	rep.FormatText(&txt)
	if err := rep.FormatJSON(&js); err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{txt.String(), js.String()} {
		if strings.Contains(out, "s3cr3t-value") || strings.Contains(out, "tok3n-value") {
			t.Fatalf("doctor leaked credentials in output")
		}
	}
	var parsed Report
	if err := json.Unmarshal(js.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}
}

func TestDoctorFailureModes(t *testing.T) {
	d1 := setupHealthyDoctor(t, fakeRclone{version: "1.60.1"})
	if rep := d1.Run(context.Background()); rep.Failures == 0 {
		t.Fatalf("expected failure for old rclone")
	}

	d2 := setupHealthyDoctor(t, fakeRclone{noSentinel: true})
	if rep := d2.Run(context.Background()); rep.Failures == 0 {
		t.Fatalf("expected failure for missing remote sentinel")
	}

	d3 := setupHealthyDoctor(t, fakeRclone{noClientID: true})
	rep3 := d3.Run(context.Background())
	if rep3.Failures != 0 || rep3.Warnings == 0 {
		t.Fatalf("expected warning (not failure) for shared client_id, got %d/%d", rep3.Failures, rep3.Warnings)
	}

	d4 := setupHealthyDoctor(t, fakeRclone{})
	d4.PathEnv = filepath.Join(d4.Cfg.Home, ".local", "share", "..", "bin") + ":/usr/bin"
	if rep4 := d4.Run(context.Background()); rep4.Warnings != 0 {
		t.Fatalf("expected cleaned PATH entry to pass without warnings, got %d", rep4.Warnings)
	}

	d5 := setupHealthyDoctor(t, fakeRclone{runErr: context.Canceled})
	rep5 := d5.Run(context.Background())
	if rep5.Failures < 2 {
		t.Fatalf("expected explicit failures when rclone fails to execute, got %d", rep5.Failures)
	}
}
