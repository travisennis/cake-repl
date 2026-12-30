package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func PromptComposer(th Theme, content, activity string, width int, showInput bool) string {
	if width < 1 {
		width = 1
	}
	divider := th.PromptBorder.Render(strings.Repeat("─", width))
	if activity != "" {
		label := th.Activity.Render(ansi.Truncate(activity, width, "…"))
		if !showInput {
			return divider + "\n" + label
		}
		rule := strings.Repeat("─", max(0, width-lipgloss.Width(label)-1))
		divider = strings.TrimRight(label+" "+th.PromptBorder.Render(rule), " ")
	}
	return divider + "\n" + lipgloss.NewStyle().MaxWidth(width).Render(content)
}
