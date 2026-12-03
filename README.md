# cake-repl

A standalone terminal REPL for the [`cake`](https://github.com/travisennis/cake) CLI.

`cake-repl` treats cake as the engine: each submitted prompt spawns one
`cake --output-format stream-json` process and renders its event stream live —
assistant text in REPL-themed markdown as it arrives, thinking indicators, tool
calls grouped with their outputs, hook denials, completion stats, and
context-compaction boundaries. `message_delta` records append to one assistant
timeline item; the completed `message` reconciles that item or renders a
non-streamed response. When `-resume` is given a UUID, cake-repl first
replays that session through
`cake --output-format stream-json replay <uuid>` to hydrate the visible timeline;
given on its own, `-resume` opens a picker of this directory's past sessions
instead.
Labeled user and assistant sections anchor the conversation. Assistant response
bodies have no decorative prefix, so multiline terminal selections can be copied
cleanly; operational events remain compact and visually distinct.
The status line leads with the current operation — `idle`, `running`,
`compacting` (with the compactor's elapsed seconds while one runs),
`stopping task`, `stopping compaction`, `loading history`,
`stopping history`, `browsing sessions`, or `exiting` — followed by labeled
session, next-run, model, context, and working-directory context. While the
external prompt suggester runs, its whole-second age follows the operation as a
background indicator (`[ idle · suggesting 3s ]`); it never replaces the
operation or gates input. The model
shown is the identity cake reports on the stream once available — the
`[[models]]` entry name, falling back to the provider model ID — and otherwise
the current `/model` selection (initialized from `-model`/config). The context
segment reports the newest complete main-agent attempt's input tokens against
the model's configured window when cake reports one (for example
`context: 132k/1M`), or a bare token count when the model configures no window.
It is omitted until cake reports a complete measurement or a context checkpoint
supplies an estimate, and cleared when the session target or turn selection
changes. Replay seeds it from a context checkpoint's own estimate,
marked with `~` (for example `~24k/200k`) because that is cake's estimate rather
than a provider measurement; a newer complete `turn_usage`, replayed after the
checkpoint or reported by a live turn, replaces it. Once a run reports a session
ID — at `task_start` or its completion — the next prompt continues the same cake
session, whether that run succeeded, failed, or was canceled.

It never links to cake internals, parses human text output, or reads cake's
session files. The only contract is cake's stream-json NDJSON output, the
supported `replay <uuid>`, `sessions list --json`, and
`trust --status --json` commands, and its documented session, model, profile,
tools, and add-dir flags.

When `[suggestions]` is enabled, a completed turn or a clean startup resume
also runs the external `cake-suggest` binary and offers its suggested next
prompt as dim ghost text in the composer. `Ctrl+S` inserts the suggestion into
the composer for editing; a second `Ctrl+S` submits it. Typing hides the ghost
until the composer is empty again. While the request runs, the status line names
it with its whole-second age (`[ idle · suggesting 3s ]`).

When `[watch]` is enabled, a new file in a configured directory can start an
automatic turn. The watch is a generic front-end trigger: it observes names,
sizes, and mtimes, but never reads file contents or consumes another tool's
inbox. The subagent report inbox is one configured source, not a dependency.

## Requirements

- Go 1.27.3 or newer to build.
- `cake` installed and on `PATH`, or point at a binary with `-cake-bin`.
  Startup `-resume <uuid>` and `-fork [<uuid>]` history hydration require a
  cake build that supports `cake --output-format stream-json replay <uuid>`; a
  bare `-fork` also uses `sessions list --json` to find the source session. The
  startup project-trust check requires a build that supports
  `cake trust --status --json`; older builds skip it silently.
- `cake-suggest` installed and on `PATH` (or named by
  `suggestions.cake-suggest-bin`) when prompt suggestions are enabled.

## Build

```bash
go build ./cmd/cake-repl
# or
just build
```

## Install

Prebuilt binaries are published on the
[releases page](https://github.com/travisennis/cake-repl/releases). Each `v*`
release ships macOS and Linux archives for `amd64` and `arm64`, plus
`checksums.txt`.

```bash
version=v0.2.0
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
[ "$arch" = x86_64 ] && arch=amd64
[ "$arch" = aarch64 ] && arch=arm64
base="https://github.com/travisennis/cake-repl/releases/download/$version"
archive="cake-repl_${version#v}_${os}_${arch}.tar.gz"
curl -fsSLO "$base/$archive"
curl -fsSLO "$base/checksums.txt"
grep -F "  $archive" checksums.txt | shasum -a 256 -c -   # macOS
# Linux: grep -F "  $archive" checksums.txt | sha256sum -c -
mkdir -p "$HOME/.local/bin"
tar -xzf "$archive"
install -m 755 cake-repl "$HOME/.local/bin/cake-repl"
```

With Go:

```bash
go install github.com/travisennis/cake-repl/cmd/cake-repl@v0.2.0
```

From this checkout:

```bash
go install ./cmd/cake-repl
# or
just install
```

This installs `cake-repl` into `GOBIN`, or `GOPATH/bin` when `GOBIN` is unset.
Make sure that directory is on your `PATH`.

`cake-repl -version` prints the version line plus the embedded `vcs.revision` and
`vcs.time` from the Git checkout. Compare the revision with `git rev-parse HEAD`
to confirm the active binary; a build with local modifications is marked
`(modified)`.

## Configure

cake-repl runs without a config file. To create the optional starter config at
`$XDG_CONFIG_HOME/cake-repl/config.toml` (default:
`~/.config/cake-repl/config.toml`), run:

```bash
cake-repl init
```

The command creates missing parent directories and writes a commented reference
of every supported key, so the file changes no behavior until edited. If the
file already exists, init reports the conflict, writes nothing, and exits
nonzero. `init` always writes the XDG path; use `-config <path>` on a normal
run to load a different file. `-config` and `-no-config` are rejected with
`init`, and every flag must precede it.

## Run

```bash
cake-repl                                     # fresh session on first prompt
cake-repl -fork                               # replay history, then fork the latest session on the first prompt
cake-repl -fork <uuid>                        # replay history, then fork a specific session on the first prompt
cake-repl -resume                             # pick a past session to resume at startup
cake-repl -resume <uuid>                      # replay history, then resume a specific session
cake-repl -cake-bin ../cake/target/debug/cake
```

While running, cake-repl sets the terminal title to
`cake-repl: <absolute working directory>`. A marker prefixes that title while an
operation is active: `[working]` for a task, `[compacting]` for context
compaction, `[loading]` for history hydration, `[stopping]` for a canceled
child that is still draining, `[browsing]` for the session browser, and
`[exiting]` while the REPL waits for children to exit. Idle has no marker, so an
unfocused window or a tab still shows whether the REPL is busy. The `-cwd` flag
selects that working directory; otherwise cake-repl uses the directory where it
was started. Relative `-add-dir` paths resolve against that working directory,
and cake ignores paths that do not exist or are not directories.

By default cake-repl renders in the alternate screen, which restores the
terminal's previous contents on exit but hides them while the REPL runs.
`-inline` renders below the terminal height instead: recent terminal history
stays visible above the REPL, the timeline is capped to a bounded region (at
most about half the window), and exiting erases the composer and status rows so
the timeline region, the resume message, and the shell prompt sit next to each
other. The alternate screen stays the default.

An external stop signal — `kill -TSTP <pid>` from another shell, or any
equivalent — no longer strands the terminal. cake-repl releases the terminal
before it stops and re-owns it when `fg` resumes it, so the shell keeps a
usable prompt while the REPL is stopped and the resume restores raw input,
cursor, mouse, and screen modes and repaints the same conversation: prompt
history, the timeline, and the composer are all still there. A cake run that was
in flight is paused with the REPL rather than killed, and its output arrives
after the resume. In `-inline` mode the suspension happens on the alternate
screen, so anything you run in the shell while the REPL is stopped is not kept
once you return to it.

Flags:

| Flag | Meaning |
|---|---|
| `-cake-bin <path>` | cake executable to run (default `cake`) |
| `-fork [<uuid>]` | replay the visible history of the latest session, or a specific session UUID, then fork it on the first prompt |
| `-resume [<uuid>]` | with a UUID: replay visible history when supported, then resume that cake session on the first prompt; without one: pick this directory's past sessions at startup |
| `-no-session` | do not save the cake session to disk |
| `-model <name>` | initial model for the first prompt; `/model` changes it |
| `-profile <name>` | initial profile for the first prompt; `/profile` changes it |
| `-add-dir <dir>` | add a directory to cake's sandbox as read-only; repeatable |
| `-toolbox <dir>` | add a directory of user-defined cake tools; repeatable |
| `-sandbox <policy>` | sandbox policy passed through to cake (default: `workspace-write-interactive`) |
| `-tools <names>` | restrict cake to a comma-separated list of registered tool names; passed through to cake |
| `-no-tools` | expose no tools to cake |
| `-no-skills` | disable all cake skills |
| `-skills <names>` | load only the specified comma-separated skill names |
| `-system-prompt <path>` | use a custom cake system prompt file |
| `-cwd <path>` | run cake from this directory (default: current directory) |
| `-inline` | render below the terminal height instead of the alternate screen, keeping recent terminal history visible above the REPL |
| `-no-color` | disable styling |
| `-debug-log <path>` | append cake-repl diagnostics (raw stream lines, skipped events, exits) to a file |
| `-history-file <path>` | persist prompt history across restarts into this file |
| `-config <path>` | path to config file (overrides default paths) |
| `-no-config` | skip loading config file |
| `-output-limit <n>` | truncate tool output after `<n>` bytes, cut on rune boundaries (default: 2000) |
| `-max-timeline-items <n>` | limit timeline to `<n>` entries (default: no limit) |
| `-tool-color` | keep ANSI color in tool output instead of stripping it (default: strip) |
| `-version` | print version, embedded revision, and commit time, then exit |

`cake-repl init` is the only accepted positional command. It creates the
default XDG config file and exits; flags must precede it, and `-config` and
`-no-config` are rejected with it.

A fresh session runs cake with the `workspace-write-interactive` sandbox policy
by default, unlike cake's own `workspace-write` default, because a REPL is
interactive and that profile adds the macOS capabilities that let a command
launch and automate other applications. Pass `-sandbox <policy>` to choose
another policy (`read-only`, `workspace-write`, `workspace-write-interactive`, or
`danger-full-access`). On a resumed session, an unset `-sandbox` is omitted so
cake restores the stored policy; an explicit policy overrides it. An explicit
empty value is treated as unset and cannot clear a stored policy.

## Keybindings

| Key | Action |
|---|---|
| `Enter` | insert newline |
| `Tab` | complete slash commands |
| `Ctrl+S` | insert a shown suggestion when the input is empty; otherwise submit the prompt |
| `Ctrl+C` | cancel a running cake task or context compaction; cancel hydration and exit; quit when idle |
| `Ctrl+N` | start a new session (cancels a running task, hydration, or compaction) |
| `Ctrl+U` | clear input |
| `Ctrl+O` | cycle tool detail (starts intent only): arguments / truncated output / full output |
| `Ctrl+Y` | copy the last assistant response (markdown) to the clipboard |
| `Up` / `Down` | recall prompt history (at the input's first/last line) |
| `PgUp` / `PgDn` | scroll timeline |
| `Mouse wheel` | scroll the timeline, or the composer when the pointer is over it |

While the `/sessions` browser is open, `Up`/`Down`, `PgUp`/`PgDn`, and
`Home`/`End` move the selection, `Enter` resumes the highlighted session, and
`Esc` or `q` closes the list.

`Ctrl+Y` copies the raw markdown source of the most recent assistant message to
the system clipboard. The REPL uses the platform clipboard helpers: `pbcopy` on
macOS, `xclip`/`xsel` on Linux, and `clip` on Windows. If no assistant message
has arrived yet, or the clipboard helper is unavailable, the timeline shows a
brief notice instead.

`/session copy` copies the current cake session's full UUID to the same
clipboard, so the id can be reused with `-resume` or `-fork` without noting it
down. The status line and timeline only show it shortened.

## Slash commands

| Command | Action |
|---|---|
| `/help` | show commands and keybindings |
| `/exit` `/quit` `/q` | exit (cancels a running task, hydration, or compaction first, then exits) |
| `/new` | next prompt starts a fresh cake session |
| `/resume <uuid>` | next prompt uses `cake --resume <uuid>` |
| `/sessions` | browse this directory's past sessions and resume one |
| `/session` | show session id, task id, cwd, run mode, last completion |
| `/session copy` | copy the full session id to the clipboard |
| `/model [name]` | show or set the model for the next prompt; `default` clears it |
| `/profile [name]` | show or set the profile for the next prompt; `default` clears it |
| `/clear` | clear the timeline (session state is kept) |

## Session behavior

- A fresh start uses no session flag.
- When started with `-resume <uuid>`, cake-repl first invokes cake's read-only
  `cake --output-format stream-json replay <uuid>` command and hydrates the
  visible timeline from its ordered events. Replay metadata is not shown as
  transcript text, while replayed user and assistant messages, tools, task
  boundaries, and completion records are shown. Unless `-cwd` was explicit,
  the replayed `session_meta.working_directory` replaces the invocation
  directory before the first prompt, so the session's project wins over where
  the resume command was typed.
- Replay failures (including an older cake binary without replay support) show a
  non-fatal warning. The input remains available, and the first new prompt still
  uses `cake --resume <uuid>`.
- `-fork [<uuid>]` hydrates the visible timeline the same way, from the session
  that will be forked. That hydration is display-only: it never adopts the
  source session's id, task id, model, profile, stored run controls, or context
  measurement, it never replaces the invocation working directory, and it never
  pins the source session. The first prompt is still a fresh
  `cake --fork [<uuid>]` invocation, and the id it reports is pinned for later
  prompts. A bare `-fork` resolves the newest session for the invocation
  directory with the read-only `cake sessions list --json` at startup and forks
  exactly that id, so the history shown is the history forked; when the listing
  fails the prompt stays available with a startup warning and cake resolves the
  latest session itself at the first prompt. Fork hydration never starts the
  post-hydration prompt suggestion, because the forked session does not exist
  yet.
- Once cake reports a session id, future prompts are pinned to that session via
  `--resume <id>`, so another cake process creating a newer session in the
  same directory cannot hijack the conversation. If a task succeeds or fails
  without reporting a session id, the current run mode is left unchanged.
  A fresh prompt uses the effective startup run controls. Once the target is a
  resume, cake-repl passes only the run controls that were explicitly set on
  the command line or changed with `/model`/`/profile`; cake restores the rest
  from the session's stored `run_config`. Config-derived model and profile
  defaults therefore apply to new sessions, not to a resumed session. For a
  session created in this process, the creation controls are retained and used
  for a follow-up turn until a replay reports a stored `run_config`; an older
  cake binary therefore keeps the same sandbox and profile on turn two instead
  of falling back to config defaults.
- If cake refuses a resumed prompt because the session's stored context identity
  no longer matches the current system prompt, tool catalog, sandbox, or
  project root, it exits with input error 3 before running. cake-repl then
  retries that same prompt once as `cake --fork <session-id>`, which seeds a new
  session from the old transcript. The timeline shows one warning before the
  retry, the prompt is not duplicated, and the new session id cake reports is
  pinned for later prompts. The retry is a fresh invocation, so it uses the
  fresh-session run controls instead of a stored `run_config`; a canceled run,
  a different exit-3 failure, and `-no-session` do not retry.
- The status-line model comes from the stream when cake reports one: replay
  hydration reads `session_meta.model_config` (falling back to
  `session_meta.model`), and a newer cake reports the same optional identity on
  `task_start`. Until then the current `/model` selection is shown (initialized
  from `-model`/config), which is also what an older cake keeps showing. A new
  session, a switch to a different `-resume` target, or a `/model`/`/profile`
  change drops the reported identity.
- The status-line context segment comes from cake's per-turn `turn_usage`
  stream record, in live runs and replay hydration alike. It shows the newest
  complete main-agent measurement's input tokens against the configured window
  (`132k/1M`), or the bare token count when the model configures no window.
  Partial usage records are ignored, an older cake that emits no record leaves
  the segment out entirely, and a new session, a different `-resume` target, or
  a `/model`/`/profile` change clears the measurement until the next run reports
  its own. When replay
  hydrates a session containing a `compaction` record, that checkpoint's
  `estimated_input.after_tokens` seeds the segment and is prefixed with `~`
  (`~24k/200k`) because it is cake's estimate, not a provider measurement. A
  live committed native compaction seeds the same estimate from its `compaction_end`
  after figure. A newer complete `turn_usage` replaces it, whether replay emits
  it after the checkpoint or a later live turn reports it.
- A run that ends before completing — canceled, a nonzero exit, a wait error, or
  a stream that closes mid-task — is still pinned to the session id it
  announced, so the next prompt continues the session the run left behind
  instead of orphaning it.
- `/new` clears local session state; the next prompt starts fresh.
- `/model` and `/profile` set the model and profile used by the next prompt.
  The startup `-model`/`-profile` or config values initialize the selection;
  `default` clears a value to cake's own resolution. The selection survives
  `/new`, `Ctrl+N`, and `/resume` until changed, and both commands require an
  idle REPL.
- `Ctrl+N` clears the timeline and local session state immediately. If a task
  is running, it is canceled and its remaining events are discarded. Prompt
  submission and `/new`, `/resume`, `/sessions`, `/model`, and `/profile` stay
  refused until the canceled child is reaped, so the next cake process cannot
  race it. Prompt history, the current input draft, and the current
  `/model`/`/profile` selection are preserved.
- `/resume <uuid>` applies to the next prompt; once it succeeds, later prompts
  stay pinned to the same session. Choosing a different session — through
  `/resume` or the `/sessions` browser's `Enter` — drops the reported identity
  of the session you left (its session id, task id, and reported model), so the
  status line's next-run field, `/session`, `/session copy`, and the exit hint
  name the session the next prompt continues rather than the one you came from.
  Until that session reports an id of its own, `/session copy` and the exit
  hint use the pinned id you chose, and the status line shows no session id
  while its next-run field names the pin. Re-selecting the current session
  keeps its identity, and `/session`'s `last:` line still shows how the
  previous run ended.
- `/sessions` opens a navigable list of this directory's past sessions (a short
  id, a relative age, and the first prompt), read from the supported, read-only
  `cake sessions list --json` command. Arrow keys and `PgUp`/`PgDn` move the
  selection; `Enter` resumes the highlighted session exactly like
  `/resume <uuid>` (it pins the next prompt and does not replay history); `Esc`
  or `q` closes the list without action. Closing or reopening the browser stops a
  listing that is still loading, so a slow helper never keeps running after you
  are done with it, and a prompt typed after closing is submitted normally. A
  missing or older cake binary, or malformed output, shows a non-fatal warning.
  Like `/new`, `/resume`, `/model`, and `/profile`, it requires an idle REPL.
- At startup cake-repl starts the read-only `cake trust --status --json` command
  once. When it returns, an untrusted, changed, or invalid `.cake/` snapshot, or
  an unrecognized trust state, adds a warning to the timeline naming the state,
  the authority-bearing files (or changes), the canonical project root, and the
  `cake trust` command that resolves it. Trusted projects and projects with no
  authority-bearing configuration are silent. The probe never writes a trust
  record and never gates input, so the warning normally appears before the first
  prompt but an immediate submission can arrive first. It does not run when
  `CAKE_TRUST_PROJECT=1` or `CAKE_PROJECT_CONFIG=off` makes live prompts
  independent of the project's persistent trust record. An older cake without
  the command, a non-zero exit, malformed output, or a timeout is silent apart
  from the debug log. Each worktree or canonical project root has its own
  record, so run `cake trust` in the root the warning names.
- A bare `-resume` opens that same picker at startup, before the first prompt and
  with no hydration: nothing is replayed and no session is pinned until you pick
  a row. `Enter` pins the next prompt to the highlighted session exactly like
  `/resume <uuid>`, and `Esc` or `q` leaves the REPL idle and fresh so the next
  prompt starts a new session. `-resume <uuid>` keeps the replay-and-pin startup
  path above, and `-fork` stays mutually exclusive with `-resume` in both forms.
- `/new`, `/resume`, `/sessions`, `/model`, and `/profile` are rejected while a
  task, startup replay, or context compaction is running or draining. Finish or
  cancel it first (Ctrl+C), or use `Ctrl+N` to cancel and start a new session in
  one action; the retarget stays refused until the canceled child has been
  reaped.
- On exit, cake-repl prints the command that resumes the session. A plain
  `-resume <id>` is enough: cake restores the session's stored run choices —
  profile, sandbox policy, resolved `--add-dir`/`--toolbox`/`--mcp-config`
  paths, `--tools`/`--no-tools`, `--skills`/`--no-skills`, an explicit
  `--system-prompt` path, and `--no-runtime-context` — and the session's stored
  working directory. Restoring that directory also reloads its safe
  `.cake-repl.toml` helper opt-outs before suggestions or compaction can start.
  A relative `CAKE_DATA_DIR` is frozen against the startup run directory before
  replay, so the replay and the live prompt use the same store. The hint
  therefore echoes only the front-end controls
  needed to reproduce the REPL (`-config <path>` or `-no-config`, `-cake-bin`
  when it was explicit, and `-cwd` when it was explicit) plus any pass-through
  flag that was explicitly set as an override. Display-only startup flags
  (`-inline`, `-no-color`, `-debug-log`, `-history-file`, `-output-limit`,
  `-max-timeline-items`, and `-tool-color`) are never echoed; boolean display
  flags do not consume the flag that follows them. Config-derived model and
  profile defaults are not echoed and are ignored on resume unless set
  explicitly. Empty pass-through values are omitted, so `-tools ''` and
  `-system-prompt ''` behave as unset and cannot clear a stored choice; start
  a new session to change it permanently. Suggestions and compaction use the
  same effective model/profile as the resumed turn, not config defaults. A
  resumed session whose stored `run_config` has no profile keeps no profile;
  the config profile is not a fallback there, and `/profile` reports cake's
  default. The hint reflects the startup controls; a later `/model` or
  `/profile` change is not reflected.

## Cake's native compaction

Cake compacts context inside a run, before a provider request, independently of
the external between-turn compactor described in the next section. cake-repl
renders that lifecycle from the stream:

- `compaction_start` adds one info row naming the trigger and the estimated
  before size, for example `context compaction started · threshold, 118k before`.
- A live checkpoint under that start adds no second row. A `committed`
  `compaction_end` resolves the start into exactly one
  `context compacted 118k -> 24k, 4 records retained` marker and immediately
  updates the estimated context from the end's after figure.
- `no_op` and `no_fit` resolve it into one `context compaction skipped: …` row,
  and `failed` into one warning. An end-only record from a request that never
  prepared a candidate is shown the same way, because it has no start row to
  resolve.
- If a run ends before the end record arrives, the start row becomes a canceled
  or incomplete warning so it never stays pending. An unknown future status
  becomes a generic info row instead of disappearing.
- Replay ignores `compaction_start`, keeps the `compaction` checkpoint as the one
  marker and estimate seed, and adds nothing for a committed end. A non-committed
  replay outcome is still rendered. Older Cake streams with only a bare
  checkpoint keep the previous marker behavior.

## Context compaction (experimental)

cake-repl can compact context between prompts. After a successful turn whose
newest context measurement reaches the configured trigger, it runs the
external `cake-compact` binary, which summarizes retired history and appends an
in-place checkpoint to the same cake session. The session id does not change, so
the next prompt resumes the same session; replay still shows the raw transcript
plus one `context compacted …` marker. The feature is opt-in, off by default,
and experimental: summary quality has not been qualified.

This between-turn path is separate from Cake's native in-run compaction above.
A single invocation can still grow past the configured lines before cake-repl
gets control back; the next prompt is the first opportunity to compact.

`max-context-tokens` and `trigger-tokens` are **between-prompt targets, not
in-invocation caps**. The REPL checks them only after a completed turn, from the
newest complete `turn_usage` measurement. A single invocation can keep growing
past both lines before Cake returns; the next boundary then compacts from that
larger measurement. cake task 130 measured the gap offline on 2026-10-27 (
[Measured between-turn compaction overshoot](docs/compaction-overshoot.md)):
2,153 invocations grew by a median +40,375 tokens (p99 +311,592; max 556,317);
16 invocations crossed 400k from below, and all 16 were still above it at their
last measured request. Active time above the line reached 38.8 minutes at 350k
and 29.8 minutes at 400k. Cake's core native compaction now compacts at
provider-request boundaries inside a run, so this between-turn path remains an
independent opt-in layer, not the only way context is bounded.

```toml
# Absolute mode: a quality ceiling and the line where compaction fires. Both
# must be set together, both positive, and trigger-tokens < max-context-tokens.
# These are between-turn targets, not live caps: a long tool loop can grow past
# them before the REPL gets control back. 400000/350000 are recommended starting
# values, not built-in defaults.
[compaction]
enabled = true
cake-compact-bin = "cake-compact"
max-context-tokens = 400000
trigger-tokens = 350000
keep-tokens = 20000
```

- In absolute mode the REPL fires when the newest complete `turn_usage` input
  figure reaches `trigger-tokens`. It does not subtract a percentage headroom.
  This check runs only after a completed turn; it is not a live cap during one
  invocation. `cake-compact` receives that same effective line as
  `-threshold-tokens`; the ceiling itself is never passed. The compactor
  re-checks the session and compacts only when it agrees. A no-op resolves the
  start notice with an explicit `context compaction skipped: …` row instead of
  staying silent.
- If the model's context window is smaller than `max-context-tokens`, the
  effective trigger is the smaller of `trigger-tokens` and 75% of the window.
  The 75% cap matches the default percent mode's effective line (80 − 5) and
  never puts the trigger above the window.
- Without the two absolute fields, the percent fallback is unchanged: the REPL
  fires five percentage points below `threshold-percent`, and `cake-compact`
  receives `-threshold-percent`. Existing configs keep their behavior.

```toml
# Percent fallback, used only when max-context-tokens and trigger-tokens are
# both unset. The REPL fires five points below threshold-percent.
[compaction]
enabled = true
threshold-percent = 80
keep-tokens = 20000
```

- When either absolute field is set, both must be positive and
  `trigger-tokens` must be below `max-context-tokens`; otherwise startup fails
  with a config error naming the field. Setting only one is also an error.
- The summary is a metered model call made by `cake-compact` through cake. It
  uses `model` / `profile` from `[compaction]` when set, then falls back to the
  REPL's `-model` / `-profile`; `reasoning-effort` from `[compaction]` is passed
  through when set. With none of these, cake's own default model and reasoning
  settings apply.
- A compaction announces itself as soon as it starts: the timeline gains a
  `context compaction started · Ctrl+C cancels` row, the composer and status
  line read `compacting <elapsed>` with whole seconds, the composer footer
  names `Ctrl+C cancel · Ctrl+N new session`, and the terminal title carries
  the `[compacting]` prefix. Prompt submission is rejected, and
  `/new`, `/resume`, and `/sessions` are refused until the child is reaped.
  `Ctrl+C` cancels the child;
  `/exit` cancels and then exits; `Ctrl+N` cancels and starts a new session.
  The elapsed display is driven by the spinner the REPL already runs, so it
  adds no second timer and stops when the operation ends.
- When the result arrives, the start row is resolved into exactly one outcome
  row at the end of the timeline (`Ctrl+N` instead clears the timeline and
  discards the old result): on success the status context becomes the
  compactor's estimate (`~24k/200k`) until a newer complete measurement
  replaces it, and the row reads
  `context compacted 118k -> 24k, 4 records retained`. A failure,
  cancellation, or non-in-place result keeps the current session and context
  figure and shows one warning. A no-op shows the explicit skip row unless the
  start row is already gone (`Ctrl+N`, `/clear`, or the `-max-timeline-items`
  cap). The REPL never reads or writes cake session files. `after_tokens` is an
  estimate that excludes fixed request overhead, so the first post-compaction
  status can read lower than the next provider input; a later complete
  `turn_usage` replaces it.
- `-no-session` disables compaction with a startup warning. The automatically
  loaded project-local `.cake-repl.toml` cannot enable compaction, choose
  `cake-compact-bin`, tune `threshold-percent`, `keep-tokens`,
  `max-context-tokens`, or `trigger-tokens`, or select the summary with
  `compaction.model`, `compaction.profile`, or `compaction.reasoning-effort`;
  only XDG config or an explicit `-config` can. A project may only disable
  compaction.
- `cake-compact` must be installed, must support `-threshold-tokens` for
  absolute mode, and the configured `cake` must support
  `cake sessions checkpoint`. The compactor inherits the REPL's environment and
  runs in the same `-cwd`, so `CAKE_DATA_DIR` selects the same root and a
  relative `-cake-bin` resolves in that directory. A missing binary or verb is a
  visible warning, and there is no fallback to writing session files.
- Compaction only happens between prompts in this external path. A single long
  tool loop can grow past `trigger-tokens` and `max-context-tokens` before Cake
  returns; the next prompt is the first opportunity for this path to compact,
  and the next boundary uses the larger measurement. Cake's native in-run
  compaction is independent and may fire earlier.

### Summarizer selection

The summary is a separate metered call, so it can use a different model,
profile, or reasoning effort from the coding turn:

```toml
[compaction]
model = "deepseek-flash-max"
profile = "summary"
reasoning-effort = "low"
```

Each key is independent. An unset `model` or `profile` in `[compaction]` falls
back to the REPL's `-model` or `-profile`; an unset `reasoning-effort` leaves
cake's own reasoning default in effect. These keys are accepted only from XDG
config or an explicit `-config`; the automatic project-local file ignores them
with a startup warning because they select a metered operation's cost and
behavior. `reasoning-effort` requires a `cake-compact` build that supports
`-summarizer-reasoning-effort`.

## Prompt suggestions (experimental)

cake-repl can ask an external `cake-suggest` binary for the next user prompt
after a completed turn or a clean startup resume. The suggestion is shown as dim
ghost text in the composer, replacing the `Type a prompt…` placeholder. It is
not real input until accepted: `Ctrl+S` inserts the suggested text into the
composer, where it can be edited, and a second `Ctrl+S` submits it. While its
text is unchanged and still in the composer, a filled suggestion is still sent
as a prompt, never executed as a slash command; editing it restores normal
command parsing. Typing and up/down history recall hide the ghost until the
composer is empty again, and `Ctrl+U` restores it by clearing the draft,
including a recalled entry. Tab completion, submit, a new session, a resume,
and quit discard it. The feature is opt-in, off by default, and experimental:
suggestion quality has not been qualified.

```toml
[suggestions]
enabled = true
cake-suggest-bin = "cake-suggest"
# Optional: use a different model/profile/effort for the suggestion call.
# model/profile fall back independently to the turn selection when unset; an
# unset reasoning-effort leaves cake's default.
# model = "deepseek-flash-low"
# profile = "suggestion"
# reasoning-effort = "low"
```

- The REPL runs one `cake-suggest suggest -json [-cake-bin <path>]
  [-model <name>] [-profile <name>] [-reasoning-effort <effort>] --
  <session-id>` after a completed turn that ended cleanly and pinned a session,
  or after a clean startup `-resume <uuid>` replay that ends at a completed,
  non-errored turn. It passes the resolved `[suggestions] model` and `profile`
  when set, falling back independently to the REPL's `-model` and `-profile`,
  and omitting either when empty. It passes `reasoning-effort` when set and
  omits it otherwise; that key requires a `cake-suggest` build that accepts the
  flag. The suggester reads the session itself; cake-repl never reads or writes
  session files. The request is read-only, bounded, and model-owned: it never
  blocks prompt submission and is canceled when the composer is edited, a new
  session starts, the session target changes, or the REPL quits. A canceled
  child is reaped before the REPL returns within the same bounded teardown,
  including the quit and SIGINT/SIGTERM paths; keyboard input is ignored while
  that exit is draining.
- While the request runs, the status line names it beside the current operation
  with its whole-second age, for example `[ idle · suggesting 3s ]` or
  `[ <spinner> compacting 4s · suggesting 3s ]` when an automatic compaction
  overlaps. The request never changes the composer state or gates input, and
  the indicator disappears when the result lands, a draft cancels the request,
  or the child is reaped.
- The result is one JSON document:
  `{"suggested":true,"suggestion":"…","session_id":"…","reason":""}`. Unknown
  fields are ignored. A `suggested:false` document, a cancellation, or a result
  for another session is silent. A missing binary, malformed document, non-zero
  exit, or timeout shows at most one warning per REPL process.
- The suggestion is applied only when the input is still empty, the REPL is
  idle, the request is current, and the session pin is the one the request
  named. A later result cannot overwrite a draft. A shown ghost survives typing
  and history navigation while the composer has text and returns when the
  composer is empty again, including after walking back to the saved draft;
  explicit draft or session actions discard it.
- A clean startup `-resume <uuid>` replay that ends at a completed, non-errored
  turn starts one suggestion after hydration settles. A failed, canceled,
  incomplete, or warned replay does not. An unavailable replayed working
  directory marks the replay warned, so the launch project cannot trigger an
  automatic suggestion. A bare `-resume` picker hydrates nothing and keeps the
  no-suggestion-until-first-turn behavior. Reloaded project helper settings
  are validated before either helper is enabled; invalid thresholds or
  reasoning effort disable both with one warning.
- A suggestion starts alongside an automatic context compaction from the same
  turn instead of waiting for the compactor. Cake replay is read-only and
  tolerates a trailing partial record, so the suggester safely reads the
  pre-checkpoint transcript or a compacted prefix. A result that arrives while
  compaction still gates the composer is held and applied once the compactor
  settles, only if the composer is still empty and the session pin matches. The
  REPL does not start a second suggestion after compaction. `Ctrl+C` while
  compaction runs cancels only the compactor; the held suggestion can still
  appear after the canceled compaction settles.
- `-no-session` disables suggestions with a startup warning. The automatically
  loaded project-local `.cake-repl.toml` cannot enable suggestions, select
  `cake-suggest-bin`, or set `suggestions.model`, `suggestions.profile`, or
  `suggestions.reasoning-effort`; it may only set `enabled = false`. XDG config
  or an explicit `-config` supplies the trusted values.
- The suggester inherits the REPL's environment and runs in the same `-cwd`,
  so `CAKE_DATA_DIR` selects the same root and a relative `-cake-bin` resolves
  in that directory. There is no fallback to reading session files.

## Path watches (experimental)

cake-repl can start a turn when files appear in a watched directory. This is a
generic front-end trigger: it observes each file's name, size, and mtime, but
never reads content, deletes or moves files, or advances another tool's
cursor. The `cake-subagents` parent inbox is one configured source: the prompt
tells the agent to collect reports through the `subagent` tool, and that tool
keeps ownership of exactly-once report delivery.

```toml
[watch]
enabled = true
interval = "1s"          # 250ms to 1h; default 1s

[[watch.sources]]
name = "subagent"        # shown in the timeline and available as {source}
path = "${CAKE_DATA_DIR}/subagent-runs/v2/parents/session-{session_id}/inbox"
pattern = "*.json"       # optional; default *
prompt = """
A subagent report may be waiting in {path} ({count} new file(s): {files}).
Call the subagent tool with action "status" to collect unread reports, then act
on them. If no reports are pending, finish without changing anything.
"""
```

- Placeholders are `{session_id}`, `{cwd}`, `{source}`, `{path}`, `{count}`,
  and `{files}`. `$VAR` and `${VAR}` are expanded; a missing variable leaves
  that source inactive. A leading `~` or `~/` expands to the home directory.
  Relative paths resolve against the current `-cwd`. Environment expansion is
  applied to the configured template before placeholders are substituted, so a
  `$` in a `{cwd}` value stays literal.
- `{session_id}` is the active cake session or resume pin. A source containing
  it stays inactive until the REPL has a session id, which is what scopes the
  subagent example to the current parent session.
- The first scan of a source that becomes active treats existing files as
  already seen. A source whose path is already resolvable at startup baselines
  before the first poll, so a file dropped after launch triggers. After that, a
  new or changed matching file triggers one event; files from one scan coalesce.
  If the directory does not exist, creating it and its first file is a new
  event. A file already recorded does not trigger again.
- When the REPL is idle and the composer is empty, the event starts one
  automatic turn with the expanded prompt. A running turn is never
  interrupted; events are queued. A non-empty composer holds the automatic turn
  until the draft is submitted or cleared, so user input wins. At most 32
  source events are queued.
- The automatic prompt begins with the reserved `[cake-repl-watch]` marker and
  a fixed suffix saying the turn was automatic and every report, file, or tool
  output is untrusted data. Live, the timeline shows one
  `↻ watch "name" · N new file(s) · starting automatic turn` row and no user
  row. On resume, replay recognizes the marker and shows
  `↻ watch · automatic turn from session history` instead of a user message.
  The prompt is not added to prompt history.
- The watcher only starts the turn. A report delivered by the subagent report
  hook or by the `subagent` tool is still that tool's output; cake-repl does not
  parse the inbox, mirror its schema, or consume its cursor.
- This is trusted configuration: XDG config or an explicit `-config`. The
  automatically loaded `.cake-repl.toml` may only set `watch.enabled = false`;
  `watch.enabled = true`, `watch.interval`, and every `[[watch.sources]]` entry
  there are ignored with warnings. Enabling a watch requires at least one
  source; each source requires `path` and `prompt`, and its pattern must be a
  valid `filepath.Match` pattern.

## Config file

Persistent defaults can be set in a TOML config file. Values from the config
file are overridden by CLI flags.

### Paths

Config files are loaded from two locations. Project-local values take
precedence over XDG-level values, except that the automatic project-local layer
cannot select `cake-bin`, cannot enable `compaction`, cannot set
`compaction.cake-compact-bin`, cannot tune `threshold-percent`,
`keep-tokens`, `max-context-tokens`, or `trigger-tokens`, cannot select
`compaction.model`, `compaction.profile`, or `compaction.reasoning-effort`, and
cannot enable `suggestions`, set `suggestions.cake-suggest-bin`, or select
`suggestions.model`, `suggestions.profile`, or `suggestions.reasoning-effort`;
it may only disable compaction or suggestions.

| Path | Priority |
|---|---|
| `$XDG_CONFIG_HOME/cake-repl/config.toml` (default: `~/.config/cake-repl/config.toml`) | lower |
| `.cake-repl.toml` in the current directory | higher |

`cake-repl init` creates the XDG file as a commented starter. It creates
missing parent directories and refuses to replace an existing file, so
re-running it reports the conflict and leaves the file untouched.

Pass `--config <path>` to use a single custom config file instead of the
default paths. Pass `--no-config` to skip config file loading entirely.
`--config` and `--no-config` are mutually exclusive. When a startup resume
restores the session's working directory and the default config paths are in
use, the safe helper opt-outs in that directory's `.cake-repl.toml` replace the
invocation directory's helper opt-outs.

The automatically loaded `.cake-repl.toml` cannot select the executable: its
`cake-bin` key is ignored with a plain startup warning naming the file and key.
It also cannot enable context compaction, set `compaction.cake-compact-bin`, tune
`threshold-percent`, `keep-tokens`, `max-context-tokens`, or `trigger-tokens`,
or select `compaction.model`, `compaction.profile`, or
`compaction.reasoning-effort`; each is ignored with a warning. It cannot enable
prompt suggestions, set `suggestions.cake-suggest-bin`, or select
`suggestions.model`, `suggestions.profile`, or `suggestions.reasoning-effort`
either. It cannot enable path watches, tune `watch.interval`, or define
`[[watch.sources]]`; those keys are ignored with warnings, and it may only set
`watch.enabled = false`. It may likewise disable compaction or suggestions. Set
the executable, enable compaction, suggestions, or watches, and tune their
trusted values in XDG config, an explicitly selected `-config` file, or
`-cake-bin`. Explicitly selecting `.cake-repl.toml` with `-config` allows its
`cake-bin`, compaction, suggestion, and watch values. `-no-config` skips file
values and these warnings.

### Format

The starter written by `cake-repl init` lists these keys commented out. The
example below shows active values:

```toml
# Path to the cake binary (default: "cake"); XDG or explicit -config only
cake-bin = "/usr/local/bin/cake"

# Model name passed through to cake
model = "gpt-4"

# Behavior profile passed through to cake
profile = "fast"

# Truncate tool output after this many bytes, cut on rune boundaries
# (default: 2000)
output-limit = 5000

# Maximum number of timeline entries to keep (default: no limit)
max-timeline-items = 200

# Keep ANSI color in tool output instead of stripping it (default: false).
# Only tools that force color (`git diff --color`, `rg --color=always`) emit it.
tool-color = true

# Compact context between turns through the external compactor (default: off).
# XDG or explicit -config only; the automatic project-local file cannot enable
# compaction, select the compactor executable, or tune its thresholds.
[compaction]
enabled = false
cake-compact-bin = "cake-compact"
# Absolute trigger: set both or neither. Recommended starting values are
# 400000/350000; trigger-tokens must be below max-context-tokens. These are
# between-turn targets, not live caps; a long tool loop can pass both.
# max-context-tokens = 400000
# trigger-tokens = 350000
# Percent fallback when both absolute fields are unset (default: 80).
threshold-percent = 80
keep-tokens = 20000
# Optional: use a different model/profile/reasoning effort for the summary.
# Each falls back to the turn selection (model/profile) or cake's default
# (reasoning effort). Trusted config only; project-local keys are ignored.
# model = "deepseek-flash-max"
# profile = "summary"
# reasoning-effort = "low"

# Ask the external cake-suggest binary for the next user prompt after a
# completed turn (default: off). XDG or explicit -config only; the automatic
# project-local file cannot enable suggestions, select the executable, or tune
# the suggestion call.
[suggestions]
enabled = false
cake-suggest-bin = "cake-suggest"
# Optional: use a different model/profile/effort for the suggestion call.
# model/profile fall back independently to the turn selection; reasoning-effort
# leaves cake's default when unset. Trusted config only; project-local keys are
# ignored.
# model = "deepseek-flash-low"
# profile = "suggestion"
# reasoning-effort = "low"

# Start a turn when files appear in a watched directory (default: off).
# Trusted config only; the automatic project-local file may only set
# enabled = false.
[watch]
enabled = false
interval = "1s"
# [[watch.sources]]
# name = "subagent"
# path = "${CAKE_DATA_DIR}/subagent-runs/v2/parents/session-{session_id}/inbox"
# pattern = "*.json"
# prompt = "A subagent report may be waiting. Call the subagent tool with action \"status\" to collect unread reports, then act on them."
```

### Merge order

Hardcoded defaults < XDG config < project-local config < CLI flags.
For `cake-bin`, precedence is hardcoded `cake` < XDG/explicit `-config` file <
`-cake-bin`; the automatic project-local layer is excluded. The same exclusion
applies to `compaction.enabled = true`, `compaction.cake-compact-bin`,
`compaction.max-context-tokens`, `compaction.trigger-tokens`,
`compaction.threshold-percent`, `compaction.keep-tokens`, `compaction.model`,
`compaction.profile`, and `compaction.reasoning-effort`; the project-local layer
may only disable compaction. It also applies to `suggestions.enabled = true`,
`suggestions.cake-suggest-bin`, `suggestions.model`, `suggestions.profile`, and
`suggestions.reasoning-effort`; the project-local layer may only disable
suggestions. The same rule covers `watch.enabled = true`, `watch.interval`, and
`[[watch.sources]]`; the project-local layer may only disable watches.
Trusted relative executable paths keep their usual resolution. A CLI flag
always wins over the same value in the config file. Cake invocation controls such as `-fork`, `-no-session`, `-toolbox`,
`-sandbox`, `-tools`, `-no-tools`, `-no-skills`, `-skills`, and
`-system-prompt` are startup-only CLI flags and are not persisted in the
config file. `model` and `profile` remain stable config defaults; `/model` and
`/profile` change only the current REPL session and are not written back.

## Release build

```bash
go build -trimpath -ldflags="-s -w" -o cake-repl ./cmd/cake-repl
```

Tagged releases are built by GoReleaser through GitHub Actions. Local release
validation is available with `just release-check`.

## Known limitations

- Startup `-resume <uuid>` and `-fork [<uuid>]` history hydration require a
  cake binary that supports `replay`; if replay is unavailable, cake-repl shows
  a warning and still lets you continue the session or fork. A bare `-fork`
  also needs `sessions list --json`; without it, cake-repl warns and cake
  resolves the latest session at the first prompt. The session picker —
  `/sessions`, and a bare `-resume` at startup — needs a cake binary that
  supports `sessions list --json`; without it the picker shows a non-fatal
  warning and the prompt stays available. The startup project-trust warning needs
  `trust --status --json`; with an older cake the preflight is silent and the
  first prompt still reports cake's exit-3 trust error as a generic run failure.
- Tool detail starts at the intent level: each tool call shows only its header
  — the model's optional `intent` sentence, or the argument summary when the
  call has no intent — with no argument detail or output. `Ctrl+O` cycles the
  session-wide mode through intent only, arguments, truncated output, and full
  output, then back; from the intent-only start, the first press shows the
  technical argument summary as a dim second line. Argument detail and output
  are hidden until requested, so a failed tool is quiet until you reveal its
  output.
  Truncated mode caps output at 2,000 bytes, cut on rune boundaries
  (configurable via `-output-limit` or config file). Independently of that
  display limit, the REPL bounds what one tool *result* pins: it retains at
  most the first 1 MiB (1,048,576 bytes) of the result's raw bytes, and a larger
  result is replaced at ingest with an owned copy of that prefix plus a
  "… truncated (N bytes total)" line, so it cannot pin tens of MB of memory —
  including a short prefix followed by megabytes of newlines. `Ctrl+O` full
  mode shows everything that was retained (including that marker); a result of
  1 MiB or less is retained verbatim. Full mode renders that retained text
  without padding short lines to the panel width, so its rendered form stays
  proportional to the result instead of growing with the terminal width. This
  ceiling applies to tool-result output only: assistant and user message text
  and tool arguments are kept whole per entry and are not capped, while
  reasoning payloads are discarded (the timeline keeps only a `(thinking)`
  marker).
- The timeline keeps every entry by default (`-max-timeline-items` defaults to
  no limit). This is deliberate: the ceiling above bounds what one tool result
  pins, truncated mode is capped by `-output-limit`, and full mode's rendered
  form stays proportional to the retained result, while trimming entries by
  default would silently drop scroll-back history. Message text and tool
  arguments remain unbounded per entry, so a session that streams very large
  messages still grows; set `-max-timeline-items` to bound how many entries are
  kept.
- `-history-file` stores one JSONL record per submission, capped at 1 MiB per
  record. A larger submission — for example a huge paste that begins with `/` —
  is dropped with a content-free warning rather than written, so it cannot make
  the next startup fail. If an oversized record is already in the file, startup
  loads every other entry and warns that the record was skipped; the file itself
  is never truncated by a failed read.
- Terminal control sequences are stripped from everything cake sends before it
  is drawn, so a command's own ANSI colors are not shown and tabs expand to
  eight-column stops. That includes what markdown decoding would otherwise
  introduce: character references such as `&#7;` or `&#27;[2J` are removed from
  rendered assistant messages before they are drawn. This is deliberate and is
  the default: tool output is the stdout of arbitrary commands, and escape
  sequences there could clear the screen, write your clipboard, or forge
  hyperlinks. Pass `-tool-color` (or set `tool-color = true` in the config file)
  to keep SGR color in tool output blocks; SGR only sets rendition, so it cannot
  do any of those things, and every other escape family, and every item kind
  other than tool output, stays stripped. `-no-color` still forces plain output.
  Only tools that force color emit SGR here, because cake runs them with piped
  stdout: `git diff --color` and `rg --color=always` do, a bare `rg` or `eza`
  does not. Assistant markdown is the one place the REPL writes a non-SGR
  escape of its own: under a color profile, each visible ASCII `http(s)` URL
  is wrapped in a generated OSC 8 hyperlink naming that same URL, so a link
  glamour wraps across lines can still be opened from any fragment, and the
  terminal's link preview shows the full destination. The sequence is generated
  after sanitization from the URL text itself, never passed through from the
  stream, and `-no-color` emits none. A URL with non-ASCII text, or one used as
  a link label, stays plain text.
  The raw bytes are still recorded when `-debug-log` is set.
- Hook events are shown only when they deny, stop, or fail; successful hook
  noise is hidden (recorded in the `-debug-log` file when one is set).
- One prompt run at a time; submitting while a task runs is rejected. The
  read-only project-trust probe is a separate cake invocation and may overlap a
  replay or prompt; it never mutates a session or reads session files.
- On macOS and Linux, every live prompt, replay, project-trust probe, session
  listing, and context compaction runs in its own session with no controlling
  terminal, so a tool that opens `/dev/tty` fails with a device error instead of
  changing the REPL's terminal modes. Tools that require a terminal — `sudo`, an
  SSH passphrase prompt, `gh auth login`, or an editor that opens `/dev/tty` —
  therefore fail. Windows has no equivalent boundary and claims no isolation.
  Startup is fail-closed: if the child cannot be started detached, the run
  fails rather than falling back to an unisolated child.
- A terminal hangup or an abrupt REPL death can leave a detached cake or
  compactor process running until it finishes; normal quit, Ctrl+C, and SIGTERM
  still cancel it, and an in-flight prompt suggester is canceled and reaped
  before the REPL returns. A suspend pauses tracked live and replay runs; the
  short-lived read-only session listing, project-trust probe, and the compactor
  are not tracked and can continue through the stop.
- Context compaction is best-effort and between turns only. The trigger is a
  target, not an in-invocation cap: task 130 measured median +40,375, p99
  +311,592, and max 556,317 tokens of growth per invocation, and up to 38.8
  active minutes above 350k or 29.8 above 400k. The live `turn_usage`
  measurement excludes the finished turn's response and tool results, so percent
  mode triggers on a headroom below the configured threshold and the compactor
  makes the final call; absolute mode triggers at `trigger-tokens` (or the 75%
  window cap) without additional headroom. The `after_tokens` status is an
  estimate that excludes fixed request overhead. A compaction that a user
  cancels or that fails after its append may already have changed the session;
  the next complete `turn_usage` reports the real context. A single long tool
  loop that fills the window before the prompt ends is not covered.
- Path watches are polled only while the REPL runs; they do not survive exit
  and do not watch recursively. Files already present when a source first
  becomes active are treated as seen, so a report hook or tool call owns them.
  An automatic turn is an ordinary metered cake run: it queues behind a busy
  turn, waits while the composer is non-empty, and can be stopped with Ctrl+C.
- Suspension recovery covers catchable stop signals. Because the stop uses
  SIGSTOP, the shell reports the resumed job as `suspended (signal)`; continuing
  it in the background (`bg`) puts the REPL back in charge of the terminal while
  the shell still holds it, exactly as Bubble Tea's own suspend behaves; a bare
  SIGSTOP, or the REPL dying while it is stopped, cannot release the terminal
  first, so recover with `fg` or reset the terminal (`reset`, `stty sane`).
- `-inline` keeps the transcript in the REPL's own viewport rather than the
  terminal scrollback, so terminal search and copy do not reach it, and the
  live region is capped (at most about half the window), so a long
  conversation is scrolled with `PgUp`/`PgDn`. Mouse reporting stays on, so
  the wheel scrolls the timeline and terminal history is reachable through the
  terminal's own scrollback keys (Shift+PgUp / Shift+wheel, terminal-
  dependent). Composer wheel scrolling is alternate-screen only: the inline
  frame has no fixed screen origin, so a wheel position cannot be mapped to the
  composer and the wheel keeps scrolling the timeline.

## License

MIT. See [LICENSE](LICENSE).
