package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/travisennis/cake-repl/internal/app"
	"github.com/travisennis/cake-repl/internal/ui"
)

const (
	tmuxThemeTimeout       = 300 * time.Millisecond
	backgroundQueryTimeout = 300 * time.Millisecond
)

func resolveAppearance(theme app.ThemeMode, profile colorprofile.Profile) (ui.Appearance, *ui.RGB) {
	return resolveAppearanceWithProbe(theme, true, profile)
}

func resolveAppearanceWithProbe(theme app.ThemeMode, allowTerminalQuery bool, profile colorprofile.Profile) (ui.Appearance, *ui.RGB) {
	if profile <= colorprofile.ASCII {
		return ui.AppearanceNeutral, nil
	}
	switch theme {
	case app.ThemeLight:
		return ui.AppearanceLight, nil
	case app.ThemeDark:
		return ui.AppearanceDark, nil
	}
	if inTmux() {
		if appearance, ok := tmuxAppearance(); ok {
			return appearance, nil
		}
	} else if allowTerminalQuery && !probeSuppressed() {
		if rgb, ok := queryTerminalBackground(); ok {
			return appearanceFromRGB(rgb), &rgb
		}
	}
	if appearance, ok := appearanceFromColorFGBG(os.Getenv("COLORFGBG")); ok {
		return appearance, nil
	}
	return ui.AppearanceNeutral, nil
}

func runtimeAppearanceQuery(prog **tea.Program, gate *sync.Mutex, profile colorprofile.Profile, logf func(string, ...any)) func(app.ThemeMode) (ui.Appearance, *ui.RGB) {
	return func(mode app.ThemeMode) (ui.Appearance, *ui.RGB) {
		return resolveRuntimeAppearance(*prog, gate, mode, profile, logf)
	}
}

func resolveRuntimeAppearance(prog *tea.Program, gate *sync.Mutex, mode app.ThemeMode, profile colorprofile.Profile, logf func(string, ...any)) (ui.Appearance, *ui.RGB) {
	if mode != app.ThemeAuto || profile <= colorprofile.ASCII || inTmux() || probeSuppressed() || prog == nil {
		return resolveAppearanceWithProbe(mode, false, profile)
	}
	gate.Lock()
	defer gate.Unlock()
	if err := prog.ReleaseTerminal(); err != nil {
		logf("theme: releasing the terminal failed: %v", err)
		return resolveAppearanceWithProbe(mode, false, profile)
	}
	appearance, background := resolveAppearanceWithProbe(mode, true, profile)
	if err := restoreTerminal(prog); err != nil {
		logf("theme: restoring the terminal failed: %v", err)
	}
	return appearance, background
}

func inTmux() bool {
	if os.Getenv("TMUX") != "" {
		return true
	}
	term := strings.ToLower(os.Getenv("TERM"))
	return strings.HasPrefix(term, "tmux") || strings.EqualFold(os.Getenv("TERM_PROGRAM"), "tmux")
}

func probeSuppressed() bool {
	term := strings.ToLower(os.Getenv("TERM"))
	return strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "dumb")
}

func tmuxAppearance() (ui.Appearance, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), tmuxThemeTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tmux", "display-message", "-p", "#{client_theme}").Output()
	if err != nil || len(out) > 32 {
		return ui.AppearanceNeutral, false
	}
	switch strings.ToLower(strings.TrimSpace(string(out))) {
	case "light":
		return ui.AppearanceLight, true
	case "dark":
		return ui.AppearanceDark, true
	default:
		return ui.AppearanceNeutral, false
	}
}

func appearanceFromColorFGBG(value string) (ui.Appearance, bool) {
	parts := strings.Split(strings.TrimSpace(value), ";")
	if len(parts) < 2 {
		return ui.AppearanceNeutral, false
	}
	index, ok := parseANSIIndex(strings.TrimSpace(parts[len(parts)-1]))
	if !ok {
		return ui.AppearanceNeutral, false
	}
	return appearanceFromRGB(ansiIndexRGB(index)), true
}

func parseANSIIndex(raw string) (uint8, bool) {
	if raw == "" || len(raw) > 3 {
		return 0, false
	}
	digits := [10]uint8{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	var index uint8
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b < '0' || b > '9' {
			return 0, false
		}
		digit := digits[int(b-'0')]
		if index > 25 || (index == 25 && digit > 5) {
			return 0, false
		}
		index = index*10 + digit
	}
	return index, true
}

func appearanceFromRGB(c ui.RGB) ui.Appearance {
	luma := 299*int(c.R) + 587*int(c.G) + 114*int(c.B)
	if luma >= 128000 {
		return ui.AppearanceLight
	}
	return ui.AppearanceDark
}

func ansiIndexRGB(index uint8) ui.RGB {
	base := [16]ui.RGB{
		{R: 0x00, G: 0x00, B: 0x00},
		{R: 0x80, G: 0x00, B: 0x00},
		{R: 0x00, G: 0x80, B: 0x00},
		{R: 0x80, G: 0x80, B: 0x00},
		{R: 0x00, G: 0x00, B: 0x80},
		{R: 0x80, G: 0x00, B: 0x80},
		{R: 0x00, G: 0x80, B: 0x80},
		{R: 0xc0, G: 0xc0, B: 0xc0},
		{R: 0x80, G: 0x80, B: 0x80},
		{R: 0xff, G: 0x00, B: 0x00},
		{R: 0x00, G: 0xff, B: 0x00},
		{R: 0xff, G: 0xff, B: 0x00},
		{R: 0x00, G: 0x00, B: 0xff},
		{R: 0xff, G: 0x00, B: 0xff},
		{R: 0x00, G: 0xff, B: 0xff},
		{R: 0xff, G: 0xff, B: 0xff},
	}
	for i := range base {
		if int(index) == i {
			return base[i]
		}
	}
	if index < 232 {
		index -= 16
		levels := [6]uint8{0, 95, 135, 175, 215, 255}
		return ui.RGB{
			R: levels[index/36],
			G: levels[(index/6)%6],
			B: levels[index%6],
		}
	}
	gray := 8 + 10*(index-232)
	return ui.RGB{R: gray, G: gray, B: gray}
}

const osc11Prefix = "\x1b]11;rgb:"

func parseOSC11Response(data []byte) (ui.RGB, bool) {
	offset := 0
	for offset < len(data) {
		rel := bytes.Index(data[offset:], []byte(osc11Prefix))
		if rel < 0 {
			return ui.RGB{}, false
		}
		start := offset + rel + len(osc11Prefix)
		end, termLen, ok := oscTerminator(data, start)
		if !ok {
			return ui.RGB{}, false
		}
		if rgb, valid := parseOSC11Components(data[start:end]); valid {
			return rgb, true
		}
		offset = end + termLen
	}
	return ui.RGB{}, false
}

func oscTerminator(data []byte, start int) (int, int, bool) {
	for i := start; i < len(data); i++ {
		switch data[i] {
		case 0x07:
			return i, 1, true
		case 0x1b:
			if i+1 >= len(data) {
				return 0, 0, false
			}
			if data[i+1] == '\\' {
				return i, 2, true
			}
			return 0, 0, false
		}
	}
	return 0, 0, false
}

func parseOSC11Components(payload []byte) (ui.RGB, bool) {
	parts := bytes.Split(payload, []byte("/"))
	if len(parts) != 3 {
		return ui.RGB{}, false
	}
	var rgb ui.RGB
	values := [3]*uint8{&rgb.R, &rgb.G, &rgb.B}
	for i, part := range parts {
		if len(part) == 0 || len(part) > 4 {
			return ui.RGB{}, false
		}
		var value uint32
		for _, b := range part {
			digit, ok := hexDigit(b)
			if !ok {
				return ui.RGB{}, false
			}
			value = value*16 + digit
		}
		var component uint8
		switch len(part) {
		case 1:
			component = uint8(value * 0x11)
		case 2:
			component = uint8(value)
		case 3:
			component = uint8(value >> 4)
		case 4:
			component = uint8(value >> 8)
		}
		*values[i] = component
	}
	return rgb, true
}

func hexDigit(b byte) (uint32, bool) {
	switch {
	case b >= '0' && b <= '9':
		return uint32(b - '0'), true
	case b >= 'a' && b <= 'f':
		return uint32(b-'a') + 10, true
	case b >= 'A' && b <= 'F':
		return uint32(b-'A') + 10, true
	default:
		return 0, false
	}
}

func hasCursorReport(data []byte) bool {
	for i := 0; i+2 < len(data); {
		rel := bytes.Index(data[i:], []byte("\x1b["))
		if rel < 0 {
			return false
		}
		pos := i + rel + 2
		digits := 0
		semicolons := 0
		for pos < len(data) {
			b := data[pos]
			if b >= '0' && b <= '9' {
				digits++
				pos++
				continue
			}
			if b == ';' && digits > 0 && semicolons == 0 {
				semicolons++
				digits = 0
				pos++
				continue
			}
			if b == 'R' && digits > 0 && semicolons == 1 {
				return true
			}
			break
		}
		if pos >= len(data) {
			return false
		}
		i = i + rel + 2
	}
	return false
}
