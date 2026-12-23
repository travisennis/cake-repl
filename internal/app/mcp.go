package app

import (
	"fmt"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/travisennis/cake-repl/internal/cake"
	"github.com/travisennis/cake-repl/internal/programstatus"
	"github.com/travisennis/cake-repl/internal/ui"
)

const (
	mcpReconnectFeature = "mcp_reconnect"
	mcpStateDeferred    = "deferred"
	mcpStateReady       = "ready"
	mcpStateUnavailable = "unavailable"
)

var mcpServerNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

type mcpServerStatus struct {
	state  string
	reason string
	hint   string
}

func validMCPServerName(name string) bool {
	return mcpServerNamePattern.MatchString(name)
}

func compactMCPText(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func (m *Model) handleMCPServerStatus(serve *serveState, e cake.ServeMCPServerStatus) {
	if !serve.ready || serve.stopping || m.exiting() {
		m.logDebug("serve: ignoring MCP server status for an inactive owner")
		return
	}
	m.applyMCPStatus(serve, e.Server, e.State, e.Reason, e.Hint)
}

func (m *Model) handleMCPReconnectResult(serve *serveState, e cake.ServeMCPReconnectResult) {
	if !serve.ready || serve.stopping || m.exiting() {
		m.logDebug("serve: ignoring MCP reconnect result for an inactive owner")
		return
	}
	if e.Server == "" {
		m.logDebug("serve: MCP reconnect result without a server")
		if pending := serve.mcpPending; pending != "" {
			serve.mcpPending = ""
			m.removeMCPPendingNotice(serve)
			m.refreshMCPNotice(serve, pending)
		}
		return
	}
	pending := serve.mcpPending == e.Server
	if serve.mcpPending != "" && !pending {
		m.logDebug("serve: MCP reconnect result for unexpected server: " + compactMCPText(e.Server))
	}
	if pending {
		serve.mcpPending = ""
	}
	m.applyMCPStatus(serve, e.Server, e.State, e.Reason, e.Hint)
	if pending {
		m.finishMCPPendingNotice(serve, e.Server)
	}
}

func (m *Model) applyMCPStatus(serve *serveState, server, state, reason, hint string) {
	if server == "" {
		m.logDebug("serve: MCP status without a server")
		return
	}
	status := mcpServerStatus{
		state:  strings.TrimSpace(state),
		reason: strings.TrimSpace(reason),
		hint:   strings.TrimSpace(hint),
	}
	switch status.state {
	case mcpStateDeferred, mcpStateReady:
		m.storeMCPStatus(serve, server, status)
		m.removeMCPNotice(serve, server)
		m.logDebug(fmt.Sprintf("serve: MCP server %s is %s", compactMCPText(server), status.state))
	case mcpStateUnavailable:
		m.storeMCPStatus(serve, server, status)
		m.updateMCPNotice(serve, server, status)
		m.logDebug(fmt.Sprintf("serve: MCP server %s is unavailable (%s)", compactMCPText(server), compactMCPText(status.reason)))
	default:
		m.logDebug("serve: unknown MCP server state: " + compactMCPText(status.state))
	}
}

func (m *Model) storeMCPStatus(serve *serveState, server string, status mcpServerStatus) {
	if serve.mcpServers == nil {
		serve.mcpServers = make(map[string]mcpServerStatus)
	}
	serve.mcpServers[server] = status
}

func (m *Model) updateMCPNotice(serve *serveState, server string, status mcpServerStatus) {
	text := mcpUnavailableText(serve, server, status)
	if id, ok := serve.mcpNotices[server]; ok && id != 0 {
		if idx := m.itemIndexByID(uint64(id)); idx >= 0 {
			if m.timeline.items[idx].Text != text {
				m.timeline.items[idx].Text = text
				m.rerenderItem(idx)
			}
			return
		}
	}
	if serve.mcpNotices == nil {
		serve.mcpNotices = make(map[string]noticeID)
	}
	serve.mcpNotices[server] = m.appendNotice(ui.Item{Kind: ui.KindWarning, Text: text})
}

func (m *Model) removeMCPNotice(serve *serveState, server string) {
	id, ok := serve.mcpNotices[server]
	if !ok {
		return
	}
	delete(serve.mcpNotices, server)
	m.removeNotice(id)
}

func (m *Model) refreshMCPNotice(serve *serveState, server string) {
	status, ok := serve.mcpServers[server]
	if !ok || status.state != mcpStateUnavailable {
		m.removeMCPNotice(serve, server)
		return
	}
	m.updateMCPNotice(serve, server, status)
}

func (m *Model) startMCPPendingNotice(serve *serveState, server string) {
	if status, ok := serve.mcpServers[server]; ok && status.state == mcpStateUnavailable {
		m.updateMCPNotice(serve, server, status)
		return
	}
	serve.mcpPendingNote = m.appendNotice(ui.Item{
		Kind: ui.KindInfo,
		Text: fmt.Sprintf("reconnecting MCP server %q…", compactMCPText(server)),
	})
}

func (m *Model) finishMCPPendingNotice(serve *serveState, server string) {
	if serve.mcpPendingNote != 0 {
		m.removeNotice(serve.mcpPendingNote)
		serve.mcpPendingNote = 0
	}
	m.refreshMCPNotice(serve, server)
}

func (m *Model) removeMCPPendingNotice(serve *serveState) {
	if serve.mcpPendingNote == 0 {
		return
	}
	m.removeNotice(serve.mcpPendingNote)
	serve.mcpPendingNote = 0
}

func (m *Model) clearServeMCP(serve *serveState) {
	if serve == nil {
		return
	}
	removed := false
	for _, id := range serve.mcpNotices {
		if m.removeNotice(id) {
			removed = true
		}
	}
	if serve.mcpPendingNote != 0 {
		if m.removeNotice(serve.mcpPendingNote) {
			removed = true
		}
	}
	serve.mcpServers = nil
	serve.mcpNotices = nil
	serve.mcpPending = ""
	serve.mcpPendingNote = 0
	serve.mcpReconnect = false
	if removed {
		m.syncViewport()
	}
}

func mcpUnavailableText(serve *serveState, server string, status mcpServerStatus) string {
	name := compactMCPText(server)
	var b strings.Builder
	fmt.Fprintf(&b, "MCP server %q unavailable", name)
	if reason := compactMCPText(status.reason); reason != "" {
		fmt.Fprintf(&b, " (%s)", reason)
	}
	if hint := compactMCPText(status.hint); hint != "" {
		b.WriteString(" · " + hint)
	}
	switch {
	case serve.mcpPending == server:
		b.WriteString(" · reconnecting…")
	case serve.mcpReconnect && validMCPServerName(server):
		fmt.Fprintf(&b, " · /mcp reconnect %s", server)
	default:
		b.WriteString(" · repair the server externally and restart cake-repl")
	}
	return b.String()
}

func (m *Model) handleMCPReconnectError(serve *serveState, e cake.ServeError) {
	if pending := serve.mcpPending; pending != "" {
		serve.mcpPending = ""
		m.removeMCPPendingNotice(serve)
		m.refreshMCPNotice(serve, pending)
	}
	code := compactMCPText(e.Code)
	message := compactMCPText(e.Message)
	text := fmt.Sprintf("MCP reconnect rejected (%s)", code)
	if message != "" {
		text += ": " + message
	}
	m.appendItem(ui.Item{Kind: ui.KindWarning, Text: text})
}

func isMCPReconnectError(e cake.ServeError) bool {
	if e.RequestType == "mcp_reconnect" {
		return true
	}
	switch e.Code {
	case "unknown_mcp_server", "mcp_server_not_failed", "mcp_reconnect_busy":
		return true
	default:
		return false
	}
}

func (m Model) mcpReconnectUnavailableText() string {
	switch {
	case m.cfg.NoSession:
		return "MCP reconnect needs a live session owner; -no-session runs one-shot — repair the server externally and run again"
	case m.serveUnsupported:
		return "this cake build does not support live MCP reconnect — repair the server externally and restart cake-repl"
	default:
		return "no live session owner — submit a prompt first, or repair the server externally and restart"
	}
}

func (m Model) reconnectMCP(server string) (tea.Model, tea.Cmd) {
	if !validMCPServerName(server) {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "invalid MCP server name"})
		return m, nil
	}
	serve := m.serve
	if serve == nil {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: m.mcpReconnectUnavailableText()})
		return m, nil
	}
	if serve.stopping {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "the previous session owner is still stopping — wait for it to exit"})
		return m, nil
	}
	if !serve.ready {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "wait for the session owner to start first"})
		return m, nil
	}
	if !serve.mcpReconnect {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: "this cake owner does not support MCP reconnect — repair the server externally and restart cake-repl"})
		return m, nil
	}
	if serve.mcpPending != "" {
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: fmt.Sprintf("an MCP reconnect is already in progress for %q", compactMCPText(serve.mcpPending))})
		return m, nil
	}
	if err := serve.client.MCPReconnect(server); err != nil {
		text := "cake serve: sending mcp_reconnect: " + err.Error()
		m.stopServeOwner()
		if turn := serve.turn; turn != nil && !turn.settled {
			if turn.interruptionRequested || m.runOp.draining() {
				next, cmd := m.settleServeTurn(turn, serveTurnResult{
					outcome:     outcomeCanceled,
					warningText: "canceled",
					failureText: text,
					statusState: programstatus.Idle,
				})
				return next, cmd
			}
			next, cmd := m.settleServeTurn(turn, serveTurnResult{
				outcome:       outcomeFailure,
				failureText:   text + "; active task stopped",
				statusState:   programstatus.Error,
				statusMessage: "cake serve reconnect failed",
			})
			return next, cmd
		}
		m.appendItem(ui.Item{Kind: ui.KindError, Text: text})
		return m, nil
	}
	serve.mcpPending = server
	m.startMCPPendingNotice(serve, server)
	return m, nil
}
