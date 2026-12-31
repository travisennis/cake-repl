package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/travisennis/cake-repl/internal/childproc"
	"github.com/travisennis/cake-repl/internal/ui"
)

const (
	gitMasterBranch       = "master"
	gitCheckTimeout       = 10 * time.Second
	gitSwitchTimeout      = 15 * time.Second
	gitCommandOutputLimit = 64 << 10
	gitCommandStderrLimit = 8 << 10
	gitConfirmHint        = "y switch · n stay · esc cancel"
)

type gitWorktreeCheck struct {
	Branch   string
	Detached bool
	Eligible bool
	Skip     string
}

type gitCheckState struct {
	seq    uint64
	cancel context.CancelFunc
	done   chan struct{}
}

func (s gitCheckState) active() bool {
	return s.done != nil
}

type gitConfirmState struct {
	open     bool
	cwd      string
	branch   string
	detached bool
}

func (s gitConfirmState) active() bool {
	return s.open
}

func (s gitConfirmState) question() string {
	if s.detached {
		return "detached HEAD is clean — switch to master for the new session?"
	}
	return "branch " + s.branch + " is clean — switch to master for the new session?"
}

type gitSwitchState struct {
	seq    uint64
	cancel context.CancelFunc
	done   chan struct{}
}

func (s gitSwitchState) active() bool {
	return s.done != nil
}

type gitCheckedMsg struct {
	seq   uint64
	cwd   string
	check gitWorktreeCheck
	err   error
}

type gitSwitchDoneMsg struct {
	seq   uint64
	moved bool
	err   error
}

func (m Model) requestNewSession() (tea.Model, tea.Cmd) {
	if m.gitCheck.active() || m.gitSwitch.active() {
		return m, nil
	}
	m.gitSeq++
	seq := m.gitSeq
	ctx, cancel := context.WithTimeout(context.Background(), gitCheckTimeout)
	done := make(chan struct{})
	m.gitCheck = gitCheckState{seq: seq, cancel: cancel, done: done}
	m.trackChild("git check", cancel, done)
	cwd := m.cfg.Cwd
	return m, func() tea.Msg {
		defer func() {
			cancel()
			close(done)
		}()
		check, err := inspectGitWorktree(ctx, cwd)
		return gitCheckedMsg{seq: seq, cwd: cwd, check: check, err: err}
	}
}

func (m Model) handleGitChecked(msg gitCheckedMsg) (tea.Model, tea.Cmd) {
	if !m.gitCheck.active() || m.gitCheck.seq != msg.seq {
		return m, nil
	}
	if m.gitCheck.cancel != nil {
		m.gitCheck.cancel()
	}
	m.gitCheck = gitCheckState{}
	if m.exiting() {
		return m.maybeQuit()
	}
	if !sameDirectory(msg.cwd, m.cfg.Cwd) {
		return m.requestNewSession()
	}
	if msg.err != nil {
		m.logDebug("git check: " + msg.err.Error())
		return m.finishNewSession("")
	}
	if !msg.check.Eligible {
		if msg.check.Skip != "" {
			m.logDebug("git check: " + msg.check.Skip)
		}
		return m.finishNewSession("")
	}
	m.gitConfirm = gitConfirmState{
		open:     true,
		cwd:      m.cfg.Cwd,
		branch:   msg.check.Branch,
		detached: msg.check.Detached,
	}
	return m, m.reportBlockedQuestion(m.gitConfirm.question())
}

func (m Model) handleGitConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "y":
		confirm := m.gitConfirm
		m.gitConfirm = gitConfirmState{}
		statusCmd := m.reportQuestionAnswered()
		if !sameDirectory(confirm.cwd, m.cfg.Cwd) {
			next, cmd := m.requestNewSession()
			return next, batchWithStatus(statusCmd, cmd)
		}
		next, cmd := m.startMasterSwitch()
		return next, batchWithStatus(statusCmd, cmd)
	case "n":
		m.gitConfirm = gitConfirmState{}
		statusCmd := m.reportQuestionAnswered()
		next, cmd := m.finishNewSession("")
		return next, batchWithStatus(statusCmd, cmd)
	case "esc":
		m.gitConfirm = gitConfirmState{}
		statusCmd := m.reportQuestionAnswered()
		next, cmd := m.resumePendingSessionWork()
		return next, batchWithStatus(statusCmd, cmd)
	}
	return m, nil
}

func (m Model) startMasterSwitch() (tea.Model, tea.Cmd) {
	waits, statusCmd := m.stopActiveForSwitch()
	m.gitSeq++
	seq := m.gitSeq
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.gitSwitch = gitSwitchState{seq: seq, cancel: cancel, done: done}
	m.trackChild("git switch", cancel, done)
	cwd := m.cfg.Cwd
	switchCmd := startGitSwitchCmd(ctx, seq, cwd, waits, done)
	cmds := []tea.Cmd{switchCmd}
	if statusCmd != nil {
		cmds = append(cmds, statusCmd)
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) stopActiveForSwitch() ([]<-chan struct{}, tea.Cmd) {
	m.cancelGoal("goal canceled: git reset")
	var waits []<-chan struct{}
	var statusCmd tea.Cmd
	if m.serve != nil && (m.runBusy() || m.serveStopping() || (m.serve.turn != nil && !m.serve.turn.settled)) {
		if turn := m.serve.turn; turn != nil && !turn.settled {
			turn.silent = true
		}
		if m.runOp.active() || m.runOp.draining() {
			if m.runOp.cancelFn != nil {
				m.runOp.cancelFn = nil
			}
			statusCmd = m.cancelRun()
		}
		if m.serve.client != nil {
			waits = append(waits, m.serve.client.Done)
		}
		m.retireServe()
	} else if m.runBusy() {
		if done := m.runOp.doneChannel(); done != nil {
			waits = append(waits, done)
		} else if m.run != nil {
			waits = append(waits, m.run.Done)
		}
		statusCmd = m.cancelRun()
	}
	if m.replayBusy() {
		if done := m.replay.doneChannel(); done != nil {
			waits = append(waits, done)
		} else if m.replay.done != nil {
			waits = append(waits, m.replay.done)
		}
		m.cancelReplay()
	}
	return waits, statusCmd
}

func startGitSwitchCmd(ctx context.Context, seq uint64, cwd string, waits []<-chan struct{}, done chan struct{}) tea.Cmd {
	return func() (msg tea.Msg) {
		defer close(done)
		for _, wait := range waits {
			if wait == nil {
				continue
			}
			select {
			case <-wait:
			case <-ctx.Done():
				return gitSwitchDoneMsg{seq: seq, err: errors.New("canceled")}
			}
		}
		switchCtx, cancel := context.WithTimeout(ctx, gitSwitchTimeout)
		defer cancel()
		check, err := inspectGitWorktree(switchCtx, cwd)
		if err != nil {
			return gitSwitchDoneMsg{seq: seq, err: err}
		}
		if !check.Eligible {
			if !check.Detached && check.Branch == gitMasterBranch {
				return gitSwitchDoneMsg{seq: seq}
			}
			return gitSwitchDoneMsg{seq: seq, err: errors.New(check.Skip)}
		}
		if err := switchToMaster(switchCtx, cwd); err != nil {
			return gitSwitchDoneMsg{seq: seq, err: err}
		}
		return gitSwitchDoneMsg{seq: seq, moved: true}
	}
}

func (m Model) handleGitSwitchDone(msg gitSwitchDoneMsg) (tea.Model, tea.Cmd) {
	if !m.gitSwitch.active() || m.gitSwitch.seq != msg.seq {
		return m, nil
	}
	if m.gitSwitch.cancel != nil {
		m.gitSwitch.cancel()
	}
	m.gitSwitch = gitSwitchState{}
	if m.exiting() {
		return m.maybeQuit()
	}
	if msg.err != nil {
		m.logDebug("git switch: " + msg.err.Error())
		m.session.OnRunEnded()
		text := "could not switch to master: " + ui.TrimForDisplay(msg.err.Error(), m.cfg.OutputLimit)
		m.appendItem(ui.Item{Kind: ui.KindError, Text: text})
		return m.resumePendingSessionWork()
	}
	notice := ""
	if msg.moved {
		notice = "Switched to master"
	}
	return m.finishNewSession(notice)
}

func (m Model) finishNewSession(notice string) (tea.Model, tea.Cmd) {
	next, cmd := m.startNewSessionWithNotice(notice)
	model := next.(Model)
	model, resumeCmd := model.resumePendingSessionWork()
	return model, tea.Batch(cmd, resumeCmd)
}

func (m Model) resumePendingSessionWork() (Model, tea.Cmd) {
	m, promptCmd := m.maybeStartInitialPrompt()
	m, goalCmd := m.advanceGoal()
	m, suggestionCmd := m.maybeStartSuggestion()
	m, watchCmd := m.maybeStartWatchTurn()
	cmds := []tea.Cmd{promptCmd, goalCmd, suggestionCmd, watchCmd}
	if suggestionCmd != nil || m.goalRequestInFlight() {
		cmds = append(cmds, m.spin.Tick)
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) cancelGitCheck() {
	if m.gitCheck.cancel != nil {
		m.gitCheck.cancel()
	}
	m.gitCheck = gitCheckState{}
}

func inspectGitWorktree(ctx context.Context, cwd string) (gitWorktreeCheck, error) {
	inside, err := gitCommand(ctx, cwd, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return gitWorktreeCheck{}, err
	}
	if inside.ExitCode != 0 {
		return gitWorktreeCheck{}, fmt.Errorf("checking git work tree: %w", gitExitFailure(inside))
	}
	if strings.TrimSpace(string(inside.Stdout)) != "true" {
		return gitWorktreeCheck{Skip: "not inside a git work tree"}, nil
	}
	branch, detached, err := gitWorktreeBranch(ctx, cwd)
	if err != nil {
		return gitWorktreeCheck{}, err
	}
	check := gitWorktreeCheck{Branch: branch, Detached: detached}
	if !detached && branch == gitMasterBranch {
		check.Skip = "already on master"
		return check, nil
	}
	master, err := gitCommand(ctx, cwd, "rev-parse", "--verify", "--quiet", "refs/heads/"+gitMasterBranch)
	if err != nil {
		return check, err
	}
	switch master.ExitCode {
	case 0:
	case 1:
		check.Skip = "no local master branch"
		return check, nil
	default:
		return check, fmt.Errorf("checking local master branch: %w", gitExitFailure(master))
	}
	inProgress, err := gitOperationInProgress(ctx, cwd)
	if err != nil {
		return check, err
	}
	if inProgress {
		check.Skip = "a git operation is in progress"
		return check, nil
	}
	status, err := gitCommand(ctx, cwd, "--no-optional-locks", "status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return check, err
	}
	if status.ExitCode != 0 {
		return check, fmt.Errorf("reading git status: %w", gitExitFailure(status))
	}
	if len(bytes.TrimSpace(status.Stdout)) > 0 {
		check.Skip = "worktree is not clean"
		return check, nil
	}
	check.Eligible = true
	return check, nil
}

func gitWorktreeBranch(ctx context.Context, cwd string) (string, bool, error) {
	res, err := gitCommand(ctx, cwd, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", false, err
	}
	switch res.ExitCode {
	case 0:
		branch := strings.TrimSpace(string(res.Stdout))
		return branch, branch == "", nil
	case 1:
		return "", true, nil
	default:
		return "", false, fmt.Errorf("reading git branch: %w", gitExitFailure(res))
	}
}

func gitOperationInProgress(ctx context.Context, cwd string) (bool, error) {
	res, err := gitCommand(ctx, cwd, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false, err
	}
	if res.ExitCode != 0 {
		return false, fmt.Errorf("reading git directory: %w", gitExitFailure(res))
	}
	dir := strings.TrimSpace(string(res.Stdout))
	if dir == "" {
		return false, errors.New("git directory is empty")
	}
	for _, name := range []string{"AM_HEAD", "BISECT_LOG", "CHERRY_PICK_HEAD", "MERGE_HEAD", "REVERT_HEAD", "rebase-apply", "rebase-merge", "sequencer"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

func switchToMaster(ctx context.Context, cwd string) error {
	res, err := gitCommand(ctx, cwd, "switch", "--no-overwrite-ignore", gitMasterBranch)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return gitExitFailure(res)
	}
	return nil
}

func gitCommand(ctx context.Context, cwd string, args ...string) (childproc.Execution, error) {
	res := childproc.Execute(childproc.ExecuteOptions{
		Context:            ctx,
		Bin:                "git",
		Args:               args,
		Cwd:                cwd,
		ImmediateGroupKill: true,
		OutputLimit:        gitCommandOutputLimit,
		StderrLimit:        gitCommandStderrLimit,
	})
	switch {
	case res.TimedOut:
		return res, errors.New("git command timed out")
	case res.Canceled:
		return res, errors.New("git command canceled")
	case res.Err != nil:
		return res, res.Err
	default:
		return res, nil
	}
}

func gitExitFailure(res childproc.Execution) error {
	detail := strings.TrimSpace(res.Stderr)
	if detail == "" {
		return fmt.Errorf("exit status %d", res.ExitCode)
	}
	return errors.New(detail)
}
