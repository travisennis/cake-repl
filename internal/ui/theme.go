package ui

import "github.com/charmbracelet/lipgloss"

type Theme struct {
	ToolColor bool

	UserAccent  lipgloss.Style
	UserSurface lipgloss.TerminalColor
	Assistant   lipgloss.Style
	ToolHeader  lipgloss.Style
	ToolArgs    lipgloss.Style
	ToolDetail  lipgloss.Style
	ToolOutput  lipgloss.Style
	Hook        lipgloss.Style
	Complete    lipgloss.Style
	Error       lipgloss.Style
	Warning     lipgloss.Style
	Info        lipgloss.Style
	Debug       lipgloss.Style

	Activity     lipgloss.Style
	Emphasis     lipgloss.Style
	ModelName    lipgloss.Style
	PromptBorder lipgloss.Style
	PromptHint   lipgloss.Style
	Placeholder  lipgloss.Style
}

func DefaultTheme() Theme {
	plain := lipgloss.NewStyle()
	muted := plain.Faint(true)
	teal := lipgloss.CompleteAdaptiveColor{
		Light: lipgloss.CompleteColor{TrueColor: "#006D70", ANSI256: "30", ANSI: "6"},
		Dark:  lipgloss.CompleteColor{TrueColor: "#78CDC5", ANSI256: "116", ANSI: "6"},
	}
	amber := lipgloss.CompleteAdaptiveColor{
		Light: lipgloss.CompleteColor{TrueColor: "#8A4D16", ANSI256: "94", ANSI: "3"},
		Dark:  lipgloss.CompleteColor{TrueColor: "#EDBA83", ANSI256: "222", ANSI: "3"},
	}
	surface := lipgloss.CompleteAdaptiveColor{
		Light: lipgloss.CompleteColor{TrueColor: "#F4EFE8", ANSI256: "254", ANSI: "7"},
		Dark:  lipgloss.CompleteColor{TrueColor: "#2D2823", ANSI256: "236", ANSI: "8"},
	}
	violet := lipgloss.CompleteAdaptiveColor{
		Light: lipgloss.CompleteColor{TrueColor: "#664593", ANSI256: "54", ANSI: "5"},
		Dark:  lipgloss.CompleteColor{TrueColor: "#C5A8EB", ANSI256: "183", ANSI: "5"},
	}
	return Theme{
		UserAccent:   plain.Foreground(amber).Bold(true),
		UserSurface:  surface,
		Assistant:    plain.Foreground(teal).Bold(true),
		ToolHeader:   plain.Foreground(violet),
		ToolArgs:     plain,
		ToolDetail:   muted,
		ToolOutput:   plain,
		Hook:         plain.Foreground(lipgloss.Color("3")),
		Complete:     muted,
		Error:        plain.Foreground(lipgloss.Color("1")).Bold(true),
		Warning:      plain.Foreground(lipgloss.Color("3")),
		Info:         plain,
		Debug:        muted,
		Activity:     plain.Foreground(violet).Bold(true),
		Emphasis:     plain.Bold(true),
		ModelName:    plain.Foreground(teal),
		PromptBorder: muted,
		PromptHint:   muted,
		Placeholder:  muted,
	}
}
