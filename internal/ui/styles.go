package ui

import "github.com/charmbracelet/lipgloss"

var (
	accent     = lipgloss.Color("45") // cyan
	accentDim  = lipgloss.Color("31")
	errorColor = lipgloss.Color("203") // red
	warnColor  = lipgloss.Color("214") // yellow
	okColor    = lipgloss.Color("78")  // green

	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
	headerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	keyStyle    = lipgloss.NewStyle().Foreground(accent).Bold(true)
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	okStyle     = lipgloss.NewStyle().Foreground(okColor)
	errStyle    = lipgloss.NewStyle().Foreground(errorColor)
	warnStyle   = lipgloss.NewStyle().Foreground(warnColor)
	bannerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))

	pickerTitleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
	pickerSelStyle    = lipgloss.NewStyle().Background(accentDim).Foreground(lipgloss.Color("15")).Width(64)
	pickerMarkStyle   = lipgloss.NewStyle().Foreground(okColor)
	pickerBoxStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accentDim).Padding(0, 1)
	pickerBorderStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))

	tableHeaderStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	tableSepStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
	selRowStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Background(lipgloss.Color("57"))
)
