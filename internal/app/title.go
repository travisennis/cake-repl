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
	sessionTitlePollWindow   = 20 * time.Second
)

type sessionTitleState struct {
	sessionID string
	value     string
	source    string
	loaded    bool
	postTurn  bool
	polled    bool
	polling   bool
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
	m.title.pollUntil = time.Time{}
}

func (m *Model) seedSessionTitle(id, title, source string) {
	id = strings.TrimSpace(id)
	title = strings.TrimSpace(title)
	if id == "" || title == "" {
		return
	}
	m.retargetSessionTitle(id)
	m.title.value = title
	m.title.source = strings.TrimSpace(source)
	m.title.loaded = true
	m.title.postTurn = true
	m.title.polled = true
}

func (m *Model) startSessionTitleLookup() tea.Cmd {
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
		sessions, err := cake.ListSessions(ctx, cake.SessionsOptions{
			Bin:      cfg.CakeBin,
			Cwd:      cfg.Cwd,
			DebugLog: cfg.DebugLog,
		})
		close(done)
		msg := sessionTitleMsg{req: req, sessionID: id, err: err}
		if err == nil {
			for _, s := range sessions {
				if strings.EqualFold(s.SessionID, id) {
					msg.found = true
					msg.title = strings.TrimSpace(s.Title)
					msg.source = strings.TrimSpace(s.TitleSource)
					msg.firstPrompt = strings.TrimSpace(s.FirstPrompt)
					break
				}
			}
		}
		return msg
	}
}

func (m *Model) syncSessionTitle(force bool) tea.Cmd {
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
	m.title.pollUntil = time.Now().Add(sessionTitlePollWindow)
	return m.startSessionTitleLookup()
}

func (m *Model) syncSessionTitleAfterTurn() tea.Cmd {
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
	if !changed && m.title.postTurn {
		return nil
	}
	if !changed && m.title.loaded && (m.session.Creation == nil || sessionTitleFinal(m.title.source, m.title.value)) {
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
	usable := false
	if msg.found {
		m.title.loaded = true
		title := strings.TrimSpace(msg.title)
		if title != "" && !sessionTitleUnready(msg.source, msg.firstPrompt) {
			usable = true
			if msg.source != "fallback" || !sessionTitleFinal(m.title.source, m.title.value) {
				m.title.value = title
				m.title.source = msg.source
			}
		}
	}
	if !m.title.polling {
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
	if !m.title.pollUntil.IsZero() && time.Now().After(m.title.pollUntil) {
		m.stopSessionTitlePolling()
		return nil
	}
	delay := sessionTitlePollInterval
	if !usable && m.title.value == "" {
		delay = sessionTitlePollRetry
	}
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
	if !m.title.pollUntil.IsZero() && time.Now().After(m.title.pollUntil) {
		m.stopSessionTitlePolling()
		return nil
	}
	return m.startSessionTitleLookup()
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
