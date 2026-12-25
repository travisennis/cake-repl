package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

const composerWheelLines = 1

func composerRows(input textarea.Model) (total, cursor int) {
	width := input.Width()
	cursorLine := input.Line()
	rowOffset := input.LineInfo().RowOffset
	lineIdx := 0
	value := input.Value()
	for {
		next := strings.IndexByte(value, '\n')
		text := value
		if next >= 0 {
			text = value[:next]
		}
		rows := wrapRows(text, width)
		if lineIdx == cursorLine {
			cursor = total + rowOffset
		}
		total += rows
		if next < 0 {
			break
		}
		value = value[next+1:]
		lineIdx++
	}
	return total, cursor
}

func wrapRows(line string, width int) int {
	rows := 1
	rowWidth := 0
	wordWidth := 0
	spaces := 0
	lineHasRunes := false
	for g := uniseg.NewGraphemes(line); g.Next(); {
		cluster := g.Str()
		r, size := utf8.DecodeRuneInString(cluster)
		if size == len(cluster) && unicode.IsSpace(r) {
			spaces++
		} else {
			wordWidth += g.Width()
		}
		if spaces > 0 {
			if rowWidth+wordWidth+spaces > width {
				rows++
				rowWidth = wordWidth + spaces
			} else {
				rowWidth += wordWidth + spaces
			}
			lineHasRunes = true
			spaces = 0
			wordWidth = 0
		} else if wordWidth+g.Width() > width {
			if lineHasRunes {
				rows++
			}
			rowWidth = wordWidth
			lineHasRunes = true
			wordWidth = 0
		}
	}
	lineWidth := rowWidth + wordWidth + spaces
	if lineWidth >= width {
		rows++
	}
	return rows
}

func (m Model) composerHeight() int {
	return inputHeightFor(m.input.Height() - 1)
}

func (m Model) composerMaxScroll() int {
	return max(0, m.input.Height()-1-m.composerHeight())
}

func (m Model) composerView() string {
	content := m.input.View()
	visible := m.composerHeight()
	lines := strings.Split(content, "\n")
	if len(lines) <= visible {
		return content
	}
	offset := max(0, min(m.composerScroll, len(lines)-1-visible))
	return strings.Join(lines[offset:offset+visible], "\n")
}

func (m Model) composerHit(y int) bool {
	if !m.ready || m.cfg.Inline {
		return false
	}
	top := m.viewport.Height()
	return y >= top && y < top+m.composerHeight()+composerVerticalChrome
}

func (m *Model) scrollComposer(delta int) {
	m.composerScroll = max(0, min(m.composerScroll+delta, m.composerMaxScroll()))
}

func (m *Model) followComposerCursor() {
	if !m.ready {
		return
	}
	cursor := m.composerCursor
	visible := m.composerHeight()
	if cursor < m.composerScroll {
		m.composerScroll = cursor
	} else if cursor >= m.composerScroll+visible {
		m.composerScroll = cursor - visible + 1
	}
	m.composerScroll = max(0, min(m.composerScroll, m.composerMaxScroll()))
}

func (m *Model) resizeComposer() {
	total, cursor := composerRows(m.input)
	if m.suggestionActive() {
		width := max(1, m.input.Width())
		ghost := ansi.Hardwrap(ansi.Wordwrap(m.suggestion.ghost, width, ""), width, true)
		total = 1 + strings.Count(ghost, "\n")
	}
	m.composerCursor = cursor
	height := total + 1
	maxHeight := m.input.MaxHeight
	if height > maxHeight {
		m.input.MaxHeight = height
	}
	m.input.SetHeight(height)
	m.input.MaxHeight = maxHeight
	m.composerScroll = max(0, min(m.composerScroll, m.composerMaxScroll()))
}

func composerCursorColumn(input textarea.Model) int {
	info := input.LineInfo()
	return info.StartColumn + info.ColumnOffset
}
