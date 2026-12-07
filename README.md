# cake-repl

A terminal REPL for the [`cake`](https://github.com/travisennis/cake) CLI. Each
prompt runs one `cake --output-format stream-json` process and renders its
events live.

> **Status:** Active. Between-turn context compaction, prompt suggestions, and
> path watches are experimental and off by default.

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
- The footer shows the project, model, and context usage as space permits.
  Use `/session` for session IDs and detailed completion stats.
- `-resume` and `-fork` replay visible history; `/sessions` browses this
  directory's past sessions.
- `-inline` keeps terminal history above the REPL; the default alternate screen
  restores the terminal on exit.

![cake-repl timeline](docs/timeline.svg)

## Requirements

- Go 1.27.3+ to build from source.
- [mise](https://mise.jdx.dev) for the pinned Go and lint/vuln/release toolchain
  used by `just ci`.
- `cake` on `PATH`, or `-cake-bin <path>`. Replay, the picker, and the startup
  trust warning need optional cake commands; older builds warn and remain
  usable. See [sessions](docs/sessions.md#startup-modes).
- `cake-suggest` on `PATH` only when prompt suggestions are enabled.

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
cake-repl -cake-bin ../cake/target/debug/cake
```

The alternate screen is the default; `-inline` keeps recent history visible
above the REPL. A bare `-resume`/`-fork` needs cake's read-only session listing;
older builds warn and stay usable. `/sessions` browses this directory's
sessions. Terminal markers and suspend recovery:
[sessions](docs/sessions.md#terminal-and-lifecycle).

## How it works

Each prompt spawns cake with `--output-format stream-json` and decodes the
NDJSON stream. Assistant deltas append to one timeline item; a completed message
reconciles it. Tool calls group with their outputs; hook denials, completion
stats, and compaction boundaries become compact rows.

Once cake reports a session id, later prompts pass `--resume <id>`, so a newer
session in the same directory cannot hijack the conversation. `-resume` and
`-fork` hydrate the visible timeline through cake's read-only `replay` command
before the first prompt. Full behavior: [sessions](docs/sessions.md).

## Features

| Feature | Default | Effect | Detail |
| --- | --- | --- | --- |
| Sessions (`-resume`, `-fork`, `/sessions`) | fresh session | replay visible history, then resume or fork | [Sessions](docs/sessions.md) |
| Cake native compaction | on in cake | compacts inside a run at provider boundaries | [Native compaction](docs/features.md#native-compaction) |
| Between-turn compaction | off | runs `cake-compact` after a turn reaches the trigger | [Compaction](docs/features.md#between-turn-compaction) |
| Summarizer selection | turn model | separate model, profile, or effort for summaries | [Summarizer](docs/features.md#summarizer-selection) |
| Prompt suggestions | off | offers `cake-suggest` output as ghost text | [Suggestions](docs/features.md#prompt-suggestions) |
| Path watches | off | starts a turn when a file appears | [Watches](docs/features.md#path-watches) |

## Configuration

`cake-repl` runs without a config file. `cake-repl init` writes a commented
starter to `$XDG_CONFIG_HOME/cake-repl/config.toml` (default:
`~/.config/cake-repl/config.toml`); flags must precede it, and `-config` and
`-no-config` are rejected.

```toml
cake-bin = "cake"
model = "gpt-4"
profile = "fast"
output-limit = 2000
tool-color = false

[compaction]
enabled = false
threshold-percent = 80
keep-tokens = 20000

[suggestions]
enabled = false

[watch]
enabled = false
```

Precedence: hardcoded defaults < XDG config < `.cake-repl.toml` < CLI flags.
The automatically loaded project-local layer may only disable compaction,
suggestions, and watches; it cannot select executables or enable or tune them.
Full keys, init behavior, and the exact trusted rule:
[configuration](docs/config.md).

## Reference

### Flags

| Flag | Meaning |
| --- | --- |
| `-cake-bin <path>` | cake executable to run (default `cake`) |
| `-fork [<uuid>]` | replay the latest or named session, then fork it on the first prompt |
| `-resume [<uuid>]` | replay and resume the named session, or pick one at startup |
| `-no-session` | do not save the cake session to disk |
| `-model <name>` | initial model for the first prompt; `/model` changes it |
| `-profile <name>` | initial profile for the first prompt; `/profile` changes it |
| `-add-dir <dir>` | add a read-only directory to cake's sandbox; repeatable |
| `-toolbox <dir>` | add a directory of user-defined cake tools; repeatable |
| `-sandbox <policy>` | sandbox policy passed to cake (default: `workspace-write-interactive`) |
| `-tools <names>` | restrict cake to a comma-separated list of registered tool names |
| `-no-tools` | expose no tools to cake |
| `-no-skills` | disable all cake skills |
| `-skills <names>` | load only the specified comma-separated skill names |
| `-system-prompt <path>` | use a custom cake system prompt file |
| `-cwd <path>` | run cake from this directory (default: current directory) |
| `-inline` | render below the terminal height, keeping recent history visible |
| `-no-color` | disable styling |
| `-debug-log <path>` | append diagnostics (raw stream lines, skipped events, exits) |
| `-history-file <path>` | persist prompt history across restarts |
| `-config <path>` | path to a config file (overrides default paths) |
| `-no-config` | skip loading config files |
| `-output-limit <n>` | truncate tool output after `<n>` bytes (default: 2000) |
| `-max-timeline-items <n>` | limit the timeline to `<n>` entries (default: no limit) |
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
| `Ctrl+C` | cancel a running task or compaction; cancel hydration and exit; quit when idle |
| `Ctrl+N` | start a new session (cancels a running task, hydration, or compaction) |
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
| `/exit` `/quit` `/q` | exit (cancels a running task, hydration, or compaction first) |
| `/new` | next prompt starts a fresh cake session |
| `/resume <uuid>` | next prompt uses `cake --resume <uuid>` |
| `/sessions` | browse this directory's past sessions and resume one |
| `/session` | show session id, task id, cwd, run mode, last completion |
| `/session copy` | copy the full session id to the clipboard |
| `/model [name]` | show or set the model for the next prompt; `default` clears it |
| `/profile [name]` | show or set the profile for the next prompt; `default` clears it |
| `/clear` | clear the timeline (session state is kept) |

## Limitations

- Replay, the picker, and the trust warning need optional cake commands. Older
  builds warn and remain usable.
- Tool detail starts at intent only. `Ctrl+O` reveals arguments, truncated
  output, then full output. Results keep at most 1 MiB; truncated mode shows
  2,000 bytes.
- The timeline is unbounded by default. `-max-timeline-items` bounds entries;
  message text and arguments remain unbounded per entry.
- Terminal escapes are stripped. `-tool-color` keeps only SGR in tool output;
  assistant `http(s)` URLs may use generated OSC 8 hyperlinks.
- One prompt at a time. Detached runs make `/dev/tty` tools (`sudo`, SSH
  passphrases, `gh auth login`, terminal editors) fail; Windows has no isolation.
- Between-turn compaction is best-effort and between prompts only. The trigger
  is a target, not an invocation cap; cancellation or failure after an append
  may change the session. [Measurements](docs/compaction-overshoot.md). Full
  list: [limitations](docs/limitations.md).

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
| Compaction, suggestions, watches | [docs/features.md](docs/features.md) |
| Config keys, paths, precedence | [docs/config.md](docs/config.md) |
| Known limitations | [docs/limitations.md](docs/limitations.md) |
| Build, release, commit workflow | [CONTRIBUTING.md](CONTRIBUTING.md) |
| Architecture and invariants | [ARCHITECTURE.md](ARCHITECTURE.md) |
| Agent guardrails | [docs/guardrails/](docs/guardrails/) |

## License

MIT. See [LICENSE](LICENSE).
