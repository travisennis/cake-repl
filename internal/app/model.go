package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/travisennis/cake-repl/internal/cake"
	"github.com/travisennis/cake-repl/internal/childproc"
	"github.com/travisennis/cake-repl/internal/programstatus"
	"github.com/travisennis/cake-repl/internal/ui"
)

type Config struct {
	CakeBin               string
	Cwd                   string
	RestoreCwd            bool
	Explicit              map[string]bool
	ReloadProjectHelpers  func(cwd string) (ProjectHelpers, error)
	Model                 string
	Profile               string
	Tools                 string
	NoTools               bool
	AddDirs               []string
	ToolboxDirs           []string
	Sandbox               string
	NoSkills              bool
	Skills                string
	SystemPrompt          string
	Fork                  bool
	ForkID                string
	HydrateID             string
	HydrateFork           bool
	InitialPrompt         string
	NoSession             bool
	InitialMode           cake.RunMode
	ResumeID              string
	StartupPicker         bool
	DebugLog              io.Writer
	Runs                  *cake.Registry
	Children              *childproc.Registry
	ProgramStatus         *programstatus.Emitter
	HistoryFile           string
	OutputLimit           int
	MaxTimelineItems      int
	ToolColor             bool
	Theme                 ThemeMode
	ColorProfile          colorprofile.Profile
	Appearance            ui.Appearance
	Background            *ui.RGB
	ResolveAppearance     func(ThemeMode) (ui.Appearance, *ui.RGB)
	NativeBackgroundQuery bool
	TerminalNotifications *TerminalNotifications
	Inline                bool
	Suggestions           SuggestionConfig
	Watch                 WatchConfig
}

type turnSelection struct {
	Model           string
	Profile         string
	ModelExplicit   bool
	ProfileExplicit bool
	ModelChanged    bool
	ProfileChanged  bool
}

type TurnSelection struct {
	Model          string
	Profile        string
	ModelChanged   bool
	ProfileChanged bool
}

type ProjectHelpers struct {
	SuggestionsEnabled bool
	WatchEnabled       bool
}

type SuggestionConfig struct {
	Enabled         bool
	Bin             string
	Model           string
	Profile         string
	ReasoningEffort string
}

type WatchConfig struct {
	Enabled  bool
	Interval time.Duration
	Sources  []WatchSource
}

type WatchSource struct {
	Name    string
	Path    string
	Pattern string
	Prompt  string
}

const (
	minInputHeight         = 1
	maxInputHeight         = 8
	composerVerticalChrome = 2
	statusHeight           = 1
	maxHistoryEntries      = 1000
	jsonlPrefix            = "\x02"
	maxHistoryRecordBytes  = 1 << 20
	maxComposerLines       = 1000
	maxComposerBytes       = 1 << 20

	defaultInputPlaceholder = "Type a prompt…"

	inlineViewportMax  = 12
	frameSafetyColumns = 2
)

type Model struct {
	cfg   Config
	theme ui.Theme
	keys  keyMap

	themeMode            ThemeMode
	themeBackground      *ui.RGB
	themeSeq             uint64
	themeQuerySeq        uint64
	themePendingMode     ThemeMode
	themePendingNotify   bool
	themeNotifyState     terminalNotifyState
	themeForced          bool
	themeRefreshQueued   bool
	themeAutoAfterForced bool

	width  int
	height int
	ready  bool

	input                   textarea.Model
	viewport                viewport.Model
	composerScroll          int
	composerCursor          int
	timeline                timeline
	timelineOffset          int
	timelineFollowBottom    bool
	noticeSeq               uint64
	streamingAssistantID    uint64
	streamingAssistantText  []byte
	streamingAssistantDirty bool
	spin                    spinner.Model

	runOp  pendingOperation
	run    *cake.Run
	runSeq uint64

	serve            *serveState
	serveSeq         uint64
	serveUnsupported bool

	runPrompt  string
	runStarted time.Time
	thinking   bool

	replay        replayState
	trustDeferred bool

	sawComplete   bool
	runOutcome    outcome
	runGeneration sessionGeneration
	status        programStatusState

	exitPhase  phase
	native     nativeCompactionState
	suggestion suggestionState
	goal       goalState
	watch      watchState

	session        sessionState
	turn           turnSelection
	history        promptHistory
	pendingCalls   map[string]*ui.ToolBlock
	toolOutputMode ui.ToolOutputMode

	gitSeq     uint64
	gitCheck   gitCheckState
	gitConfirm gitConfirmState
	gitSwitch  gitSwitchState

	completionPrefix  string
	completionMatches []string
	completionIdx     int

	browser     sessionBrowser
	sessionList list.Model

	startupCmd    tea.Cmd
	pendingPrompt string

	sessionListSeq    uint64
	sessionListReq    uint64
	sessionListCancel context.CancelFunc
	sessionListDone   map[uint64]chan struct{}

	titleSeq uint64
	title    sessionTitleState
}

func New(cfg Config) Model {
	th := newModelTheme(cfg.ToolColor, cfg.Appearance, cfg.Background, cfg.ColorProfile)

	input := textarea.New()
	input.SetPromptFunc(2, func(info textarea.PromptInfo) string {
		if info.LineNumber == 0 {
			return "› "
		}
		return "  "
	})
	input.Placeholder = defaultInputPlaceholder
	applyComposerTheme(&input, th)
	input.ShowLineNumbers = false
	input.CharLimit = 0
	input.MaxHeight = maxComposerLines
	input.SetHeight(minInputHeight)
	input.Focus()

	spin := spinner.New()
	spin.Spinner = spinner.MiniDot

	themeMode := cfg.Theme
	if themeMode == "" {
		themeMode = ThemeAuto
	}
	themeNotifyState := terminalNotifyIdle
	if themeMode == ThemeAuto && cfg.NativeBackgroundQuery && cfg.TerminalNotifications != nil {
		themeNotifyState = terminalNotifyChecking
	}

	m := Model{
		cfg:                  cfg,
		timelineFollowBottom: true,
		theme:                th,
		themeMode:            themeMode,
		themeBackground:      cloneRGB(cfg.Background),
		themeNotifyState:     themeNotifyState,
		themeForced:          themeMode == ThemeLight || themeMode == ThemeDark,
		keys:                 defaultKeyMap(),
		input:                input,
		spin:                 spin,
		sessionList:          newSessionList(th.Appearance),
		sessionListDone:      map[uint64]chan struct{}{},
		pendingCalls:         map[string]*ui.ToolBlock{},
		toolOutputMode:       ui.ToolOutputIntent,
		session:              newSessionState(cfg.InitialMode, cfg.ResumeID),
		status:               initialProgramStatusState(),
		turn: turnSelection{
			Model:           cfg.Model,
			Profile:         cfg.Profile,
			ModelExplicit:   cfg.Explicit["model"] && cfg.Model != "",
			ProfileExplicit: cfg.Explicit["profile"] && cfg.Profile != "",
		},
		watch:         newWatchState(cfg.Watch),
		trustDeferred: cfg.RestoreCwd,
		pendingPrompt: cfg.InitialPrompt,
	}
	m.watch.prime(m.watchSessionID(), m.cfg.Cwd)
	if m.watchEnabled() {
		m.watch.tickArmed = true
	}
	if cfg.HydrateID != "" {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		m.replay.begin(ctx, m.session.Generation(), cfg.HydrateID, cfg.HydrateFork, cancel, done)
		m.trackChild("replay", cancel, done)
	}
	m.appendItem(ui.Item{Kind: ui.KindInfo, Text: "cake-repl — /help for commands"})

	if cfg.StartupPicker {
		m, m.startupCmd = m.openSessionBrowser()
	}

	if cfg.HistoryFile != "" {
		m.loadHistory(cfg.HistoryFile)
	}

	if !cfg.RestoreCwd {
		if cmd := m.syncSessionTitle(false); cmd != nil {
			m.startupCmd = tea.Batch(m.startupCmd, cmd)
		}
	}

	return m
}

func (m *Model) loadHistory(path string) {
	f, err := os.Open(path) //nolint:gosec // user-provided path from -history-file
	if err != nil {
		return
	}
	defer f.Close() //nolint:errcheck // best-effort on close

	entries, skipped, malformed, err := readHistory(f)

	if err == nil && len(entries) > maxHistoryEntries {
		entries = entries[len(entries)-maxHistoryEntries:]
		var b strings.Builder
		for _, e := range entries {
			b.WriteString(encodeHistoryEntry(e))
		}
		_ = os.WriteFile(path, []byte(b.String()), 0o600)
	}

	m.history.entries = entries
	m.history.idx = len(entries)

	if skipped > 0 {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: historySkipWarning(skipped)})
	}
	if malformed > 0 {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: historyMalformedWarning(malformed)})
	}
	if err != nil {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: historyReadWarning})
	}
}

func readHistory(r io.Reader) (entries []string, skipped, malformed int, err error) {
	br := bufio.NewReaderSize(r, maxHistoryRecordBytes)
	for {
		line, rerr := br.ReadSlice('\n')
		if errors.Is(rerr, bufio.ErrBufferFull) {
			skipped++
			for errors.Is(rerr, bufio.ErrBufferFull) {
				_, rerr = br.ReadSlice('\n')
			}
			if rerr != nil && !errors.Is(rerr, io.EOF) {
				return entries, skipped, malformed, rerr
			}
			if errors.Is(rerr, io.EOF) {
				return entries, skipped, malformed, nil
			}
			continue
		}
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return entries, skipped, malformed, rerr
		}
		if s := trimHistoryLine(line); s != "" {
			if strings.HasPrefix(s, jsonlPrefix) {
				var v *string
				if json.Unmarshal([]byte(s[len(jsonlPrefix):]), &v) == nil && v != nil {
					entries = append(entries, *v)
				} else {
					malformed++
				}
			} else {
				entries = append(entries, s)
			}
		}
		if errors.Is(rerr, io.EOF) {
			return entries, skipped, malformed, nil
		}
	}
}

func trimHistoryLine(line []byte) string {
	s := strings.TrimSuffix(string(line), "\n")
	return strings.TrimSuffix(s, "\r")
}

func historySkipWarning(n int) string {
	return fmt.Sprintf("skipped %d oversized history record(s) (over %d MiB)", n, maxHistoryRecordBytes>>20)
}

func historyMalformedWarning(n int) string {
	return fmt.Sprintf("skipped %d malformed history record(s)", n)
}

const historyReadWarning = "prompt history could not be read completely"

func historyTooLargeWarning() string {
	return fmt.Sprintf("prompt too large to save to history (over %d MiB)", maxHistoryRecordBytes>>20)
}

func encodeHistoryEntry(text string) string {
	j, _ := json.Marshal(text)
	return jsonlPrefix + string(j) + "\n"
}

func (m Model) CancelRunning() error {
	if m.cfg.Children != nil {
		return m.cfg.Children.Shutdown(ChildTeardownTimeout)
	}
	return m.cancelRunning(ChildTeardownTimeout)
}

func (m *Model) cancelReplay() {
	m.replay.cancel()
}

func (m *Model) cancelRun() tea.Cmd {
	active := m.runOp.active()
	m.runOp.cancel()
	if !active {
		return nil
	}
	return m.reportProgramStatus(programstatus.Idle, "")
}

func (m Model) SessionData() (sessionID, cwd string) {
	if m.session.SessionID != "" {
		return m.session.SessionID, m.cfg.Cwd
	}
	if m.session.ResumeID != "" {
		return m.session.ResumeID, m.cfg.Cwd
	}
	return "", m.cfg.Cwd
}

func (m Model) TurnSelection() TurnSelection {
	return TurnSelection{
		Model:          m.turn.Model,
		Profile:        m.turn.Profile,
		ModelChanged:   m.turn.ModelChanged,
		ProfileChanged: m.turn.ProfileChanged,
	}
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		textarea.Blink,
		m.initialProgramStatusCmd(),
	}
	if m.themeNotifyState == terminalNotifyChecking {
		cmds = append(cmds, tea.Raw(ansi.RequestModeLightDark))
	}
	if !m.trustDeferred {
		if cmd := startTrustProbeCmd(m.cfg); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if m.startupCmd != nil {
		cmds = append(cmds, m.startupCmd)
	}
	if m.watchEnabled() {
		cmds = append(cmds, watchTickCmd(m.cfg.Watch.Interval))
	}
	if m.replay.phase() == replayLoading {
		cmds = append(cmds, startReplayCmd(m.cfg, m.replay.op.key, m.replay.ctx, m.replay.done))
	}
	return tea.Batch(cmds...)
}

func windowTitle(cwd, sessionTitle, marker string) string {
	title := "cake: " + titleLine(homeRelativePath(cwd))
	if sanitized := titleLine(sessionTitle); sanitized != "" {
		title = sanitized + " | cake"
	}
	if marker != "" {
		title = marker + " " + title
	}
	return title
}

func titleLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return ' '
		}
		return r
	}, ui.Sanitize(s))
	return strings.TrimSpace(s)
}

func homeRelativePath(path string) string {
	if path == "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	home = filepath.Clean(home)
	if filepath.Dir(home) == home {
		return path
	}
	rel, err := filepath.Rel(home, filepath.Clean(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	if rel == "." {
		return "~"
	}
	return filepath.Join("~", rel)
}

func IdleTitleSequence(cwd string) string {
	return ansi.SetWindowTitle(windowTitle(cwd, "", ""))
}

func (m Model) IdleTitleSequence() string {
	return ansi.SetWindowTitle(windowTitle(m.cfg.Cwd, m.title.value, ""))
}

func (m *Model) renderTimelineItem(it ui.Item, width int) string {
	return ui.RenderItem(m.theme, it, width, m.cfg.OutputLimit, m.toolOutputMode)
}

func (m *Model) appendItem(it ui.Item) {
	if m.timeline.append(it, m.cfg.MaxTimelineItems, m.renderTimelineItem) > 0 {
		m.dropDetachedPendingCalls()
	}
}

func (m *Model) nextTimelineID() uint64 {
	m.noticeSeq++
	return m.noticeSeq
}

func (m *Model) itemIndexByID(id uint64) int {
	if id == 0 {
		return -1
	}
	for i := len(m.timeline.items) - 1; i >= 0; i-- {
		if m.timeline.items[i].ID == id {
			return i
		}
	}
	return -1
}

func (m *Model) assistantItemIndexByProviderID(id string) int {
	if id == "" {
		return -1
	}
	for i := len(m.timeline.items) - 1; i >= 0; i-- {
		it := m.timeline.items[i]
		if it.Kind == ui.KindAssistant && it.ProviderID == id {
			return i
		}
	}
	return -1
}

func (m *Model) resetAssistantStream() {
	m.streamingAssistantID = 0
	m.streamingAssistantText = nil
	m.streamingAssistantDirty = false
}

func (m *Model) flushAssistantStream() {
	if !m.streamingAssistantDirty {
		return
	}
	m.streamingAssistantDirty = false
	idx := m.itemIndexByID(m.streamingAssistantID)
	if idx < 0 || m.timeline.items[idx].Kind != ui.KindAssistant {
		m.resetAssistantStream()
		return
	}
	m.timeline.items[idx].Text = string(m.streamingAssistantText)
	m.rerenderItem(idx)
}

func (m *Model) endAssistantStream() {
	m.flushAssistantStream()
	m.streamingAssistantID = 0
	m.streamingAssistantText = nil
	m.streamingAssistantDirty = false
}

func (m *Model) appendAssistantDelta(id, delta string) {
	if delta == "" {
		return
	}
	idx := m.assistantItemIndexByProviderID(id)
	if idx < 0 {
		active := m.itemIndexByID(m.streamingAssistantID)
		if active >= 0 {
			it := m.timeline.items[active]
			if id == "" || it.ProviderID == "" || it.ProviderID == id {
				idx = active
			}
		}
	}
	if idx < 0 {
		if m.streamingAssistantDirty {
			m.flushAssistantStream()
		}
		itemID := m.nextTimelineID()
		m.streamingAssistantID = itemID
		m.streamingAssistantText = append(m.streamingAssistantText[:0], delta...)
		m.streamingAssistantDirty = false
		m.appendItem(ui.Item{ID: itemID, Kind: ui.KindAssistant, Text: string(m.streamingAssistantText), ProviderID: id})
		return
	}
	it := &m.timeline.items[idx]
	if m.streamingAssistantID != it.ID {
		if m.streamingAssistantDirty {
			m.flushAssistantStream()
		}
		m.streamingAssistantText = append(m.streamingAssistantText[:0], it.Text...)
		m.streamingAssistantID = it.ID
	}
	m.streamingAssistantText = append(m.streamingAssistantText, delta...)
	m.streamingAssistantDirty = true
	if it.ProviderID == "" {
		it.ProviderID = id
	}
}

func (m *Model) finishAssistantStream(id, content string) bool {
	idx := m.assistantItemIndexByProviderID(id)
	if idx < 0 {
		idx = m.itemIndexByID(m.streamingAssistantID)
	}
	if idx < 0 {
		return false
	}
	itemID := m.timeline.items[idx].ID
	if strings.TrimSpace(content) == "" {
		m.removeItemAt(idx)
	} else {
		it := &m.timeline.items[idx]
		it.Text = content
		if id != "" {
			it.ProviderID = id
		}
		m.rerenderItem(idx)
	}
	if m.streamingAssistantID == itemID {
		m.resetAssistantStream()
	}
	return true
}

func (m *Model) abortAssistantStream(id string) {
	idx := m.assistantItemIndexByProviderID(id)
	if idx < 0 {
		idx = m.itemIndexByID(m.streamingAssistantID)
	}
	if idx < 0 {
		m.resetAssistantStream()
		return
	}
	itemID := m.timeline.items[idx].ID
	m.removeItemAt(idx)
	if m.streamingAssistantID == itemID {
		m.resetAssistantStream()
	}
}

func (m *Model) firstPendingToolIdx() int {
	i := len(m.timeline.items) - 1
	for i >= 0 && m.timeline.items[i].Kind == ui.KindTool && m.timeline.items[i].Tool != nil && !m.timeline.items[i].Tool.Done {
		i--
	}
	i++
	if i < len(m.timeline.items) {
		return i
	}
	return -1
}

func (m Model) lastAssistantMarkdown() (text string, ok bool) {
	for i := len(m.timeline.items) - 1; i >= 0; i-- {
		it := m.timeline.items[i]
		if it.Kind == ui.KindAssistant && strings.TrimSpace(it.Text) != "" {
			return it.Text, true
		}
	}
	return "", false
}

func (m *Model) removeItemAt(idx int) {
	if m.timeline.remove(idx) {
		m.dropDetachedPendingCalls()
	}
}

func (m *Model) insertItemAt(idx int, it ui.Item) {
	if m.timeline.insert(idx, it, m.cfg.MaxTimelineItems, m.renderTimelineItem) > 0 {
		m.dropDetachedPendingCalls()
	}
}

func (m *Model) toolIndex(tool *ui.ToolBlock) int {
	if tool == nil {
		return -1
	}
	for i := range m.timeline.items {
		if m.timeline.items[i].Tool == tool {
			return i
		}
	}
	return -1
}

func (m *Model) pendingTool(callID string) (tool *ui.ToolBlock, idx int, ok bool) {
	tool, ok = m.pendingCalls[callID]
	if !ok {
		return nil, -1, false
	}
	if idx = m.toolIndex(tool); idx >= 0 {
		return tool, idx, true
	}
	delete(m.pendingCalls, callID)
	return nil, -1, false
}

func (m *Model) dropDetachedPendingCalls() {
	if len(m.pendingCalls) == 0 {
		return
	}
	attached := make(map[*ui.ToolBlock]struct{}, len(m.timeline.items))
	for i := range m.timeline.items {
		if tool := m.timeline.items[i].Tool; tool != nil {
			attached[tool] = struct{}{}
		}
	}
	for callID, tool := range m.pendingCalls {
		if _, ok := attached[tool]; !ok {
			delete(m.pendingCalls, callID)
		}
	}
}

func (m *Model) rerenderItem(idx int) {
	m.timeline.rerender(idx, m.renderTimelineItem)
}

func (m *Model) rerenderToolItems() {
	m.timeline.rerenderTools(m.renderTimelineItem)
}

func (m *Model) syncViewport() {
	m.flushAssistantStream()
	if !m.timeline.takeDirty() {
		return
	}
	m.syncTimelineWindow()
}

func (m *Model) syncTimelineWindow() {
	if !m.ready {
		return
	}
	height := m.viewport.Height()
	maxOffset := max(0, m.timeline.totalLines()-height)
	if m.timelineFollowBottom {
		m.timelineOffset = maxOffset
	} else {
		m.timelineOffset = max(0, min(m.timelineOffset, maxOffset))
	}
	m.timelineFollowBottom = m.timelineOffset >= maxOffset
	m.viewport.SetContentLines(m.timeline.window(m.timelineOffset, height))
	m.viewport.SetYOffset(0)
}

func (m *Model) scrollTimeline(delta int) {
	if !m.ready {
		return
	}
	height := m.viewport.Height()
	maxOffset := max(0, m.timeline.totalLines()-height)
	m.timelineOffset = max(0, min(m.timelineOffset+delta, maxOffset))
	m.timelineFollowBottom = m.timelineOffset >= maxOffset
	m.viewport.SetContentLines(m.timeline.window(m.timelineOffset, height))
	m.viewport.SetYOffset(0)
}

func (m *Model) layout() {
	if m.width <= 0 || m.height <= 0 {
		return
	}
	frameWidth := m.frameWidth()
	m.input.SetWidth(frameWidth)
	m.resizeComposer()
	inputHeight := m.composerHeight()

	vpHeight := m.height - inputHeight - composerVerticalChrome - statusHeight
	if m.cfg.Inline {
		vpHeight = inlineViewportHeight(m.height, inputHeight)
	}
	if vpHeight < 1 {
		vpHeight = 1
	}
	m.resizeSessionList(vpHeight)
	if !m.ready {
		m.viewport = viewport.New(viewport.WithWidth(frameWidth), viewport.WithHeight(vpHeight))
		m.ready = true
		m.timeline.resize(frameWidth, m.renderTimelineItem)
		m.timelineOffset = 0
		m.timelineFollowBottom = true
		m.syncTimelineWindow()
		return
	}

	oldHeight := m.viewport.Height()
	oldLines := m.timeline.totalLines()
	m.viewport.SetHeight(vpHeight)
	if m.viewport.Width() != frameWidth {
		m.viewport.SetWidth(frameWidth)
		m.timelineFollowBottom = m.timelineOffset >= max(0, oldLines-oldHeight)
		m.timeline.resize(frameWidth, m.renderTimelineItem)
		m.syncTimelineWindow()
		return
	}
	if oldHeight != vpHeight {
		m.syncTimelineWindow()
	}
}

func (m Model) frameWidth() int {
	w := m.width - frameSafetyColumns
	if w < 1 {
		return 1
	}
	return w
}

func inputHeightFor(n int) int {
	if n < minInputHeight {
		return minInputHeight
	}
	if n > maxInputHeight {
		return maxInputHeight
	}
	return n
}

func inlineViewportHeight(height, inputHeight int) int {
	vp := height - inputHeight - composerVerticalChrome - statusHeight
	if vp > inlineViewportMax {
		vp = inlineViewportMax
	}
	if half := height/2 - inputHeight - composerVerticalChrome - statusHeight; vp > half {
		vp = half
	}
	if vp < 1 {
		vp = 1
	}
	return vp
}

func (m Model) ComposerRows() int {
	if !m.ready {
		return 0
	}
	return m.composerHeight() + composerVerticalChrome
}
