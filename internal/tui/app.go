package tui

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/doctor"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/folders"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/i18n"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/logrot"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/notify"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/rclone"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/setup"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/syncer"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/systemd"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/trash"
)

type viewState int

const (
	viewMenu viewState = iota
	viewRunning
	viewOutput
	viewTrash
	viewFilters
	viewFolders
)

type actionID int

const (
	actSetup actionID = iota
	actDoctor
	actSync
	actDryRun
	actToggleTimer
	actStatus
	actTrash
	actFilters
	actFolders
)

type Deps struct {
	Cfg     *config.Config
	Rclone  rclone.Runner
	Systemd systemd.Manager
	Online  func(ctx context.Context) bool
	Version string
}

type menuItem struct {
	id      actionID
	section int
	label   func() string
}

type taskDoneMsg struct {
	title string
	out   string
	err   error
}

type foldersLoadedMsg struct {
	dirs      []string
	selective bool
	selected  map[string]bool
	err       error
}

type folderCreatedMsg struct {
	name string
	err  error
}

type model struct {
	ctx  context.Context
	deps Deps

	state          viewState
	standalonePick bool
	cursor         int
	items          []menuItem
	timerActive    bool
	needSetup      bool

	spinner      spinner.Model
	runningTitle string

	outputTitle string
	outputLines []string
	outputErr   error
	scroll      int
	height      int
	width       int

	trashItems  []string
	trashCursor int
	trashMsg    string

	filterCursor     int
	filterMsg        string
	filterNeedResync bool

	folderDirs       []string
	folderSelected   map[string]bool
	folderSelective  bool
	folderCursor     int
	folderCreating   bool
	folderInput      textinput.Model
	folderMsg        string
	folderNeedResync bool
}

func newModel(ctx context.Context, deps Deps) model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("39"))

	ti := textinput.New()
	ti.Placeholder = i18n.T("NombreDeCarpeta", "FolderName")
	ti.CharLimit = 128

	m := model{
		ctx:            ctx,
		deps:           deps,
		state:          viewMenu,
		spinner:        sp,
		height:         24,
		width:          80,
		folderSelected: make(map[string]bool),
		folderInput:    ti,
	}
	m.items = []menuItem{
		{actSetup, 0, func() string { return i18n.T("Asistente inicial (setup)", "Setup wizard (setup)") }},
		{actDoctor, 0, func() string { return i18n.T("Diagnóstico (doctor)", "System check (doctor)") }},
		{actSync, 1, func() string { return i18n.T("Sincronizar ahora (sync)", "Sync now (sync)") }},
		{actDryRun, 1, func() string { return i18n.T("Simular sin cambios (dry-run)", "Dry run (dry-run)") }},
		{actToggleTimer, 1, func() string {
			if m.timerActive {
				return i18n.T("Pausar automático", "Pause auto-sync")
			}
			return i18n.T("Reanudar automático", "Resume auto-sync")
		}},
		{actStatus, 1, func() string { return i18n.T("Estado y logs (status)", "Status & logs (status)") }},
		{actFolders, 2, func() string { return i18n.T("Carpetas de Drive (selectivo)", "Drive folders (selective)") }},
		{actTrash, 2, func() string { return i18n.T("Papelera local (trash)", "Local trash (trash)") }},
		{actFilters, 2, func() string { return i18n.T("Exclusiones (filter.txt)", "Exclusions (filter.txt)") }},
	}
	m.refreshTimer()
	return m
}

func (m *model) refreshTimer() {
	if m.deps.Systemd != nil {
		m.timerActive = m.deps.Systemd.IsActive(m.deps.Cfg.TimerUnit)
	}
}

func (m model) Init() tea.Cmd {
	if m.standalonePick {
		return tea.Batch(m.spinner.Tick, m.loadFoldersCmd())
	}
	return m.spinner.Tick
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = msg.Height
		if msg.Width > 0 {
			m.width = msg.Width
		}
		return m, nil
	case spinner.TickMsg:
		if m.state == viewRunning {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
		return m, nil
	case foldersLoadedMsg:
		m.state = viewFolders
		m.folderCursor = 0
		m.folderCreating = false
		m.folderNeedResync = false
		if msg.err != nil {
			m.folderMsg = styleBadgeErr.Render("Error: ") + msg.err.Error()
			m.folderDirs = nil
			return m, nil
		}
		m.folderDirs = msg.dirs
		m.folderSelective = msg.selective
		m.folderSelected = msg.selected
		if len(msg.dirs) == 0 {
			m.folderMsg = styleBadgeWarn.Render(i18n.T("No hay carpetas aún en Drive. Pulsa 'n' para crear una.", "No folders in Drive yet. Press 'n' to create one."))
		} else {
			m.folderMsg = ""
		}
		return m, nil
	case folderCreatedMsg:
		m.state = viewFolders
		if msg.err != nil {
			m.folderMsg = styleBadgeErr.Render("Error: ") + msg.err.Error()
			return m, nil
		}
		m.folderSelected[msg.name] = true
		m.folderSelective = true
		found := false
		for _, d := range m.folderDirs {
			if d == msg.name {
				found = true
				break
			}
		}
		if !found {
			m.folderDirs = append(m.folderDirs, msg.name)
		}
		m.folderMsg = styleBadgeOK.Render(i18n.T("Carpeta creada y marcada: ", "Folder created & selected: ")) + msg.name
		return m, nil
	case taskDoneMsg:
		m.state = viewOutput
		m.outputTitle = msg.title
		m.outputErr = msg.err
		text := strings.TrimRight(msg.out, "\n")
		if text == "" {
			m.outputLines = nil
		} else {
			m.outputLines = strings.Split(text, "\n")
		}
		m.scroll = 0
		m.refreshTimer()
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.state {
		case viewMenu:
			return m.updateMenu(msg)
		case viewOutput:
			return m.updateOutput(msg)
		case viewTrash:
			return m.updateTrash(msg)
		case viewFilters:
			return m.updateFilters(msg)
		case viewFolders:
			return m.updateFolders(msg)
		}
	}
	return m, nil
}

func (m model) updateMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		return m, tea.Quit
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		} else {
			m.cursor = len(m.items) - 1
		}
	case "down", "j":
		if m.cursor < len(m.items)-1 {
			m.cursor++
		} else {
			m.cursor = 0
		}
	case "enter", " ":
		return m.triggerAction(m.items[m.cursor].id)
	}
	return m, nil
}

func (m model) triggerAction(id actionID) (tea.Model, tea.Cmd) {
	switch id {
	case actSetup:
		m.needSetup = true
		return m, tea.Quit
	case actFolders:
		m.state = viewRunning
		m.runningTitle = i18n.T("Consultando carpetas de Google Drive...", "Listing Google Drive folders...")
		return m, tea.Batch(m.spinner.Tick, m.loadFoldersCmd())
	case actTrash:
		items, _ := trash.List(m.deps.Cfg.TrashBase)
		m.trashItems = items
		m.trashCursor = 0
		m.trashMsg = ""
		m.state = viewTrash
		return m, nil
	case actFilters:
		m.filterCursor = 0
		m.filterMsg = ""
		m.state = viewFilters
		return m, nil
	case actDoctor:
		m.state = viewRunning
		m.runningTitle = i18n.T("Ejecutando diagnóstico...", "Running diagnostics...")
		return m, tea.Batch(m.spinner.Tick, m.runDoctorCmd())
	case actSync:
		m.state = viewRunning
		m.runningTitle = i18n.T("Sincronizando con Google Drive...", "Syncing with Google Drive...")
		return m, tea.Batch(m.spinner.Tick, m.runSyncCmd("sync"))
	case actDryRun:
		m.state = viewRunning
		m.runningTitle = i18n.T("Simulando sincronización...", "Running dry-run...")
		return m, tea.Batch(m.spinner.Tick, m.runSyncCmd("dry-run"))
	case actStatus:
		m.state = viewRunning
		m.runningTitle = i18n.T("Cargando estado...", "Loading status...")
		return m, tea.Batch(m.spinner.Tick, m.runSyncCmd("status"))
	case actToggleTimer:
		m.state = viewRunning
		if m.timerActive {
			m.runningTitle = i18n.T("Pausando timer...", "Pausing timer...")
			return m, tea.Batch(m.spinner.Tick, m.runSyncCmd("pause"))
		}
		m.runningTitle = i18n.T("Reactivando timer...", "Resuming timer...")
		return m, tea.Batch(m.spinner.Tick, m.runSyncCmd("resume"))
	}
	return m, nil
}

func (m model) loadFoldersCmd() tea.Cmd {
	return func() tea.Msg {
		dirs, err := folders.ListRemote(m.ctx, m.deps.Rclone, m.deps.Cfg.Remote)
		if err != nil {
			return foldersLoadedMsg{err: err}
		}
		sel, items, rerr := folders.ReadSelection(m.deps.Cfg.FilterFile)
		if rerr != nil {
			return foldersLoadedMsg{err: rerr}
		}
		selected := make(map[string]bool)
		for _, it := range items {
			selected[it] = true
			// Keep previously selected folders visible even if not in ListRemote.
			found := false
			for _, d := range dirs {
				if d == it {
					found = true
					break
				}
			}
			if !found {
				dirs = append(dirs, it)
			}
		}
		return foldersLoadedMsg{dirs: dirs, selective: sel, selected: selected}
	}
}

func (m model) createFolderCmd(name string) tea.Cmd {
	return func() tea.Msg {
		created, err := folders.CreateRemote(m.ctx, m.deps.Rclone, m.deps.Cfg.Remote, name)
		return folderCreatedMsg{name: created, err: err}
	}
}

func (m model) runDoctorCmd() tea.Cmd {
	return func() tea.Msg {
		var buf bytes.Buffer
		doc := &doctor.Doctor{
			Cfg:     m.deps.Cfg,
			Rclone:  m.deps.Rclone,
			Systemd: m.deps.Systemd,
			Version: m.deps.Version,
		}
		rep := doc.Run(m.ctx)
		rep.FormatText(&buf)
		var err error
		if rep.Failures > 0 {
			err = fmt.Errorf(i18n.T("%d fallos críticos", "%d critical failures"), rep.Failures)
		}
		return taskDoneMsg{title: "doctor", out: buf.String(), err: err}
	}
}

func (m model) runSyncCmd(op string) tea.Cmd {
	return func() tea.Msg {
		var out, errOut bytes.Buffer
		s := &syncer.Syncer{
			Cfg:      m.deps.Cfg,
			Rclone:   m.deps.Rclone,
			Systemd:  m.deps.Systemd,
			Notifier: notify.DesktopNotifier{Enabled: m.deps.Cfg.EnableNotifications},
			Logger:   &logrot.Logger{Path: m.deps.Cfg.LogFile, MaxBytes: m.deps.Cfg.LogMaxBytes, Stderr: &errOut},
			OnlineFn: m.deps.Online,
			Stdout:   &out,
			Stderr:   &errOut,
		}
		var err error
		switch op {
		case "sync":
			err = s.Sync(m.ctx)
		case "dry-run":
			err = s.DryRun(m.ctx)
		case "resync":
			err = s.ResyncNow(m.ctx)
		case "status":
			err = s.Status()
		case "pause":
			err = s.Pause()
		case "resume":
			err = s.Resume()
		}
		combined := out.String()
		if errOut.Len() > 0 {
			combined += errOut.String()
		}
		if combined == "" && err == nil {
			combined = i18n.T("Completado sin errores.", "Completed successfully.")
		}
		return taskDoneMsg{title: op, out: combined, err: err}
	}
}

func (m model) updateOutput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "enter":
		if m.standalonePick {
			return m, tea.Quit
		}
		m.state = viewMenu
	case "up", "k":
		if m.scroll > 0 {
			m.scroll--
		}
	case "down", "j":
		if m.scroll < len(m.outputLines)-1 {
			m.scroll++
		}
	}
	return m, nil
}

func (m model) updateTrash(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.state = viewMenu
	case "up", "k":
		if m.trashCursor > 0 {
			m.trashCursor--
		}
	case "down", "j":
		if m.trashCursor < len(m.trashItems)-1 {
			m.trashCursor++
		}
	case "enter", "f":
		if len(m.trashItems) == 0 {
			return m, nil
		}
		force := msg.String() == "f"
		target := m.trashItems[m.trashCursor]
		dest, err := trash.Restore(m.deps.Cfg.TrashBase, m.deps.Cfg.LocalDir, target, force)
		if err != nil {
			m.trashMsg = styleBadgeErr.Render("Error: ") + err.Error()
		} else {
			m.trashMsg = styleBadgeOK.Render(i18n.T("Restaurado: ", "Restored: ")) + dest
			m.trashItems, _ = trash.List(m.deps.Cfg.TrashBase)
			if m.trashCursor >= len(m.trashItems) && m.trashCursor > 0 {
				m.trashCursor--
			}
		}
	}
	return m, nil
}

func (m model) updateFilters(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.state = viewMenu
	case "up", "k":
		if m.filterCursor > 0 {
			m.filterCursor--
		}
	case "down", "j":
		if m.filterCursor < len(FilterPresets)-1 {
			m.filterCursor++
		}
	case "enter", " ":
		pat := FilterPresets[m.filterCursor]
		enabled, err := ToggleFilter(m.deps.Cfg.FilterFile, pat)
		if err != nil {
			m.filterMsg = styleBadgeErr.Render("Error: ") + err.Error()
		} else {
			m.filterNeedResync = true
			if enabled {
				m.filterMsg = styleBadgeWarn.Render(i18n.T("Activado: ", "Enabled: ")) + pat + " — " + i18n.T("pulsa 'r' para aplicar ahora", "press 'r' to apply now")
			} else {
				m.filterMsg = styleBadgeWarn.Render(i18n.T("Desactivado: ", "Disabled: ")) + pat + " — " + i18n.T("pulsa 'r' para aplicar ahora", "press 'r' to apply now")
			}
		}
	case "r":
		if m.filterNeedResync {
			m.filterNeedResync = false
			m.state = viewRunning
			m.runningTitle = i18n.T("Aplicando exclusiones (--resync)...", "Applying exclusions (--resync)...")
			return m, tea.Batch(m.spinner.Tick, m.runSyncCmd("resync"))
		}
	}
	return m, nil
}

func (m model) updateFolders(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.folderCreating {
		switch msg.String() {
		case "esc":
			m.folderCreating = false
			m.folderInput.SetValue("")
			return m, nil
		case "enter":
			name := strings.TrimSpace(m.folderInput.Value())
			m.folderCreating = false
			m.folderInput.SetValue("")
			if name == "" {
				return m, nil
			}
			m.state = viewRunning
			m.runningTitle = i18n.T("Creando carpeta en Google Drive...", "Creating folder in Google Drive...")
			return m, tea.Batch(m.spinner.Tick, m.createFolderCmd(name))
		default:
			var cmd tea.Cmd
			m.folderInput, cmd = m.folderInput.Update(msg)
			return m, cmd
		}
	}

	switch msg.String() {
	case "esc", "q":
		if m.standalonePick {
			return m, tea.Quit
		}
		m.state = viewMenu
	case "up", "k":
		if m.folderCursor > 0 {
			m.folderCursor--
		}
	case "down", "j":
		if m.folderCursor < len(m.folderDirs)-1 {
			m.folderCursor++
		}
	case " ", "enter":
		if len(m.folderDirs) == 0 {
			return m, nil
		}
		name := m.folderDirs[m.folderCursor]
		if !m.folderSelective {
			for _, d := range m.folderDirs {
				m.folderSelected[d] = true
			}
			m.folderSelective = true
		}
		m.folderSelected[name] = !m.folderSelected[name]
		m.folderNeedResync = false
		m.folderMsg = ""
	case "a":
		m.folderSelective = false
		for k := range m.folderSelected {
			delete(m.folderSelected, k)
		}
		m.folderNeedResync = false
		m.folderMsg = styleBadgeWarn.Render(i18n.T("Modo: todo \"Mi unidad\". Pulsa 's' para guardar.", "Mode: full \"My Drive\". Press 's' to save."))
	case "n":
		m.folderCreating = true
		m.folderInput.SetValue("")
		m.folderInput.Focus()
		return m, textinput.Blink
	case "s":
		var chosen []string
		for _, d := range m.folderDirs {
			if m.folderSelected[d] {
				chosen = append(chosen, d)
			}
		}
		if m.folderSelective && len(chosen) == 0 {
			m.folderMsg = styleBadgeErr.Render(i18n.T("Marca al menos 1 carpeta o pulsa 'a' para sincronizar todo.", "Select at least 1 folder or press 'a' for full sync."))
			return m, nil
		}
		if err := folders.WriteSelection(m.deps.Cfg.FilterFile, m.folderSelective, chosen); err != nil {
			m.folderMsg = styleBadgeErr.Render("Error: ") + err.Error()
			return m, nil
		}
		m.folderNeedResync = true
		m.folderMsg = styleBadgeOK.Render(i18n.T("Guardado en filter.txt. ", "Saved to filter.txt. ")) +
			i18n.T("Las carpetas desmarcadas NO se borran de Drive ni de tu PC. Pulsa 'r' para aplicar con --resync.",
				"Unchecked folders are NOT deleted from Drive or your PC. Press 'r' to apply with --resync.")
	case "r":
		if m.folderNeedResync {
			m.folderNeedResync = false
			m.state = viewRunning
			m.runningTitle = i18n.T("Aplicando nueva selección (--resync)...", "Applying new selection (--resync)...")
			return m, tea.Batch(m.spinner.Tick, m.runSyncCmd("resync"))
		}
	}
	return m, nil
}

func (m model) View() string {
	switch m.state {
	case viewRunning:
		return fmt.Sprintf("\n  %s %s\n", m.spinner.View(), m.runningTitle)
	case viewOutput:
		return m.viewOutputScreen()
	case viewTrash:
		return m.viewTrashScreen()
	case viewFilters:
		return m.viewFiltersScreen()
	case viewFolders:
		return m.viewFoldersScreen()
	default:
		return m.viewMenuScreen()
	}
}

func (m model) viewMenuScreen() string {
	var b strings.Builder
	badge := styleBadgeErr.Render(i18n.T("inactivo", "inactive"))
	if m.timerActive {
		badge = styleBadgeOK.Render(i18n.T("activo", "active"))
	}

	header := fmt.Sprintf("%s  (timer: %s)\n%s",
		styleTitle.Render("gdrive-sync v"+m.deps.Version),
		badge,
		styleSubtle.Render(m.deps.Cfg.LocalDir+" <-> "+m.deps.Cfg.Remote),
	)
	b.WriteString("\n")
	b.WriteString(styleHeaderBox.Render(header))
	b.WriteString("\n\n")

	sections := []string{
		i18n.T("Configuración", "Setup"),
		i18n.T("Sincronización", "Sync"),
		i18n.T("Archivos", "Files"),
	}

	lastSec := -1
	for i, it := range m.items {
		if it.section != lastSec {
			if lastSec != -1 {
				b.WriteString("\n")
			}
			b.WriteString("  " + styleSection.Render(sections[it.section]) + "\n")
			lastSec = it.section
		}
		if i == m.cursor {
			b.WriteString("    " + styleSelected.Render("▸ "+it.label()) + "\n")
		} else {
			b.WriteString("      " + styleNormal.Render(it.label()) + "\n")
		}
	}

	b.WriteString("\n")
	b.WriteString("  " + styleSubtle.Render(i18n.T("↑/↓ mover · Enter seleccionar · q salir", "↑/↓ move · Enter select · q quit")))
	b.WriteString("\n")
	return b.String()
}

func (m model) viewOutputScreen() string {
	var b strings.Builder
	status := styleBadgeOK.Render("OK")
	if m.outputErr != nil {
		status = styleBadgeErr.Render("ERROR: " + m.outputErr.Error())
	}
	b.WriteString(fmt.Sprintf("\n  %s  [%s]\n\n", styleTitle.Render(m.outputTitle), status))

	maxLines := m.height - 6
	if maxLines < 8 {
		maxLines = 8
	}
	end := m.scroll + maxLines
	if end > len(m.outputLines) {
		end = len(m.outputLines)
	}
	wrapW := m.width - 4
	if wrapW < 20 {
		wrapW = 20
	}
	wrapStyle := lipgloss.NewStyle().Width(wrapW)
	b.WriteString(wrapStyle.Render(strings.Join(m.outputLines[m.scroll:end], "\n")))
	b.WriteString("\n")

	b.WriteString("\n")
	b.WriteString("  " + styleSubtle.Render(i18n.T("↑/↓ desplazar · Enter/Esc volver", "↑/↓ scroll · Enter/Esc back")))
	b.WriteString("\n")
	return b.String()
}

func (m model) viewTrashScreen() string {
	var b strings.Builder
	b.WriteString("\n  " + styleTitle.Render(i18n.T("Papelera local (trash)", "Local trash (trash)")) + "\n\n")
	if len(m.trashItems) == 0 {
		b.WriteString("  " + styleSubtle.Render(i18n.T("La papelera local está vacía.", "Local trash is empty.")) + "\n")
	} else {
		for i, it := range m.trashItems {
			if i == m.trashCursor {
				b.WriteString("  " + styleSelected.Render("▸ "+it) + "\n")
			} else {
				b.WriteString("    " + styleNormal.Render(it) + "\n")
			}
		}
	}
	if m.trashMsg != "" {
		b.WriteString("\n  " + m.trashMsg + "\n")
	}
	b.WriteString("\n  " + styleSubtle.Render(i18n.T("↑/↓ mover · Enter restaurar · f forzar · Esc volver", "↑/↓ move · Enter restore · f force · Esc back")) + "\n")
	return b.String()
}

func (m model) viewFiltersScreen() string {
	var b strings.Builder
	b.WriteString("\n  " + styleTitle.Render(i18n.T("Exclusiones comunes", "Common exclusions")) + " " + styleSubtle.Render("("+m.deps.Cfg.FilterFile+")") + "\n\n")
	if _, err := os.Stat(m.deps.Cfg.FilterFile); err != nil {
		b.WriteString("  " + styleBadgeErr.Render(i18n.T("No existe filter.txt. Ejecuta primero el asistente (setup).", "Missing filter.txt. Run setup first.")) + "\n")
	} else {
		for i, pat := range FilterPresets {
			mark := "[ ]"
			if HasFilter(m.deps.Cfg.FilterFile, pat) {
				mark = styleBadgeOK.Render("[x]")
			}
			if i == m.filterCursor {
				b.WriteString(fmt.Sprintf("  %s %s %s\n", styleSelected.Render("▸"), mark, styleSelected.Render(pat)))
			} else {
				b.WriteString(fmt.Sprintf("    %s %s\n", mark, styleNormal.Render(pat)))
			}
		}
	}
	if m.filterMsg != "" {
		b.WriteString("\n  " + m.filterMsg + "\n")
	}
	b.WriteString("\n  " + styleSubtle.Render(i18n.T("↑/↓ mover · Space alternar · r aplicar · Esc volver", "↑/↓ move · Space toggle · r apply · Esc back")) + "\n")
	return b.String()
}

func (m model) viewFoldersScreen() string {
	var b strings.Builder
	modeLabel := styleBadgeOK.Render(i18n.T("Todo \"Mi unidad\"", "Full \"My Drive\""))
	if m.folderSelective {
		modeLabel = styleBadgeWarn.Render(i18n.T("Selectivo", "Selective"))
	}
	b.WriteString(fmt.Sprintf("\n  %s  [%s]\n\n",
		styleTitle.Render(i18n.T("Carpetas de Google Drive", "Google Drive folders")), modeLabel))

	if len(m.folderDirs) == 0 {
		b.WriteString("  " + styleSubtle.Render(i18n.T("(Sin carpetas en el remoto)", "(No folders on remote)")) + "\n")
	} else {
		for i, dir := range m.folderDirs {
			mark := "[ ]"
			if !m.folderSelective || m.folderSelected[dir] {
				mark = styleBadgeOK.Render("[x]")
			}
			if i == m.folderCursor {
				b.WriteString(fmt.Sprintf("  %s %s %s/\n", styleSelected.Render("▸"), mark, styleSelected.Render(dir)))
			} else {
				b.WriteString(fmt.Sprintf("    %s %s/\n", mark, styleNormal.Render(dir)))
			}
		}
	}

	if m.folderCreating {
		b.WriteString("\n  " + i18n.T("Nueva carpeta: ", "New folder: ") + m.folderInput.View() + "\n")
		b.WriteString("  " + styleSubtle.Render(i18n.T("Enter crear · Esc cancelar", "Enter create · Esc cancel")) + "\n")
		return b.String()
	}

	if m.folderMsg != "" {
		b.WriteString("\n  " + m.folderMsg + "\n")
	}
	b.WriteString("\n  " + styleSubtle.Render(i18n.T(
		"↑/↓ mover · Space marcar · n nueva · a todo · s guardar · r resync · Esc volver",
		"↑/↓ move · Space toggle · n new · a all · s save · r resync · Esc back",
	)) + "\n")
	return b.String()
}

// Run launches the interactive Bubble Tea menu, handing control cleanly to setup when chosen.
func Run(ctx context.Context, deps Deps) error {
	for {
		tuiCtx, cancelTUI := context.WithCancel(ctx)
		m := newModel(tuiCtx, deps)
		p := tea.NewProgram(m)
		finalModel, err := p.Run()
		cancelTUI()
		if err != nil {
			return err
		}
		fm, ok := finalModel.(model)
		if !ok || !fm.needSetup {
			return nil
		}
		fmt.Println()
		setupCtx, cancelSetup := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		serr := setup.RunCLI(setupCtx, deps.Cfg, deps.Rclone, deps.Systemd, deps.Version, os.Stdin, os.Stdout, os.Stderr)
		cancelSetup()
		if serr != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", serr)
		}
		fmt.Print(i18n.T("\nPresiona Enter para volver al menú...", "\nPress Enter to return to menu..."))
		var dummy string
		_, _ = fmt.Scanln(&dummy)
	}
}

// RunFolderPicker opens the selective Drive folder picker directly.
func RunFolderPicker(ctx context.Context, deps Deps) error {
	tuiCtx, cancelTUI := context.WithCancel(ctx)
	defer cancelTUI()
	m := newModel(tuiCtx, deps)
	m.standalonePick = true
	m.state = viewRunning
	m.runningTitle = i18n.T("Consultando carpetas de Google Drive...", "Listing Google Drive folders...")
	p := tea.NewProgram(m)
	_, err := p.Run()
	return err
}
