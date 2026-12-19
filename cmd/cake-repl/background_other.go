//go:build !darwin && !linux

package main

import "github.com/travisennis/cake-repl/internal/ui"

func queryTerminalBackground() (ui.RGB, bool) {
	return ui.RGB{}, false
}
