package app

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/travisennis/cake-repl/internal/ui"
)

type ThemeMode string

const (
	ThemeAuto  ThemeMode = "auto"
	ThemeLight ThemeMode = "light"
	ThemeDark  ThemeMode = "dark"
)

func NormalizeTheme(value string) (ThemeMode, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case string(ThemeAuto):
		return ThemeAuto, nil
	case string(ThemeLight):
		return ThemeLight, nil
	case string(ThemeDark):
		return ThemeDark, nil
	default:
		return "", fmt.Errorf("theme must be %q, %q, or %q, got %q", ThemeAuto, ThemeLight, ThemeDark, value)
	}
}

type TerminalResumedMsg struct{}

const themeQueryTimeout = 300 * time.Millisecond

type themeQueryTimeoutMsg struct {
	seq uint64
}

type themeResolvedMsg struct {
	seq        uint64
	mode       ThemeMode
	appearance ui.Appearance
	background *ui.RGB
}

func defaultAppearance(mode ThemeMode) ui.Appearance {
	switch mode {
	case ThemeLight:
		return ui.AppearanceLight
	case ThemeDark:
		return ui.AppearanceDark
	default:
		return ui.AppearanceNeutral
	}
}

func newModelTheme(toolColor bool, appearance ui.Appearance, background *ui.RGB, profile colorprofile.Profile) ui.Theme {
	th := ui.NewTheme(appearance, background, profile)
	th.ToolColor = toolColor
	return th
}

func applyComposerTheme(input *textarea.Model, th ui.Theme) {
	styles := input.Styles()
	styles.Focused = textarea.StyleState{Prompt: th.UserAccent, Placeholder: th.Placeholder}
	styles.Blurred = styles.Focused
	styles.Cursor.Color = lipgloss.NoColor{}
	input.SetStyles(styles)
	if input.Focused() {
		_ = input.Focus()
	} else {
		input.Blur()
	}
}

func cloneRGB(c *ui.RGB) *ui.RGB {
	if c == nil {
		return nil
	}
	v := *c
	return &v
}

func sameRGB(a, b *ui.RGB) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func appearanceLabel(a ui.Appearance) string {
	switch a {
	case ui.AppearanceLight:
		return "light"
	case ui.AppearanceDark:
		return "dark"
	default:
		return "neutral"
	}
}

func (m Model) themeStatus() string {
	if m.themeMode == ThemeAuto {
		return "theme: auto (" + appearanceLabel(m.theme.Appearance) + ")"
	}
	return "theme: " + string(m.themeMode)
}

func (m Model) startThemeChange(mode ThemeMode, notify bool) (Model, tea.Cmd) {
	m.themeMode = mode
	if m.themePendingMode == mode {
		m.themePendingNotify = m.themePendingNotify || notify
		return m, nil
	}
	m.themeSeq++
	seq := m.themeSeq
	m.themePendingMode = mode
	m.themePendingNotify = notify
	if mode == ThemeAuto && m.cfg.NativeBackgroundQuery {
		m.themeQuerySeq = seq
		return m, tea.Batch(tea.RequestBackgroundColor, tea.Tick(themeQueryTimeout, func(time.Time) tea.Msg {
			return themeQueryTimeoutMsg{seq: seq}
		}))
	}
	m.themeQuerySeq = 0
	resolver := m.cfg.ResolveAppearance
	return m, func() tea.Msg {
		appearance := defaultAppearance(mode)
		var background *ui.RGB
		if resolver != nil {
			appearance, background = resolver(mode)
		}
		return themeResolvedMsg{
			seq:        seq,
			mode:       mode,
			appearance: appearance,
			background: background,
		}
	}
}

func (m Model) finishBackgroundColor(msg tea.BackgroundColorMsg) (Model, tea.Cmd) {
	if m.themePendingMode != ThemeAuto || m.themeQuerySeq == 0 || m.themeQuerySeq != m.themeSeq {
		return m, nil
	}
	if msg.Color == nil {
		return m, nil
	}
	r, g, b, a := msg.RGBA()
	if a == 0 {
		return m, nil
	}
	rgb := ui.RGB{R: uint8((r >> 8) & 0xff), G: uint8((g >> 8) & 0xff), B: uint8((b >> 8) & 0xff)}
	return m.finishThemeResolved(themeResolvedMsg{
		seq:        m.themeQuerySeq,
		mode:       ThemeAuto,
		appearance: ui.AppearanceFromRGB(rgb),
		background: &rgb,
	})
}

func (m Model) finishThemeQueryTimeout(msg themeQueryTimeoutMsg) Model {
	if msg.seq != m.themeSeq || m.themeQuerySeq != msg.seq {
		return m
	}
	m.themeQuerySeq = 0
	m.themePendingMode = ""
	m.themePendingNotify = false
	return m
}

func (m Model) refreshAutoTheme() (Model, tea.Cmd) {
	if m.exiting() || m.themeMode != ThemeAuto {
		return m, nil
	}
	if m.cfg.NativeBackgroundQuery && m.themePendingMode == ThemeAuto {
		notify := m.themePendingNotify
		m.themePendingMode = ""
		m.themePendingNotify = false
		m.themeQuerySeq = 0
		return m.startThemeChange(ThemeAuto, notify)
	}
	return m.startThemeChange(ThemeAuto, false)
}

func (m *Model) applyTheme(mode ThemeMode, appearance ui.Appearance, background *ui.RGB) bool {
	m.themeMode = mode
	if m.theme.Appearance == appearance && sameRGB(m.themeBackground, background) {
		return false
	}
	m.themeBackground = cloneRGB(background)
	m.theme = newModelTheme(m.cfg.ToolColor, appearance, background, m.cfg.ColorProfile)
	applyComposerTheme(&m.input, m.theme)
	applySessionListTheme(&m.sessionList, appearance)
	m.timeline.invalidate(m.renderTimelineItem)
	return true
}

func (m Model) finishThemeResolved(msg themeResolvedMsg) (Model, tea.Cmd) {
	if msg.seq != m.themeSeq {
		return m, nil
	}
	notify := m.themePendingNotify
	m.themePendingMode = ""
	m.themePendingNotify = false
	m.themeQuerySeq = 0
	if m.exiting() {
		return m.maybeQuit()
	}
	changed := m.applyTheme(msg.mode, msg.appearance, msg.background)
	if notify {
		m.appendItem(ui.Item{Kind: ui.KindInfo, Text: m.themeStatus()})
	}
	if changed || notify {
		m.syncViewport()
	}
	return m, nil
}
