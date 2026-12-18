package tui

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/doctor"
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

type setupRequestMsg struct{}

type model struct {
	ctx  context.Context
	deps Deps

	state       viewState
	cursor      int
	items       []menuItem
	timerActive bool
	needSetup   bool

	spinner      spinner.Model
	runningTitle string

	outputTitle string
	outputLines []string
	outputErr   error
	scroll      int
	height      int

	trashItems  []string
	trashCursor int
	trashMsg    string

	filterCursor int
	filterMsg    string
}

func newModel(ctx context.Context, deps Deps) model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("39"))

	m := model{
		ctx:     ctx,
		deps:    deps,
		state:   viewMenu,
		spinner: sp,
		height:  24,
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
	return m.spinner.Tick
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = msg.Height
		return m, nil
	case spinner.TickMsg:
		if m.state == viewRunning {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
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
		} else if enabled {
			m.filterMsg = styleBadgeWarn.Render(i18n.T("Activado: ", "Enabled: ")) + pat + " — " + i18n.T("ejecuta 'gdrive-sync resync'", "run 'gdrive-sync resync'")
		} else {
			m.filterMsg = styleBadgeWarn.Render(i18n.T("Desactivado: ", "Disabled: ")) + pat + " — " + i18n.T("ejecuta 'gdrive-sync resync'", "run 'gdrive-sync resync'")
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
	for _, line := range m.outputLines[m.scroll:end] {
		b.WriteString("  " + line + "\n")
	}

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
	b.WriteString("\n  " + styleSubtle.Render(i18n.T("↑/↓ mover · Space/Enter alternar · Esc volver", "↑/↓ move · Space/Enter toggle · Esc back")) + "\n")
	return b.String()
}

// Run launches the interactive Bubble Tea menu, handing control cleanly to setup when chosen.
func Run(ctx context.Context, deps Deps) error {
	for {
		m := newModel(ctx, deps)
		p := tea.NewProgram(m)
		finalModel, err := p.Run()
		if err != nil {
			return err
		}
		fm, ok := finalModel.(model)
		if !ok || !fm.needSetup {
			return nil
		}
		fmt.Println()
		if serr := setup.RunCLI(ctx, deps.Cfg, deps.Rclone, deps.Systemd, deps.Version, os.Stdin, os.Stdout, os.Stderr); serr != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", serr)
		}
		fmt.Print(i18n.T("\nPresiona Enter para volver al menú...", "\nPress Enter to return to menu..."))
		var dummy string
		_, _ = fmt.Scanln(&dummy)
	}
}
