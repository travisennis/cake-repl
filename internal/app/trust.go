package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/travisennis/cake-repl/internal/cake"
	"github.com/travisennis/cake-repl/internal/ui"
)

const trustProbeTimeout = 10 * time.Second

type trustStatusMsg struct {
	status cake.TrustStatus
	err    error
}

func projectTrustOverridden() bool {
	return os.Getenv("CAKE_TRUST_PROJECT") == "1" ||
		os.Getenv("CAKE_PROJECT_CONFIG") == "off"
}

func (m *Model) startDeferredTrustProbe() tea.Cmd {
	if !m.trustDeferred {
		return nil
	}
	m.trustDeferred = false
	return startTrustProbeCmd(m.cfg)
}

func startTrustProbeCmd(cfg Config) tea.Cmd {
	if cfg.CakeBin == "" || projectTrustOverridden() {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), trustProbeTimeout)
		defer cancel()
		done := make(chan struct{})
		if cfg.Children != nil {
			cfg.Children.Register("trust status", cancel, done)
		}
		defer close(done)
		status, err := cake.ReadTrustStatus(ctx, cake.TrustOptions{
			Bin:      cfg.CakeBin,
			Cwd:      cfg.Cwd,
			DebugLog: cfg.DebugLog,
		})
		return trustStatusMsg{status: status, err: err}
	}
}

func (m *Model) handleTrustStatus(msg trustStatusMsg) {
	if msg.err != nil {
		m.logDebug("trust status probe: " + msg.err.Error())
		return
	}
	if !msg.status.NeedsAttention() {
		return
	}
	m.appendItem(ui.Item{Kind: ui.KindWarning, Text: trustWarning(msg.status)})
}

func trustWarning(status cake.TrustStatus) string {
	root := status.ProjectRoot
	if root == "" {
		root = "this project"
	}
	switch status.State {
	case cake.TrustStateUntrusted:
		return fmt.Sprintf(
			"project configuration is untrusted: %s. Run cake trust in %s before prompting; prompts exit 3 until it is trusted.",
			trustAuthoritySummary(status), root,
		)
	case cake.TrustStateChanged:
		return fmt.Sprintf(
			"project configuration changed since it was trusted: %s. Run cake trust in %s to review and trust the new snapshot; prompts exit 3 until then.",
			trustChangeSummary(status), root,
		)
	case cake.TrustStateInvalid:
		reason := strings.TrimSpace(status.InvalidReason)
		if reason == "" {
			reason = "the trust record cannot be used"
		}
		return fmt.Sprintf(
			"project configuration trust is invalid for %s: %s. Run cake trust in %s to review and replace the record; prompts exit 3 until it is trusted.",
			trustAuthoritySummary(status), reason, root,
		)
	default:
		return fmt.Sprintf(
			"project configuration trust state is %q: %s. Run cake trust --status in %s.",
			string(status.State), trustAuthoritySummary(status), root,
		)
	}
}

func trustAuthoritySummary(status cake.TrustStatus) string {
	paths := make([]string, 0, len(status.Authority))
	keys := make(map[string][]string, len(status.Authority))
	seenKeys := make(map[string]map[string]bool, len(status.Authority))
	for _, source := range status.Authority {
		if strings.TrimSpace(source.Path) == "" {
			continue
		}
		if _, seen := seenKeys[source.Path]; !seen {
			paths = append(paths, source.Path)
			seenKeys[source.Path] = make(map[string]bool, len(source.Keys))
		}
		for _, key := range source.Keys {
			if strings.TrimSpace(key) == "" || seenKeys[source.Path][key] {
				continue
			}
			seenKeys[source.Path][key] = true
			keys[source.Path] = append(keys[source.Path], key)
		}
	}
	if len(paths) == 0 {
		return "authority-bearing project configuration"
	}
	details := make([]string, 0, min(len(paths), 2))
	for _, path := range paths[:min(len(paths), 2)] {
		detail := path
		if len(keys[path]) > 0 {
			detail += ": " + strings.Join(keys[path], ", ")
		}
		details = append(details, detail)
	}
	suffix := ""
	if len(paths) > len(details) {
		suffix = fmt.Sprintf(", … and %d more", len(paths)-len(details))
	}
	return fmt.Sprintf("%d authority-bearing file%s (%s%s)",
		len(paths), plural(len(paths)), strings.Join(details, ", "), suffix)
}

type trustChangeGroup struct {
	path    string
	changes []string
	seen    map[string]bool
}

func trustChangeSummary(status cake.TrustStatus) string {
	groups := make([]trustChangeGroup, 0, len(status.Changes))
	index := make(map[string]int, len(status.Changes))
	for _, change := range status.Changes {
		if strings.TrimSpace(change.Path) == "" {
			continue
		}
		idx, ok := index[change.Path]
		if !ok {
			idx = len(groups)
			index[change.Path] = idx
			groups = append(groups, trustChangeGroup{path: change.Path, seen: map[string]bool{}})
		}
		detail := change.Change
		if strings.TrimSpace(detail) == "" {
			detail = ""
		}
		if detail == "" || groups[idx].seen[detail] {
			continue
		}
		groups[idx].seen[detail] = true
		groups[idx].changes = append(groups[idx].changes, detail)
	}
	if len(groups) == 0 {
		return trustAuthoritySummary(status)
	}
	details := make([]string, 0, min(len(groups), 2))
	for _, group := range groups[:min(len(groups), 2)] {
		detail := group.path
		if len(group.changes) > 0 {
			detail += ": " + strings.Join(group.changes, ", ")
		}
		details = append(details, detail)
	}
	suffix := ""
	if len(groups) > len(details) {
		suffix = fmt.Sprintf(", … and %d more", len(groups)-len(details))
	}
	return fmt.Sprintf("%d changed file%s (%s%s)",
		len(groups), plural(len(groups)), strings.Join(details, ", "), suffix)
}
