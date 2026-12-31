package app

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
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

type terminalNotifyState uint8

const (
	terminalNotifyIdle terminalNotifyState = iota
	terminalNotifyChecking
	terminalNotifyUnsupported
	terminalNotifySupported
)

type TerminalNotifications struct {
	enabled atomic.Bool
}

func NewTerminalNotifications() *TerminalNotifications {
	return &TerminalNotifications{}
}

func (n *TerminalNotifications) Enabled() bool {
	return n != nil && n.enabled.Load()
}

func (n *TerminalNotifications) SetEnabled(enabled bool) {
	if n != nil {
		n.enabled.Store(enabled)
	}
}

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

func (m Model) ensureThemeNotifications() (Model, tea.Cmd) {
	if m.exiting() || !m.cfg.NativeBackgroundQuery || m.cfg.TerminalNotifications == nil {
		return m, nil
	}
	switch m.themeNotifyState {
	case terminalNotifyIdle:
		m.themeNotifyState = terminalNotifyChecking
		return m, tea.Raw(ansi.RequestModeLightDark)
	case terminalNotifySupported:
		if !m.cfg.TerminalNotifications.Enabled() {
			m.cfg.TerminalNotifications.SetEnabled(true)
			return m, tea.Raw(ansi.SetModeLightDark + ansi.RequestLightDarkReport)
		}
	}
	return m, nil
}

func (m Model) finishThemeModeReport(msg tea.ModeReportMsg) (Model, tea.Cmd) {
	if msg.Mode != ansi.ModeLightDark || m.themeNotifyState != terminalNotifyChecking || m.cfg.TerminalNotifications == nil {
		return m, nil
	}
	switch msg.Value {
	case ansi.ModeSet, ansi.ModeReset, ansi.ModePermanentlySet:
		m.themeNotifyState = terminalNotifySupported
		if m.themeMode != ThemeAuto {
			return m, nil
		}
		m.cfg.TerminalNotifications.SetEnabled(true)
		return m, tea.Raw(ansi.SetModeLightDark + ansi.RequestLightDarkReport)
	default:
		m.themeNotifyState = terminalNotifyUnsupported
		return m, nil
	}
}

func (m Model) resumeThemeNotifications() (Model, tea.Cmd) {
	if m.exiting() || m.themeMode != ThemeAuto || !m.cfg.NativeBackgroundQuery || m.themeNotifyState != terminalNotifySupported || m.cfg.TerminalNotifications == nil || m.cfg.TerminalNotifications.Enabled() {
		return m, nil
	}
	m.cfg.TerminalNotifications.SetEnabled(true)
	return m, tea.Raw(ansi.SetModeLightDark)
}

func (m Model) handleTerminalResumed() (Model, tea.Cmd) {
	next, notifyCmd := m.resumeThemeNotifications()
	next, themeCmd := next.refreshAutoTheme()
	statusCmd := next.reemitProgramStatus()
	return next, tea.Batch(notifyCmd, themeCmd, statusCmd)
}

func (m Model) handleThemeColorSchemeChange() (Model, tea.Cmd) {
	if m.exiting() || m.themeNotifyState != terminalNotifySupported {
		return m, nil
	}
	return m.refreshAutoTheme()
}

func (m Model) startThemeChange(mode ThemeMode, notify bool) (Model, tea.Cmd) {
	wasForced := m.themeForced
	m.themeMode = mode
	var notifyCmd tea.Cmd
	if mode == ThemeAuto {
		m.themeForced = false
		m, notifyCmd = m.ensureThemeNotifications()
	} else {
		m.themeRefreshQueued = false
		m.themeAutoAfterForced = false
	}
	if m.themePendingMode == mode {
		m.themePendingNotify = m.themePendingNotify || notify
		return m, notifyCmd
	}
	m.themeSeq++
	seq := m.themeSeq
	m.themePendingMode = mode
	m.themePendingNotify = notify
	if mode == ThemeAuto && m.cfg.NativeBackgroundQuery {
		m.themeQuerySeq = seq
		timeout := tea.Tick(themeQueryTimeout, func(time.Time) tea.Msg {
			return themeQueryTimeoutMsg{seq: seq}
		})
		if wasForced {
			m.themeAutoAfterForced = true
			return m, tea.Sequence(notifyCmd, tea.Raw(ansi.ResetBackgroundColor+ansi.ResetForegroundColor), tea.RequestBackgroundColor, timeout)
		}
		return m, tea.Batch(notifyCmd, tea.RequestBackgroundColor, timeout)
	}
	m.themeQuerySeq = 0
	resolver := m.cfg.ResolveAppearance
	return m, tea.Batch(notifyCmd, func() tea.Msg {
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
	})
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

func (m Model) finishThemeQueryTimeout(msg themeQueryTimeoutMsg) (Model, tea.Cmd) {
	if msg.seq != m.themeSeq || m.themeQuerySeq != msg.seq {
		return m, nil
	}
	notify := m.themePendingNotify
	m.themeQuerySeq = 0
	m.themePendingMode = ""
	m.themePendingNotify = false
	if m.themeRefreshQueued {
		m.themeRefreshQueued = false
		if m.themeMode == ThemeAuto && !m.exiting() {
			return m.startThemeChange(ThemeAuto, notify)
		}
		return m, nil
	}
	if m.themeAutoAfterForced && m.themeMode == ThemeAuto {
		m.themeAutoAfterForced = false
		if m.exiting() {
			return m.maybeQuit()
		}
		appearance := defaultAppearance(ThemeAuto)
		if resolver := m.cfg.ResolveAppearance; resolver != nil {
			appearance, _ = resolver(ThemeAuto)
		}
		m.themePendingNotify = notify
		return m.finishThemeResolved(themeResolvedMsg{
			seq:        m.themeSeq,
			mode:       ThemeAuto,
			appearance: appearance,
		})
	}
	if notify && m.themeMode == ThemeAuto && !m.exiting() {
		m.themePendingNotify = true
		return m.finishThemeResolved(themeResolvedMsg{
			seq:        m.themeSeq,
			mode:       ThemeAuto,
			appearance: m.theme.Appearance,
			background: m.themeBackground,
		})
	}
	return m, nil
}

func (m Model) refreshAutoTheme() (Model, tea.Cmd) {
	if m.exiting() || m.themeMode != ThemeAuto {
		return m, nil
	}
	if m.cfg.NativeBackgroundQuery && m.themePendingMode == ThemeAuto {
		m.themeRefreshQueued = true
		return m, nil
	}
	return m.startThemeChange(ThemeAuto, false)
}

func (m *Model) applyTheme(mode ThemeMode, appearance ui.Appearance, background *ui.RGB) bool {
	m.themeMode = mode
	m.themeForced = mode == ThemeLight || mode == ThemeDark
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
		m.themeRefreshQueued = false
		m.themeAutoAfterForced = false
		return m.maybeQuit()
	}
	changed := m.applyTheme(msg.mode, msg.appearance, msg.background)
	if msg.mode == ThemeAuto {
		m.themeAutoAfterForced = false
	}
	if notify {
		m.appendItem(ui.Item{Kind: ui.KindInfo, Text: m.themeStatus()})
	}
	if changed || notify {
		m.syncViewport()
	}
	if m.themeRefreshQueued {
		m.themeRefreshQueued = false
		if m.themeMode == ThemeAuto {
			return m.startThemeChange(ThemeAuto, false)
		}
	}
	return m, nil
}
