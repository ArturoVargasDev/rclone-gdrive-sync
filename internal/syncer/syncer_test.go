package syncer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/lock"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/logrot"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/notify"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/rclone"
)

type fakeRunner struct {
	calls  [][]string
	events []rclone.LogEvent
	err    error
	fn     func(args []string) ([]rclone.LogEvent, error)
}

func (f *fakeRunner) LookPath() (string, error)                                       { return "/usr/bin/rclone", nil }
func (f *fakeRunner) Run(_ context.Context, _ []string) (string, string, error)       { return "", "", nil }
func (f *fakeRunner) RunInteractive(_ context.Context, _ []string, _ io.Reader, _, _ io.Writer) error {
	return nil
}
func (f *fakeRunner) RunStream(_ context.Context, args []string, onLine func(rclone.LogEvent)) error {
	f.calls = append(f.calls, args)
	evs, err := f.events, f.err
	if f.fn != nil {
		evs, err = f.fn(args)
	}
	for _, ev := range evs {
		onLine(ev)
	}
	return err
}

type fakeSystemd struct {
	active bool
	starts int
	stops  int
}

func (s *fakeSystemd) IsActive(string) bool                  { return s.active }
func (s *fakeSystemd) Start(string) error                    { s.active = true; s.starts++; return nil }
func (s *fakeSystemd) Stop(string) error                     { s.active = false; s.stops++; return nil }
func (s *fakeSystemd) EnableNow(string) error                { s.active = true; return nil }
func (s *fakeSystemd) DaemonReload() error                   { return nil }
func (s *fakeSystemd) StatusText(string) string              { return "active" }
func (s *fakeSystemd) LingerEnabled(string) (bool, bool)     { return true, true }

type fakeNotifier struct{ sent int }

func (n *fakeNotifier) Send(notify.Urgency, string, string) { n.sent++ }

func newTestSyncer(t *testing.T, withPrior bool) (*Syncer, *fakeRunner, *fakeSystemd, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	cfg := config.Default(home, filepath.Join(home, ".config"), filepath.Join(dir, "run"))
	_ = os.MkdirAll(cfg.LocalDir, 0o755)
	_ = os.MkdirAll(filepath.Dir(cfg.FilterFile), 0o755)
	_ = os.MkdirAll(cfg.WorkDir, 0o755)
	_ = os.WriteFile(filepath.Join(cfg.LocalDir, "RCLONE_TEST"), []byte("sentinel"), 0o644)
	_ = os.WriteFile(cfg.FilterFile, []byte("- *.tmp\n"), 0o644)
	if withPrior {
		_ = os.WriteFile(filepath.Join(cfg.WorkDir, "test.path1.lst"), nil, 0o644)
	}
	fr := &fakeRunner{}
	fs := &fakeSystemd{}
	var out, errOut bytes.Buffer
	s := &Syncer{
		Cfg:      cfg,
		Rclone:   fr,
		Systemd:  fs,
		Notifier: &fakeNotifier{},
		Logger:   &logrot.Logger{Path: cfg.LogFile, MaxBytes: cfg.LogMaxBytes},
		OnlineFn: func(context.Context) bool { return true },
		Stdout:   &out,
		Stderr:   &errOut,
	}
	return s, fr, fs, &out
}

func TestSyncLockBusySkips(t *testing.T) {
	s, fr, _, _ := newTestSyncer(t, true)
	lk, err := lock.Acquire(s.Cfg.LockFile, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lk.Release() }()

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("expected nil on busy lock, got %v", err)
	}
	if len(fr.calls) != 0 {
		t.Fatalf("expected no rclone calls when lock is busy")
	}
}

func TestSyncErrorClassificationNoResync(t *testing.T) {
	cases := []struct {
		name  string
		prior bool
		msg   string
	}{
		{"too many deletes", true, "ERROR : Bisync aborted: too many deletes"},
		{"quota 403 empty workdir", false, "googleapi: Error 403: Rate Limit Exceeded, rateLimitExceeded"},
		{"quota 429 empty workdir", false, "Error 429: Too Many Requests"},
		{"sentinel empty workdir", false, "check-access: access test failed, RCLONE_TEST not found"},
	}

	for _, tc := range cases {
		s, fr, _, _ := newTestSyncer(t, tc.prior)
		fr.events = []rclone.LogEvent{{Level: "error", Msg: tc.msg}}
		fr.err = errors.New("exit 1")

		if err := s.Sync(context.Background()); err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
		if len(fr.calls) != 1 || slices.Contains(fr.calls[0], "--resync") {
			t.Fatalf("%s: expected single non-resync call, got %v", tc.name, fr.calls)
		}
	}
}

func TestSyncFirstRunTriggersResync(t *testing.T) {
	s, fr, _, _ := newTestSyncer(t, false)
	fr.fn = func(args []string) ([]rclone.LogEvent, error) {
		if slices.Contains(args, "--resync") {
			return nil, nil
		}
		return []rclone.LogEvent{{Level: "error", Msg: "cannot find prior listings"}}, errors.New("exit 1")
	}

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("expected first run to succeed via --resync, got %v", err)
	}
	if len(fr.calls) != 2 || !slices.Contains(fr.calls[1], "--resync") {
		t.Fatalf("expected second call with --resync, got %v", fr.calls)
	}
}

func TestManualOverrideRestoresTimerOnFailure(t *testing.T) {
	s, fr, fs, _ := newTestSyncer(t, true)
	fs.active = true
	fr.err = errors.New("rclone failed")

	err := s.ManualOverride(context.Background(), "force", strings.NewReader("y\n"))
	if err == nil {
		t.Fatalf("expected error from failed rclone")
	}
	if !fs.active || fs.stops != 1 || fs.starts != 1 {
		t.Fatalf("expected timer to be stopped and restored: %+v", fs)
	}
	if len(fr.calls) != 1 || !slices.Contains(fr.calls[0], "--force") {
		t.Fatalf("expected --force call, got %v", fr.calls)
	}
}

func TestDryRun(t *testing.T) {
	s, fr, _, out := newTestSyncer(t, true)
	fr.events = []rclone.LogEvent{{Level: "info", Msg: "Bisync successful"}}
	if err := s.DryRun(context.Background()); err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if len(fr.calls) != 1 || !slices.Contains(fr.calls[0], "--dry-run") {
		t.Fatalf("expected --dry-run flag, got %v", fr.calls)
	}
	if !strings.Contains(out.String(), "Bisync successful") {
		t.Fatalf("expected dry-run output on stdout, got %q", out.String())
	}
}

type syncSafeBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncSafeBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncSafeBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestLogsFollowsRotation(t *testing.T) {
	s, _, _, _ := newTestSyncer(t, true)
	var out syncSafeBuf
	s.Stdout = &out

	_ = os.MkdirAll(filepath.Dir(s.Cfg.LogFile), 0o755)
	_ = os.WriteFile(s.Cfg.LogFile, []byte("before\n"), 0o644)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- s.Logs(ctx)
	}()

	// Wait briefly for initial read, then atomically replace log file
	deadline := make(chan struct{})
	go func() {
		for range 40 {
			if strings.Contains(out.String(), "before") {
				close(deadline)
				return
			}
			_, _ = os.Stat(s.Cfg.LogFile)
			// 20ms sleep via context timeout
			c, cxl := context.WithTimeout(ctx, 20e6)
			<-c.Done()
			cxl()
		}
		close(deadline)
	}()
	<-deadline

	tmp := s.Cfg.LogFile + ".tmp"
	_ = os.WriteFile(tmp, []byte("after-rotate\n"), 0o644)
	_ = os.Rename(tmp, s.Cfg.LogFile)

	for range 40 {
		if strings.Contains(out.String(), "after-rotate") {
			break
		}
		c, cxl := context.WithTimeout(ctx, 50e6)
		<-c.Done()
		cxl()
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Logs returned error: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "before") || !strings.Contains(got, "after-rotate") {
		t.Fatalf("expected both pre- and post-rotation lines, got %q", got)
	}
}

func TestCleanStaleRcloneLock(t *testing.T) {
	s, _, _, _ := newTestSyncer(t, true)
	deadLck := filepath.Join(s.Cfg.WorkDir, "dead.lck")
	liveLck := filepath.Join(s.Cfg.WorkDir, "live.lck")
	_ = os.WriteFile(deadLck, []byte(`{"PID":"9999999"}`), 0o644)
	_ = os.WriteFile(liveLck, []byte(`{"PID":"`+strconv.Itoa(os.Getpid())+`"}`), 0o644)

	s.cleanStaleRcloneLocks()

	if _, err := os.Stat(deadLck); !os.IsNotExist(err) {
		t.Fatalf("expected dead-PID lockfile to be removed")
	}
	if _, err := os.Stat(liveLck); err != nil {
		t.Fatalf("expected live-PID lockfile to remain: %v", err)
	}
}
