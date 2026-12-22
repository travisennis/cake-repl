package main

import tea "charm.land/bubbletea/v2"

func restoreTerminal(prog *tea.Program) error {
	return prog.RestoreTerminal()
}
