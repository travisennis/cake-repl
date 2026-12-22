//go:build windows

package main

import (
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/travisennis/cake-repl/internal/app"
	"github.com/travisennis/cake-repl/internal/cake"
)

func watchSuspend(_ *tea.Program, _ bool, _ *cake.Registry, _ *sync.Mutex, _ *app.TerminalNotifications, _ func(string, ...any)) func() {
	return func() {}
}
