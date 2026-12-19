package app

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/travisennis/cake-repl/internal/programstatus"
)

type programStatusState struct {
	seq     uint64
	state   programstatus.State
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
	return m.programStatusCommand(m.status.seq, m.status.state, m.status.message)
}

func (m Model) programStatusCommand(seq uint64, state programstatus.State, message string) tea.Cmd {
	emitter := m.cfg.ProgramStatus
	if emitter == nil {
		return nil
	}
	return func() tea.Msg {
		emitter.Emit(seq, state, message)
		return nil
	}
}

func (m *Model) reportProgramStatus(state programstatus.State, message string) tea.Cmd {
	if m.status.set && m.status.state == state && m.status.message == message {
		return nil
	}
	m.status.set = true
	m.status.state = state
	m.status.message = message
	m.status.seq++
	return m.programStatusCommand(m.status.seq, state, message)
}
