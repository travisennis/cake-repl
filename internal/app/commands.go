package app

import (
	"fmt"
	"regexp"
	"strings"
)

type CommandKind int

const (
	CmdHelp CommandKind = iota
	CmdExit
	CmdNew
	CmdResume
	CmdSession
	CmdModel
	CmdProfile
	CmdTheme
	CmdClear
	CmdSessions
	CmdMCP
	CmdGoal
)

type Command struct {
	Kind CommandKind
	Arg  string
}

var commandTable = []struct {
	name string
	kind CommandKind
}{
	{"/help", CmdHelp},
	{"/exit", CmdExit},
	{"/new", CmdNew},
	{"/resume", CmdResume},
	{"/sessions", CmdSessions},
	{"/session", CmdSession},
	{"/model", CmdModel},
	{"/profile", CmdProfile},
	{"/theme", CmdTheme},
	{"/mcp", CmdMCP},
	{"/goal", CmdGoal},
	{"/clear", CmdClear},
	{"/quit", CmdExit},
	{"/q", CmdExit},
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func IsSessionID(s string) bool {
	return uuidRe.MatchString(s)
}

func ParseCommand(input string) (cmd Command, ok bool, err error) {
	trimmed := strings.TrimSpace(input)
	if !strings.HasPrefix(trimmed, "/") {
		return Command{}, false, nil
	}
	fields := strings.Fields(trimmed)
	name := strings.ToLower(fields[0])
	args := fields[1:]

	for _, entry := range commandTable {
		if entry.name == name {
			switch entry.kind {
			case CmdHelp, CmdExit, CmdNew, CmdClear, CmdSessions:
				if len(args) != 0 {
					return Command{}, true, fmt.Errorf("usage: %s", name)
				}
				return Command{Kind: entry.kind}, true, nil
			case CmdResume:
				if len(args) != 1 {
					return Command{}, true, fmt.Errorf("usage: /resume <uuid>")
				}
				if !IsSessionID(args[0]) {
					return Command{}, true, fmt.Errorf("invalid session uuid: %s", args[0])
				}
				return Command{Kind: CmdResume, Arg: strings.ToLower(args[0])}, true, nil
			case CmdSession:
				if len(args) == 0 {
					return Command{Kind: CmdSession}, true, nil
				}
				if len(args) == 1 && strings.EqualFold(args[0], "copy") {
					return Command{Kind: CmdSession, Arg: "copy"}, true, nil
				}
				return Command{}, true, fmt.Errorf("usage: /session [copy]")
			case CmdModel, CmdProfile:
				arg, valid := parseTurnSelectionArg(strings.TrimSpace(trimmed[len(fields[0]):]))
				if !valid {
					return Command{}, true, fmt.Errorf("usage: %s [<name>|default]", name)
				}
				if strings.EqualFold(arg, "default") {
					arg = "default"
				}
				return Command{Kind: entry.kind, Arg: arg}, true, nil
			case CmdTheme:
				if len(args) == 0 {
					return Command{Kind: CmdTheme}, true, nil
				}
				if len(args) != 1 {
					return Command{}, true, fmt.Errorf("usage: /theme [auto|light|dark]")
				}
				mode, err := NormalizeTheme(args[0])
				if err != nil {
					return Command{}, true, err
				}
				return Command{Kind: CmdTheme, Arg: string(mode)}, true, nil
			case CmdMCP:
				if len(args) != 2 || !strings.EqualFold(args[0], "reconnect") {
					return Command{}, true, fmt.Errorf("usage: /mcp reconnect <server>")
				}
				if !validMCPServerName(args[1]) {
					return Command{}, true, fmt.Errorf("invalid MCP server name: %s", args[1])
				}
				return Command{Kind: CmdMCP, Arg: args[1]}, true, nil
			case CmdGoal:
				rest := strings.TrimSpace(trimmed[len(fields[0]):])
				if rest == "" {
					return Command{Kind: CmdGoal}, true, nil
				}
				if strings.EqualFold(rest, "stop") {
					return Command{Kind: CmdGoal, Arg: "stop"}, true, nil
				}
				if len(rest) > maxGoalBytes {
					return Command{}, true, fmt.Errorf("goal prompt is %d bytes, above the %d byte limit", len(rest), maxGoalBytes)
				}
				return Command{Kind: CmdGoal, Arg: rest}, true, nil
			default:
				return Command{Kind: entry.kind}, true, nil
			}
		}
	}

	return Command{}, true, fmt.Errorf("unknown command: %s (try /help)", name)
}

func parseTurnSelectionArg(rest string) (string, bool) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", true
	}
	if rest[0] == '"' || rest[0] == '\'' {
		if len(rest) < 2 || rest[len(rest)-1] != rest[0] || strings.Count(rest, string(rest[0])) != 2 {
			return "", false
		}
		value := rest[1 : len(rest)-1]
		if strings.TrimSpace(value) == "" {
			return "", false
		}
		return value, true
	}
	if strings.ContainsAny(rest, `"'`) {
		return "", false
	}
	fields := strings.Fields(rest)
	if len(fields) != 1 {
		return "", false
	}
	return fields[0], true
}

const HelpText = `appearance
  -theme <mode>     auto (default), light, or dark; auto follows the terminal background
                    and terminal light/dark notifications where supported; forced
                    modes also set the terminal background and foreground
  -no-color         disable styling (NO_COLOR is also honored)

commands
  /help            show this help
  /exit /quit /q   exit (cancels a running task, hydration, or an active goal first)
  /new             start a fresh cake session on the next prompt
  /resume <uuid>   resume a specific cake session on the next prompt
                   (startup -resume <uuid> also reloads visible history;
                   startup -resume with no uuid picks a session instead)
  /session         show session id, task id, cwd, run mode, last result
  /session copy    copy the full session id to the clipboard
  /goal <prompt>   start a bounded goal loop (10 turns) with this first prompt
  /goal            show active goal status
  /goal stop       cancel the active goal
  /sessions        browse past sessions in this directory and pick one to resume
  /model [name]    show or set the model override for the next prompt
                   (default clears the override; a resumed session keeps its stored model)
  /profile [name]  show or set the profile override for the next prompt
                   (default clears the override; a resumed session keeps its stored profile)
  /theme [mode]    show or set appearance: auto, light, or dark
                   (light/dark set the terminal colors; auto resets them, follows
                   terminal light/dark changes, and re-detects on resume)
  /mcp reconnect <server>
                   retry an unavailable MCP server on the current owner
                   (the warning names the server and any repair hint; owners
                   without reconnect need an external repair and restart)
  /clear           clear the timeline (session state is kept)

  /goal <prompt>, /new, /resume, /sessions, /model, and /profile require an idle REPL

keybindings
  enter            insert newline
  ctrl+s           submit prompt (or insert a shown suggestion when empty)
  ctrl+c           cancel active goal or running task; cancel hydration and exit;
                   quit when idle
  ctrl+n           start a new session (cancels a running task, hydration, or
                   an active goal); on a clean non-master worktree asks:
                   y switch to master, n stay on the current branch, esc cancel
  ctrl+u           clear input
  ctrl+o           cycle tool detail (starts intent only): arguments / truncated / full
  ctrl+y           copy last assistant response (markdown)
  tab              complete slash commands
  up/down          recall prompt history (at the input's first/last line)
  pgup/pgdn        scroll timeline
  mouse wheel      scroll timeline or the composer under the pointer`
