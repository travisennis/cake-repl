# cake-repl

A terminal REPL for the [`cake`](https://github.com/travisennis/cake) CLI. It keeps
one long-lived `cake serve --session new|<uuid> --stdio` session owner per
conversation and renders its streamed turns live, falling back to one-shot
`cake --output-format stream-json` runs when `serve` is unavailable or does not
fit the run.

> **Status:** Active. Native context compaction runs inside Cake; prompt
> suggestions and path watches are experimental and off by default. `/goal`
> runs an explicit bounded goal loop using the same external suggester.

```sh
brew install travisennis/tap/cake-repl
cake-repl
```

- `cake` must be installed and on `PATH`; use `brew install travisennis/tap/cake`
  or pass `-cake-bin`.
- Type a prompt. `Enter` inserts a newline; `Ctrl+S` submits, or accepts a shown
  suggestion while the composer is empty.
- The composer grows as you type. During a turn it shows elapsed time, and
  active tools are marked in the conversation.
- The footer shows the project directory and, when cake reports one, the
  active session's title (`<project> | <title>`), along with the model and
  context usage as space permits.
  Use `/session` for session IDs and detailed completion stats.
- `Ctrl+C` interrupts the active turn without closing the session owner;
  `/new` or `Ctrl+N` retires the owner and starts a fresh session. On a clean
  non-`master` Git worktree, `Ctrl+N` first asks whether to switch to `master`.
- `-resume` and `-fork` replay visible history; `/sessions` browses this
  directory's past sessions.
- `-inline` keeps terminal history above the REPL; the default alternate screen
  restores the terminal on exit.

![cake-repl timeline](docs/timeline.svg)

## Requirements

- Go 1.27.5+ to build from source.
- [mise](https://mise.jdx.dev) for the pinned Go and lint/vuln/release toolchain
  used by `just ci`.
- `cake` on `PATH`, or `-cake-bin <path>`. Native compaction lifecycle
  rendering needs Cake 0.2.0 or newer; Cake 0.4.0 enables adaptive scheduling
  by default. A Cake build with `serve --stdio` keeps one session owner
  per conversation; older builds and `-no-session` use one-shot runs, and an
  initial `-fork` uses one-shot for its first prompt. Replay, the picker, and
  the startup trust warning need
  optional cake commands; older builds warn and remain usable. Session titles
  in the terminal title and footer need a Cake build whose `sessions list
  --json` includes `title`; older builds keep the working-directory title and
  the first-prompt picker preview. A build that also reports `title_state` lets
  the REPL stop first-turn title polling as soon as generation ends; older
  builds keep the bounded poll. Targeted `--session` title lookups need a build
  that accepts the flag; older builds fall back to the full listing. The Cake
  0.4.0 release is affected: it returns no title fields and rejects targeted
  `--session` lookups, so it keeps the working-directory title and uses the
  full-listing fallback. See
  [sessions](docs/sessions.md#live-session-owner) and
  [compaction](docs/features.md#native-compaction).
- `cake-suggest` on `PATH` for prompt suggestions or `/goal`; goal mode needs a
  `cake-suggest` build that supports `-goal` and returns `goal_met` /
  `goal_reason`.

## Install

```sh
brew install travisennis/tap/cake-repl
# or
curl -fsSL https://raw.githubusercontent.com/travisennis/homebrew-tap/master/install.sh | sh -s -- cake-repl
```

Archive and checksum verification use the
[shared verification procedure](https://github.com/travisennis/homebrew-tap/blob/master/docs/verify.md).

From source:

```sh
go install github.com/travisennis/cake-repl/cmd/cake-repl@latest
# or, from this checkout:
just install
```

`just install` writes to `GOBIN`, or `GOPATH/bin`. `cake-repl -version` prints
the release version plus embedded revision and commit time.

## Run

```sh
cake-repl
cake-repl -resume                 # pick a past session
cake-repl -resume <uuid>          # replay history, then resume
cake-repl -fork [<uuid>]          # replay history, then fork on the first prompt
cake-repl -prompt "summarize the working tree"   # submit an initial prompt once ready
cake-repl -cake-bin ../cake/target/debug/cake
```

The alternate screen is the default; `-inline` keeps recent history visible
above the REPL. `-theme auto` (the default) follows the terminal background
and supported terminal light/dark notifications; `-theme light` or `-theme
dark` forces a palette at startup and sets the terminal background and
foreground to match, and `/theme` switches it at runtime (`auto` resets those
terminal colors when selected and re-detects on resume).
`-no-color`/`NO_COLOR` disable styling. A bare `-resume`/`-fork` needs cake's
read-only session listing; older builds warn and stay usable. `/sessions`
browses this directory's sessions. On a terminal, cake-repl emits OSC 7501
Program Status Protocol (revision 0.4) root records (`app=cake-repl`) for
`idle` (startup and user cancel), `working`, `done`, `error` (generated
sink-safe messages only), and `blocked` with `kind=question` while the
branch-switch confirmation waits (generated question text). After a SIGCONT
resume it re-emits the current record so the terminal recovers a working or
blocked status lost at the shell prompt. Reports are best-effort and only when
stdout is a terminal; redirected output and rendered UI never carry the
sequence. Terminals that ignore it discard it. Terminal markers, program
status, and suspend recovery:
[sessions](docs/sessions.md#terminal-and-lifecycle).

## How it works

The first prompt starts one long-lived `cake serve --session new --stdio`
owner (or `--session <uuid>` when resuming) and validates its `ready` frame.
Each prompt is a `prompt` frame; the REPL correlates `prompt_accepted`,
`queued`, `prompt_cancelled`, `serve_error`, and `task_start.prompt_id`, and
renders the stream-json task records cake returns between `task_start` and
`task_complete`. An owner that advertises `mcp_reconnect` also publishes
`mcp_server_status` for its visible enabled MCP servers: unavailable servers
appear as one compact warning with the safe reason and repair hint, while
healthy and deferred servers stay quiet. `/mcp reconnect <server>` explicitly
retries one unavailable server on the current owner; recovery or owner
retirement clears the warning. Older owners that do not advertise reconnect
show external-repair-and-restart guidance instead.
Assistant deltas append to one timeline item; a completed message reconciles
it. Tool calls group with their outputs; hook denials, completion stats, and
Cake's native compaction lifecycle become compact rows. `Ctrl+C` sends an
`interrupt` frame and keeps the owner; a new session, a different resume
target, or a model/profile change retires it with `shutdown` and waits for it
to exit before the next prompt. An owner that exits mid-turn settles as a
failure and is never retried automatically.

One-shot `cake --output-format stream-json` runs remain the path for
`-no-session`, an initial `-fork` (later prompts serve the forked session), a
cake binary without `serve`, and an owner whose `ready` protocol, version, or
required capability is unsupported. A build without `serve` or an unsupported
`ready` keeps later prompts one-shot for that process; a fatal startup error
before the prompt is sent falls back for that prompt only, after the owner
exits.

Once cake reports a session id, later prompts pass `--resume <id>` (or
`--session <id>` to the owner), so a newer session in the same directory cannot
hijack the conversation. `-resume` and `-fork` hydrate the visible timeline
through cake's read-only `replay` command before the first prompt. Full
behavior: [sessions](docs/sessions.md).

## Features

| Feature | Default | Effect | Detail |
| --- | --- | --- | --- |
| Sessions (`-resume`, `-fork`, `/sessions`) | fresh session | replay visible history, then resume or fork | [Sessions](docs/sessions.md) |
| Live session owner (`serve --stdio`) | Cake build with `serve` | one owner per conversation; one-shot fallback otherwise | [Sessions](docs/sessions.md#live-session-owner) |
| MCP server status and reconnect | live `serve` owner | warns on unavailable servers; explicit `/mcp reconnect <server>` | [Sessions](docs/sessions.md#live-session-owner) |
| Cake native compaction | configured in Cake | compacts inside a run, including adaptive soft and mid-task scheduling | [Native compaction](docs/features.md#native-compaction) |
| Prompt suggestions | off | offers `cake-suggest` output as ghost text | [Suggestions](docs/features.md#prompt-suggestions) |
| Goals (`/goal <prompt>`) | explicit | runs a bounded automatic turn loop toward a model-judged goal | [Goals](docs/features.md#goals) |
| Path watches | off | starts a turn when a file appears | [Watches](docs/features.md#path-watches) |

## Configuration

`cake-repl` runs without a config file. `cake-repl init` writes a commented
starter to `$XDG_CONFIG_HOME/cake-repl/config.toml` when `XDG_CONFIG_HOME` is
absolute, or to an absolute home directory's `.config/cake-repl/config.toml`
otherwise; `init` fails with `cannot determine the config directory` when
neither resolves. Flags must precede `init`; `-config` and `-no-config` are
rejected with it, and an explicit empty `-config ""` is rejected on a normal
run.

```toml
cake-bin = "cake"
model = "gpt-4"
profile = "fast"
theme = "auto"
output-limit = 2000
tool-color = false

[suggestions]
enabled = false

[watch]
enabled = false
```

Context compaction is configured in Cake's `settings.toml`, not cake-repl; old
cake-repl `[compaction]` settings are ignored with a warning. Precedence:
hardcoded defaults < XDG config < `.cake-repl.toml` in the working directory
(`-cwd` or the launch directory) < CLI flags. For helper
settings, the automatically loaded project-local layer may only disable
suggestions and watches; it cannot select executables or enable or tune them.
Goal mode has no config section or named goal list. `/goal <prompt>` uses the
`[suggestions]` helper binary, model, profile, and reasoning-effort settings;
`suggestions.enabled` controls only automatic ghost suggestions.
`theme` (`auto`, `light`, or `dark`) may be set in either config layer;
automatic detection is tmux-aware, queries the terminal background when
appropriate at startup, follows supported terminal light/dark notifications,
and falls back to `COLORFGBG`, then a neutral terminal-palette appearance when
unknown; runtime `/theme auto` and resume refreshes use Bubble Tea's
background query without releasing the terminal. Forced `light`/`dark` also
set the terminal background and foreground through Bubble Tea's `View` until
changed or exit, and user-message blocks use a surface that matches the
resolved palette.
`/theme [mode]` changes the appearance for the
current REPL without restarting it or writing config, and `/theme` shows the
selected mode and resolved palette. Full keys, init behavior, appearance
behavior, and the exact trusted rule: [configuration](docs/config.md).

## Reference

### Flags

| Flag | Meaning |
| --- | --- |
| `-cake-bin <path>` | cake executable to run (default `cake`) |
| `-fork [<uuid>]` | replay the latest or named session, then fork it on the first prompt |
| `-resume [<uuid>]` | replay and resume the named session, or pick one at startup |
| `-prompt <text>` | submit this prompt once the TUI is ready and startup hydration or the picker has finished |
| `-no-session` | do not save the cake session to disk |
| `-model <name>` | initial model for the first prompt; `/model` changes it |
| `-profile <name>` | initial profile for the first prompt; `/profile` changes it |
| `-theme <mode>` | startup appearance: `auto` (detect background and follow supported terminal light/dark changes), `light`, or `dark` (default: `auto`); forced modes set the terminal background and foreground; `/theme` changes it at runtime |
| `-add-dir <dir>` | add a read-only directory to cake's sandbox; repeatable |
| `-toolbox <dir>` | add a directory of user-defined cake tools; repeatable |
| `-sandbox <policy>` | sandbox policy passed to cake (default: `workspace-write-interactive`) |
| `-tools <names>` | restrict cake to a comma-separated list of registered tool names |
| `-no-tools` | expose no tools to cake |
| `-no-skills` | disable all cake skills |
| `-skills <names>` | load only the specified comma-separated skill names |
| `-system-prompt <path>` | use a custom cake system prompt file |
| `-cwd <path>` | working directory for cake and the automatic project-local `.cake-repl.toml` (default: current directory) |
| `-inline` | render below the terminal height, keeping recent history visible |
| `-no-color` | disable styling |
| `-debug-log <path>` | append diagnostics (raw stream lines, skipped events, exits) |
| `-history-file <path>` | persist prompt history across restarts |
| `-config <path>` | path to a config file (overrides default paths) |
| `-no-config` | skip loading config files |
| `-output-limit <n>` | truncate tool output after `<n>` bytes; must be zero or greater (0 = default 2000) |
| `-max-timeline-items <n>` | limit the timeline to `<n>` entries; must be zero or greater (0 = no limit) |
| `-tool-color` | keep ANSI color in tool output instead of stripping it |
| `-version` | print version, embedded revision, and commit time, then exit |

`-sandbox` defaults to `workspace-write-interactive`; a resumed session
restores its stored policy unless set explicitly. [Sandbox details](docs/sessions.md#sandbox).

### Keybindings

| Key | Action |
| --- | --- |
| `Enter` | insert newline |
| `Tab` | complete slash commands |
| `Ctrl+S` | insert a shown suggestion when the input is empty; otherwise submit the prompt |
| `Ctrl+C` | cancel the active goal or running task; cancel hydration and exit; quit when idle |
| `Ctrl+N` | start a new session (cancels a running task, hydration, or an active goal); from a clean non-`master` Git worktree, asks first: `y` switch to `master`, `n` stay on the current branch, `Esc` cancel |
| `Ctrl+U` | clear input |
| `Ctrl+O` | cycle tool detail (starts intent only): arguments / truncated output / full output |
| `Ctrl+Y` | copy the last assistant response (markdown) to the clipboard |
| `Up` / `Down` | recall prompt history (at the input's first/last line) |
| `PgUp` / `PgDn` | scroll timeline |
| `Mouse wheel` | scroll the timeline, or the composer when the pointer is over it |

### Slash commands

| Command | Action |
| --- | --- |
| `/help` | show commands and keybindings |
| `/exit` `/quit` `/q` | exit (cancels a running task, hydration, or an active goal first) |
| `/new` | next prompt starts a fresh cake session |
| `/resume <uuid>` | next prompt uses `cake --resume <uuid>` |
| `/sessions` | browse this directory's past sessions and resume one |
| `/session` | show session id, task id, cwd, run mode, last completion |
| `/session copy` | copy the full session id to the clipboard |
| `/goal [prompt]` | start a bounded goal loop with the prompt as its first turn; without an argument, show active goal status |
| `/goal stop` | cancel the active goal; when idle, start a goal whose prompt is `stop` |
| `/model [name]` | show or set the model for the next prompt; `default` clears it |
| `/profile [name]` | show or set the profile for the next prompt; `default` clears it |
| `/theme [mode]` | show or set the appearance: `auto`, `light`, or `dark`; forced modes set the terminal background and foreground; `auto` resets them, follows terminal light/dark changes, and re-detects on resume |
| `/mcp reconnect <server>` | retry one unavailable MCP server on the current owner when it advertises `mcp_reconnect`; older owners and one-shot runs need external repair and restart |
| `/clear` | clear the timeline (session state is kept) |

Submitting a slash command other than `/new`, `/resume`, `/sessions`, and
`/exit` preserves a shown prompt suggestion; `/goal <prompt>` clears it. `/goal`
and `/goal stop` work while a turn runs, while `/goal <prompt>` requires an idle
REPL. `/goal stop` is the stop subcommand only while a goal is active; when no
goal is active, it starts a goal whose literal prompt is `stop`. Commands that
take no argument (`/help`, `/exit`, `/quit`, `/q`, `/new`, `/clear`,
`/sessions`) reject extra arguments with a usage error.

## Limitations

- Replay, the picker, the trust warning, and `serve` are optional cake
  surfaces. Older builds warn or fall back to one-shot runs and remain usable;
  a long-lived owner holds its session lock until it exits. The Cake 0.4.0
  release omits session title fields and rejects targeted `--session`, so it
  keeps the working-directory title and scans the full listing. MCP status and
  reconnect require an owner that advertises `mcp_reconnect`; one-shot runs
  have no live reconnect, so repair a failed server externally and restart or
  run again.
- Tool detail starts at intent only. `Ctrl+O` reveals arguments, truncated
  output, then full output. Results keep at most 1 MiB; truncated mode shows
  2,000 bytes.
- The timeline is unbounded by default. `-max-timeline-items` bounds entries;
  message text and arguments remain unbounded per entry. Pasted or loaded
  composer text is capped at 1,000 logical lines or 1 MiB, and malformed or
  oversized history records are skipped with content-free warnings.
- Terminal escapes are stripped. `-tool-color` keeps only SGR in tool output;
  assistant `http(s)` URLs may use generated OSC 8 hyperlinks for complete
  standalone URLs, with trailing punctuation left outside.
- One prompt at a time; goals are in-memory, model-judged, stop after 10 turns,
  and need a persisted session and goal-capable `cake-suggest`. Detached runs
  make `/dev/tty` tools (`sudo`, SSH passphrases, `gh auth login`, terminal
  editors) fail; Windows has no isolation.
- Context compaction runs inside Cake and is configured in Cake's settings.
  Cake 0.2.0+ renders the native lifecycle; Cake 0.4.0 enables adaptive
  scheduling by default. Full list: [limitations](docs/limitations.md).

## Development

Install the pinned toolchain once with `mise install --locked`, then run
`mise exec -- just ci`. It runs `fmt-check`, `tidy-check`, `vet`, `lint`,
`deadcode`, `vuln`, `build`, and `release-check`. Plain `just ci` enters mise and
checks the lockfile. `just build`, `just install`, and `just release-check` cover
the common paths; prefix them with `mise exec --` to use the pinned tools.
Release builds and commit workflow: [CONTRIBUTING](CONTRIBUTING.md).

## Docs

| Need | Authority |
| --- | --- |
| Install and verify release archives | [homebrew-tap verification](https://github.com/travisennis/homebrew-tap/blob/master/docs/verify.md) |
| Sessions, resume/fork, picker, terminal lifecycle | [docs/sessions.md](docs/sessions.md) |
| Compaction, suggestions, goals, watches | [docs/features.md](docs/features.md) |
| Config keys, paths, precedence | [docs/config.md](docs/config.md) |
| Known limitations | [docs/limitations.md](docs/limitations.md) |
| Build, release, commit workflow | [CONTRIBUTING.md](CONTRIBUTING.md) |
| Architecture and invariants | [ARCHITECTURE.md](ARCHITECTURE.md) |
| Agent guardrails | [docs/guardrails/](docs/guardrails/) |

## License

MIT. See [LICENSE](LICENSE).
