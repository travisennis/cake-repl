package app

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/travisennis/cake-repl/internal/cake"
)

type sessionTitleState struct {
	sessionID string
	value     string
	loaded    bool
	postTurn  bool
	cancel    context.CancelFunc
	done      chan struct{}
}

type sessionTitleMsg struct {
	req       uint64
	sessionID string
	title     string
	err       error
}

func (m Model) titleSessionID() string {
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
		title := ""
		if err == nil {
			for _, s := range sessions {
				if strings.EqualFold(s.SessionID, id) {
					title = strings.TrimSpace(s.Title)
					break
				}
			}
		}
		return sessionTitleMsg{req: req, sessionID: id, title: title, err: err}
	}
}

func (m *Model) syncSessionTitle(force bool) tea.Cmd {
	id := m.titleSessionID()
	if id == "" {
		if m.title.sessionID != "" || m.title.value != "" || m.title.done != nil {
			m.resetSessionTitle()
		}
		return nil
	}
	if !strings.EqualFold(id, m.title.sessionID) {
		m.cancelSessionTitle()
		m.title = sessionTitleState{sessionID: id}
		force = true
	}
	if !force && (m.title.value != "" || m.title.loaded || m.title.done != nil) {
		return nil
	}
	return m.startSessionTitleLookup()
}

func (m *Model) syncSessionTitleAfterTurn() tea.Cmd {
	id := m.titleSessionID()
	if id == "" {
		if m.title.sessionID != "" || m.title.value != "" || m.title.done != nil {
			m.resetSessionTitle()
		}
		return nil
	}
	changed := !strings.EqualFold(id, m.title.sessionID)
	if changed {
		m.cancelSessionTitle()
		m.title = sessionTitleState{sessionID: id}
	}
	if m.session.LastComplete == nil {
		return nil
	}
	if !changed && m.title.postTurn {
		return nil
	}
	if !changed && m.session.Creation == nil && m.title.loaded {
		return nil
	}
	m.title.postTurn = true
	return m.startSessionTitleLookup()
}

func (m *Model) applySessionTitle(msg sessionTitleMsg) {
	if msg.req != m.titleSeq {
		return
	}
	m.title.done = nil
	m.title.cancel = nil
	if msg.err != nil {
		m.title.loaded = false
		m.title.postTurn = false
		m.logDebug("session title lookup: " + msg.err.Error())
		return
	}
	m.title.loaded = true
	if !strings.EqualFold(msg.sessionID, m.title.sessionID) {
		return
	}
	if msg.title != "" {
		m.title.value = msg.title
	}
}
