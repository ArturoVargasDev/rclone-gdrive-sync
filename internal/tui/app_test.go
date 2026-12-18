package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/i18n"
)

type fakeSysd struct{ active bool }

func (f fakeSysd) IsActive(string) bool              { return f.active }
func (f fakeSysd) Start(string) error                { return nil }
func (f fakeSysd) Stop(string) error                 { return nil }
func (f fakeSysd) EnableNow(string) error            { return nil }
func (f fakeSysd) StatusText(string) string          { return "" }
func (f fakeSysd) LingerEnabled(string) (bool, bool) { return true, true }

func newTestModel(t *testing.T) model {
	t.Helper()
	i18n.Set(i18n.EN)
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	cfg := config.Default(home, filepath.Join(home, ".config"), filepath.Join(dir, "run"))
	_ = os.MkdirAll(filepath.Dir(cfg.FilterFile), 0o755)
	_ = os.WriteFile(cfg.FilterFile, []byte("- *.tmp\n"), 0o644)

	return newModel(context.Background(), Deps{
		Cfg:     cfg,
		Systemd: fakeSysd{active: true},
		Version: "2.0.0-dev",
	})
}

func TestMenuNavigationAndQuit(t *testing.T) {
	m := newTestModel(t)
	if !strings.Contains(m.View(), "Setup wizard") || !strings.Contains(m.View(), "active") {
		t.Fatalf("unexpected initial menu view:\n%s", m.View())
	}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m2 := next.(model)
	if m2.cursor != 1 {
		t.Fatalf("expected cursor=1, got %d", m2.cursor)
	}

	_, cmd := m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd == nil {
		t.Fatalf("expected quit cmd on 'q'")
	}
}

func TestFiltersAndTrashViews(t *testing.T) {
	m := newTestModel(t)

	// Open filters screen (last item)
	m.cursor = len(m.items) - 1
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mf := next.(model)
	if mf.state != viewFilters {
		t.Fatalf("expected viewFilters, got %v", mf.state)
	}

	next, _ = mf.Update(tea.KeyMsg{Type: tea.KeySpace})
	mf2 := next.(model)
	if !HasFilter(m.deps.Cfg.FilterFile, FilterPresets[0]) {
		t.Fatalf("expected first preset to be toggled on")
	}
	if !strings.Contains(mf2.View(), "gdrive-sync resync") {
		t.Fatalf("expected resync reminder in view:\n%s", mf2.View())
	}

	// Open trash screen and restore a file
	trashFile := filepath.Join(m.deps.Cfg.TrashBase, "2026-12-01", "doc.txt")
	_ = os.MkdirAll(filepath.Dir(trashFile), 0o755)
	_ = os.WriteFile(trashFile, []byte("ok"), 0o644)

	m.cursor = len(m.items) - 2
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mt := next.(model)
	if mt.state != viewTrash || len(mt.trashItems) != 1 {
		t.Fatalf("expected viewTrash with 1 item, got state=%v items=%v", mt.state, mt.trashItems)
	}
	next, _ = mt.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mt2 := next.(model)
	if len(mt2.trashItems) != 0 {
		t.Fatalf("expected trash item to be restored and removed from list")
	}
}

func TestRunningToOutputTransition(t *testing.T) {
	m := newTestModel(t)
	m.state = viewRunning
	next, _ := m.Update(taskDoneMsg{title: "dry-run", out: "Bisync successful\n"})
	mo := next.(model)
	if mo.state != viewOutput || !strings.Contains(mo.View(), "Bisync successful") {
		t.Fatalf("expected viewOutput with result, got state=%v view=%s", mo.state, mo.View())
	}
}
