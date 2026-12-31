package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/travisennis/cake-repl/internal/childproc"
)

const ChildTeardownTimeout = 5 * time.Second

func (m Model) trackChild(name string, cancel func(), done <-chan struct{}) {
	if m.cfg.Children != nil {
		m.cfg.Children.Register(name, cancel, done)
	}
}

func (m Model) cancelRunning(timeout time.Duration) error {
	if m.run != nil {
		m.run.Cancel()
	}
	m.cancelRun()
	if m.serve != nil && m.serve.client != nil {
		m.serve.client.Cancel()
	}
	m.cancelReplay()
	m.cancelSuggestion()
	m.goal.request.invalidate()
	m.cancelSessionList()
	m.cancelSessionTitle()
	if m.gitCheck.cancel != nil {
		m.gitCheck.cancel()
	}
	if m.gitSwitch.cancel != nil {
		m.gitSwitch.cancel()
	}

	ops := make([]childproc.Operation, 0, 7+len(m.sessionListDone))
	if done := m.runOp.doneChannel(); done != nil {
		ops = append(ops, childproc.Operation{Name: "run", Done: done})
	} else if m.run != nil {
		ops = append(ops, childproc.Operation{Name: "run", Done: m.run.Done})
	}
	if m.serve != nil && m.serve.client != nil {
		ops = append(ops, childproc.Operation{Name: "serve", Done: m.serve.client.Done})
	}
	if done := m.replay.doneChannel(); done != nil {
		ops = append(ops, childproc.Operation{Name: "replay", Done: done})
	}
	if done := m.suggestion.doneChannel(); done != nil {
		ops = append(ops, childproc.Operation{Name: "suggestion", Done: done})
	}
	if done := m.goal.doneChannel(); done != nil {
		ops = append(ops, childproc.Operation{Name: "goal suggestion", Done: done})
	}
	for req, done := range m.sessionListDone {
		ops = append(ops, childproc.Operation{Name: fmt.Sprintf("session listing %d", req), Done: done})
	}
	if m.title.done != nil {
		ops = append(ops, childproc.Operation{Name: "session title", Done: m.title.done})
	}
	if m.gitCheck.done != nil {
		ops = append(ops, childproc.Operation{Name: "git check", Done: m.gitCheck.done})
	}
	if m.gitSwitch.done != nil {
		ops = append(ops, childproc.Operation{Name: "git switch", Done: m.gitSwitch.done})
	}

	timedOut := childproc.WaitForReap(ops, timeout)
	if len(timedOut) == 0 {
		return nil
	}
	return fmt.Errorf("shutdown timed out waiting for %s", strings.Join(timedOut, ", "))
}
