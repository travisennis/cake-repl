package ui

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type Status struct {
	Project    string
	Title      string
	Model      string
	Context    string
	Mode       string
	Background string
	Hint       string
}

func StatusLine(th Theme, width int, status Status) string {
	const sep = " · "
	sepWidth := lipgloss.Width(sep)
	hints := strings.Split(status.Hint, sep)
	right := hints[0]
	if lipgloss.Width(right) > width {
		right = ""
	}

	free := width - lipgloss.Width(right)
	if right != "" {
		free -= 2
	}
	used := 0
	take := func(value string) string {
		if value == "" {
			return ""
		}
		size := lipgloss.Width(value)
		if used > 0 {
			size += sepWidth
		}
		if size > free {
			return ""
		}
		free -= size
		used++
		return value
	}

	mode := take(status.Mode)
	background := take(status.Background)
	model := take(flattenLine(Sanitize(status.Model)))
	context := ""
	if status.Context != "" {
		context = take(status.Context + " context")
	}
	project := ""
	budget := free
	if used > 0 {
		budget -= sepWidth
	}
	if budget >= 1 {
		label := projectTitleLabel(status.Project, status.Title, budget)
		if label != "" {
			free -= lipgloss.Width(label)
			if used > 0 {
				free -= sepWidth
			}
			used++
			project = label
		}
	}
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

func projectTitleLabel(project, title string, budget int) string {
	project = flattenLine(Sanitize(project))
	title = flattenLine(Sanitize(title))
	if project == "" {
		project = title
		title = ""
	}
	if project == "" {
		return ""
	}
	if title == "" {
		if lipgloss.Width(project) <= budget {
			return project
		}
		return ansi.Truncate(project, budget, "…")
	}
	const divider = " | "
	full := project + divider + title
	if lipgloss.Width(full) <= budget {
		return full
	}
	projectWidth := lipgloss.Width(project)
	if budget <= projectWidth {
		return ansi.Truncate(project, budget, "…")
	}
	remaining := budget - projectWidth - lipgloss.Width(divider)
	if remaining >= 1 {
		if lipgloss.Width(title) <= remaining {
			return project + divider + title
		}
		if remaining >= 2 {
			return project + divider + ansi.Truncate(title, remaining, "…")
		}
	}
	return project
}

func ConfirmLine(th Theme, width int, question, hint string) string {
	if width < 1 {
		width = 1
	}
	question = flattenLine(Sanitize(question))
	hint = flattenLine(Sanitize(hint))
	if hint == "" {
		return th.Warning.Render(ansi.Truncate(question, width, "…"))
	}
	hintWidth := lipgloss.Width(hint)
	if hintWidth >= width {
		return th.PromptHint.Render(ansi.Truncate(hint, width, "…"))
	}
	questionWidth := width - hintWidth - 1
	if questionWidth < 1 {
		return strings.Repeat(" ", width-hintWidth) + th.PromptHint.Render(hint)
	}
	q := ansi.Truncate(question, questionWidth, "…")
	gap := max(0, width-lipgloss.Width(q)-hintWidth)
	return th.Warning.Render(q) + strings.Repeat(" ", gap) + th.PromptHint.Render(hint)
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
