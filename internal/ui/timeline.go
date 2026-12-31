package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/cellbuf"
)

type Kind int

const (
	KindUser Kind = iota
	KindAssistant
	KindTool
	KindHook
	KindWatch
	KindGoal
	KindComplete
	KindError
	KindWarning
	KindInfo
)

type Item struct {
	ID         uint64
	Kind       Kind
	Text       string
	ProviderID string
	Tool       *ToolBlock
}

type ToolOutputMode int

const (
	ToolOutputIntent ToolOutputMode = iota
	ToolOutputArguments
	ToolOutputTruncated
	ToolOutputFull
)

func (m ToolOutputMode) Cycle() ToolOutputMode {
	switch m {
	case ToolOutputIntent:
		return ToolOutputArguments
	case ToolOutputArguments:
		return ToolOutputTruncated
	case ToolOutputTruncated:
		return ToolOutputFull
	case ToolOutputFull:
		return ToolOutputIntent
	default:
		return ToolOutputIntent
	}
}

type ToolBlock struct {
	Name      string
	Arguments string
	Output    string
	Done      bool
}

func RenderItem(th Theme, it Item, width int, outputLimit int, toolOutputMode ToolOutputMode) string {
	if width < 8 {
		width = 8
	}
	if outputLimit <= 0 {
		outputLimit = DefaultOutputLimit
	}
	it.Text = Sanitize(it.Text)
	wrap := func(style lipgloss.Style, s string) string {
		return style.Width(width).Render(s)
	}
	switch it.Kind {
	case KindUser:
		return renderUser(th, it.Text, width)
	case KindAssistant:
		return th.Assistant.Render("Cake") + "\n" + RenderMarkdown(it.Text, width, th.Appearance, th.Profile)
	case KindTool:
		return renderTool(th, it.Tool, width, outputLimit, toolOutputMode)
	case KindHook:
		return wrap(th.Hook, "⚑ "+it.Text)
	case KindWatch:
		return wrap(th.Info, "↻ "+it.Text)
	case KindGoal:
		return wrap(th.Info, "↻ "+it.Text)
	case KindComplete:
		return wrap(th.Complete, "  "+it.Text)
	case KindError:
		return wrap(th.Error, "✗ "+it.Text)
	case KindWarning:
		return wrap(th.Warning, "! "+it.Text)
	case KindInfo:
		return wrap(th.Info, "i "+it.Text)
	default:
		return wrap(th.Debug, it.Text)
	}
}

func renderUser(th Theme, text string, width int) string {
	bodyWidth := width - 2
	wrapped := lipgloss.NewStyle().Width(bodyWidth).Render(text)
	rows := append([]string{"You"}, strings.Split(wrapped, "\n")...)
	surface := userSurfaceEnabled(th)
	var b strings.Builder
	for i, row := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		gutter := th.UserAccent
		content := lipgloss.NewStyle()
		if i == 0 {
			content = th.UserAccent
		}
		if surface {
			gutter = gutter.Background(th.UserSurface)
			content = content.Background(th.UserSurface).Width(bodyWidth)
		}
		b.WriteString(gutter.Width(2).Render("▌ "))
		b.WriteString(content.Render(row))
	}
	return b.String()
}

func userSurfaceEnabled(th Theme) bool {
	if th.UserSurface == nil {
		return false
	}
	switch th.Profile {
	case colorprofile.ANSI256, colorprofile.TrueColor:
		return true
	default:
		return false
	}
}

func renderTool(th Theme, tool *ToolBlock, width int, outputLimit int, outputMode ToolOutputMode) string {
	if tool == nil {
		return ""
	}
	if outputLimit <= 0 {
		outputLimit = DefaultOutputLimit
	}
	name := Sanitize(tool.Name)
	intent := Sanitize(IntentFromToolArgs(tool.Arguments))
	summary := Sanitize(SummarizeToolArgs(tool.Name, tool.Arguments))
	headerSummary := summary
	if intent != "" {
		headerSummary = intent
	}
	if !tool.Done {
		name += " (running)"
	}
	header := renderToolHeader(th, name, headerSummary, width)
	lines := []string{header}
	if outputMode != ToolOutputIntent {
		switch {
		case intent != "":
			lines = append(lines, indent(th.ToolDetail.Width(width-2).Render(summary)))
		default:
			if rest := strings.SplitN(summary, "\n", 2); len(rest) == 2 {
				lines = append(lines, th.ToolArgs.Width(width).Render(rest[1]))
			}
		}
	}
	if tool.Done && (outputMode == ToolOutputTruncated || outputMode == ToolOutputFull) {
		output := tool.Output
		if keepOutputSGR(th) {
			output = SanitizeToolOutput(output, true, styleOpen(th.ToolOutput))
		} else {
			output = Sanitize(output)
		}
		switch {
		case strings.TrimSpace(output) == "":
			lines = append(lines, th.ToolOutput.Render("  (no output)"))
		default:
			if outputMode == ToolOutputFull {
				out := trimPartialEscape(strings.TrimRight(output, "\n"))
				lines = append(lines, renderFullToolOutput(th.ToolOutput, out, width-2))
			} else {
				lines = append(lines, indent(th.ToolOutput.Width(width-2).Render(TrimForDisplay(output, outputLimit))))
			}
		}
	}
	return strings.Join(lines, "\n")
}

func renderFullToolOutput(style lipgloss.Style, out string, width int) string {
	if width < 1 {
		width = 1
	}
	open, close := styleSequences(style)
	wrapped := cellbuf.Wrap(out, width, "")
	return open + indent(wrapped) + close
}

func keepOutputSGR(th Theme) bool {
	return th.ToolColor && th.Profile > colorprofile.ASCII
}

func styleOpen(style lipgloss.Style) string {
	open, _ := styleSequences(style)
	return open
}

func styleSequences(style lipgloss.Style) (open, close string) {
	const sentinel = "\ue000"
	open, rest, ok := strings.Cut(style.Render(sentinel), sentinel)
	if !ok {
		return "", ""
	}
	return open, rest
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}
