package cake

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

type Event interface {
	EventType() string
}

type TaskStart struct {
	Type        string `json:"type"`
	SessionID   string `json:"session_id"`
	TaskID      string `json:"task_id"`
	PromptID    string `json:"prompt_id,omitempty"`
	Timestamp   string `json:"timestamp"`
	Model       string `json:"model,omitempty"`
	ModelConfig string `json:"model_config,omitempty"`
}

func (e TaskStart) EventType() string { return "task_start" }

type Message struct {
	Type      string `json:"type"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	ID        string `json:"id,omitempty"`
	Status    string `json:"status,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

func (e Message) EventType() string { return "message" }

type MessageDelta struct {
	Type      string `json:"type"`
	TaskID    string `json:"task_id,omitempty"`
	ID        string `json:"id,omitempty"`
	Delta     string `json:"delta"`
	Timestamp string `json:"timestamp,omitempty"`
}

func (e MessageDelta) EventType() string { return "message_delta" }

type MessageAborted struct {
	Type      string `json:"type"`
	TaskID    string `json:"task_id,omitempty"`
	ID        string `json:"id,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

func (e MessageAborted) EventType() string { return "message_aborted" }

type Reasoning struct {
	Type      string           `json:"type"`
	ID        string           `json:"id"`
	Summary   ReasoningSummary `json:"summary,omitempty"`
	Timestamp string           `json:"timestamp,omitempty"`
}

type ReasoningSummary []string

func (s *ReasoningSummary) UnmarshalJSON(data []byte) error {
	var values []json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil {
		return nil
	}
	out := make(ReasoningSummary, 0, len(values))
	for _, value := range values {
		var text string
		if json.Unmarshal(value, &text) == nil {
			out = append(out, text)
			continue
		}
		var object struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(value, &object) == nil && object.Text != "" {
			out = append(out, object.Text)
		}
	}
	*s = out
	return nil
}

func (e Reasoning) EventType() string { return "reasoning" }

type SessionMeta struct {
	Type        string            `json:"type"`
	SessionID   string            `json:"session_id"`
	Cwd         string            `json:"working_directory,omitempty"`
	Model       string            `json:"model,omitempty"`
	ModelConfig string            `json:"model_config,omitempty"`
	Profile     string            `json:"profile,omitempty"`
	RunConfig   *SessionRunConfig `json:"run_config,omitempty"`
	CreatedAt   string            `json:"created_at,omitempty"`
	UpdatedAt   string            `json:"updated_at,omitempty"`
}

type SessionRunConfig struct {
	Profile string `json:"profile,omitempty"`
}

func (e SessionMeta) EventType() string { return "session_meta" }

type PromptContext struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	TaskID    string `json:"task_id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	Timestamp string `json:"timestamp"`
}

func (e PromptContext) EventType() string { return "prompt_context" }

type SkillActivated struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	TaskID    string `json:"task_id"`
	Timestamp string `json:"timestamp"`
	Name      string `json:"name"`
	Path      string `json:"path"`
}

func (e SkillActivated) EventType() string { return "skill_activated" }

type McpToolsActivated struct {
	Type      string   `json:"type"`
	SessionID string   `json:"session_id"`
	TaskID    string   `json:"task_id"`
	Timestamp string   `json:"timestamp"`
	Tools     []string `json:"tools"`
}

func (e McpToolsActivated) EventType() string { return "mcp_tools_activated" }

type ReplayError struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	Kind      string `json:"kind"`
	Error     string `json:"error"`
	ExitCode  int    `json:"exit_code"`
}

func (e ReplayError) EventType() string { return "replay_error" }

type Compaction struct {
	CheckpointVersion            int
	CheckpointID                 string
	SessionID                    string
	TaskID                       string
	Timestamp                    string
	Trigger                      string
	Cause                        string
	Strategy                     string
	StrategyFallback             bool
	SummaryTargetTokens          int
	EstimatedSummaryTokens       int
	Summary                      string
	RetainedCount                int
	EstimatedInput               CompactionEstimate
	SummaryInstructionVersion    int
	SummaryInstructionProvenance *SummaryInstructionProvenance
	Model                        CompactionModel
	SummaryUsage                 *CompactionSummaryUsage
	SummaryTimeMS                int64
}

type CompactionSummaryUsage struct {
	InputTokens             int
	CachedTokens            int
	OutputTokens            int
	ReasoningTokens         int
	SummaryVisibleTokens    int
	TotalTokens             int
	CachedTokensReported    *bool
	ReasoningTokensReported *bool
}

const maxCompactionSummaryBytes = 200

type CompactionEstimate struct {
	BeforeTokens int
	AfterTokens  int
	Basis        string
}

type CompactionModel struct {
	Model       string
	ModelConfig string
}

type SummaryInstructionProvenance struct {
	Source string
	SHA256 string
}

func decodeSummaryInstructionProvenance(raw json.RawMessage) *SummaryInstructionProvenance {
	var fields map[string]json.RawMessage
	if !decodeOptionalField(raw, &fields) {
		return nil
	}
	provenance := &SummaryInstructionProvenance{}
	decodeOptionalField(fields["source"], &provenance.Source)
	decodeOptionalField(fields["sha256"], &provenance.SHA256)
	return provenance
}

func (e Compaction) EventType() string { return "compaction" }

func (e *Compaction) UnmarshalJSON(data []byte) error {
	return scanJSONObject(data, func(key, raw []byte, arrayCount int) error {
		switch string(key) {
		case "checkpoint_version":
			decodeOptionalField(raw, &e.CheckpointVersion)
		case "checkpoint_id":
			decodeOptionalField(raw, &e.CheckpointID)
		case "session_id":
			decodeOptionalField(raw, &e.SessionID)
		case "task_id":
			decodeOptionalField(raw, &e.TaskID)
		case "timestamp":
			decodeOptionalField(raw, &e.Timestamp)
		case "trigger":
			decodeOptionalField(raw, &e.Trigger)
		case "cause":
			decodeOptionalField(raw, &e.Cause)
		case "strategy":
			decodeOptionalField(raw, &e.Strategy)
		case "strategy_fallback":
			decodeOptionalField(raw, &e.StrategyFallback)
		case "summary_target_tokens":
			decodeOptionalField(raw, &e.SummaryTargetTokens)
		case "estimated_summary_tokens":
			decodeOptionalField(raw, &e.EstimatedSummaryTokens)
		case "summary_instruction_version":
			decodeOptionalField(raw, &e.SummaryInstructionVersion)
		case "summary_instruction_provenance":
			e.SummaryInstructionProvenance = decodeSummaryInstructionProvenance(raw)
		case "summary_time_ms":
			decodeOptionalField(raw, &e.SummaryTimeMS)
		case "summary_usage":
			var summaryUsage map[string]json.RawMessage
			if decodeOptionalField(raw, &summaryUsage) {
				usage := &CompactionSummaryUsage{}
				decodeOptionalField(summaryUsage["input_tokens"], &usage.InputTokens)
				decodeOptionalField(summaryUsage["cached_tokens"], &usage.CachedTokens)
				decodeOptionalField(summaryUsage["output_tokens"], &usage.OutputTokens)
				decodeOptionalField(summaryUsage["reasoning_tokens"], &usage.ReasoningTokens)
				decodeOptionalField(summaryUsage["summary_visible_tokens"], &usage.SummaryVisibleTokens)
				decodeOptionalField(summaryUsage["total_tokens"], &usage.TotalTokens)
				var cachedReported bool
				if value := summaryUsage["cached_tokens_reported"]; len(value) > 0 && strings.TrimSpace(string(value)) != "null" {
					if json.Unmarshal(value, &cachedReported) == nil {
						usage.CachedTokensReported = &cachedReported
					}
				}
				var reasoningReported bool
				if value := summaryUsage["reasoning_tokens_reported"]; len(value) > 0 && strings.TrimSpace(string(value)) != "null" {
					if json.Unmarshal(value, &reasoningReported) == nil {
						usage.ReasoningTokensReported = &reasoningReported
					}
				}
				e.SummaryUsage = usage
			}
		case "summary":
			var summary string
			if decodeOptionalField(raw, &summary) {
				e.Summary = boundedFirstLine(summary, maxCompactionSummaryBytes)
			}
		case "estimated_input":
			var estimate map[string]json.RawMessage
			if decodeOptionalField(raw, &estimate) {
				decodeOptionalField(estimate["before_tokens"], &e.EstimatedInput.BeforeTokens)
				decodeOptionalField(estimate["after_tokens"], &e.EstimatedInput.AfterTokens)
				decodeOptionalField(estimate["basis"], &e.EstimatedInput.Basis)
			}
		case "model":
			var model map[string]json.RawMessage
			if decodeOptionalField(raw, &model) {
				decodeOptionalField(model["model"], &e.Model.Model)
				decodeOptionalField(model["model_config"], &e.Model.ModelConfig)
			}
		case "retained":
			e.RetainedCount = arrayCount
		}
		return nil
	})
}

const (
	CompactionStatusCommitted = "committed"
	CompactionStatusNoOp      = "no_op"
	CompactionStatusNoFit     = "no_fit"
	CompactionStatusFailed    = "failed"
)

const maxCompactionReasonBytes = 1024

type CompactionStart struct {
	SessionID                    string
	TaskID                       string
	CheckpointID                 string
	Timestamp                    string
	Trigger                      string
	Cause                        string
	Strategy                     string
	StrategyFallback             bool
	EstimatedBeforeTokens        int
	EstimatedAfterTokens         int
	EstimatedReductionTokens     int
	ContextWindow                int
	SummaryTargetTokens          int
	SummaryInstructionVersion    int
	SummaryInstructionProvenance *SummaryInstructionProvenance
}

func (e CompactionStart) EventType() string { return "compaction_start" }

func (e *CompactionStart) UnmarshalJSON(data []byte) error {
	return scanJSONObject(data, func(key, raw []byte, _ int) error {
		switch string(key) {
		case "session_id":
			decodeOptionalField(raw, &e.SessionID)
		case "task_id":
			decodeOptionalField(raw, &e.TaskID)
		case "checkpoint_id":
			decodeOptionalField(raw, &e.CheckpointID)
		case "timestamp":
			decodeOptionalField(raw, &e.Timestamp)
		case "trigger":
			decodeOptionalField(raw, &e.Trigger)
		case "cause":
			decodeOptionalField(raw, &e.Cause)
		case "strategy":
			decodeOptionalField(raw, &e.Strategy)
		case "strategy_fallback":
			decodeOptionalField(raw, &e.StrategyFallback)
		case "estimated_before_tokens":
			decodeOptionalField(raw, &e.EstimatedBeforeTokens)
		case "estimated_after_tokens":
			decodeOptionalField(raw, &e.EstimatedAfterTokens)
		case "estimated_reduction_tokens":
			decodeOptionalField(raw, &e.EstimatedReductionTokens)
		case "context_window":
			decodeOptionalField(raw, &e.ContextWindow)
		case "summary_target_tokens":
			decodeOptionalField(raw, &e.SummaryTargetTokens)
		case "summary_instruction_version":
			decodeOptionalField(raw, &e.SummaryInstructionVersion)
		case "summary_instruction_provenance":
			e.SummaryInstructionProvenance = decodeSummaryInstructionProvenance(raw)
		}
		return nil
	})
}

type CompactionEnd struct {
	SessionID                string
	TaskID                   string
	CheckpointID             string
	Timestamp                string
	Trigger                  string
	Cause                    string
	Strategy                 string
	StrategyFallback         bool
	Status                   string
	EstimatedBeforeTokens    int
	EstimatedAfterTokens     int
	EstimatedReductionTokens int
	SummaryTargetTokens      int
	EstimatedSummaryTokens   int
	Basis                    string
	RetiredCount             int
	RetainedCount            int
	ElapsedMS                int64
	FailureClass             string
	Reason                   string
}

func (e CompactionEnd) EventType() string { return "compaction_end" }

func (e *CompactionEnd) UnmarshalJSON(data []byte) error {
	return scanJSONObject(data, func(key, raw []byte, _ int) error {
		switch string(key) {
		case "session_id":
			decodeOptionalField(raw, &e.SessionID)
		case "task_id":
			decodeOptionalField(raw, &e.TaskID)
		case "checkpoint_id":
			decodeOptionalField(raw, &e.CheckpointID)
		case "timestamp":
			decodeOptionalField(raw, &e.Timestamp)
		case "trigger":
			decodeOptionalField(raw, &e.Trigger)
		case "cause":
			decodeOptionalField(raw, &e.Cause)
		case "strategy":
			decodeOptionalField(raw, &e.Strategy)
		case "strategy_fallback":
			decodeOptionalField(raw, &e.StrategyFallback)
		case "status":
			decodeOptionalField(raw, &e.Status)
		case "estimated_before_tokens":
			decodeOptionalField(raw, &e.EstimatedBeforeTokens)
		case "estimated_after_tokens":
			decodeOptionalField(raw, &e.EstimatedAfterTokens)
		case "estimated_reduction_tokens":
			decodeOptionalField(raw, &e.EstimatedReductionTokens)
		case "summary_target_tokens":
			decodeOptionalField(raw, &e.SummaryTargetTokens)
		case "estimated_summary_tokens":
			decodeOptionalField(raw, &e.EstimatedSummaryTokens)
		case "basis":
			decodeOptionalField(raw, &e.Basis)
		case "retired_count":
			decodeOptionalField(raw, &e.RetiredCount)
		case "retained_count":
			decodeOptionalField(raw, &e.RetainedCount)
		case "elapsed_ms":
			decodeOptionalField(raw, &e.ElapsedMS)
		case "failure_class":
			decodeOptionalField(raw, &e.FailureClass)
		case "reason":
			var reason string
			if decodeOptionalField(raw, &reason) {
				e.Reason = boundedFirstLine(reason, maxCompactionReasonBytes)
			}
		}
		return nil
	})
}

func decodeOptionalField(raw json.RawMessage, dst any) bool {
	if len(raw) == 0 {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

func boundedFirstLine(s string, limit int) string {
	if line, _, ok := strings.Cut(s, "\n"); ok {
		s = line
	}
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

type FunctionCall struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Timestamp string `json:"timestamp,omitempty"`
}

func (e FunctionCall) EventType() string { return "function_call" }

type FunctionCallOutput struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Output    string `json:"output"`
	Timestamp string `json:"timestamp,omitempty"`
}

func (e FunctionCallOutput) EventType() string { return "function_call_output" }

type HookEvent struct {
	Type             string `json:"type"`
	Timestamp        string `json:"timestamp"`
	TaskID           string `json:"task_id"`
	Event            string `json:"event"`
	Source           string `json:"source,omitempty"`
	CallID           string `json:"call_id,omitempty"`
	ToolName         string `json:"tool_name,omitempty"`
	ToolInputSummary string `json:"tool_input_summary,omitempty"`
	SourceFile       string `json:"source_file"`
	Command          string `json:"command"`
	ExitCode         *int   `json:"exit_code,omitempty"`
	DurationMS       int64  `json:"duration_ms"`
	Decision         string `json:"decision"`
	ResolvedDecision string `json:"resolved_decision,omitempty"`
	FailClosed       bool   `json:"fail_closed"`
	Stdout           string `json:"stdout"`
	Stderr           string `json:"stderr"`
}

func (e HookEvent) EventType() string { return "hook_event" }

type TaskComplete struct {
	Type          string `json:"type"`
	Subtype       string `json:"subtype"`
	IsError       bool   `json:"is_error"`
	DurationMS    int64  `json:"duration_ms"`
	TurnCount     int    `json:"turn_count"`
	ToolCallCount int    `json:"tool_call_count"`
	SessionID     string `json:"session_id"`
	TaskID        string `json:"task_id"`
	Result        string `json:"result,omitempty"`
	Error         string `json:"error,omitempty"`
	Model         string `json:"model,omitempty"`
	ModelConfig   string `json:"model_config,omitempty"`
	Usage         Usage  `json:"usage"`
}

func (e TaskComplete) EventType() string { return "task_complete" }

type TurnUsage struct {
	Type                   string `json:"type"`
	SessionID              string `json:"session_id,omitempty"`
	TaskID                 string `json:"task_id,omitempty"`
	Turn                   int    `json:"turn"`
	Usage                  Usage  `json:"usage"`
	Attempt                int    `json:"attempt,omitempty"`
	TerminalClass          string `json:"terminal_class,omitempty"`
	UsagePresence          string `json:"usage_presence,omitempty"`
	Model                  string `json:"model,omitempty"`
	ResponseModel          string `json:"response_model,omitempty"`
	ProviderRequestID      string `json:"provider_request_id,omitempty"`
	ContextWindow          int    `json:"context_window,omitempty"`
	RemainingContextTokens int    `json:"remaining_context_tokens,omitempty"`
	Timestamp              string `json:"timestamp,omitempty"`
}

func (e TurnUsage) EventType() string { return "turn_usage" }

type Usage struct {
	InputTokens         int          `json:"input_tokens"`
	OutputTokens        int          `json:"output_tokens"`
	TotalTokens         int          `json:"total_tokens"`
	InputTokensDetails  UsageDetails `json:"input_tokens_details,omitempty"`
	OutputTokensDetails UsageDetails `json:"output_tokens_details,omitempty"`
}

type UsageDetails struct {
	CachedTokens     int `json:"cached_tokens,omitempty"`
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
	ReasoningTokens  int `json:"reasoning_tokens,omitempty"`
}

type Unknown struct {
	Type string
}

func (e Unknown) EventType() string { return e.Type }
