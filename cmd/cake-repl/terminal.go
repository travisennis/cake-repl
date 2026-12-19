package main

import tea "github.com/charmbracelet/bubbletea"

func restoreTerminal(prog *tea.Program) error {
	if err := prog.RestoreTerminal(); err != nil {
		return err
	}
	if stdoutIsTerminal() {
		prog.Send(tea.EnableMouseCellMotion())
	}
	return nil
}
