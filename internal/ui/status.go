package ui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type Status struct {
	Project    string
	Model      string
	Context    string
	Mode       string
	Background string
	Hint       string
}

func StatusLine(th Theme, width int, status Status) string {
	const sep = " · "
	hints := strings.Split(status.Hint, sep)
	right := hints[0]
	if lipgloss.Width(right) > width {
		right = ""
	}

	free := width - lipgloss.Width(right)
	if right != "" {
		free -= 2
	}
	hasField := false
	fit := func(value string) string {
		size := lipgloss.Width(value)
		if hasField {
			size += lipgloss.Width(sep)
		}
		if value == "" || size > free {
			return ""
		}
		free -= size
		hasField = true
		return value
	}

	mode := fit(status.Mode)
	background := fit(status.Background)
	project := fit(flattenLine(Sanitize(status.Project)))
	context := ""
	if status.Context != "" {
		context = fit(status.Context + " context")
	}
	model := fit(flattenLine(Sanitize(status.Model)))
	var left []string
	for _, field := range []struct {
		value string
		style lipgloss.Style
	}{
		{project, th.Emphasis},
		{model, th.ModelName},
		{context, lipgloss.NewStyle()},
		{mode, th.Emphasis},
		{background, th.Activity},
	} {
		if field.value != "" {
			left = append(left, field.style.Render(field.value))
		}
	}
	if right != "" {
		right = th.Emphasis.Render(right)
	}
	for _, hint := range hints[1:] {
		size := lipgloss.Width(sep + hint)
		if right == "" || size > free {
			break
		}
		right += th.PromptHint.Render(sep + hint)
		free -= size
	}
	metadata := strings.Join(left, th.PromptHint.Render(sep))
	gap := max(0, width-lipgloss.Width(metadata)-lipgloss.Width(right))
	return metadata + strings.Repeat(" ", gap) + right
}

func flattenLine(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return ' '
		}
		return r
	}, s)
}

func ContextValue(used, window int, estimated bool) string {
	if used <= 0 {
		return ""
	}
	value := CompactTokens(used)
	if estimated {
		value = "~" + value
	}
	if window > 0 {
		value += "/" + CompactTokens(window)
	}
	return value
}

func CompactTokens(n int) string {
	if n <= 0 {
		return "0"
	}
	if n < 1_000 {
		return strconv.Itoa(n)
	}
	if n < 1_000_000 {
		thousands := (n + 500) / 1_000
		if thousands >= 1_000 {
			return "1M"
		}
		return strconv.Itoa(thousands) + "k"
	}
	tenths := (n + 50_000) / 100_000
	if tenths%10 == 0 {
		return strconv.Itoa(tenths/10) + "M"
	}
	return strconv.Itoa(tenths/10) + "." + strconv.Itoa(tenths%10) + "M"
}

func ShortID(id string) string {
	runes := []rune(id)
	if len(runes) > 8 {
		return string(runes[:8])
	}
	return id
}
