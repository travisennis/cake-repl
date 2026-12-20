package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/travisennis/cake-repl/internal/cake"
	"github.com/travisennis/cake-repl/internal/ui"
)

type nativeCompactionState struct {
	pending bool
	notice  noticeID

	started          time.Time
	trigger          string
	cause            string
	strategy         string
	strategyFallback bool

	checkpointSeen bool
	before         int
	after          int
	retained       int
	window         int
}

func (s *nativeCompactionState) reset() {
	*s = nativeCompactionState{}
}

func (m *Model) nativeCompactionStart(e cake.CompactionStart) {
	if m.native.pending {
		m.settleNativeCompaction("context compaction interrupted")
	}
	m.native = nativeCompactionState{
		window:           e.ContextWindow,
		started:          time.Now(),
		trigger:          e.Trigger,
		cause:            e.Cause,
		strategy:         e.Strategy,
		strategyFallback: e.StrategyFallback,
	}
	m.logDebug(fmt.Sprintf("compaction start: checkpoint=%s trigger=%s cause=%s strategy=%s fallback=%v before=%d after_estimate=%d reduction_estimate=%d target=%d window=%d instruction_version=%d",
		e.CheckpointID, e.Trigger, e.Cause, e.Strategy, e.StrategyFallback, e.EstimatedBeforeTokens, e.EstimatedAfterTokens, e.EstimatedReductionTokens, e.SummaryTargetTokens, e.ContextWindow, e.SummaryInstructionVersion))
	text := "context compaction started"
	var details []string
	if trigger := strings.TrimSpace(e.Trigger); trigger != "" {
		details = append(details, trigger)
	}
	if e.EstimatedBeforeTokens > 0 {
		details = append(details, "~"+ui.CompactTokens(e.EstimatedBeforeTokens)+" before")
	}
	if len(details) > 0 {
		text += " · " + strings.Join(details, ", ")
	}
	m.native.notice = m.appendNotice(ui.Item{Kind: ui.KindInfo, Text: text})
	m.native.pending = true
}

func (m *Model) nativeCompactionCheckpoint(e cake.Compaction) {
	m.native.checkpointSeen = true
	m.native.before = e.EstimatedInput.BeforeTokens
	m.native.after = e.EstimatedInput.AfterTokens
	m.native.retained = e.RetainedCount
	m.logCompactionDiagnostics("compaction checkpoint", e)
	if m.native.pending {
		return
	}
	m.session.OnCompactionEstimate(e.EstimatedInput.AfterTokens, 0)
	m.appendItem(ui.Item{
		Kind: ui.KindInfo,
		Text: withElapsed(compactionMarker(e.EstimatedInput.BeforeTokens, e.EstimatedInput.AfterTokens, e.RetainedCount), e.SummaryTimeMS),
	})
}

func (m *Model) logCompactionDiagnostics(label string, e cake.Compaction) {
	usage := "none"
	if e.SummaryUsage != nil {
		usage = fmt.Sprintf("input=%d cached=%d output=%d reasoning=%d visible=%d total=%d cached_reported=%s reasoning_reported=%s",
			e.SummaryUsage.InputTokens, e.SummaryUsage.CachedTokens, e.SummaryUsage.OutputTokens, e.SummaryUsage.ReasoningTokens, e.SummaryUsage.SummaryVisibleTokens, e.SummaryUsage.TotalTokens, boolPointerText(e.SummaryUsage.CachedTokensReported), boolPointerText(e.SummaryUsage.ReasoningTokensReported))
	}
	m.logDebug(fmt.Sprintf("%s: checkpoint=%s trigger=%s cause=%s strategy=%s fallback=%v before=%d after=%d retained=%d target=%d estimated_summary=%d summary_time_ms=%d summary_usage={%s} model=%s/%s instruction_version=%d",
		label, e.CheckpointID, e.Trigger, e.Cause, e.Strategy, e.StrategyFallback, e.EstimatedInput.BeforeTokens, e.EstimatedInput.AfterTokens, e.RetainedCount, e.SummaryTargetTokens, e.EstimatedSummaryTokens, e.SummaryTimeMS, usage, e.Model.Model, e.Model.ModelConfig, e.SummaryInstructionVersion))
}

func boolPointerText(value *bool) string {
	if value == nil {
		return "absent"
	}
	if *value {
		return "true"
	}
	return "false"
}

func (m *Model) nativeCompactionEnd(e cake.CompactionEnd) {
	before := e.EstimatedBeforeTokens
	if before <= 0 {
		before = m.native.before
	}
	after := e.EstimatedAfterTokens
	if after <= 0 {
		after = m.native.after
	}
	retained := e.RetainedCount
	if retained <= 0 {
		retained = m.native.retained
	}
	elapsedMS := e.ElapsedMS
	if elapsedMS <= 0 && m.native.pending && !m.native.started.IsZero() {
		if elapsed := time.Since(m.native.started).Milliseconds(); elapsed > 0 {
			elapsedMS = elapsed
		}
	}
	strategy := firstNonEmpty(e.Strategy, m.native.strategy)
	cause := firstNonEmpty(e.Cause, m.native.cause)
	trigger := firstNonEmpty(e.Trigger, m.native.trigger)
	fallback := e.StrategyFallback || m.native.strategyFallback
	m.logDebug(fmt.Sprintf("compaction end: checkpoint=%s status=%s trigger=%s cause=%s strategy=%s fallback=%v basis=%s before=%d after=%d reduction=%d retired=%d retained=%d target=%d estimated_summary=%d elapsed_ms=%d failure_class=%s reason=%q",
		e.CheckpointID, e.Status, trigger, cause, strategy, fallback, e.Basis, before, after, e.EstimatedReductionTokens, e.RetiredCount, retained, e.SummaryTargetTokens, e.EstimatedSummaryTokens, elapsedMS, e.FailureClass, e.Reason))

	switch e.Status {
	case cake.CompactionStatusCommitted:
		pending := m.native.pending
		checkpointSeen := m.native.checkpointSeen
		m.removeNativeNotice()
		if pending || !checkpointSeen {
			m.appendItem(ui.Item{Kind: ui.KindInfo, Text: withElapsed(compactionMarker(before, after, retained), elapsedMS)})
		}
		m.session.OnCompactionEstimate(after, m.native.window)

	case cake.CompactionStatusNoOp, cake.CompactionStatusNoFit:
		m.removeNativeNotice()
		m.appendItem(ui.Item{
			Kind: ui.KindInfo,
			Text: withElapsed(compactionSkippedText(e.Reason, m.cfg.OutputLimit), elapsedMS),
		})

	case cake.CompactionStatusFailed:
		m.removeNativeNotice()
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: withElapsed(nativeCompactionFailedText(e.Reason, m.cfg.OutputLimit), elapsedMS)})

	default:
		m.removeNativeNotice()
		status := strings.TrimSpace(e.Status)
		if status == "" {
			status = "unknown"
		}
		m.appendItem(ui.Item{Kind: ui.KindInfo, Text: withElapsed("context compaction ended: "+status, elapsedMS)})
	}
	m.native.reset()
}

func withElapsed(text string, elapsedMS int64) string {
	if elapsedMS <= 0 {
		return text
	}
	return text + " · " + humanDuration(elapsedMS)
}

func (m *Model) nativeCompactionEndReplay(e cake.CompactionEnd) {
	switch e.Status {
	case cake.CompactionStatusCommitted:
		return
	case cake.CompactionStatusNoOp, cake.CompactionStatusNoFit:
		m.appendItem(ui.Item{
			Kind: ui.KindInfo,
			Text: compactionSkippedText(e.Reason, m.cfg.OutputLimit),
		})
	case cake.CompactionStatusFailed:
		m.appendItem(ui.Item{Kind: ui.KindWarning, Text: nativeCompactionFailedText(e.Reason, m.cfg.OutputLimit)})
	default:
		status := strings.TrimSpace(e.Status)
		if status == "" {
			status = "unknown"
		}
		m.appendItem(ui.Item{Kind: ui.KindInfo, Text: "context compaction ended: " + status})
	}
}

func (m *Model) settleNativeCompaction(text string) {
	m.removeNativeNotice()
	m.appendItem(ui.Item{Kind: ui.KindWarning, Text: text})
	m.native.reset()
}

func (m *Model) removeNativeNotice() {
	id := m.native.notice
	m.native.notice = 0
	m.native.pending = false
	m.removeNotice(id)
}

func nativeCompactionFailedText(reason string, outputLimit int) string {
	text := "context compaction failed"
	if reason = strings.TrimSpace(reason); reason != "" {
		text += ": " + ui.TrimForDisplay(reason, outputLimit)
	}
	return text
}

func compactionSkippedText(reason string, outputLimit int) string {
	text := "context compaction skipped"
	if reason = strings.TrimSpace(reason); reason != "" {
		text += ": " + ui.TrimForDisplay(reason, outputLimit)
	}
	return text
}
