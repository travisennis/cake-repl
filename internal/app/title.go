package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/travisennis/cake-repl/internal/cake"
)

const (
	sessionTitlePollInterval = 2 * time.Second
	sessionTitlePollRetry    = 500 * time.Millisecond
	sessionTitleLegacyWindow = 20 * time.Second
	sessionTitleRetryLimit   = 5
)

type sessionTitleState struct {
	sessionID string
	value     string
	source    string
	state     string
	loaded    bool
	postTurn  bool
	polled    bool
	polling   bool
	unready   int
	pollUntil time.Time
	cancel    context.CancelFunc
	done      chan struct{}
}

type sessionTitleMsg struct {
	req         uint64
	sessionID   string
	found       bool
	title       string
	source      string
	state       string
	firstPrompt string
	err         error
}

type sessionTitlePollMsg struct {
	req       uint64
	sessionID string
}

func (m Model) titleSessionID() string {
	if m.cfg.NoSession {
		return ""
	}
	if m.session.SessionID != "" {
		return m.session.SessionID
	}
	return m.session.ResumeID
}

func (m *Model) cancelSessionTitle() {
	if m.title.cancel != nil {
		m.title.cancel()
		m.title.cancel = nil
	}
}

func (m *Model) resetSessionTitle() {
	m.cancelSessionTitle()
	m.titleSeq++
	m.title = sessionTitleState{}
}

func (m *Model) retargetSessionTitle(id string) {
	m.cancelSessionTitle()
	m.titleSeq++
	m.title = sessionTitleState{sessionID: id}
}

func (m *Model) stopSessionTitlePolling() {
	m.title.polling = false
	m.title.unready = 0
	m.title.pollUntil = time.Time{}
}

func (m *Model) seedSessionTitle(id, title, source, state string) {
	if m.cfg.NoSession {
		m.resetSessionTitle()
		return
	}
	id = strings.TrimSpace(id)
	title = strings.TrimSpace(title)
	if id == "" || title == "" {
		return
	}
	source = strings.TrimSpace(source)
	state = strings.TrimSpace(state)
	m.retargetSessionTitle(id)
	m.title.value = title
	m.title.source = source
	m.title.state = state
	m.title.loaded = true
	m.title.postTurn = !sessionTitleProvisional(source, state)
	m.title.polled = true
}

func (m *Model) startSessionTitleLookup() tea.Cmd {
	if m.exiting() {
		return nil
	}
	if m.title.done != nil {
		m.cancelSessionTitle()
	}
	m.titleSeq++
	req := m.titleSeq
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.title.cancel = cancel
	m.title.done = done
	m.trackChild(fmt.Sprintf("session title %d", req), cancel, done)
	id := m.title.sessionID
	cfg := m.cfg
	return func() tea.Msg {
		summary, found, err := cake.LookupSession(ctx, cake.SessionsOptions{
			Bin: cfg.CakeBin,
			Cwd: cfg.Cwd,
		}, id)
		close(done)
		msg := sessionTitleMsg{req: req, sessionID: id, err: err}
		if err == nil && found {
			msg.found = true
			msg.title = strings.TrimSpace(summary.Title)
			msg.source = strings.TrimSpace(summary.TitleSource)
			msg.state = strings.TrimSpace(summary.TitleState)
			msg.firstPrompt = strings.TrimSpace(summary.FirstPrompt)
		}
		return msg
	}
}

func (m *Model) syncSessionTitle(force bool) tea.Cmd {
	if m.exiting() {
		return nil
	}
	id := m.titleSessionID()
	if id == "" {
		if m.title.sessionID != "" || m.title.value != "" || m.title.done != nil || m.title.polling {
			m.resetSessionTitle()
		}
		return nil
	}
	if !strings.EqualFold(id, m.title.sessionID) {
		m.retargetSessionTitle(id)
		force = true
	}
	if !force && (m.title.value != "" || m.title.loaded || m.title.done != nil || m.title.polling) {
		return nil
	}
	return m.startSessionTitleLookup()
}

func (m *Model) startFreshSessionTitlePolling() tea.Cmd {
	if m.exiting() {
		return nil
	}
	if m.session.Creation == nil || m.cfg.NoSession {
		return nil
	}
	id := m.titleSessionID()
	if id == "" {
		return nil
	}
	if !strings.EqualFold(id, m.title.sessionID) {
		m.retargetSessionTitle(id)
	}
	if m.title.polled || sessionTitleFinal(m.title.source, m.title.value) {
		return nil
	}
	m.title.polled = true
	m.title.polling = true
	m.title.unready = 0
	m.title.pollUntil = time.Now().Add(sessionTitleLegacyWindow)
	return m.startSessionTitleLookup()
}

func (m *Model) syncSessionTitleAfterTurn() tea.Cmd {
	if m.exiting() {
		return nil
	}
	if m.title.polling && sessionTitleGenerating(m.title.state) {
		return nil
	}
	m.stopSessionTitlePolling()
	id := m.titleSessionID()
	if id == "" {
		if m.title.sessionID != "" || m.title.value != "" || m.title.done != nil || m.title.polling {
			m.resetSessionTitle()
		}
		return nil
	}
	changed := !strings.EqualFold(id, m.title.sessionID)
	if changed {
		m.retargetSessionTitle(id)
	}
	if m.session.LastComplete == nil {
		return nil
	}
	provisional := m.title.loaded && sessionTitleProvisional(m.title.source, m.title.state)
	if !changed && m.title.postTurn && !provisional {
		return nil
	}
	if !changed && m.title.loaded && !provisional && (m.session.Creation == nil || sessionTitleFinal(m.title.source, m.title.value)) {
		return nil
	}
	m.title.postTurn = true
	return m.startSessionTitleLookup()
}

func (m *Model) applySessionTitle(msg sessionTitleMsg) tea.Cmd {
	if msg.req != m.titleSeq || !strings.EqualFold(msg.sessionID, m.title.sessionID) {
		return nil
	}
	m.title.done = nil
	m.title.cancel = nil
	if msg.err != nil {
		m.title.loaded = false
		m.title.postTurn = false
		m.stopSessionTitlePolling()
		m.logDebug("session title lookup: " + msg.err.Error())
		return nil
	}
	state := strings.TrimSpace(msg.state)
	usable := false
	if msg.found {
		m.title.loaded = true
		m.title.state = state
		title := strings.TrimSpace(msg.title)
		if title != "" && !sessionTitleUnready(msg.source, msg.firstPrompt) {
			usable = true
			if msg.source != "fallback" || !sessionTitleFinal(m.title.source, m.title.value) {
				m.title.value = title
				m.title.source = msg.source
			}
		}
	}
	if !m.title.polling && (!msg.found || !sessionTitleGenerating(state)) {
		return nil
	}
	if sessionTitleFinal(m.title.source, m.title.value) {
		m.stopSessionTitlePolling()
		return nil
	}
	if msg.found && msg.title == "" && msg.source == "" {
		m.stopSessionTitlePolling()
		return nil
	}
	if msg.found && usable && msg.source != "fallback" {
		m.title.postTurn = true
		m.stopSessionTitlePolling()
		return nil
	}
	if msg.found && state != "" {
		if !sessionTitleGenerating(state) {
			if usable {
				m.title.postTurn = true
			}
			m.stopSessionTitlePolling()
			return nil
		}
		m.title.polling = true
		m.title.pollUntil = time.Time{}
	}
	if state == "" && !m.title.pollUntil.IsZero() && time.Now().After(m.title.pollUntil) {
		m.stopSessionTitlePolling()
		return nil
	}
	if !usable {
		return m.scheduleSessionTitleRetry(sessionTitleGenerating(state))
	}
	m.title.unready = 0
	return m.scheduleSessionTitlePoll(sessionTitlePollInterval)
}

func (m *Model) scheduleSessionTitleRetry(generating bool) tea.Cmd {
	if !generating && m.title.pollUntil.IsZero() && m.title.unready >= sessionTitleRetryLimit {
		m.stopSessionTitlePolling()
		return nil
	}
	m.title.unready++
	return m.scheduleSessionTitlePoll(sessionTitlePollRetry)
}

func (m *Model) scheduleSessionTitlePoll(delay time.Duration) tea.Cmd {
	m.title.polling = true
	req := m.titleSeq
	id := m.title.sessionID
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return sessionTitlePollMsg{req: req, sessionID: id}
	})
}

func (m *Model) handleSessionTitlePoll(msg sessionTitlePollMsg) tea.Cmd {
	if msg.req != m.titleSeq || !strings.EqualFold(msg.sessionID, m.title.sessionID) {
		return nil
	}
	if !m.title.polling || m.exiting() {
		m.stopSessionTitlePolling()
		return nil
	}
	if m.title.done != nil {
		return nil
	}
	if m.title.state == "" && !m.title.pollUntil.IsZero() && time.Now().After(m.title.pollUntil) {
		m.stopSessionTitlePolling()
		return nil
	}
	return m.startSessionTitleLookup()
}

func sessionTitleGenerating(state string) bool {
	return state == "generating"
}

func sessionTitleProvisional(source, state string) bool {
	return source == "fallback" && sessionTitleGenerating(state)
}

func sessionTitleFinal(source, title string) bool {
	switch source {
	case "generated", "manual":
		return true
	case "":
		return title != ""
	default:
		return false
	}
}

func sessionTitleUnready(source, firstPrompt string) bool {
	return source == "fallback" && strings.TrimSpace(firstPrompt) == ""
}
