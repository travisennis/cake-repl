package app

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/travisennis/cake-repl/internal/cake"
	"github.com/travisennis/cake-repl/internal/ui"
)

func (m Model) View() tea.View {
	v := tea.NewView("starting cake-repl…")
	v.AltScreen = !m.cfg.Inline
	v.MouseMode = tea.MouseModeCellMotion
	if m.themeForced {
		v.BackgroundColor = m.theme.TerminalBackground
		v.ForegroundColor = m.theme.TerminalForeground
	}
	if !m.ready {
		return v
	}
	p := m.presentationState()
	body := m.viewport.View()
	if p.browser {
		body = m.browserView()
	}
	activity := p.label
	if p.activity == activityRunning {
		activity = m.spin.View() + " " + activity
	}
	composer := ui.PromptComposer(m.theme, m.composerView(), activity, m.frameWidth(), m.input.Value() != "")
	v.SetContent(strings.Join([]string{
		body,
		composer,
		"",
		m.statusLineFor(p),
	}, "\n"))
	v.WindowTitle = windowTitle(m.cfg.Cwd, m.title.value, p.titleMarker)
	return v
}

func (m Model) browserView() string {
	width := m.frameWidth()
	bodyHeight := m.viewport.Height()
	fill := lipgloss.NewStyle().Width(width).Height(bodyHeight).MaxWidth(width).MaxHeight(bodyHeight)
	capBody := lipgloss.NewStyle().MaxWidth(width).MaxHeight(bodyHeight)

	var body string
	switch m.browser.phase {
	case browserLoading:
		body = fill.Render(m.theme.Debug.Render("loading sessions…"))
	case browserError:
		body = fill.Render(m.theme.Warning.Render("sessions unavailable: " + ui.Sanitize(m.browser.err)))
	case browserEmpty:
		body = fill.Render(m.theme.Info.Render("no sessions in " + ui.Sanitize(filepath.Base(m.cfg.Cwd))))
	case browserReady:
		body = capBody.Render(m.sessionList.View())
	}
	return body
}

func (m Model) statusLineFor(p presentation) string {
	if m.gitConfirm.active() {
		return ui.ConfirmLine(m.theme, m.frameWidth(), m.gitConfirm.question(), gitConfirmHint)
	}
	if m.gitSwitch.active() {
		return ui.ConfirmLine(m.theme, m.frameWidth(), "switching to master…", "")
	}
	if m.gitCheck.active() {
		return ui.ConfirmLine(m.theme, m.frameWidth(), "checking git worktree…", "")
	}
	mode := ""
	switch {
	case m.goal.active:
		mode = fmt.Sprintf("goal %d/%d", m.goal.turns, maxGoalTurns)
	case m.cfg.NoSession:
		mode = "unsaved"
	case m.cfg.Fork:
		mode = "fork next"
	}

	context := ""
	if c := m.session.Context; c != nil {
		context = ui.ContextValue(c.Tokens, c.Window, c.Estimated)
	}

	return ui.StatusLine(m.theme, m.frameWidth(), ui.Status{
		Project:    filepath.Base(m.cfg.Cwd),
		Title:      m.title.value,
		Model:      m.displayModel(),
		Context:    context,
		Mode:       mode,
		Background: p.background,
		Hint:       p.hint,
	})
}

func (m Model) displayModel() string {
	return m.effectiveModel()
}

func (m Model) effectiveModel() string {
	if m.turn.ModelExplicit {
		return m.turn.Model
	}
	if m.session.Model != "" {
		return m.session.Model
	}
	return m.turn.Model
}

func (m Model) effectiveProfile() string {
	if m.turn.ProfileExplicit {
		return m.turn.Profile
	}
	if mode, _ := m.session.RunOptions(); mode == cake.RunResume && m.session.ProfileKnown {
		return m.session.Profile
	}
	return m.turn.Profile
}
