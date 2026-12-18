package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/folders"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/i18n"
)

type fakeSysd struct{ active bool }

func (f fakeSysd) IsActive(string) bool              { return f.active }
func (f fakeSysd) Start(string) error                { return nil }
func (f fakeSysd) Stop(string) error                 { return nil }
func (f fakeSysd) EnableNow(string) error            { return nil }
func (f fakeSysd) StatusText(string) string          { return "" }
func (f fakeSysd) DaemonReload() error { return nil }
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
		Version: "2.1.0",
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
	if !mf2.filterNeedResync || !strings.Contains(mf2.View(), "press 'r' to apply") {
		t.Fatalf("expected apply prompt in view:\n%s", mf2.View())
	}
	next, _ = mf2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	if next.(model).state != viewRunning {
		t.Fatalf("expected 'r' to transition to viewRunning")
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

func TestFoldersViewToggleSaveAndCreate(t *testing.T) {
	m := newTestModel(t)
	next, _ := m.Update(foldersLoadedMsg{
		dirs:     []string{"Docs", "Videos"},
		selected: map[string]bool{},
	})
	mf := next.(model)
	if mf.state != viewFolders {
		t.Fatalf("expected viewFolders, got %v", mf.state)
	}

	// From full "My Drive" mode (selective=false), toggling "Docs" must uncheck only "Docs" and keep "Videos" checked
	next, _ = mf.Update(tea.KeyMsg{Type: tea.KeySpace})
	mf = next.(model)
	next, _ = mf.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	mf = next.(model)
	if !mf.folderNeedResync {
		t.Fatalf("expected folderNeedResync=true after saving")
	}

	sel, items, err := folders.ReadSelection(m.deps.Cfg.FilterFile)
	if err != nil || !sel || len(items) != 1 || items[0] != "Videos" {
		t.Fatalf("unexpected filter.txt selection: sel=%v items=%v err=%v", sel, items, err)
	}

	// Inline folder creation result marks new folder
	next, _ = mf.Update(folderCreatedMsg{name: "Projects"})
	mf = next.(model)
	if !mf.folderSelected["Projects"] || !mf.folderSelective {
		t.Fatalf("expected newly created folder to be selected")
	}

	// 'a' resets to full My Drive mode
	next, _ = mf.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	mf = next.(model)
	if mf.folderSelective {
		t.Fatalf("expected selective=false after pressing 'a'")
	}
}

func TestRunningToOutputTransition(t *testing.T) {
	m := newTestModel(t)
	m.width = 40
	m.state = viewRunning
	longLine := "ERROR : Bisync failed because of a very long diagnostic message that wraps cleanly"
	next, _ := m.Update(taskDoneMsg{title: "dry-run", out: longLine + "\n"})
	mo := next.(model)
	if mo.state != viewOutput || !strings.Contains(mo.View(), "wraps cleanly") {
		t.Fatalf("expected viewOutput with wrapped result, got state=%v view=%s", mo.state, mo.View())
	}
}
