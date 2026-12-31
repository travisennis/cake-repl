package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/travisennis/cake-repl/internal/cake"
	"github.com/travisennis/cake-repl/internal/programstatus"
	"github.com/travisennis/cake-repl/internal/ui"
)

const requiredServeFeature = "prompt_cancelled"

type serveState struct {
	client          *cake.Serve
	key             operationKey
	ready           bool
	stopping        bool
	sessionID       string
	resumeRequested string
	fresh           bool
	options         cake.ServeOptions
	turn            *serveTurn
	promptSeq       uint64
	mcpReconnect    bool
	mcpServers      map[string]mcpServerStatus
	mcpNotices      map[string]noticeID
	mcpPending      string
	mcpPendingNote  noticeID
}

type serveTurn struct {
	key                   operationKey
	promptID              string
	prompt                string
	opts                  cake.Options
	sent                  bool
	accepted              bool
	taskStarted           bool
	taskID                string
	taskComplete          bool
	completedOK           bool
	interrupted           bool
	cancelledReason       string
	errorText             string
	interruptionRequested bool
	settled               bool
	silent                bool
	fallback              bool
	fallbackReason        string
	fallbackDisable       bool
}

type serveTurnResult struct {
	outcome       outcome
	failureText   string
	warningText   string
	statusState   programstatus.State
	statusMessage string
}

type serveEventsMsg struct {
	key    operationKey
	client *cake.Serve
	evs    []cake.Event
}

type serveDoneMsg struct {
	key    operationKey
	client *cake.Serve
	res    cake.Result
}

func waitForServe(client *cake.Serve, key operationKey) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-client.Events
		if !ok {
			return serveDoneMsg{key: key, client: client, res: <-client.Result}
		}
		evs := []cake.Event{ev}
		for len(evs) < maxEventsPerBatch {
			select {
			case ev, ok := <-client.Events:
				if !ok {
					return serveEventsMsg{key: key, client: client, evs: evs}
				}
				evs = append(evs, ev)
			default:
				return serveEventsMsg{key: key, client: client, evs: evs}
			}
		}
		return serveEventsMsg{key: key, client: client, evs: evs}
	}
}

func (m Model) useServe(opts cake.Options) bool {
	if m.serveUnsupported || m.cfg.NoSession {
		return false
	}
	if opts.Mode == cake.RunFresh && opts.Fork {
		return false
	}
	if opts.Mode == cake.RunResume && opts.ResumeID == "" {
		return false
	}
	return true
}

func serveResumeID(opts cake.Options) string {
	if opts.Mode == cake.RunResume {
		return opts.ResumeID
	}
	return ""
}

func serveOptionsFrom(opts cake.Options) cake.ServeOptions {
	return cake.ServeOptions{
		Bin:          opts.Bin,
		Cwd:          opts.Cwd,
		Mode:         opts.Mode,
		ResumeID:     opts.ResumeID,
		Model:        opts.Model,
		Profile:      opts.Profile,
		Tools:        opts.Tools,
		NoTools:      opts.NoTools,
		ToolboxDirs:  append([]string(nil), opts.ToolboxDirs...),
		Sandbox:      opts.Sandbox,
		NoSkills:     opts.NoSkills,
		Skills:       opts.Skills,
		SystemPrompt: opts.SystemPrompt,
		AddDirs:      append([]string(nil), opts.AddDirs...),
		DebugLog:     opts.DebugLog,
		Registry:     opts.Registry,
	}
}

func serveModelCompatible(owner cake.ServeOptions, want string) bool {
	return owner.Model == want || (owner.Mode == cake.RunFresh && want == "")
}

func serveInputsCompatible(owner, want cake.ServeOptions) bool {
	return owner.Bin == want.Bin &&
		owner.Cwd == want.Cwd &&
		serveModelCompatible(owner, want.Model) &&
		owner.Profile == want.Profile &&
		owner.Tools == want.Tools &&
		owner.NoTools == want.NoTools &&
		owner.Sandbox == want.Sandbox &&
		owner.NoSkills == want.NoSkills &&
		owner.Skills == want.Skills &&
		owner.SystemPrompt == want.SystemPrompt &&
		slices.Equal(owner.AddDirs, want.AddDirs) &&
		slices.Equal(owner.ToolboxDirs, want.ToolboxDirs)
}

func (m Model) serveMatches(serve *serveState, opts cake.Options) bool {
	if serve == nil || !serve.ready || serve.stopping {
		return false
	}
	if opts.Mode != cake.RunResume {
		return false
	}
	if !serveInputsCompatible(serve.options, serveOptionsFrom(opts)) {
		return false
	}
	return strings.EqualFold(serve.sessionID, opts.ResumeID)
}

func (m Model) serveStopping() bool {
	return m.serve != nil && m.serve.stopping
}

func (m Model) startTurn(prompt string, opts cake.Options, record bool) (Model, tea.Cmd) {
	if m.exiting() || m.runBusy() {
		return m, nil
	}
	if !m.useServe(opts) {
		return m.startRunCmd(prompt, opts, record)
	}
	if m.serve != nil {
		if m.serveStopping() {
			return m, nil
		}
		if !m.serveMatches(m.serve, opts) {
			if m.serve.ready {
				m.retireServe()
				m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "stopping the previous session owner — submit again after it exits"})
				return m, nil
			}
			return m, nil
		}
	}
	return m.startServeTurn(prompt, opts, record)
}

func (m Model) startServeTurn(prompt string, opts cake.Options, record bool) (Model, tea.Cmd) {
	serve := m.serve
	created := false
	if serve == nil {
		serveOpts := serveOptionsFrom(opts)
		client, err := cake.StartServe(serveOpts)
		if err != nil {
			m.appendItem(ui.Item{Kind: ui.KindError, Text: err.Error()})
			m.syncViewport()
			return m, m.reportProgramStatus(programstatus.Error, err.Error())
		}
		m.serveSeq++
		key := operationKey{
			generation: m.session.Generation(),
			request:    m.serveSeq,
			sessionID:  serveResumeID(opts),
		}
		serve = &serveState{
			client:          client,
			key:             key,
			resumeRequested: serveResumeID(opts),
			fresh:           opts.Mode != cake.RunResume,
			options:         serveOpts,
		}
		m.serve = serve
		m.trackChild("serve", client.Cancel, client.Done)
		created = true
	}

	m.sawComplete = false
	m.runOutcome = outcomeNone
	m.runGeneration = 0
	m.suggestion.hydrated = false
	m.runPrompt = prompt
	m.runStarted = time.Now()
	m.thinking = false
	m.cfg.Fork = false
	m.cfg.ForkID = ""
	m.resetCompletion()
	if opts.Mode == cake.RunFresh {
		m.session.Creation = controlsFromOptions(opts)
	}

	m.runSeq++
	serve.promptSeq++
	turn := &serveTurn{
		key: operationKey{
			generation: m.session.Generation(),
			request:    m.runSeq,
			sessionID:  serveResumeID(opts),
		},
		promptID: fmt.Sprintf("p%d", serve.promptSeq),
		prompt:   prompt,
		opts:     opts,
	}
	serve.turn = turn
	cancelFn := func() {
		if turn.settled {
			return
		}
		turn.interruptionRequested = true
		if serve.ready && turn.sent && serve.client != nil {
			if err := serve.client.Interrupt(); err != nil && m.cfg.DebugLog != nil {
				fmt.Fprintf(m.cfg.DebugLog, "repl: serve interrupt write failed: %v\n", err)
			}
		}
	}
	m.runOp.begin(turn.key, cancelFn, serve.client.Done)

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
	if serve.ready {
		if err := serve.client.Prompt(turn.promptID, prompt); err != nil {
			m.stopServeOwner()
			next, cmd := m.settleServeTurn(turn, serveTurnResult{
				outcome:       outcomeFailure,
				failureText:   "cake serve: sending prompt: " + err.Error(),
				statusState:   programstatus.Error,
				statusMessage: "cake serve prompt failed",
			})
			return next, cmd
		}
		turn.sent = true
	}

	var cmds []tea.Cmd
	cmds = append(cmds, m.spin.Tick)
	if statusCmd != nil {
		cmds = append(cmds, statusCmd)
	}
	if created {
		cmds = append(cmds, waitForServe(serve.client, serve.key))
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) retireServe() {
	if m.serve == nil || m.serve.stopping {
		return
	}
	m.serve.stopping = true
	m.clearServeMCP(m.serve)
	if m.serve.client != nil {
		if err := m.serve.client.Shutdown(); err != nil {
			m.logDebug("serve shutdown write: " + err.Error())
		}
	}
}

func (m *Model) stopServeOwner() {
	if m.serve == nil || m.serve.stopping {
		return
	}
	m.serve.stopping = true
	m.clearServeMCP(m.serve)
	if m.serve.client != nil {
		m.serve.client.Cancel()
	}
}

func (m *Model) retireServeIfModelChanged() {
	if m.serve == nil || m.serve.stopping {
		return
	}
	if m.runOptions("").Model != m.serve.options.Model {
		m.retireServe()
	}
}

func (m *Model) retireServeIfProfileChanged() {
	if m.serve == nil || m.serve.stopping {
		return
	}
	if m.runOptions("").Profile != m.serve.options.Profile {
		m.retireServe()
	}
}

func (m Model) serveTurnStale(serve *serveState, turn *serveTurn) bool {
	if turn == nil || turn.settled {
		return false
	}
	if m.exiting() || turn.silent || (serve != nil && serve.stopping) {
		return true
	}
	return turn.key.generation != m.session.Generation()
}

func (m Model) handleServeEvents(msg serveEventsMsg) (tea.Model, tea.Cmd) {
	if m.serve == nil || m.serve.client != msg.client || m.serve.key != msg.key {
		return m, waitForServe(msg.client, msg.key)
	}
	var cmds []tea.Cmd
	for _, ev := range msg.evs {
		if cmd := m.handleServeEvent(ev); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	m.syncViewport()
	cmds = append(cmds, waitForServe(msg.client, msg.key))
	return m, tea.Batch(cmds...)
}

func (m *Model) handleServeEvent(ev cake.Event) tea.Cmd {
	serve := m.serve
	if serve == nil {
		return nil
	}
	turn := serve.turn
	if turn != nil && !turn.settled && turn.fallback {
		return nil
	}
	switch e := ev.(type) {
	case cake.ServeReady:
		return m.handleServeReady(serve, e)
	case cake.ServePromptAccepted:
		if turn != nil && !turn.settled && e.ID == turn.promptID {
			turn.accepted = true
			return nil
		}
		m.logDebug("serve prompt_accepted for unknown prompt: " + e.ID)
		return nil
	case cake.ServeQueued:
		if turn != nil && !turn.settled && e.ID == turn.promptID {
			turn.accepted = true
			if !turn.silent && turn.key.generation == m.session.Generation() {
				m.appendItem(ui.Item{Kind: ui.KindInfo, Text: fmt.Sprintf("prompt queued (position %d, depth %d)", e.Position, e.QueueDepth)})
			}
			return nil
		}
		m.logDebug("serve queued for unknown prompt: " + e.ID)
		return nil
	case cake.ServePromptCancelled:
		if turn != nil && !turn.settled && e.ID == turn.promptID {
			turn.cancelledReason = e.Reason
			return nil
		}
		m.logDebug("serve prompt_cancelled for unknown prompt: " + e.ID)
		return nil
	case cake.ServeError:
		return m.handleServeError(serve, e)
	case cake.ServeMCPServerStatus:
		m.handleMCPServerStatus(serve, e)
		return nil
	case cake.ServeMCPReconnectResult:
		m.handleMCPReconnectResult(serve, e)
		return nil
	case cake.ServeIdle:
		return m.handleServeIdle(serve, e)
	default:
		return m.handleServeStreamEvent(serve, ev, turn)
	}
}

func (m *Model) handleServeReady(serve *serveState, e cake.ServeReady) tea.Cmd {
	if serve.ready {
		m.logDebug("serve: duplicate ready frame")
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "cake serve sent a duplicate ready frame"})
		return nil
	}
	turn := serve.turn
	if m.serveTurnStale(serve, turn) || serve.stopping || m.exiting() {
		m.abandonServeTurn(turn)
		m.retireServe()
		return nil
	}
	if e.Protocol != "cake-serve" || e.Version != 1 || e.Features == nil {
		return m.fallbackFromServe(turn, fmt.Sprintf("unsupported serve protocol %q version %d", e.Protocol, e.Version), true)
	}
	if !hasServeFeature(e.Features, requiredServeFeature) {
		return m.fallbackFromServe(turn, "cake serve does not advertise "+requiredServeFeature, true)
	}
	if e.SessionID == "" {
		return m.failServeReady(serve, turn, "cake serve ready missing session_id")
	}
	if serve.fresh {
		if e.Resumed {
			return m.failServeReady(serve, turn, "cake serve resumed a session for a fresh conversation")
		}
	} else {
		if !e.Resumed {
			return m.failServeReady(serve, turn, "cake serve did not resume session "+serve.resumeRequested)
		}
		if !strings.EqualFold(e.SessionID, serve.resumeRequested) {
			return m.failServeReady(serve, turn, fmt.Sprintf("cake serve resumed session %q, want %q", e.SessionID, serve.resumeRequested))
		}
	}
	if e.Cwd == "" {
		return m.failServeReady(serve, turn, "cake serve ready missing cwd")
	}
	cwdRestored := false
	if !sameDirectory(e.Cwd, m.cfg.Cwd) {
		if !m.cfg.RestoreCwd || serve.fresh {
			return m.failServeReady(serve, turn, fmt.Sprintf("cake serve cwd %q does not match working directory %q", e.Cwd, m.cfg.Cwd))
		}
		m.cfg.Cwd = e.Cwd
		serve.options.Cwd = e.Cwd
		m.applyRestoredProjectHelpers(e.Cwd)
		m.cfg.RestoreCwd = false
		cwdRestored = true
	}
	trustCmd := m.startDeferredTrustProbe()
	watchCmd := m.ensureWatchTick()
	withTrust := func(cmd tea.Cmd) tea.Cmd {
		cmds := make([]tea.Cmd, 0, 3)
		if trustCmd != nil {
			cmds = append(cmds, trustCmd)
		}
		if watchCmd != nil {
			cmds = append(cmds, watchCmd)
		}
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		switch len(cmds) {
		case 0:
			return nil
		case 1:
			return cmds[0]
		default:
			return tea.Batch(cmds...)
		}
	}

	serve.ready = true
	serve.sessionID = e.SessionID
	serve.mcpReconnect = hasServeFeature(e.Features, mcpReconnectFeature)
	m.logDebug(fmt.Sprintf("serve ready: protocol=%s version=%d resumed=%v session=%s features=%s", e.Protocol, e.Version, e.Resumed, e.SessionID, strings.Join(e.Features, ",")))
	if turn == nil || turn.settled {
		return withTrust(nil)
	}
	if turn.silent || serve.stopping || turn.key.generation != m.session.Generation() {
		m.abandonServeTurn(turn)
		return withTrust(nil)
	}
	m.session.OnServeReady(e.SessionID)

	var titleCmd tea.Cmd
	if !serve.fresh {
		titleCmd = m.syncSessionTitle(cwdRestored)
	}

	if turn.interruptionRequested || m.runOp.draining() {
		next, cmd := m.settleServeTurn(turn, serveTurnResult{
			outcome:     outcomeCanceled,
			warningText: "canceled",
			statusState: programstatus.Idle,
		})
		*m = next
		return withTrust(tea.Batch(cmd, titleCmd))
	}
	if err := serve.client.Prompt(turn.promptID, turn.prompt); err != nil {
		m.stopServeOwner()
		next, cmd := m.settleServeTurn(turn, serveTurnResult{
			outcome:       outcomeFailure,
			failureText:   "cake serve: sending prompt: " + err.Error(),
			statusState:   programstatus.Error,
			statusMessage: "cake serve prompt failed",
		})
		*m = next
		return withTrust(tea.Batch(cmd, titleCmd))
	}
	turn.sent = true
	return withTrust(titleCmd)
}

func (m *Model) failServeReady(serve *serveState, turn *serveTurn, text string) tea.Cmd {
	if m.serve == serve {
		m.retireServe()
	}
	if turn != nil && !turn.settled && (turn.interruptionRequested || m.runOp.draining()) {
		next, cmd := m.settleServeTurn(turn, serveTurnResult{
			outcome:     outcomeCanceled,
			warningText: "canceled",
			statusState: programstatus.Idle,
		})
		*m = next
		return cmd
	}
	next, cmd := m.settleServeTurn(turn, serveTurnResult{
		outcome:       outcomeFailure,
		failureText:   text,
		statusState:   programstatus.Error,
		statusMessage: "cake serve ready rejected",
	})
	*m = next
	return cmd
}

func (m *Model) fallbackFromServe(turn *serveTurn, reason string, disable bool) tea.Cmd {
	m.logDebug("serve fallback: " + reason)
	if disable {
		m.serveUnsupported = true
	}
	if turn == nil || turn.settled {
		m.stopServeOwner()
		return nil
	}
	if m.serveTurnStale(m.serve, turn) {
		m.abandonServeTurn(turn)
		m.stopServeOwner()
		return nil
	}
	if turn.interruptionRequested || m.runOp.draining() {
		m.stopServeOwner()
		next, cmd := m.settleServeTurn(turn, serveTurnResult{
			outcome:     outcomeCanceled,
			warningText: "canceled",
			statusState: programstatus.Idle,
		})
		*m = next
		return cmd
	}
	turn.fallback = true
	turn.fallbackReason = reason
	turn.fallbackDisable = disable
	m.stopServeOwner()
	return nil
}

func servePromptErrorMatches(turn *serveTurn, e cake.ServeError) bool {
	if turn == nil || turn.settled {
		return false
	}
	if e.PromptID != "" {
		return e.PromptID == turn.promptID
	}
	if !turn.sent || turn.accepted || turn.taskStarted {
		return false
	}
	if e.RequestType != "" {
		return e.RequestType == "prompt"
	}
	return e.Code == "invalid_prompt" || e.Code == "invalid_image" || e.Code == "invalid_json" || e.Code == "invalid_frame"
}

func (m *Model) handleServeError(serve *serveState, e cake.ServeError) tea.Cmd {
	turn := serve.turn
	if m.serveTurnStale(serve, turn) || serve.stopping || m.exiting() {
		m.abandonServeTurn(turn)
		m.retireServe()
		return nil
	}
	if !e.Fatal && isMCPReconnectError(e) {
		m.handleMCPReconnectError(serve, e)
		return nil
	}
	text := fmt.Sprintf("cake serve error (%s): %s", e.Code, e.Message)
	if servePromptErrorMatches(turn, e) {
		if !turn.accepted && !turn.taskStarted {
			if e.Fatal {
				m.retireServe()
			}
			next, cmd := m.settleServeTurn(turn, serveTurnResult{
				outcome:       outcomeFailure,
				failureText:   fmt.Sprintf("cake serve rejected prompt (%s): %s", e.Code, e.Message),
				statusState:   programstatus.Error,
				statusMessage: "prompt rejected",
			})
			*m = next
			return cmd
		}
		if !e.Fatal {
			turn.errorText = text
			m.logDebug("serve nonfatal error: " + text)
			return nil
		}
		if !turn.taskStarted {
			turn.errorText = text
			m.retireServe()
			next, cmd := m.settleServeTurn(turn, serveTurnResult{
				outcome:       outcomeFailure,
				failureText:   text,
				statusState:   programstatus.Error,
				statusMessage: "cake serve failed",
			})
			*m = next
			return cmd
		}
	}
	if e.Fatal {
		if turn != nil && !turn.settled {
			if !turn.sent {
				return m.fallbackFromServe(turn, text, false)
			}
			m.retireServe()
			next, cmd := m.settleServeTurn(turn, serveTurnResult{
				outcome:       outcomeFailure,
				failureText:   text,
				statusState:   programstatus.Error,
				statusMessage: "cake serve failed",
			})
			*m = next
			return cmd
		}
		m.appendItem(ui.Item{Kind: ui.KindError, Text: text})
		m.retireServe()
		return nil
	}
	if turn != nil && !turn.settled && (turn.accepted || turn.taskStarted) {
		if e.PromptID == "" || e.PromptID == turn.promptID {
			turn.errorText = text
			m.logDebug("serve nonfatal error: " + text)
			return nil
		}
	}
	if turn != nil && !turn.settled && e.PromptID == "" {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: text})
		return nil
	}
	if turn == nil || turn.settled {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: text})
		return nil
	}
	m.logDebug("serve nonfatal error: " + text)
	return nil
}

func (m *Model) handleServeIdle(serve *serveState, e cake.ServeIdle) tea.Cmd {
	turn := serve.turn
	if turn == nil || turn.settled {
		m.logDebug("serve idle with no active prompt: outcome=" + e.Outcome)
		return nil
	}
	if m.serveTurnStale(serve, turn) {
		m.abandonServeTurn(turn)
		return nil
	}
	next, cmd := m.settleServeTurn(turn, serveIdleResult(turn, e))
	*m = next
	return cmd
}

func serveIdleResult(turn *serveTurn, e cake.ServeIdle) serveTurnResult {
	switch {
	case turn.interrupted || e.Outcome == "interrupted":
		return serveTurnResult{outcome: outcomeCanceled, warningText: "canceled", statusState: programstatus.Idle}
	case turn.interruptionRequested && (!turn.taskComplete || !turn.completedOK):
		return serveTurnResult{outcome: outcomeCanceled, warningText: "canceled", statusState: programstatus.Idle}
	case turn.errorText != "":
		return serveTurnResult{outcome: outcomeFailure, failureText: turn.errorText, statusState: programstatus.Error, statusMessage: "task failed"}
	case e.Outcome == "success":
		if turn.taskComplete && turn.completedOK {
			return serveTurnResult{outcome: outcomeSuccess, statusState: programstatus.Done}
		}
		if turn.taskComplete {
			return serveTurnResult{outcome: outcomeFailure, statusState: programstatus.Error, statusMessage: "task failed"}
		}
		return serveTurnResult{
			outcome:       outcomeFailure,
			failureText:   "cake serve returned to idle without completing the task",
			statusState:   programstatus.Error,
			statusMessage: "task failed",
		}
	case e.Outcome == "error":
		if turn.taskComplete {
			if turn.completedOK {
				return serveTurnResult{outcome: outcomeSuccess, statusState: programstatus.Done}
			}
			return serveTurnResult{outcome: outcomeFailure, statusState: programstatus.Error, statusMessage: "task failed"}
		}
		if turn.cancelledReason != "" {
			return serveTurnResult{
				outcome:       outcomeFailure,
				failureText:   "cake serve cancelled prompt: " + turn.cancelledReason,
				statusState:   programstatus.Error,
				statusMessage: "task failed",
			}
		}
		return serveTurnResult{
			outcome:       outcomeFailure,
			failureText:   "cake serve returned to idle with an error",
			statusState:   programstatus.Error,
			statusMessage: "task failed",
		}
	default:
		status := strings.TrimSpace(e.Outcome)
		if status == "" {
			status = "unknown"
		}
		return serveTurnResult{
			outcome:       outcomeFailure,
			failureText:   "cake serve returned an unexpected idle outcome: " + status,
			statusState:   programstatus.Error,
			statusMessage: "task failed",
		}
	}
}

func (m *Model) handleServeStreamEvent(serve *serveState, ev cake.Event, turn *serveTurn) tea.Cmd {
	if turn == nil || turn.settled {
		m.logDebug("serve stream record with no active prompt: " + ev.EventType())
		return nil
	}
	if turn.key.generation != m.session.Generation() || turn.silent {
		return nil
	}
	switch e := ev.(type) {
	case cake.TaskStart:
		if e.PromptID != "" && e.PromptID != turn.promptID {
			return m.failServeProtocol(turn, fmt.Sprintf("cake serve started prompt %q, want %q", e.PromptID, turn.promptID))
		}
		if e.SessionID == "" || !strings.EqualFold(e.SessionID, serve.sessionID) {
			return m.failServeProtocol(turn, fmt.Sprintf("cake serve started session %q, want %q", e.SessionID, serve.sessionID))
		}
		turn.accepted = true
		turn.taskStarted = true
		turn.taskID = e.TaskID
		m.applyEvent(ev)
	case cake.Message:
		m.applyEvent(ev)
		if e.Role == "user" {
			return m.startFreshSessionTitlePolling()
		}
	case cake.TaskComplete:
		if !turn.taskStarted {
			return m.failServeProtocol(turn, "cake serve sent task_complete without task_start")
		}
		if turn.taskID != "" && e.TaskID != "" && e.TaskID != turn.taskID {
			return m.failServeProtocol(turn, fmt.Sprintf("cake serve task id %q changed to %q", turn.taskID, e.TaskID))
		}
		if e.SessionID == "" || !strings.EqualFold(e.SessionID, serve.sessionID) {
			return m.failServeProtocol(turn, fmt.Sprintf("cake serve completed session %q, want %q", e.SessionID, serve.sessionID))
		}
		turn.taskComplete = true
		turn.completedOK = !e.IsError && e.Subtype == "success"
		if e.Subtype == "interrupted" {
			turn.interrupted = true
			m.endAssistantStream()
			m.session.OnTaskComplete(e)
			m.session.OnModel(e.ModelConfig, e.Model)
			m.sawComplete = true
			return nil
		}
		m.applyEvent(ev)
	default:
		m.applyEvent(ev)
	}
	return nil
}

func (m *Model) failServeProtocol(turn *serveTurn, text string) tea.Cmd {
	m.retireServe()
	next, cmd := m.settleServeTurn(turn, serveTurnResult{
		outcome:       outcomeFailure,
		failureText:   text,
		statusState:   programstatus.Error,
		statusMessage: "cake serve protocol error",
	})
	*m = next
	return cmd
}

func (m *Model) settleServeTurn(turn *serveTurn, res serveTurnResult) (Model, tea.Cmd) {
	if turn == nil || turn.settled {
		return *m, nil
	}
	turn.settled = true
	if m.runOp.key == turn.key {
		m.runOp.cancelFn = nil
		m.runOp.settle(turn.key)
	}
	if m.serve != nil && m.serve.turn == turn {
		m.serve.turn = nil
	}
	m.run = nil
	if turn.key.generation != m.session.Generation() {
		m.sawComplete = false
		m.runOutcome = outcomeNone
		m.runGeneration = 0
		if m.exiting() {
			next, cmd := m.maybeQuit()
			return next, cmd
		}
		return *m, nil
	}
	m.finishPendingTools()
	if m.native.pending {
		text := "context compaction incomplete"
		if res.outcome == outcomeCanceled {
			text = "context compaction canceled"
		}
		m.settleNativeCompaction(text)
	}
	if res.warningText != "" {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: res.warningText})
	}
	if res.failureText != "" {
		m.appendItem(ui.Item{Kind: ui.KindError, Text: res.failureText})
	}
	m.sawComplete = false
	m.runOutcome = res.outcome
	m.runGeneration = turn.key.generation
	m.session.OnRunEnded()
	m.syncViewport()
	return m.completeTurn(res.statusState, res.statusMessage)
}

func (m *Model) abandonServeTurn(turn *serveTurn) {
	if turn == nil || turn.settled {
		return
	}
	turn.settled = true
	if m.runOp.key == turn.key {
		m.runOp.cancelFn = nil
		m.runOp.settle(turn.key)
	}
	if m.serve != nil && m.serve.turn == turn {
		m.serve.turn = nil
	}
	if turn.key.generation == m.session.Generation() {
		m.sawComplete = false
		m.runOutcome = outcomeNone
		m.runGeneration = 0
	}
}

func (m Model) handleServeDone(msg serveDoneMsg) (tea.Model, tea.Cmd) {
	if m.serve == nil || m.serve.client != msg.client || m.serve.key != msg.key {
		return m.maybeQuit()
	}
	serve := m.serve
	m.serve = nil
	m.clearServeMCP(serve)
	turn := serve.turn
	if turn == nil && (m.runOp.active() || m.runOp.draining()) {
		m.runOp.cancelFn = nil
		m.runOp.settle(m.runOp.key)
	}
	if turn != nil && !turn.settled {
		switch {
		case m.exiting() || turn.silent || turn.key.generation != m.session.Generation() || (serve.stopping && !turn.fallback):
			m.abandonServeTurn(turn)
		case turn.interruptionRequested:
			next, cmd := m.settleServeTurn(turn, serveTurnResult{
				outcome:     outcomeCanceled,
				warningText: "canceled",
				statusState: programstatus.Idle,
			})
			m = next
			m.syncViewport()
			return m, cmd
		case turn.fallback:
			reason := turn.fallbackReason
			if reason == "" {
				reason = serveExitSummary(msg.res)
			}
			return m.handleServeFallbackDone(turn, reason, turn.fallbackDisable)
		case !turn.sent:
			return m.handleServeFallbackDone(turn, serveExitSummary(msg.res), true)
		default:
			next, cmd := m.settleServeTurn(turn, serveOwnerExitResult(turn, msg.res))
			m = next
			m.syncViewport()
			return m, cmd
		}
	}
	if !m.exiting() && !serve.stopping {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: serveOwnerExitText(msg.res)})
	}
	m.syncViewport()
	next, cmd := m.afterPresentationChange()
	return next, cmd
}

func (m Model) handleServeFallbackDone(turn *serveTurn, reason string, disable bool) (tea.Model, tea.Cmd) {
	m.logDebug("serve fallback after exit: " + reason)
	if disable {
		m.serveUnsupported = true
	}
	turn.settled = true
	if m.runOp.key == turn.key {
		m.runOp.cancelFn = nil
		m.runOp.settle(turn.key)
	}
	next, cmd := m.startRunCmd(turn.prompt, turn.opts, false)
	return next, cmd
}

func serveOwnerExitResult(turn *serveTurn, res cake.Result) serveTurnResult {
	if turn.interruptionRequested || turn.interrupted || res.Canceled {
		return serveTurnResult{outcome: outcomeCanceled, warningText: "canceled", statusState: programstatus.Idle}
	}
	if turn.errorText != "" {
		return serveTurnResult{
			outcome:       outcomeFailure,
			failureText:   turn.errorText,
			statusState:   programstatus.Error,
			statusMessage: "task failed",
		}
	}
	return serveTurnResult{
		outcome:       outcomeFailure,
		failureText:   "cake serve owner exited before completing the task: " + serveExitSummary(res),
		statusState:   programstatus.Error,
		statusMessage: "cake serve owner exited",
	}
}

func serveExitSummary(res cake.Result) string {
	switch {
	case res.Err != nil:
		if res.Stderr != "" {
			return fmt.Sprintf("%v (stderr: %s)", res.Err, firstLine(res.Stderr))
		}
		return res.Err.Error()
	case res.ExitCode != 0:
		if res.Stderr != "" {
			return fmt.Sprintf("exit status %d: %s", res.ExitCode, firstLine(res.Stderr))
		}
		return fmt.Sprintf("exit status %d", res.ExitCode)
	case res.Stderr != "":
		return firstLine(res.Stderr)
	default:
		return "owner exited"
	}
}

func serveOwnerExitText(res cake.Result) string {
	if res.Canceled {
		return "cake serve owner stopped"
	}
	return "cake serve owner exited unexpectedly: " + serveExitSummary(res)
}

func hasServeFeature(features []string, name string) bool {
	for _, feature := range features {
		if feature == name {
			return true
		}
	}
	return false
}

func sameDirectory(a, b string) bool {
	canonical := func(path string) string {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved
		}
		return filepath.Clean(path)
	}
	return canonical(a) == canonical(b)
}

func firstLine(text string) string {
	text = strings.TrimSpace(text)
	if line, _, ok := strings.Cut(text, "\n"); ok {
		return strings.TrimSpace(line)
	}
	return text
}
