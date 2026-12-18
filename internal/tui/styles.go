package tui

import "github.com/charmbracelet/lipgloss"

var (
	styleHeaderBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("39")).
			Padding(0, 1)

	styleTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("39"))

	styleSection = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("252"))

	styleSelected = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("39"))

	styleNormal = lipgloss.NewStyle().
			Foreground(lipgloss.Color("250"))

	styleSubtle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("242"))

	styleBadgeOK = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("42"))

	styleBadgeWarn = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("214"))

	styleBadgeErr = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("196"))
)
