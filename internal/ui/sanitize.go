package ui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

const tabStop = 8

func Sanitize(s string) string {
	if s == "" {
		return s
	}
	if !needsScrub(s) {
		return s
	}
	s = ansi.Strip(s)
	if !needsScrub(s) {
		return s
	}
	var sc scrubber
	sc.trackWidth = strings.IndexByte(s, '\t') >= 0
	sc.b.Grow(len(s))
	for _, r := range s {
		sc.writeRune(r)
	}
	return sc.sanitized()
}

func SanitizeToolOutput(s string, keepSGR bool, openSeq string) string {
	if !keepSGR {
		return Sanitize(s)
	}
	return scrubKeepingSGR(s, openSeq)
}

func scrubKeepingSGR(s string, openSeq string) string {
	if s == "" {
		return s
	}
	var sc scrubber
	sc.trackWidth = strings.IndexByte(s, '\t') >= 0
	sc.b.Grow(len(s))
	p := ansi.NewParser()
	var state byte
	for len(s) > 0 {
		if state == ansi.NormalState {
			c := s[0]
			if c != 0x1b {
				if c >= 0x20 && c < 0x7f {
					j := 1
					for j < len(s) {
						b := s[j]
						if b < 0x20 || b >= 0x7f {
							break
						}
						j++
					}
					sc.writeText(s[:j])
					s = s[j:]
					continue
				}
				if c == '\n' || c == '\t' {
					sc.writeRune(rune(c))
					s = s[1:]
					continue
				}
				if c < 0x20 || c == 0x7f {
					s = s[1:]
					continue
				}
			}
		}
		seq, _, n, newState := ansi.DecodeSequence(s, state, p)
		if n == 0 {
			break
		}
		state = newState
		s = s[n:]
		if seq[0] == 0x1b || (len(seq) > 1 && !utf8.ValidString(seq)) {
			safe, reset := keepSGRPolicy(seq, p)
			if !safe {
				continue
			}
			sc.writeSequence(seq)
			if reset {
				sc.writeSequence(openSeq)
			}
			continue
		}
		text := seq
		if !utf8.ValidString(text) {
			text = ansi.Strip(text)
		}
		for _, r := range text {
			sc.writeRune(r)
		}
	}
	return sc.sanitized()
}

func keepSGRPolicy(seq string, p *ansi.Parser) (safe, reset bool) {
	if len(seq) < 3 || seq[0] != 0x1b || seq[1] != '[' {
		return false, false
	}
	cmd := p.Command()
	if parser.Command(cmd) != 'm' || parser.Prefix(cmd) != 0 || parser.Intermediate(cmd) != 0 {
		return false, false
	}
	return sgrPolicy(p.Params())
}

func sgrPolicy(params ansi.Params) (safe, reset bool) {
	if len(params) == 0 {
		return true, true
	}
	for i := 0; i < len(params); {
		v := paramAt(params, i)
		switch v {
		case 38, 48, 58:
			n, ok := colorArgs(params, i+1)
			if !ok {
				return false, false
			}
			i += n + 1
		default:
			if !safeSGR(v) {
				return false, false
			}
			if v == 0 || v == 39 || v == 49 {
				reset = true
			}
			i++
		}
	}
	return true, reset
}

func colorArgs(params ansi.Params, start int) (int, bool) {
	if start >= len(params) {
		return 0, false
	}
	switch paramAt(params, start) {
	case 5:
		if start+1 >= len(params) || !inByteRange(paramAt(params, start+1)) {
			return 0, false
		}
		return 2, true
	case 2:
		if start+3 >= len(params) {
			return 0, false
		}
		for j := start + 1; j <= start+3; j++ {
			if !inByteRange(paramAt(params, j)) {
				return 0, false
			}
		}
		return 4, true
	default:
		return 0, false
	}
}

func paramAt(params ansi.Params, i int) int {
	v, _, _ := params.Param(i, 0)
	return v
}

func inByteRange(v int) bool {
	return v >= 0 && v <= 255
}

func safeSGR(v int) bool {
	switch v {
	case 0, 1, 2, 3, 4, 7, 9,
		21, 22, 23, 24, 27, 29,
		39, 49, 59:
		return true
	}
	return v >= 30 && v <= 37 || v >= 40 && v <= 47 ||
		v >= 90 && v <= 97 || v >= 100 && v <= 107
}

func trimPartialEscape(s string) string {
	i := strings.LastIndexByte(s, 0x1b)
	if i < 0 {
		return s
	}
	p := ansi.NewParser()
	var state byte
	rest := s[i:]
	for len(rest) > 0 {
		_, _, n, newState := ansi.DecodeSequence(rest, state, p)
		if n == 0 {
			break
		}
		state = newState
		rest = rest[n:]
	}
	if state != ansi.NormalState {
		return s[:i]
	}
	return s
}

type scrubber struct {
	b          strings.Builder
	run        strings.Builder
	col        int
	trackWidth bool
}

func (s *scrubber) writeRune(r rune) {
	switch {
	case r == '\n':
		if s.trackWidth {
			s.flush()
			s.col = 0
		}
		s.b.WriteByte('\n')
	case r == '\t':
		s.flush()
		pad := tabStop - s.col%tabStop
		s.b.WriteString(strings.Repeat(" ", pad))
		s.col += pad
	case isControl(r):
	default:
		if s.trackWidth {
			s.run.WriteRune(r)
		} else {
			s.b.WriteRune(r)
		}
	}
}

func (s *scrubber) writeSequence(seq string) {
	if s.trackWidth {
		s.flush()
	}
	s.b.WriteString(seq)
}

func (s *scrubber) writeText(text string) {
	if s.trackWidth {
		s.run.WriteString(text)
	} else {
		s.b.WriteString(text)
	}
}

func (s *scrubber) flush() {
	if s.run.Len() == 0 {
		return
	}
	rs := s.run.String()
	if s.trackWidth {
		s.col += ansi.StringWidth(rs)
	}
	s.b.WriteString(rs)
	s.run.Reset()
}

func (s *scrubber) sanitized() string {
	if s.trackWidth {
		s.flush()
	}
	return s.b.String()
}

func needsScrub(s string) bool {
	for i := 0; i < len(s); {
		c := s[i]
		if c < 0x80 {
			if c == '\n' {
				i++
				continue
			}
			if c == '\t' || c < 0x20 || c == 0x7f {
				return true
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			return true
		}
		if isControl(r) {
			return true
		}
		i += size
	}
	return false
}

func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}
