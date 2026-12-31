package cake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/travisennis/cake-repl/internal/childproc"
)

const sessionsOutputLimit = 8 << 20

var targetedLookupUnsupported sync.Map

var errTargetedLookupUnsupported = errors.New("targeted session lookup unsupported")

type SessionSummary struct {
	SessionID   string
	FirstPrompt string
	Title       string
	TitleSource string
	TitleState  string
	Timestamp   time.Time
}

type SessionsOptions struct {
	Bin      string
	Cwd      string
	DebugLog io.Writer
}

type sessionRow struct {
	SessionID   string `json:"session_id"`
	FirstPrompt string `json:"first_prompt"`
	Title       string `json:"title"`
	TitleSource string `json:"title_source"`
	TitleState  string `json:"title_state"`
	Timestamp   string `json:"timestamp"`
}

type sessionsEnvelope struct {
	Data struct {
		Sessions []sessionRow `json:"sessions"`
	} `json:"data"`
}

func ListSessions(ctx context.Context, opts SessionsOptions) ([]SessionSummary, error) {
	res := childproc.Execute(childproc.ExecuteOptions{
		Context:            ctx,
		Bin:                opts.Bin,
		Args:               []string{"sessions", "list", "--json"},
		Cwd:                opts.Cwd,
		ImmediateGroupKill: true,
		OutputLimit:        sessionsOutputLimit,
		DebugLog:           opts.DebugLog,
	})
	if res.Err != nil || res.ExitCode != 0 {
		return nil, sessionsCommandError(opts.Bin, outcomeCause(res.Outcome), res.Stderr)
	}
	if res.Overflowed {
		return nil, fmt.Errorf("%s sessions list output exceeded %d bytes", opts.Bin, sessionsOutputLimit)
	}
	if opts.DebugLog != nil {
		fmt.Fprintf(opts.DebugLog, "sessions list: %s\n", res.Stdout)
	}
	return decodeSessions(res.Stdout)
}

func LookupSession(ctx context.Context, opts SessionsOptions, sessionID string) (SessionSummary, bool, error) {
	if ctx.Err() != nil {
		return SessionSummary{}, false, sessionsCommandError(opts.Bin, contextCause(ctx), "")
	}
	if !targetedLookupDisabled(opts.Bin) {
		summary, found, err := lookupSessionTargeted(ctx, opts, sessionID)
		switch {
		case err == nil:
			return summary, found, nil
		case errors.Is(err, errTargetedLookupUnsupported):
			disableTargetedLookup(opts.Bin)
		default:
			return SessionSummary{}, false, err
		}
	}
	return lookupSessionLegacy(ctx, opts, sessionID)
}

func targetedLookupDisabled(bin string) bool {
	_, ok := targetedLookupUnsupported.Load(bin)
	return ok
}

func disableTargetedLookup(bin string) {
	targetedLookupUnsupported.Store(bin, struct{}{})
}

func lookupSessionTargeted(ctx context.Context, opts SessionsOptions, sessionID string) (SessionSummary, bool, error) {
	res := childproc.Execute(childproc.ExecuteOptions{
		Context:            ctx,
		Bin:                opts.Bin,
		Args:               []string{"sessions", "list", "--json", "--session", sessionID},
		Cwd:                opts.Cwd,
		ImmediateGroupKill: true,
		OutputLimit:        sessionsOutputLimit,
		DebugLog:           opts.DebugLog,
	})
	if res.TimedOut || res.Canceled {
		return SessionSummary{}, false, sessionsCommandError(opts.Bin, outcomeCause(res.Outcome), res.Stderr)
	}
	if res.Err != nil || res.ExitCode != 0 {
		if res.Err == nil && res.ExitCode == 3 && validSessionUUID(sessionID) {
			return SessionSummary{}, false, errTargetedLookupUnsupported
		}
		return SessionSummary{}, false, sessionsCommandError(opts.Bin, outcomeCause(res.Outcome), res.Stderr)
	}
	if res.Overflowed {
		return SessionSummary{}, false, fmt.Errorf("%s sessions list output exceeded %d bytes", opts.Bin, sessionsOutputLimit)
	}
	summary, found, err := decodeSessionLookup(bytes.NewReader(res.Stdout), sessionID)
	if err != nil {
		return SessionSummary{}, false, fmt.Errorf("decoding sessions list output: %w", err)
	}
	return summary, found, nil
}

func validSessionUUID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i := range len(id) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if id[i] != '-' {
				return false
			}
			continue
		}
		if !isHexDigit(id[i]) {
			return false
		}
	}
	return true
}

func lookupSessionLegacy(ctx context.Context, opts SessionsOptions, sessionID string) (SessionSummary, bool, error) {
	if ctx.Err() != nil {
		return SessionSummary{}, false, sessionsCommandError(opts.Bin, contextCause(ctx), "")
	}
	lookupCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var canceled atomic.Bool
	cmd := childproc.NewCommand(lookupCtx, opts.Bin, []string{"sessions", "list", "--json"}, opts.Cwd, childproc.CommandOptions{
		ImmediateGroupKill: true,
		OnCancel: func() bool {
			canceled.Store(true)
			return true
		},
		DebugLog: opts.DebugLog,
	})
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return SessionSummary{}, false, fmt.Errorf("opening %s sessions list stdout: %w", opts.Bin, err)
	}
	stderr := childproc.NewTailBuffer(childproc.DefaultStderr)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		cancel()
		return SessionSummary{}, false, fmt.Errorf("starting %s sessions list: %w", opts.Bin, err)
	}
	limited := &io.LimitedReader{R: stdout, N: sessionsOutputLimit}
	summary, found, decodeErr := decodeSessionLookup(limited, sessionID)
	if found {
		cancel()
		_ = cmd.Wait()
		cmd.Reaped()
		return summary, true, nil
	}
	if decodeErr != nil {
		cancel()
		_ = cmd.Wait()
		cmd.Reaped()
		switch {
		case ctx.Err() != nil:
			return SessionSummary{}, false, sessionsCommandError(opts.Bin, contextCause(ctx), stderr.String())
		case limited.N == 0:
			return SessionSummary{}, false, fmt.Errorf("%s sessions list output exceeded %d bytes", opts.Bin, sessionsOutputLimit)
		default:
			return SessionSummary{}, false, fmt.Errorf("decoding sessions list output: %w", decodeErr)
		}
	}
	waitErr := cmd.Wait()
	cmd.Reaped()
	outcome := childproc.Classify(cmd.Cmd, waitErr, ctx.Err(), canceled.Load(), stderr)
	if outcome.Err != nil || outcome.ExitCode != 0 {
		return SessionSummary{}, false, sessionsCommandError(opts.Bin, outcomeCause(outcome), stderr.String())
	}
	return SessionSummary{}, false, nil
}

func sessionsCommandError(bin string, cause error, stderr string) error {
	msg := fmt.Sprintf("running %s sessions list: %v", bin, cause)
	if stderr != "" {
		msg += ": " + stderr
	}
	return errors.New(msg)
}

func outcomeCause(outcome childproc.Outcome) error {
	switch {
	case outcome.TimedOut:
		return errors.New("timed out")
	case outcome.Canceled:
		return errors.New("canceled")
	case outcome.Err != nil:
		return outcome.Err
	default:
		return fmt.Errorf("exit status %d", outcome.ExitCode)
	}
}

func contextCause(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("timed out")
	}
	return errors.New("canceled")
}

func decodeSessions(raw []byte) ([]SessionSummary, error) {
	var env sessionsEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("decoding sessions list output: %w", err)
	}
	rows := env.Data.Sessions
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]SessionSummary, 0, len(rows))
	for _, row := range rows {
		if row.SessionID == "" {
			continue
		}
		out = append(out, sessionSummary(row))
	}
	return out, nil
}

func decodeSessionLookup(r io.Reader, sessionID string) (SessionSummary, bool, error) {
	dec := json.NewDecoder(r)
	token, err := dec.Token()
	if err != nil {
		return SessionSummary{}, false, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return SessionSummary{}, false, errors.New("expected sessions envelope object")
	}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return SessionSummary{}, false, err
		}
		key, ok := token.(string)
		if !ok {
			return SessionSummary{}, false, errors.New("expected sessions envelope field")
		}
		if key == "data" {
			summary, found, err := decodeSessionData(dec, sessionID)
			if err != nil || found {
				return summary, found, err
			}
			continue
		}
		if err := skipJSONValue(dec); err != nil {
			return SessionSummary{}, false, err
		}
	}
	if _, err := dec.Token(); err != nil {
		return SessionSummary{}, false, err
	}
	return SessionSummary{}, false, nil
}

func decodeSessionData(dec *json.Decoder, sessionID string) (SessionSummary, bool, error) {
	token, err := dec.Token()
	if err != nil {
		return SessionSummary{}, false, err
	}
	if token == nil {
		return SessionSummary{}, false, nil
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return SessionSummary{}, false, errors.New("expected sessions data object")
	}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return SessionSummary{}, false, err
		}
		key, ok := token.(string)
		if !ok {
			return SessionSummary{}, false, errors.New("expected sessions data field")
		}
		if key == "sessions" {
			summary, found, err := decodeSessionRows(dec, sessionID)
			if err != nil || found {
				return summary, found, err
			}
			continue
		}
		if err := skipJSONValue(dec); err != nil {
			return SessionSummary{}, false, err
		}
	}
	if _, err := dec.Token(); err != nil {
		return SessionSummary{}, false, err
	}
	return SessionSummary{}, false, nil
}

func decodeSessionRows(dec *json.Decoder, sessionID string) (SessionSummary, bool, error) {
	token, err := dec.Token()
	if err != nil {
		return SessionSummary{}, false, err
	}
	if token == nil {
		return SessionSummary{}, false, nil
	}
	if delim, ok := token.(json.Delim); !ok || delim != '[' {
		return SessionSummary{}, false, errors.New("expected sessions array")
	}
	for dec.More() {
		var row sessionRow
		if err := dec.Decode(&row); err != nil {
			return SessionSummary{}, false, err
		}
		if row.SessionID != "" && strings.EqualFold(row.SessionID, sessionID) {
			return sessionSummary(row), true, nil
		}
	}
	if _, err := dec.Token(); err != nil {
		return SessionSummary{}, false, err
	}
	return SessionSummary{}, false, nil
}

func skipJSONValue(dec *json.Decoder) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok || (delim != '{' && delim != '[') {
		return nil
	}
	for dec.More() {
		if delim == '{' {
			if _, keyErr := dec.Token(); keyErr != nil {
				return keyErr
			}
		}
		if valueErr := skipJSONValue(dec); valueErr != nil {
			return valueErr
		}
	}
	_, err = dec.Token()
	return err
}

func sessionSummary(row sessionRow) SessionSummary {
	summary := SessionSummary{
		SessionID:   row.SessionID,
		FirstPrompt: row.FirstPrompt,
		Title:       row.Title,
		TitleSource: row.TitleSource,
		TitleState:  row.TitleState,
	}
	if ts, err := time.Parse(time.RFC3339, row.Timestamp); err == nil {
		summary.Timestamp = ts
	}
	return summary
}
