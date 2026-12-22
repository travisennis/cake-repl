//go:build !windows

package main

import (
	"os"
	"os/signal"
	"sync"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/travisennis/cake-repl/internal/app"
	"github.com/travisennis/cake-repl/internal/cake"
)

func suspendOnce(prog *tea.Program, inline bool, runs *cake.Registry, gate *sync.Mutex, notifications *app.TerminalNotifications, logf func(string, ...any)) bool {
	gate.Lock()
	defer gate.Unlock()
	if err := prog.ReleaseTerminal(); err != nil {
		logf("suspend: releasing the terminal failed: %v; leaving the REPL running", err)
		return false
	}
	clearTerminalNotifications(notifications)
	writeTerminal(parkSequence(inline))
	if runs != nil {
		runs.StopAll()
	}
	if err := syscall.Kill(0, syscall.SIGSTOP); err != nil {
		logf("suspend: stopping the process group failed: %v; resuming", err)
	}
	if runs != nil {
		runs.ContinueAll()
	}
	writeTerminal(leaveParkSequence(inline))
	if err := prog.RestoreTerminal(); err != nil {
		logf("suspend: restoring the terminal failed: %v", err)
	}
	return true
}

func watchSuspend(prog *tea.Program, inline bool, runs *cake.Registry, gate *sync.Mutex, notifications *app.TerminalNotifications, logf func(string, ...any)) func() {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGTSTP, syscall.SIGCONT)
	done := make(chan struct{})

	go func() {
		for {
			select {
			case <-done:
				return
			case sig := <-signals:
				if sig == syscall.SIGCONT {
					prog.Send(app.TerminalResumedMsg{})
					continue
				}
			}
			suspendOnce(prog, inline, runs, gate, notifications, logf)
		}
	}()

	return func() {
		signal.Stop(signals)
		close(done)
	}
}

func parkSequence(inline bool) string {
	if !inline {
		return ""
	}
	return ansi.SetMode(ansi.ModeAltScreenSaveCursor)
}

func leaveParkSequence(inline bool) string {
	if !inline {
		return ""
	}
	return ansi.ResetMode(ansi.ModeAltScreenSaveCursor)
}
