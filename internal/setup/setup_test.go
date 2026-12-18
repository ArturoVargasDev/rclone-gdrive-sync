package setup

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/rclone"
)

type fakeRunner struct {
	interactiveCalls [][]string
	runCalls         [][]string
	hasRemote        bool
	hasSentinel      bool
}

func (f *fakeRunner) LookPath() (string, error) { return "/usr/bin/rclone", nil }
func (f *fakeRunner) RunStream(context.Context, []string, func(rclone.LogEvent)) error {
	return nil
}
func (f *fakeRunner) RunInteractive(_ context.Context, args []string, _ io.Reader, _, _ io.Writer) error {
	f.interactiveCalls = append(f.interactiveCalls, args)
	if len(args) >= 2 && args[0] == "config" && args[1] == "create" {
		f.hasRemote = true
	}
	return nil
}
func (f *fakeRunner) Run(_ context.Context, args []string) (string, string, error) {
	f.runCalls = append(f.runCalls, args)
	switch args[0] {
	case "version":
		return "rclone v1.76.1\n", "", nil
	case "listremotes":
		if f.hasRemote {
			return "gdrive:\n", "", nil
		}
		return "", "", nil
	case "lsf":
		if f.hasSentinel {
			return "RCLONE_TEST\n", "", nil
		}
		return "", "", nil
	case "copyto":
		f.hasSentinel = true
		return "", "", nil
	}
	return "", "", nil
}

func TestExpandPathAndEnsureLocalSetup(t *testing.T) {
	got, err := ExpandPath("~/Nube/", "/home/u")
	if err != nil || got != "/home/u/Nube" {
		t.Fatalf("unexpected ExpandPath: %q err=%v", got, err)
	}
	if _, err := ExpandPath("relative/path", "/home/u"); err == nil {
		t.Fatalf("expected error for relative path")
	}

	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	cfg := config.Default(home, filepath.Join(home, ".config"), "")
	if err := EnsureLocalSetup(cfg, filepath.Join(home, "Cloud")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfg.FilterFile); err != nil {
		t.Fatalf("expected filter.txt to be created: %v", err)
	}
	data, _ := os.ReadFile(cfg.ConfigFile)
	if !strings.Contains(string(data), `LOCAL_DIR="$HOME/Cloud"`) {
		t.Fatalf("expected LOCAL_DIR=$HOME/Cloud in config.conf, got:\n%s", string(data))
	}
}

func TestCreateUpdateAndSentinel(t *testing.T) {
	fr := &fakeRunner{}
	var out, errOut bytes.Buffer
	secret := "GOCSPX-sup3rsecret"

	if err := CreateRemote(context.Background(), fr, "gdrive", "cid-1", secret, true, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if len(fr.interactiveCalls) != 1 || !slices.Contains(fr.interactiveCalls[0], "config_is_local=false") {
		t.Fatalf("expected headless config create call, got %v", fr.interactiveCalls)
	}
	if strings.Contains(out.String()+errOut.String(), secret) {
		t.Fatalf("secret leaked to output")
	}

	if err := UpdateRemoteClientID(context.Background(), fr, "gdrive", "cid-2", secret, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if len(fr.interactiveCalls) != 3 || fr.interactiveCalls[1][1] != "update" || fr.interactiveCalls[2][1] != "reconnect" {
		t.Fatalf("expected update + reconnect, got %v", fr.interactiveCalls)
	}

	cfg := config.Default(t.TempDir(), "", "")
	_ = os.MkdirAll(cfg.LocalDir, 0o755)
	uploaded, err := EnsureSentinel(context.Background(), fr, cfg)
	if err != nil || !uploaded {
		t.Fatalf("expected first EnsureSentinel to upload, uploaded=%v err=%v", uploaded, err)
	}
	uploaded2, err := EnsureSentinel(context.Background(), fr, cfg)
	if err != nil || uploaded2 {
		t.Fatalf("expected second EnsureSentinel to be idempotent, uploaded=%v err=%v", uploaded2, err)
	}
}
