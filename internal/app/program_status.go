package app

import (
	tea "charm.land/bubbletea/v2"
	"github.com/travisennis/cake-repl/internal/programstatus"
)

type programStatusState struct {
	seq     uint64
	state   programstatus.State
	kind    programstatus.Kind
	message string
	set     bool
}

func initialProgramStatusState() programStatusState {
	return programStatusState{
		seq:   1,
		state: programstatus.Idle,
		set:   true,
	}
}

func (m Model) initialProgramStatusCmd() tea.Cmd {
	return m.programStatusCommand(m.status.seq, m.status.state, m.status.kind, m.status.message)
}

func (m Model) programStatusCommand(seq uint64, state programstatus.State, kind programstatus.Kind, message string) tea.Cmd {
	emitter := m.cfg.ProgramStatus
	if emitter == nil {
		return nil
	}
	return func() tea.Msg {
		emitter.Emit(seq, state, kind, message)
		return nil
	}
}

func (m *Model) reemitProgramStatus() tea.Cmd {
	if !m.status.set {
		return nil
	}
	m.status.seq++
	return m.programStatusCommand(m.status.seq, m.status.state, m.status.kind, m.status.message)
}

func (m *Model) reportProgramStatus(state programstatus.State, message string) tea.Cmd {
	return m.reportProgramStatusKind(state, "", message)
}

func (m *Model) reportProgramStatusKind(state programstatus.State, kind programstatus.Kind, message string) tea.Cmd {
	if m.status.set && m.status.state == state && m.status.kind == kind && m.status.message == message {
		return nil
	}
	m.status.set = true
	m.status.state = state
	m.status.kind = kind
	m.status.message = message
	m.status.seq++
	return m.programStatusCommand(m.status.seq, state, kind, message)
}

func (m *Model) reportBlockedQuestion(message string) tea.Cmd {
	return m.reportProgramStatusKind(programstatus.Blocked, programstatus.Question, message)
}

func (m *Model) reportQuestionAnswered() tea.Cmd {
	if m.runActive() {
		return m.reportProgramStatus(programstatus.Working, "")
	}
	return m.reportProgramStatus(programstatus.Idle, "")
}

func batchWithStatus(statusCmd, cmd tea.Cmd) tea.Cmd {
	if statusCmd == nil {
		return cmd
	}
	if cmd == nil {
		return statusCmd
	}
	return tea.Batch(statusCmd, cmd)
}
