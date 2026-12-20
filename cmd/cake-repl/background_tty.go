//go:build darwin || linux

package main

import (
	"time"

	"github.com/travisennis/cake-repl/internal/ui"
	"golang.org/x/sys/unix"
)

func queryTerminalBackground() (ui.RGB, bool) {
	fd, err := unix.Open("/dev/tty", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return ui.RGB{}, false
	}
	defer func() {
		_ = unix.Close(fd)
	}()

	oldState, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
	if err != nil {
		return ui.RGB{}, false
	}
	raw := *oldState
	raw.Lflag &^= unix.ECHO | unix.ICANON
	raw.Cc[unix.VMIN] = 1
	raw.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, ioctlWriteTermios, &raw); err != nil {
		return ui.RGB{}, false
	}
	defer func() {
		_ = unix.IoctlSetTermios(fd, ioctlWriteTermios, oldState)
	}()

	query := []byte("\x1b]11;?\x1b\\\x1b[6n")
	for len(query) > 0 {
		n, err := unix.Write(fd, query)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n <= 0 {
			return ui.RGB{}, false
		}
		query = query[n:]
	}

	deadline := time.Now().Add(backgroundQueryTimeout)
	if err := unix.SetNonblock(fd, true); err != nil {
		return ui.RGB{}, false
	}
	data := make([]byte, 0, 128)
	chunk := make([]byte, 128)
	var rgb ui.RGB
	haveRGB := false
	haveCursor := false
	for {
		if haveRGB && haveCursor {
			return rgb, true
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		n, err := readTerminal(fd, chunk, remaining)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n <= 0 {
			break
		}
		if len(data)+n > 4096 {
			break
		}
		data = append(data, chunk[:n]...)
		if !haveRGB {
			if parsed, ok := parseOSC11Response(data); ok {
				rgb = parsed
				haveRGB = true
			}
		}
		if hasCursorReport(data) {
			haveCursor = true
		}
		if haveCursor && !haveRGB {
			return ui.RGB{}, false
		}
	}
	if haveRGB {
		return rgb, true
	}
	return ui.RGB{}, false
}

func readTerminal(fd int, buf []byte, timeout time.Duration) (int, error) {
	if timeout <= 0 {
		return 0, nil
	}
	deadline := time.Now().Add(timeout)
	for {
		n, err := unix.Read(fd, buf)
		if err == unix.EAGAIN {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return 0, nil
			}
			if remaining > 5*time.Millisecond {
				remaining = 5 * time.Millisecond
			}
			time.Sleep(remaining)
			continue
		}
		return n, err
	}
}
