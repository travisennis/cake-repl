package cake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/travisennis/cake-repl/internal/childproc"
)

const serveShutdownTimeout = 3 * time.Second

type ServeReady struct {
	Type      string   `json:"type"`
	Protocol  string   `json:"protocol"`
	Version   int      `json:"version"`
	SessionID string   `json:"session_id"`
	Resumed   bool     `json:"resumed"`
	Cwd       string   `json:"cwd"`
	Features  []string `json:"features"`
}

func (e ServeReady) EventType() string { return "ready" }

type ServeIdle struct {
	Type       string `json:"type"`
	LastTaskID string `json:"last_task_id,omitempty"`
	Outcome    string `json:"outcome"`
}

func (e ServeIdle) EventType() string { return "idle" }

type ServePromptAccepted struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

func (e ServePromptAccepted) EventType() string { return "prompt_accepted" }

type ServeQueued struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	Position   int    `json:"position"`
	QueueDepth int    `json:"queue_depth"`
}

func (e ServeQueued) EventType() string { return "queued" }

type ServePromptCancelled struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

func (e ServePromptCancelled) EventType() string { return "prompt_cancelled" }

type ServeError struct {
	Type        string `json:"type"`
	Code        string `json:"code"`
	Message     string `json:"message"`
	Fatal       bool   `json:"fatal"`
	PromptID    string `json:"prompt_id,omitempty"`
	RequestType string `json:"request_type,omitempty"`
}

func (e ServeError) EventType() string { return "serve_error" }

type ServeMCPServerStatus struct {
	Type   string `json:"type"`
	Server string `json:"server"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	Hint   string `json:"hint,omitempty"`
}

func (e ServeMCPServerStatus) EventType() string { return "mcp_server_status" }

type ServeMCPReconnectResult struct {
	Type   string `json:"type"`
	Server string `json:"server"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	Hint   string `json:"hint,omitempty"`
}

func (e ServeMCPReconnectResult) EventType() string { return "mcp_reconnect_result" }

func ParseServeLine(line []byte) (Event, error) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return nil, nil
	}
	typ, err := extractType(trimmed)
	if err != nil {
		return nil, fmt.Errorf("malformed serve line: %w", err)
	}
	if typ == "" {
		return nil, fmt.Errorf("malformed serve line: missing type")
	}
	switch typ {
	case "ready":
		return decodeJSONEvent[ServeReady](trimmed, typ, "malformed serve line", "frame")
	case "idle":
		return decodeJSONEvent[ServeIdle](trimmed, typ, "malformed serve line", "frame")
	case "prompt_accepted":
		return decodeJSONEvent[ServePromptAccepted](trimmed, typ, "malformed serve line", "frame")
	case "queued":
		return decodeJSONEvent[ServeQueued](trimmed, typ, "malformed serve line", "frame")
	case "prompt_cancelled":
		return decodeJSONEvent[ServePromptCancelled](trimmed, typ, "malformed serve line", "frame")
	case "serve_error":
		return decodeJSONEvent[ServeError](trimmed, typ, "malformed serve line", "frame")
	case "mcp_server_status":
		return decodeJSONEvent[ServeMCPServerStatus](trimmed, typ, "malformed serve line", "frame")
	case "mcp_reconnect_result":
		return decodeJSONEvent[ServeMCPReconnectResult](trimmed, typ, "malformed serve line", "frame")
	default:
		ev, err := decodeStreamEvent(trimmed, typ, "malformed serve line")
		if err != nil || ev != nil {
			return ev, err
		}
		if err := scanJSONObject(trimmed, nil); err != nil {
			return nil, fmt.Errorf("malformed serve line: %w", err)
		}
		return Unknown{Type: typ}, nil
	}
}

type ServeOptions struct {
	Bin          string
	Cwd          string
	Mode         RunMode
	ResumeID     string
	Model        string
	Profile      string
	Tools        string
	NoTools      bool
	ToolboxDirs  []string
	Sandbox      string
	NoSkills     bool
	Skills       string
	SystemPrompt string
	AddDirs      []string
	DebugLog     io.Writer
	Registry     *Registry
}

func (o ServeOptions) SessionArg() string {
	if o.Mode == RunResume && o.ResumeID != "" {
		return o.ResumeID
	}
	return "new"
}

func (o ServeOptions) Args() []string {
	args := make([]string, 0, 16)
	if o.Model != "" {
		args = append(args, "--model", o.Model)
	}
	if o.Profile != "" {
		args = append(args, "--profile", o.Profile)
	}
	for _, dir := range o.AddDirs {
		if dir != "" {
			args = append(args, "--add-dir", dir)
		}
	}
	for _, dir := range o.ToolboxDirs {
		if dir != "" {
			args = append(args, "--toolbox", dir)
		}
	}
	if o.Sandbox != "" {
		args = append(args, "--sandbox", o.Sandbox)
	}
	if o.Tools != "" {
		args = append(args, "--tools", o.Tools)
	}
	if o.NoTools {
		args = append(args, "--no-tools")
	}
	if o.NoSkills {
		args = append(args, "--no-skills")
	}
	if o.Skills != "" {
		args = append(args, "--skills", o.Skills)
	}
	if o.SystemPrompt != "" {
		args = append(args, "--system-prompt", o.SystemPrompt)
	}
	return append(args, "serve", "--session", o.SessionArg(), "--stdio")
}

type Serve struct {
	Events <-chan Event
	Result <-chan Result
	Done   <-chan struct{}

	stdin        io.WriteCloser
	stdinClose   sync.Once
	shutdownOnce sync.Once
	writeMu      sync.Mutex
	cancel       context.CancelFunc
	pid          atomic.Int64
	phase        atomic.Uint32
	cmd          *childproc.Command
}

func (s *Serve) processPID() int64 {
	if s == nil {
		return 0
	}
	return s.pid.Load()
}

func (s *Serve) currentPhase() processPhase {
	return processPhase(s.phase.Load())
}

func (s *Serve) markRunning() {
	s.phase.CompareAndSwap(uint32(processStarting), uint32(processRunning))
}

func (s *Serve) beginCancel() bool {
	for {
		switch phase := s.currentPhase(); phase {
		case processStarting, processRunning:
			if s.phase.CompareAndSwap(uint32(phase), uint32(processCancelRequested)) {
				return true
			}
		default:
			return false
		}
	}
}

func (s *Serve) markReaped() {
	s.phase.Store(uint32(processReaped))
	if s.cmd != nil {
		s.cmd.Reaped()
	}
}

func (s *Serve) closeStdin() {
	s.stdinClose.Do(func() {
		if s.stdin != nil {
			_ = s.stdin.Close()
		}
	})
}

func (s *Serve) writeJSON(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	for len(data) > 0 {
		n, writeErr := s.stdin.Write(data)
		if writeErr != nil {
			return writeErr
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func (s *Serve) Prompt(id, content string) error {
	return s.writeJSON(map[string]string{
		"type":    "prompt",
		"id":      id,
		"content": content,
	})
}

func (s *Serve) Interrupt() error {
	return s.writeJSON(map[string]string{"type": "interrupt"})
}

func (s *Serve) MCPReconnect(server string) error {
	return s.writeJSON(map[string]string{
		"type":   "mcp_reconnect",
		"server": server,
	})
}

func (s *Serve) Shutdown() error {
	var err error
	s.shutdownOnce.Do(func() {
		err = s.writeJSON(map[string]string{"type": "shutdown"})
		s.closeStdin()
		go func() {
			select {
			case <-s.Done:
			case <-time.After(serveShutdownTimeout):
				s.Cancel()
			}
		}()
	})
	return err
}

func (s *Serve) Cancel() {
	if s == nil {
		return
	}
	s.closeStdin()
	if s.cancel != nil {
		s.cancel()
	}
}

func StartServe(opts ServeOptions) (*Serve, error) {
	ctx, cancel := context.WithCancel(context.Background())
	grace := childproc.DefaultGrace
	events := make(chan Event, 64)
	result := make(chan Result, 1)
	done := make(chan struct{})
	serve := &Serve{Events: events, Result: result, Done: done, cancel: cancel}

	cmd := childproc.NewCommand(ctx, opts.Bin, opts.Args(), opts.Cwd, childproc.CommandOptions{
		WaitDelay: grace + time.Second,
		Grace:     grace,
		OnCancel:  serve.beginCancel,
		DebugLog:  opts.DebugLog,
	})
	serve.cmd = cmd

	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("opening stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		return nil, fmt.Errorf("opening stdout pipe: %w", err)
	}
	serve.stdin = stdin
	stderr := childproc.NewTailBuffer(childproc.DefaultStderr)
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		cancel()
		return nil, fmt.Errorf("starting %s serve: %w", opts.Bin, err)
	}
	serve.pid.Store(int64(cmd.Process.Pid))
	serve.markRunning()
	if opts.Registry != nil {
		opts.Registry.Add(serve)
	}

	go func() {
		defer cancel()
		reader := newNDJSONReader(stdout)
		dropping := false
		sendEvent := func(ev Event) {
			if dropping {
				return
			}
			select {
			case events <- ev:
				return
			default:
			}
			select {
			case events <- ev:
			case <-ctx.Done():
				dropping = true
			}
		}
		for {
			line, readErr := reader.next()
			if len(line) > 0 {
				writeDebugStreamLine(opts.DebugLog, "serve stdout", line)
				ev, parseErr := ParseServeLine(line)
				if parseErr != nil {
					sendEvent(ParseError{Err: parseErr})
				} else if ev != nil {
					sendEvent(ev)
				}
			}
			if readErr != nil {
				if opts.DebugLog != nil && !errors.Is(readErr, io.EOF) {
					fmt.Fprintf(opts.DebugLog, "serve stdout read error: %v\n", readErr)
				}
				break
			}
		}

		waitErr := cmd.Wait()
		serve.closeStdin()
		cancelRequested := serve.currentPhase().cancelRequested()
		serve.markReaped()
		close(done)
		if opts.Registry != nil {
			opts.Registry.Remove(serve)
		}
		outcome := childproc.Classify(cmd.Cmd, waitErr, ctx.Err(), cancelRequested, stderr)
		res := Result{
			ExitCode: outcome.ExitCode,
			Stderr:   outcome.Stderr,
			Canceled: outcome.Canceled,
			Err:      outcome.Err,
		}
		if opts.DebugLog != nil {
			fmt.Fprintf(opts.DebugLog, "serve exit: code=%d canceled=%v err=%v\n", res.ExitCode, res.Canceled, res.Err)
		}
		result <- res
		close(result)
		close(events)
	}()

	return serve, nil
}
