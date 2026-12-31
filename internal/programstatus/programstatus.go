package programstatus

import (
	"encoding/base64"
	"io"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

type State string

const (
	Idle    State = "idle"
	Working State = "working"
	Done    State = "done"
	Error   State = "error"
	Blocked State = "blocked"
)

type Kind string

const Question Kind = "question"

const (
	appName         = "cake-repl"
	maxMessageBytes = 2048
	ellipsis        = "…"
)

type Emitter struct {
	mu         sync.Mutex
	out        io.Writer
	isTerminal func() bool
	lastSeq    uint64
}

func NewEmitter(out io.Writer, isTerminal func() bool) *Emitter {
	return &Emitter{out: out, isTerminal: isTerminal}
}

func (e *Emitter) Emit(seq uint64, state State, kind Kind, message string) {
	if e == nil || e.out == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if seq <= e.lastSeq {
		return
	}
	e.lastSeq = seq
	if e.isTerminal == nil || !e.isTerminal() {
		return
	}
	_, _ = io.WriteString(e.out, formatRecord(state, kind, message))
}

func formatRecord(state State, kind Kind, message string) string {
	var record strings.Builder
	record.WriteString("\x1b]7501;state=")
	record.WriteString(string(state))
	if state == Blocked && kind != "" {
		record.WriteString(":kind=")
		record.WriteString(string(kind))
	}
	record.WriteString(":app=")
	record.WriteString(appName)
	if normalized := normalizeMessage(message); normalized != "" {
		record.WriteString(":msg=")
		record.WriteString(base64.StdEncoding.EncodeToString([]byte(normalized)))
	}
	record.WriteString("\x1b\\")
	return record.String()
}

func normalizeMessage(message string) string {
	var normalized strings.Builder
	spacePending := false
	for _, r := range message {
		if unicode.IsSpace(r) || isDisallowedControl(r) {
			if normalized.Len() > 0 {
				spacePending = true
			}
			continue
		}
		if spacePending {
			normalized.WriteByte(' ')
			spacePending = false
		}
		normalized.WriteRune(r)
	}
	text := normalized.String()
	if text == "" {
		return ""
	}
	return truncateMessage(text)
}

func isDisallowedControl(r rune) bool {
	return r <= 0x1f || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}

func truncateMessage(message string) string {
	if len(message) <= maxMessageBytes {
		return message
	}
	limit := maxMessageBytes - len(ellipsis)
	var truncated strings.Builder
	truncated.Grow(maxMessageBytes)
	for _, r := range message {
		if truncated.Len()+utf8.RuneLen(r) > limit {
			break
		}
		truncated.WriteRune(r)
	}
	truncated.WriteString(ellipsis)
	return truncated.String()
}
