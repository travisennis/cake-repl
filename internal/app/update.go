package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/travisennis/cake-repl/internal/cake"
	"github.com/travisennis/cake-repl/internal/programstatus"
	"github.com/travisennis/cake-repl/internal/ui"
)

const maxEventsPerBatch = 10

const maxRetainedToolOutputBytes = 1 << 20

func capRetainedToolOutput(output string) string {
	return ui.CapOwned(output, maxRetainedToolOutputBytes)
}

type eventsMsg struct {
	key operationKey
	evs []cake.Event
}

type runDoneMsg struct {
	key operationKey
	res cake.Result
}

type clipboardResultMsg struct {
	sessionID bool
	chars     int
	err       error
}

func waitForRun(run *cake.Run, key operationKey) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-run.Events
		if !ok {
			return runDoneMsg{key: key, res: <-run.Result}
		}
		evs := []cake.Event{ev}
		for len(evs) < maxEventsPerBatch {
			select {
			case ev, ok := <-run.Events:
				if !ok {
					return eventsMsg{key: key, evs: evs}
				}
				evs = append(evs, ev)
			default:
				return eventsMsg{key: key, evs: evs}
			}
		}
		return eventsMsg{key: key, evs: evs}
	}
}

type sessionsLoadedMsg struct {
	req      uint64
	sessions []cake.SessionSummary
	err      error
}

func (m Model) startSessionListLoad() (Model, tea.Cmd) {
	m.cancelSessionList()
	m.sessionListSeq++
	m.sessionListReq = m.sessionListSeq
	ctx, cancel := context.WithCancel(context.Background())
	m.sessionListCancel = cancel
	if m.sessionListDone == nil {
		m.sessionListDone = map[uint64]chan struct{}{}
	}
	done := make(chan struct{})
	req := m.sessionListReq
	m.sessionListDone[req] = done
	m.trackChild(fmt.Sprintf("session listing %d", req), cancel, done)
	cfg := m.cfg
	return m, func() tea.Msg {
		sessions, err := cake.ListSessions(ctx, cake.SessionsOptions{
			Bin:      cfg.CakeBin,
			Cwd:      cfg.Cwd,
			DebugLog: cfg.DebugLog,
		})
		close(done)
		return sessionsLoadedMsg{req: req, sessions: sessions, err: err}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		m.syncViewport()
		next, cmd := m.maybeStartInitialPrompt()
		return next, cmd

	case TerminalResumedMsg:
		return m.handleTerminalResumed()

	case tea.ModeReportMsg:
		return m.finishThemeModeReport(msg)

	case uv.DarkColorSchemeEvent, uv.LightColorSchemeEvent:
		return m.handleThemeColorSchemeChange()

	case themeResolvedMsg:
		return m.finishThemeResolved(msg)

	case themeQueryTimeoutMsg:
		return m.finishThemeQueryTimeout(msg)

	case tea.BackgroundColorMsg:
		return m.finishBackgroundColor(msg)

	case trustStatusMsg:
		m.handleTrustStatus(msg)
		m.syncViewport()
		return m, nil

	case gitCheckedMsg:
		next, cmd := m.handleGitChecked(msg)
		model := next.(Model)
		model.syncViewport()
		return model, cmd

	case gitSwitchDoneMsg:
		next, cmd := m.handleGitSwitchDone(msg)
		model := next.(Model)
		model.syncViewport()
		return model, cmd

	case watchTickMsg:
		return m.handleWatchTick()

	case spinner.TickMsg:
		if !m.runBusy() && !m.suggestionInFlight() && !m.goalRequestInFlight() {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		now := msg.Time
		if now.IsZero() {
			now = time.Now()
		}
		if m.suggestionInFlight() {
			m.refreshSuggestionElapsed(now)
		}
		if m.goalRequestInFlight() {
			m.refreshGoalElapsed(now)
		}
		return m, cmd

	case suggestionDoneMsg:
		next := m.finishSuggestion(msg)
		if next.exiting() {
			return next.maybeQuit()
		}
		return next, nil

	case goalDoneMsg:
		next, cmd := m.finishGoalSuggestion(msg)
		if next.goal.active {
			var goalCmd tea.Cmd
			next, goalCmd = next.advanceGoal()
			if goalCmd != nil {
				if cmd == nil {
					cmd = goalCmd
				} else {
					cmd = tea.Batch(cmd, goalCmd)
				}
				if next.goalRequestInFlight() {
					cmd = tea.Batch(cmd, next.spin.Tick)
				}
			}
		} else {
			var suggestionCmd tea.Cmd
			next, suggestionCmd = next.startSuggestionAfterGoal()
			if suggestionCmd != nil {
				if cmd == nil {
					cmd = suggestionCmd
				} else {
					cmd = tea.Batch(cmd, suggestionCmd)
				}
			}
		}
		if next.exiting() {
			q, qcmd := next.maybeQuit()
			return q, tea.Batch(cmd, qcmd)
		}
		next.syncViewport()
		return next, cmd

	case replayStartedMsg:
		return m.finishReplayStart(msg)

	case replayEventsMsg:
		return m.handleReplayEvents(msg)

	case replayDoneMsg:
		return m.finishReplay(msg)

	case eventsMsg:
		if m.run == nil || msg.key != m.runOp.key {
			return m, nil
		}
		sawUser := false
		if msg.key.generation == m.session.Generation() {
			for _, ev := range msg.evs {
				if message, ok := ev.(cake.Message); ok && message.Role == "user" {
					sawUser = true
				}
				m.applyEvent(ev)
			}
		}
		m.syncViewport()
		if sawUser {
			titleCmd := m.startFreshSessionTitlePolling()
			return m, tea.Batch(waitForRun(m.run, msg.key), titleCmd)
		}
		return m, waitForRun(m.run, msg.key)

	case serveEventsMsg:
		return m.handleServeEvents(msg)

	case serveDoneMsg:
		return m.handleServeDone(msg)

	case runDoneMsg:
		return m.finishRunMsg(msg)

	case clipboardResultMsg:
		if msg.err != nil {
			m.appendItem(ui.Item{Kind: ui.KindError, Text: "copy failed: " + msg.err.Error()})
			m.syncViewport()
			return m, nil
		}
		var text string
		if msg.sessionID {
			text = "copied session id to clipboard"
		} else {
			text = fmt.Sprintf("copied %d chars to clipboard", msg.chars)
		}
		m.appendItem(ui.Item{Kind: ui.KindInfo, Text: text})
		m.syncViewport()
		return m, nil

	case sessionsLoadedMsg:
		if m.sessionListDone != nil {
			delete(m.sessionListDone, msg.req)
		}
		if m.exiting() {
			return m.maybeQuit()
		}
		if msg.req != m.sessionListReq {
			return m, nil
		}
		m.sessionListCancel = nil
		if msg.err != nil {
			m.browser.failed(ui.TrimForDisplay(msg.err.Error(), m.cfg.OutputLimit))
			m.resetSessionList()
			return m, nil
		}
		now := time.Now()
		items := make([]list.Item, 0, len(msg.sessions))
		for _, s := range msg.sessions {
			items = append(items, newSessionItem(s, now))
		}
		m.sessionList.SetItems(items)
		m.sessionList.ResetSelected()
		m.browser.loaded(len(items))
		return m, nil

	case sessionTitleMsg:
		cmd := m.applySessionTitle(msg)
		if m.exiting() {
			return m.maybeQuit()
		}
		return m, cmd

	case sessionTitlePollMsg:
		return m, m.handleSessionTitlePoll(msg)

	case tea.MouseWheelMsg:
		if msg.Button == tea.MouseWheelUp || msg.Button == tea.MouseWheelDown {
			if m.composerHit(msg.Y) {
				delta := composerWheelLines
				if msg.Button == tea.MouseWheelUp {
					delta = -delta
				}
				m.scrollComposer(delta)
				return m, nil
			}
			if m.viewport.MouseWheelEnabled && !msg.Mod.Contains(tea.ModShift) {
				delta := m.viewport.MouseWheelDelta
				if msg.Button == tea.MouseWheelUp {
					delta = -delta
				}
				m.scrollTimeline(delta)
				return m, nil
			}
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}

	case tea.PasteMsg:
		model := m.handlePaste(msg.Content)
		model.syncViewport()
		next, cmd := model.advanceGoal()
		return next, cmd

	case tea.KeyPressMsg:
		mm, cmd := m.handleKey(msg)
		m = mm.(Model)
		m.syncViewport()
		next, goalCmd := m.advanceGoal()
		m = next
		if goalCmd != nil {
			if cmd == nil {
				cmd = goalCmd
			} else {
				cmd = tea.Batch(cmd, goalCmd)
			}
			if m.goalRequestInFlight() {
				cmd = tea.Batch(cmd, m.spin.Tick)
			}
		}
		return m, cmd

	case tea.KeyReleaseMsg, tea.KeyboardEnhancementsMsg:
		return m, nil
	}

	var cmd tea.Cmd
	before := m.input.Length()
	m.input, cmd = m.input.Update(msg)
	if m.input.Length() != before {
		m.layout()
		m.followComposerCursor()
	}
	return m, cmd
}

func (m Model) quit() (Model, tea.Cmd) {
	if !m.exiting() {
		m.exitPhase = phaseDraining
		if m.suggestion.doneChannel() != nil {
			m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "canceling prompt suggestion, then exiting…"})
		}
		if m.goalRequestBusy() {
			m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "canceling goal evaluation, then exiting…"})
		}
	}
	var statusCmd tea.Cmd
	if m.serve != nil {
		if turn := m.serve.turn; turn != nil && !turn.settled {
			turn.silent = true
		}
		if m.runOp.active() || m.runOp.draining() {
			if m.runOp.cancelFn != nil {
				m.runOp.cancelFn = nil
			}
			statusCmd = m.cancelRun()
		}
		m.retireServe()
	} else {
		statusCmd = m.cancelRun()
	}
	if m.gitCheck.cancel != nil {
		m.gitCheck.cancel()
	}
	if m.gitSwitch.cancel != nil {
		m.gitSwitch.cancel()
	}
	m.gitConfirm = gitConfirmState{}
	m.cancelReplay()
	m.clearSuggestion()
	m.cancelGoal("")
	m.cancelSessionList()
	m.stopSessionTitlePolling()
	m.cancelSessionTitle()
	m.syncViewport()
	next, cmd := m.afterPresentationChange()
	if statusCmd == nil {
		return next, cmd
	}
	if cmd == nil {
		return next, statusCmd
	}
	return next, tea.Batch(statusCmd, cmd)
}

func (m Model) afterPresentationChange() (Model, tea.Cmd) {
	return m.maybeQuit()
}

func (m Model) maybeQuit() (Model, tea.Cmd) {
	if !m.exiting() {
		return m, nil
	}
	if m.runBusy() || m.replayBusy() || m.suggestionBusy() || m.goalRequestBusy() ||
		len(m.sessionListDone) > 0 || m.title.done != nil || m.serve != nil ||
		m.gitCheck.active() || m.gitSwitch.active() {
		return m, nil
	}
	return m, tea.Quit
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.exiting() {
		return m, nil
	}
	if m.gitConfirm.active() {
		return m.handleGitConfirmKey(msg)
	}
	if m.browser.open() {
		return m.handleBrowserKey(msg)
	}
	if key.Matches(msg, m.keys.NewSession) {
		return m.requestNewSession()
	}
	if m.gitCheck.active() {
		switch {
		case msg.String() == "esc":
			m.cancelGitCheck()
			return m.resumePendingSessionWork()
		case key.Matches(msg, m.keys.CancelQuit):
			m.cancelGitCheck()
		case key.Matches(msg, m.keys.Submit) && (strings.TrimSpace(m.input.Value()) != "" || m.suggestionActive()):
			m.cancelGitCheck()
		}
	}
	switch {
	case key.Matches(msg, m.keys.CancelQuit):
		if m.goalActive() {
			var statusCmd tea.Cmd
			if m.runBusy() {
				statusCmd = m.cancelRun()
			}
			m.cancelGoal("goal canceled")
			next, suggestionCmd := m.startSuggestionAfterGoal()
			m = next
			if suggestionCmd != nil {
				if statusCmd == nil {
					statusCmd = suggestionCmd
				} else {
					statusCmd = tea.Batch(statusCmd, suggestionCmd)
				}
			}
			return m, statusCmd
		}
		if m.runBusy() {
			statusCmd := m.cancelRun()
			return m, statusCmd
		}
		return m.quit()

	case key.Matches(msg, m.keys.Submit):
		return m.submit()

	case key.Matches(msg, m.keys.ClearInput):
		m.input.Reset()
		m.resetCompletion()
		m.suggestion.filledText = ""
		m.layout()
		m.followComposerCursor()
		m.hideSuggestion()
		return m, nil

	case key.Matches(msg, m.keys.PageUp):
		m.scrollTimeline(-m.viewport.Height())
		return m, nil

	case key.Matches(msg, m.keys.PageDown):
		m.scrollTimeline(m.viewport.Height())
		return m, nil

	case key.Matches(msg, m.keys.TabComplete):
		return m.handleTabComplete()

	case key.Matches(msg, m.keys.ToggleToolOutput):
		return m.toggleToolOutput()

	case key.Matches(msg, m.keys.CopyLastAssistant):
		return m.copyLastAssistant()

	case key.Matches(msg, m.keys.HistoryPrev):
		if m.input.Line() == 0 {
			if text, ok := m.history.Prev(m.input.Value()); ok {
				m.hideSuggestionForHistory()
				m.setComposerValue(text)
				m.layout()
				m.followComposerCursor()
				return m, nil
			}
		}

	case key.Matches(msg, m.keys.HistoryNext):
		if m.input.Line() == m.input.LineCount()-1 {
			if text, ok := m.history.Next(); ok {
				m.hideSuggestionForHistory()
				m.setComposerValue(text)
				m.layout()
				m.followComposerCursor()
				return m, nil
			}
		}
	}

	m.hideSuggestion()
	m.resetCompletion()

	var cmd tea.Cmd
	line, col, length := m.input.Line(), composerCursorColumn(m.input), m.input.Length()
	m.input, cmd = m.input.Update(msg)
	moved := m.input.Line() != line || composerCursorColumn(m.input) != col || m.input.Length() != length
	if m.suggestion.filledText != "" && !m.filledSuggestion() {
		m.suggestion.filledText = ""
	}
	m.layout()
	if moved {
		m.followComposerCursor()
	}
	return m, cmd
}

func (m Model) handlePaste(text string) Model {
	if m.exiting() || m.browser.open() || m.gitConfirm.active() || text == "" {
		return m
	}
	m.hideSuggestion()
	m.resetCompletion()
	bounded, truncated := boundComposerText(text, len(m.input.Value()), m.input.LineCount())
	if bounded != "" {
		m.input.InsertString(bounded)
	}
	if truncated {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: composerTruncationWarning()})
	}
	m.layout()
	m.followComposerCursor()
	return m
}

func (m *Model) setComposerValue(text string) bool {
	m.resetCompletion()
	bounded, truncated := boundComposerText(text, 0, 1)
	m.input.SetValue(bounded)
	return truncated
}

func boundComposerText(text string, currentBytes, currentLines int) (string, bool) {
	if text == "" {
		return text, false
	}
	remainingBytes := maxComposerBytes - currentBytes
	if remainingBytes < 0 {
		remainingBytes = 0
	}
	remainingLines := maxComposerLines - max(1, currentLines)
	if remainingLines < 0 {
		remainingLines = 0
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		i += size
		if r == utf8.RuneError {
			continue
		}
		bytesNeeded := utf8.RuneLen(r)
		linesNeeded := 0
		switch {
		case r == '\r' || r == '\n':
			bytesNeeded = 1
			linesNeeded = 1
		case r == '\t':
			bytesNeeded = 4
		case unicode.IsControl(r):
			continue
		}
		if bytesNeeded > remainingBytes || linesNeeded > remainingLines {
			return b.String(), true
		}
		b.WriteString(text[i-size : i])
		remainingBytes -= bytesNeeded
		remainingLines -= linesNeeded
	}
	return b.String(), false
}

func composerTruncationWarning() string {
	return fmt.Sprintf("pasted text truncated at %d lines or %d MiB", maxComposerLines, maxComposerBytes>>20)
}

func (m Model) handleBrowserKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "ctrl+c":
		m.closeBrowser()
		next, promptCmd := m.maybeStartInitialPrompt()
		return next, promptCmd
	case "enter":
		if !m.browserSelectable() {
			return m, nil
		}
		if it, ok := m.sessionList.SelectedItem().(sessionItem); ok {
			m.closeBrowser()
			next, resumeCmd := m.resumeSession(it.summary.SessionID, it.summary.Title, it.summary.TitleSource, it.summary.TitleState)
			model := next.(Model)
			model, promptCmd := model.maybeStartInitialPrompt()
			return model, tea.Batch(resumeCmd, promptCmd)
		}
		return m, nil
	case "up", "down", "pgup", "pgdown", "home", "end":
		var cmd tea.Cmd
		m.sessionList, cmd = m.sessionList.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) startNewSessionWithNotice(notice string) (tea.Model, tea.Cmd) {
	m.clearSuggestion()
	m.cancelGoal("")
	m.session.Reset()
	m.resetSessionTitle()
	m.resetCompletion()
	m.cfg.RestoreCwd = false
	m.cfg.Fork = false
	m.cfg.ForkID = ""
	m.watch.queue = nil
	var statusCmd tea.Cmd
	if m.serve != nil {
		if turn := m.serve.turn; turn != nil && !turn.settled {
			turn.silent = true
		}
		if m.runOp.active() || m.runOp.draining() {
			if m.runOp.cancelFn != nil {
				m.runOp.cancelFn = nil
			}
			statusCmd = m.cancelRun()
		}
		m.retireServe()
	} else if m.runBusy() {
		statusCmd = m.cancelRun()
	}
	if m.replayBusy() {
		m.cancelReplay()
	}
	m.sawComplete = false
	m.runOutcome = outcomeNone
	m.runGeneration = 0
	m.timeline.clear()
	m.resetAssistantStream()
	m.pendingCalls = map[string]*ui.ToolBlock{}
	m.native.reset()
	if notice != "" {
		m.appendItem(ui.Item{Kind: ui.KindInfo, Text: notice})
	}
	m.appendItem(ui.Item{Kind: ui.KindInfo, Text: "New session"})
	return m, statusCmd
}

func (m Model) toggleToolOutput() (tea.Model, tea.Cmd) {
	m.toolOutputMode = m.toolOutputMode.Cycle()
	m.rerenderToolItems()
	return m, nil
}

func (m Model) clipboardCmd(text string, sessionID bool) tea.Cmd {
	chars := utf8.RuneCountInString(text)
	return func() tea.Msg {
		return clipboardResultMsg{sessionID: sessionID, chars: chars, err: clipboard.WriteAll(text)}
	}
}

func (m Model) copyLastAssistant() (tea.Model, tea.Cmd) {
	text, ok := m.lastAssistantMarkdown()
	if !ok {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "no assistant response to copy"})
		return m, nil
	}
	return m, m.clipboardCmd(text, false)
}

func (m Model) copySessionID() (tea.Model, tea.Cmd) {
	id, _ := m.SessionData()
	if id == "" {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "no session id to copy"})
		return m, nil
	}
	return m, m.clipboardCmd(id, true)
}

func (m Model) handleTabComplete() (next tea.Model, cmd tea.Cmd) {
	before := m.input.Value()
	filled := m.suggestion.filledText
	defer func() {
		if model, ok := next.(Model); ok {
			if model.input.Value() == before && filled != "" {
				model.suggestion.filledText = filled
			}
			next = model
		}
	}()
	m.clearSuggestion()
	input := m.input.Value()

	if m.completionPrefix != "" && (m.completionIdx < 0 ||
		m.completionIdx >= len(m.completionMatches) ||
		m.completionMatches[m.completionIdx] != input) {
		m.resetCompletion()
	}

	known := []string{}
	if m.session.SessionID != "" {
		known = append(known, m.session.SessionID)
	}
	if m.session.ResumeID != "" {
		known = append(known, m.session.ResumeID)
	}

	if m.completionPrefix == "" {
		m.resetCompletion()
		matches, ok := completeSlash(input, known)
		if !ok {
			return m, nil
		}
		if len(matches) == 1 {
			m.input.SetValue(matches[0])
			m.layout()
			m.followComposerCursor()
			return m, nil
		}
		m.completionPrefix = input
		m.completionMatches = matches
		m.completionIdx = 0
		m.input.SetValue(matches[0])
		m.layout()
		m.followComposerCursor()
		return m, nil
	}

	m.completionIdx++
	if m.completionIdx >= len(m.completionMatches) {
		prefix := m.completionPrefix
		m.resetCompletion()
		m.input.SetValue(prefix)
		m.layout()
		m.followComposerCursor()
		return m, nil
	}

	m.input.SetValue(m.completionMatches[m.completionIdx])
	m.layout()
	m.followComposerCursor()
	return m, nil
}

func (m *Model) resetCompletion() {
	m.completionPrefix = ""
	m.completionMatches = nil
	m.completionIdx = 0
}

func (m Model) submit() (tea.Model, tea.Cmd) {
	if m.exiting() {
		return m, nil
	}
	text := strings.TrimSpace(m.input.Value())
	if text == "" && m.suggestionActive() {
		m.fillSuggestion()
		return m, nil
	}
	if text == "" {
		return m, nil
	}
	m.resetCompletion()
	if m.filledSuggestion() {
		return m.submitPrompt(text)
	}
	return m.submitText(text)
}

func (m Model) submitText(raw string) (tea.Model, tea.Cmd) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return m, nil
	}
	if cmd, ok, err := ParseCommand(text); ok {
		if m.history.Add(text) && m.persistHistory(text) {
			m.appendItem(ui.Item{Kind: ui.KindWarning, Text: historyTooLargeWarning()})
		}
		m.input.Reset()
		m.resetCompletion()
		m.layout()
		m.followComposerCursor()
		if err != nil {
			m.appendItem(ui.Item{Kind: ui.KindError, Text: err.Error()})
			return m, nil
		}
		return m.execCommand(cmd)
	}
	return m.submitPrompt(text)
}

func (m Model) submitPrompt(text string) (tea.Model, tea.Cmd) {
	if gate := m.admitPrompt(); !gate.allowed {
		if gate.text != "" {
			m.appendItem(ui.Item{Kind: ui.KindWarning, Text: gate.text})
		}
		return m, nil
	}
	if m.goalActive() {
		m.cancelGoal("goal canceled: manual prompt submitted")
	}
	return m.startTurn(text, m.runOptions(text), true)
}

func (m Model) maybeStartInitialPrompt() (Model, tea.Cmd) {
	if m.pendingPrompt == "" || !m.ready {
		return m, nil
	}
	if gate := m.admitPrompt(); !gate.allowed {
		return m, nil
	}
	prompt := m.pendingPrompt
	m.pendingPrompt = ""
	next, cmd := m.submitText(prompt)
	model := next.(Model)
	model.syncViewport()
	return model, cmd
}

func (m Model) maybeStartInitialPromptAfter(tail tea.Cmd) (Model, tea.Cmd) {
	if m.pendingPrompt == "" {
		return m, tail
	}
	next, promptCmd := m.maybeStartInitialPrompt()
	if promptCmd == nil {
		return next, tail
	}
	if tail == nil {
		return next, promptCmd
	}
	return next, tea.Batch(tail, promptCmd)
}

func needsIdle(kind CommandKind) bool {
	return kind == CmdNew || kind == CmdResume || kind == CmdSessions ||
		kind == CmdModel || kind == CmdProfile
}

func (m Model) execCommand(cmd Command) (tea.Model, tea.Cmd) {
	if m.exiting() {
		return m, nil
	}
	if needsIdle(cmd.Kind) {
		if gate := m.admitRetarget(); !gate.allowed {
			if gate.text != "" {
				m.appendItem(ui.Item{Kind: ui.KindWarning, Text: gate.text})
			}
			return m, nil
		}
	}

	switch cmd.Kind {
	case CmdHelp:
		m.appendItem(ui.Item{Kind: ui.KindInfo, Text: HelpText})

	case CmdExit:
		switch {
		case m.runBusy():
			m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "canceling task, then exiting…"})
		case m.replayBusy():
			m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "canceling session history load, then exiting…"})
		}
		return m.quit()

	case CmdNew:
		m.clearSuggestion()
		m.cancelGoal("goal canceled: new session")
		if m.serve != nil {
			if turn := m.serve.turn; turn != nil && !turn.settled {
				turn.silent = true
			}
			m.retireServe()
		}
		m.session.Reset()
		m.resetSessionTitle()
		m.resetCompletion()
		m.cfg.RestoreCwd = false
		m.cfg.Fork = false
		m.cfg.ForkID = ""
		m.watch.queue = nil
		m.native.reset()
		m.appendItem(ui.Item{Kind: ui.KindInfo, Text: "next prompt starts a fresh cake session"})

	case CmdResume:
		return m.resumeSession(cmd.Arg, "", "", "")

	case CmdSessions:
		next, cmd := m.openSessionBrowser()
		return next, cmd

	case CmdMCP:
		return m.reconnectMCP(cmd.Arg)

	case CmdGoal:
		return m.execGoal(cmd.Arg)

	case CmdSession:
		if cmd.Arg == "copy" {
			return m.copySessionID()
		}
		m.appendItem(ui.Item{Kind: ui.KindInfo, Text: m.sessionInfo()})

	case CmdModel:
		before := m.runOptions("").Model
		switch cmd.Arg {
		case "":
			m.appendItem(ui.Item{Kind: ui.KindInfo, Text: m.modelSelectionStatus()})
		case "default":
			m.selectModel("")
			m.retireServeIfModelChanged()
			m.appendItem(ui.Item{Kind: ui.KindInfo, Text: m.selectionClearedText("model")})
		default:
			m.selectModel(cmd.Arg)
			m.retireServeIfModelChanged()
			m.appendItem(ui.Item{Kind: ui.KindInfo, Text: "next prompt model: " + cmd.Arg})
		}
		if m.runOptions("").Model != before {
			wasGoal := m.goalActive()
			m.cancelGoal("goal canceled: model changed")
			if wasGoal {
				next, cmd := m.startSuggestionAfterGoal()
				m = next
				if cmd != nil {
					return m, cmd
				}
			}
		}

	case CmdProfile:
		before := m.runOptions("").Profile
		switch cmd.Arg {
		case "":
			m.appendItem(ui.Item{Kind: ui.KindInfo, Text: m.profileSelectionStatus()})
		case "default":
			m.selectProfile("")
			m.retireServeIfProfileChanged()
			m.appendItem(ui.Item{Kind: ui.KindInfo, Text: m.selectionClearedText("profile")})
		default:
			m.selectProfile(cmd.Arg)
			m.retireServeIfProfileChanged()
			m.appendItem(ui.Item{Kind: ui.KindInfo, Text: "next prompt profile: " + cmd.Arg})
		}
		if m.runOptions("").Profile != before {
			wasGoal := m.goalActive()
			m.cancelGoal("goal canceled: profile changed")
			if wasGoal {
				next, cmd := m.startSuggestionAfterGoal()
				m = next
				if cmd != nil {
					return m, cmd
				}
			}
		}

	case CmdTheme:
		if cmd.Arg == "" {
			m.appendItem(ui.Item{Kind: ui.KindInfo, Text: m.themeStatus()})
			return m, nil
		}
		return m.startThemeChange(ThemeMode(cmd.Arg), true)

	case CmdClear:
		m.timeline.clear()
		m.resetAssistantStream()
		m.pendingCalls = map[string]*ui.ToolBlock{}
		m.native.reset()
	}
	return m, nil
}

func (m *Model) selectModel(model string) {
	m.turn.Model = model
	m.turn.ModelExplicit = model != ""
	m.turn.ModelChanged = true
	if mode, _ := m.session.RunOptions(); mode != cake.RunResume {
		m.session.Model = ""
	}
	m.session.Context = nil
}

func (m *Model) selectProfile(profile string) {
	m.turn.Profile = profile
	m.turn.ProfileExplicit = profile != ""
	m.turn.ProfileChanged = true
	if mode, _ := m.session.RunOptions(); mode != cake.RunResume {
		m.session.Model = ""
		m.session.Profile = ""
		m.session.ProfileKnown = false
	}
	m.session.Context = nil
}

func (m Model) modelSelectionStatus() string {
	if model := m.displayModel(); model != "" {
		return "model: " + model
	}
	return "model: (cake default)"
}

func (m Model) profileSelectionStatus() string {
	if profile := m.effectiveProfile(); profile != "" {
		return "profile: " + profile
	}
	return "profile: (cake default)"
}

func (m Model) selectionClearedText(kind string) string {
	if mode, _ := m.session.RunOptions(); mode == cake.RunResume {
		return "next prompt " + kind + ": (stored session value)"
	}
	return "next prompt " + kind + ": (cake default)"
}

func (m Model) resumeSession(id, title, titleSource, titleState string) (tea.Model, tea.Cmd) {
	m.clearSuggestion()
	m.resetCompletion()
	if m.serve != nil {
		current := m.serve.ready && strings.EqualFold(m.serve.sessionID, id)
		if !current {
			if turn := m.serve.turn; turn != nil && !turn.settled {
				turn.silent = true
			}
			if m.runOp.active() || m.runOp.draining() {
				if m.runOp.cancelFn != nil {
					m.runOp.cancelFn = nil
				}
				m.cancelRun()
			}
			m.retireServe()
		}
	}
	changed := m.session.NextMode != cake.RunResume || !strings.EqualFold(m.session.ResumeID, id)
	m.session.UseResume(id)
	if changed {
		m.cancelGoal("goal canceled: session changed")
		m.cfg.RestoreCwd = false
		m.cfg.Fork = false
		m.cfg.ForkID = ""
		m.watch.queue = nil
	}
	m.appendItem(ui.Item{Kind: ui.KindInfo, Text: "next prompt resumes session " + id})
	if strings.TrimSpace(title) != "" {
		m.seedSessionTitle(id, title, titleSource, titleState)
		return m, nil
	}
	titleCmd := m.syncSessionTitle(true)
	return m, titleCmd
}

func (m Model) persistHistory(text string) (oversized bool) {
	if m.cfg.HistoryFile == "" {
		return false
	}
	rec := encodeHistoryEntry(text)
	if len(rec) > maxHistoryRecordBytes {
		return true
	}
	f, err := os.OpenFile(m.cfg.HistoryFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	defer f.Close() //nolint:errcheck // best-effort on close
	_, _ = f.WriteString(rec)
	return false
}

func (m Model) runOptions(prompt string) cake.Options {
	mode, resumeID := m.session.RunOptions()
	return m.runOptionsFor(mode, resumeID, prompt)
}

func (m Model) runOptionsFor(mode cake.RunMode, resumeID, prompt string) cake.Options {
	restore := mode == cake.RunResume
	opts := cake.Options{
		Bin:       m.cfg.CakeBin,
		Cwd:       m.cfg.Cwd,
		Prompt:    prompt,
		Mode:      mode,
		ResumeID:  resumeID,
		NoSession: m.cfg.NoSession,
		DebugLog:  m.cfg.DebugLog,
		Registry:  m.cfg.Runs,
	}
	if mode == cake.RunFresh {
		opts.Fork = m.cfg.Fork
		opts.ForkID = m.cfg.ForkID
	}
	if restore && !m.session.RestoreKnown && m.session.Creation != nil {
		m.session.Creation.apply(&opts)
	}
	if !restore || m.turn.ModelExplicit {
		opts.Model = m.turn.Model
	}
	if !restore || m.turn.ProfileExplicit {
		opts.Profile = m.turn.Profile
	}
	if !restore || m.cfg.Explicit["add-dir"] {
		opts.AddDirs = m.cfg.AddDirs
	}
	if !restore || m.cfg.Explicit["toolbox"] {
		opts.ToolboxDirs = m.cfg.ToolboxDirs
	}
	if !restore || m.cfg.Explicit["sandbox"] {
		opts.Sandbox = m.cfg.Sandbox
	}
	if !restore || m.cfg.Explicit["tools"] {
		opts.Tools = m.cfg.Tools
	}
	if !restore || m.cfg.Explicit["no-tools"] {
		opts.NoTools = m.cfg.NoTools
	}
	if !restore || m.cfg.Explicit["no-skills"] {
		opts.NoSkills = m.cfg.NoSkills
	}
	if !restore || m.cfg.Explicit["skills"] {
		opts.Skills = m.cfg.Skills
	}
	if !restore || m.cfg.Explicit["system-prompt"] {
		opts.SystemPrompt = m.cfg.SystemPrompt
	}
	return opts
}

func (m Model) startRunCmd(prompt string, opts cake.Options, record bool) (Model, tea.Cmd) {
	m.sawComplete = false
	m.runOutcome = outcomeNone
	m.runGeneration = 0
	m.suggestion.hydrated = false
	m.runPrompt = prompt
	run, err := cake.Start(opts)
	if err != nil {
		m.appendItem(ui.Item{Kind: ui.KindError, Text: err.Error()})
		m.syncViewport()
		return m, m.reportProgramStatus(programstatus.Error, err.Error())
	}
	if opts.Mode == cake.RunFresh {
		m.session.Creation = controlsFromOptions(opts)
	}
	m.trackChild("run", run.Cancel, run.Done)

	resumeID := ""
	if opts.Mode == cake.RunResume {
		resumeID = opts.ResumeID
	}
	m.runSeq++
	key := operationKey{generation: m.session.Generation(), request: m.runSeq, sessionID: resumeID}
	m.runOp.begin(key, run.Cancel, run.Done)
	m.run = run
	m.runStarted = time.Now()
	m.thinking = false
	m.cfg.Fork = false
	m.cfg.ForkID = ""
	m.resetCompletion()
	if record {
		if m.history.Add(prompt) && m.persistHistory(prompt) {
			m.appendItem(ui.Item{Kind: ui.KindWarning, Text: historyTooLargeWarning()})
		}
		m.appendItem(ui.Item{Kind: ui.KindUser, Text: prompt})
		m.input.Reset()
	}
	m.clearSuggestion()
	m.layout()
	m.followComposerCursor()
	statusCmd := m.reportProgramStatus(programstatus.Working, "")
	trustCmd := m.startDeferredTrustProbe()
	return m, tea.Batch(m.spin.Tick, waitForRun(run, key), statusCmd, trustCmd)
}

func (m Model) forkRetryOptions(sourceID string) cake.Options {
	opts := m.runOptionsFor(cake.RunFresh, "", m.runPrompt)
	opts.Fork = true
	opts.ForkID = sourceID
	opts.NoSession = false
	if !m.turn.ModelExplicit {
		opts.Model = ""
	}
	if m.turn.ProfileExplicit || m.session.ProfileKnown {
		opts.Profile = m.effectiveProfile()
	}
	return opts
}

func (m Model) retryFork(sourceID string) (tea.Model, tea.Cmd) {
	m.appendItem(ui.Item{
		Kind: ui.KindWarning,
		Text: "session context changed — retrying as a fork of " + ui.ShortID(sourceID),
	})
	m.syncViewport()
	next, cmd := m.startRunCmd(m.runPrompt, m.forkRetryOptions(sourceID), false)
	return next, cmd
}

func (m *Model) applyEvent(ev cake.Event) {
	m.applyEventMode(ev, false)
}

func (m *Model) applyReplayEvent(ev cake.Event) bool {
	return m.applyEventMode(ev, true)
}

func (m *Model) applyEventMode(ev cake.Event, replay bool) bool {
	cwdRestored := false
	displayOnly := replay && m.replay.sourceFork
	m.thinking = false
	switch e := ev.(type) {
	case cake.TaskStart:
		m.endAssistantStream()
		if !displayOnly {
			if replay {
				m.session.HydrateTaskStart(e)
			} else {
				m.session.OnTaskStart(e)
			}
			m.session.OnModel(e.ModelConfig, e.Model)
		}
		if replay {
			m.sawComplete = false
		}

	case cake.SessionMeta:
		if replay {
			if !displayOnly {
				if e.SessionID != "" {
					m.session.SessionID = e.SessionID
				}
				m.session.OnModel(e.ModelConfig, e.Model)
				m.session.OnStoredRunConfig(e.RunConfig, e.Profile)
			}
			if m.cfg.RestoreCwd && e.Cwd != "" {
				if info, err := os.Stat(e.Cwd); err == nil && info.IsDir() {
					m.cfg.Cwd = e.Cwd
					m.applyRestoredProjectHelpers(e.Cwd)
					m.cfg.RestoreCwd = false
					cwdRestored = true
				} else {
					m.replay.warned = true
					m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "session working directory is unavailable: " + e.Cwd})
				}
			}
		}

	case cake.PromptContext:
		if replay && !displayOnly {
			if e.SessionID != "" {
				m.session.SessionID = e.SessionID
			}
			if e.TaskID != "" {
				m.session.TaskID = e.TaskID
			}
		}

	case cake.SkillActivated:
		if e.Name != "" {
			m.logDebug("skill activated: " + e.Name)
		}

	case cake.McpToolsActivated:
		if len(e.Tools) > 0 {
			m.logDebug("MCP tools activated: " + strings.Join(e.Tools, ", "))
		}

	case cake.Message:
		switch e.Role {
		case "assistant":
			if m.finishAssistantStream(e.ID, e.Content) {
				break
			}
			if strings.TrimSpace(e.Content) != "" {
				if idx := m.firstPendingToolIdx(); idx >= 0 {
					m.insertItemAt(idx, ui.Item{Kind: ui.KindAssistant, Text: e.Content, ProviderID: e.ID})
				} else {
					m.appendItem(ui.Item{Kind: ui.KindAssistant, Text: e.Content, ProviderID: e.ID})
				}
			}
		case "user":
			if replay && strings.TrimSpace(e.Content) != "" {
				if text, ok := replayWatchNotice(e.Content); ok {
					m.appendItem(ui.Item{Kind: ui.KindWatch, Text: text})
				} else if text, ok := replayGoalNotice(e.Content); ok {
					m.appendItem(ui.Item{Kind: ui.KindGoal, Text: text})
				} else {
					m.appendItem(ui.Item{Kind: ui.KindUser, Text: e.Content})
				}
			}
		default:
			m.logDebug(fmt.Sprintf("%s message: %s", e.Role, e.Content))
		}

	case cake.MessageDelta:
		m.appendAssistantDelta(e.ID, e.Delta)

	case cake.MessageAborted:
		m.abortAssistantStream(e.ID)

	case cake.Reasoning:
		m.thinking = !replay

	case cake.FunctionCall:
		tool := &ui.ToolBlock{
			Name:      e.Name,
			Arguments: e.Arguments,
		}
		m.appendItem(ui.Item{Kind: ui.KindTool, Tool: tool})
		m.pendingCalls[e.CallID] = tool

	case cake.FunctionCallOutput:
		if tool, idx, ok := m.pendingTool(e.CallID); ok {
			tool.Output = capRetainedToolOutput(e.Output)
			tool.Done = true
			delete(m.pendingCalls, e.CallID)
			m.rerenderItem(idx)
		} else {
			m.appendItem(ui.Item{Kind: ui.KindTool, Tool: &ui.ToolBlock{
				Name:      "(tool output)",
				Arguments: "{}",
				Output:    capRetainedToolOutput(e.Output),
				Done:      true,
			}})
		}

	case cake.HookEvent:
		if line, show := describeHook(e); show {
			m.appendItem(ui.Item{Kind: ui.KindHook, Text: line})
		} else {
			m.logDebug("hook " + line)
		}

	case cake.TurnUsage:
		if !displayOnly {
			m.session.OnTurnUsage(e)
		}

	case cake.Compaction:
		if replay {
			if !displayOnly {
				m.session.OnCompaction(e)
			}
			m.appendItem(ui.Item{
				Kind: ui.KindInfo,
				Text: compactionMarker(e.EstimatedInput.BeforeTokens, e.EstimatedInput.AfterTokens, e.RetainedCount),
			})
		} else {
			m.nativeCompactionCheckpoint(e)
		}

	case cake.CompactionStart:
		if replay {
			m.logDebug("compaction started: " + e.Trigger)
		} else {
			m.nativeCompactionStart(e)
		}

	case cake.CompactionEnd:
		if replay {
			m.nativeCompactionEndReplay(e)
		} else {
			m.nativeCompactionEnd(e)
		}

	case cake.TaskComplete:
		m.endAssistantStream()
		if !displayOnly {
			if replay {
				m.session.HydrateTaskComplete(e)
			} else {
				m.session.OnTaskComplete(e)
			}
			m.session.OnModel(e.ModelConfig, e.Model)
		}
		m.sawComplete = true
		switch {
		case e.Subtype == "interrupted":
			m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "canceled"})
		case e.IsError:
			text := "task failed"
			if e.Error != "" {
				text += ": " + e.Error
			}
			m.appendItem(ui.Item{Kind: ui.KindError, Text: text})
		default:
			m.appendItem(ui.Item{Kind: ui.KindComplete, Text: "Done in " + humanDuration(e.DurationMS)})
		}

	case cake.ReplayError:
		if replay {
			text := "session replay failed"
			if e.Kind != "" {
				text += " (" + e.Kind + ")"
			}
			if e.Error != "" {
				text += ": " + e.Error
			}
			m.replay.warned = true
			m.appendItem(ui.Item{Kind: ui.KindWarning, Text: text})
		}

	case cake.ParseError:
		if replay {
			m.replay.warned = true
		}
		if e.Err != nil {
			m.logDebug("malformed stream line: " + e.Err.Error())
		} else {
			m.logDebug("malformed stream line")
		}
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "malformed stream line"})

	case cake.Unknown:
		m.logDebug("unknown event type: " + e.Type)
	}
	return cwdRestored
}

func (m *Model) applyRestoredProjectHelpers(cwd string) {
	if m.cfg.ReloadProjectHelpers == nil {
		return
	}
	m.cancelGoal("goal canceled: helper config changed")
	helpers, err := m.cfg.ReloadProjectHelpers(cwd)
	if err != nil {
		m.cfg.Suggestions.Enabled = false
		m.cfg.Watch.Enabled = false
		m.clearSuggestion()
		m.watch.queue = nil
		m.watch.tracker = nil
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "project config: " + err.Error()})
		return
	}
	if !m.cfg.NoSession {
		m.cfg.Suggestions.Enabled = helpers.SuggestionsEnabled
	}
	if !m.cfg.Suggestions.Enabled {
		m.clearSuggestion()
	}
	m.cfg.Watch.Enabled = helpers.WatchEnabled
	if !m.cfg.Watch.Enabled {
		m.watch.queue = nil
		m.watch.tracker = nil
	} else if m.watch.tracker == nil {
		m.watch = newWatchState(m.cfg.Watch)
		m.watch.prime(m.watchSessionID(), cwd)
	}
}

func (m *Model) logDebug(text string) {
	if m.cfg.DebugLog != nil {
		fmt.Fprintf(m.cfg.DebugLog, "repl: %s\n", text)
	}
}

func (m *Model) finishPendingTools() {
	for callID := range m.pendingCalls {
		tool, idx, ok := m.pendingTool(callID)
		if ok {
			tool.Done = true
			tool.Output = "(no output — task ended)"
			m.rerenderItem(idx)
		}
		delete(m.pendingCalls, callID)
	}
}

func (m Model) finishRunMsg(msg runDoneMsg) (tea.Model, tea.Cmd) {
	return m.finishRunKey(msg.key, msg.res)
}

func (m Model) finishRunKey(key operationKey, res cake.Result) (tea.Model, tea.Cmd) {
	if !m.runOp.settle(key) {
		return m.maybeQuit()
	}
	m.run = nil

	if key.generation != m.session.Generation() {
		m.sawComplete = false
		m.runOutcome = outcomeNone
		m.runGeneration = 0
		if m.exiting() {
			return m.maybeQuit()
		}
		return m, nil
	}

	m.finishPendingTools()
	interrupted := m.sawComplete && m.session.LastComplete != nil &&
		m.session.LastComplete.Subtype == "interrupted"
	if m.native.pending {
		text := "context compaction incomplete"
		if interrupted || res.Canceled {
			text = "context compaction canceled"
		}
		m.settleNativeCompaction(text)
	}

	result := outcomeSuccess
	statusState := programstatus.Done
	statusMessage := ""
	switch {
	case interrupted:
		result = outcomeCanceled
		statusState = programstatus.Idle
	case res.Canceled:
		result = outcomeCanceled
		statusState = programstatus.Idle
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "canceled"})
	case res.Err != nil:
		result = outcomeFailure
		statusState = programstatus.Error
		statusMessage = "cake failed: " + res.Err.Error()
		m.appendItem(ui.Item{Kind: ui.KindError, Text: statusMessage})
	case res.ContextMismatch() && key.sessionID != "" && !m.cfg.NoSession:
		m.session.OnRunEnded()
		m.syncViewport()
		if m.exiting() {
			return m.maybeQuit()
		}
		return m.retryFork(key.sessionID)
	case res.ExitCode != 0:
		result = outcomeFailure
		statusState = programstatus.Error
		statusMessage = fmt.Sprintf("cake exited with code %d", res.ExitCode)
		text := statusMessage
		if res.Stderr != "" {
			text += "\n" + ui.TrimForDisplay(res.Stderr, m.cfg.OutputLimit)
		}
		m.appendItem(ui.Item{Kind: ui.KindError, Text: text})
	case !m.sawComplete:
		result = outcomeFailure
		statusState = programstatus.Error
		statusMessage = "cake exited before completing the task"
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: statusMessage})
	case m.session.LastComplete == nil || m.session.LastComplete.IsError:
		result = outcomeFailure
		statusState = programstatus.Error
		statusMessage = "task failed"
	}
	m.sawComplete = false
	m.runOutcome = result
	m.runGeneration = key.generation

	m.session.OnRunEnded()

	m.syncViewport()
	return m.completeTurn(statusState, statusMessage)
}

func (m Model) completeTurn(statusState programstatus.State, statusMessage string) (Model, tea.Cmd) {
	statusCmd := m.reportProgramStatus(statusState, statusMessage)
	if m.exiting() {
		next, cmd := m.maybeQuit()
		if statusCmd == nil {
			return next, cmd
		}
		if cmd == nil {
			return next, statusCmd
		}
		return next, tea.Sequence(statusCmd, cmd)
	}

	var cmds []tea.Cmd
	if statusCmd != nil {
		cmds = append(cmds, statusCmd)
	}
	if titleCmd := m.syncSessionTitleAfterTurn(); titleCmd != nil {
		cmds = append(cmds, titleCmd)
	}
	if m.goal.active {
		if !m.completedTurn() {
			text := "goal stopped: task failed"
			if m.runOutcome == outcomeCanceled {
				text = "goal stopped: task canceled"
			}
			next, goalCmd := m.finishGoal(text, true)
			m = next
			if goalCmd != nil {
				cmds = append(cmds, goalCmd)
			}
		} else {
			m.goal.awaitingEval = true
			next, cmd := m.advanceGoal()
			m = next
			if cmd != nil {
				cmds = append(cmds, cmd)
				if m.goalRequestInFlight() {
					cmds = append(cmds, m.spin.Tick)
				}
			}
		}
	} else if m.completedTurn() && !m.watchQueued() {
		next, cmd := m.maybeStartSuggestion()
		m = next
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if !m.exiting() && !m.goal.active {
		next, cmd := m.maybeStartWatchTurn()
		m = next
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if len(cmds) == 0 {
		return m, nil
	}
	return m, tea.Batch(cmds...)
}

func (m Model) sessionInfo() string {
	orNone := func(s string) string {
		if s == "" {
			return "(none)"
		}
		return s
	}
	mode, resumeID := m.session.RunOptions()
	modeText := mode.String()
	if mode == cake.RunResume {
		modeText += " " + resumeID
	}
	lines := []string{
		"session:  " + orNone(m.session.SessionID),
		"task:     " + orNone(m.session.TaskID),
		"cwd:      " + m.cfg.Cwd,
		"next run: " + modeText,
	}
	if model := m.displayModel(); model != "" {
		lines = append(lines, "model:    "+model)
	}
	if profile := m.effectiveProfile(); profile != "" {
		lines = append(lines, "profile:  "+profile)
	}
	if m.cfg.Tools != "" {
		lines = append(lines, "tools:    "+m.cfg.Tools)
	}
	if c := m.session.LastComplete; c != nil {
		outcome := "success"
		switch {
		case c.Subtype == "interrupted":
			outcome = "canceled"
		case c.IsError:
			outcome = "error"
		}
		lines = append(lines, "last:     "+outcome+" · "+completionSummary(*c))
	}
	return strings.Join(lines, "\n")
}

func describeHook(e cake.HookEvent) (string, bool) {
	decision := e.ResolvedDecision
	if decision == "" {
		decision = e.Decision
	}
	var b strings.Builder
	b.WriteString("hook " + e.Event)
	if e.ToolName != "" {
		b.WriteString(" [" + e.ToolName + "]")
	}
	if decision != "" {
		b.WriteString(" → " + decision)
	}
	if e.ExitCode != nil && *e.ExitCode != 0 {
		fmt.Fprintf(&b, " (exit %d)", *e.ExitCode)
	}
	if stderr := strings.TrimSpace(e.Stderr); stderr != "" {
		lines := strings.SplitN(stderr, "\n", 2)
		b.WriteString(": " + lines[0])
	}

	benign := decision == "" || decision == "allow" || decision == "none"
	failed := e.ExitCode != nil && *e.ExitCode != 0
	return b.String(), !benign || failed
}

func compactionMarker(before, after, retained int) string {
	var b strings.Builder
	b.WriteString("context compacted")
	if before > 0 && after > 0 {
		fmt.Fprintf(&b, " ~%s -> ~%s", ui.CompactTokens(before), ui.CompactTokens(after))
	}
	if retained > 0 {
		fmt.Fprintf(&b, ", %d record%s retained", retained, plural(retained))
	}
	return b.String()
}

func completionSummary(e cake.TaskComplete) string {
	return fmt.Sprintf("done in %s · %d turn%s · %d tool call%s · %s tokens · session %s",
		humanDuration(e.DurationMS),
		e.TurnCount, plural(e.TurnCount),
		e.ToolCallCount, plural(e.ToolCallCount),
		fmt.Sprintf("%d in / %d out", e.Usage.InputTokens, e.Usage.OutputTokens),
		ui.ShortID(e.SessionID))
}

func humanDuration(ms int64) string {
	d := time.Duration(ms) * time.Millisecond
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", ms)
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	default:
		h := int(d.Hours())
		m := int(d.Minutes()) % 60
		s := int(d.Seconds()) % 60
		return fmt.Sprintf("%dh%02dm%02ds", h, m, s)
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
