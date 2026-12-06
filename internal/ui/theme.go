package ui

import "github.com/charmbracelet/lipgloss"

type Theme struct {
	ToolColor bool

	UserLabel  lipgloss.Style
	Assistant  lipgloss.Style
	ToolHeader lipgloss.Style
	ToolArgs   lipgloss.Style
	ToolDetail lipgloss.Style
	ToolOutput lipgloss.Style
	Hook       lipgloss.Style
	Complete   lipgloss.Style
	Error      lipgloss.Style
	Warning    lipgloss.Style
	Info       lipgloss.Style
	Debug      lipgloss.Style

	PromptBorder lipgloss.Style
	PromptHint   lipgloss.Style
	Placeholder  lipgloss.Style
}

func DefaultTheme() Theme {
	plain := lipgloss.NewStyle()
	muted := plain.Faint(true)
	accent := lipgloss.CompleteAdaptiveColor{
		Light: lipgloss.CompleteColor{TrueColor: "#006D70", ANSI256: "30", ANSI: "6"},
		Dark:  lipgloss.CompleteColor{TrueColor: "#78CDC5", ANSI256: "116", ANSI: "6"},
	}
	return Theme{
		UserLabel:    plain.Bold(true),
		Assistant:    plain.Foreground(accent).Bold(true),
		ToolHeader:   plain,
		ToolArgs:     plain,
		ToolDetail:   muted,
		ToolOutput:   muted,
		Hook:         plain.Foreground(lipgloss.Color("3")),
		Complete:     muted,
		Error:        plain.Foreground(lipgloss.Color("1")).Bold(true),
		Warning:      plain.Foreground(lipgloss.Color("3")),
		Info:         plain,
		Debug:        muted,
		PromptBorder: muted,
		PromptHint:   muted,
		Placeholder:  muted,
	}
}
