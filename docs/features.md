# Features

Cake manages context compaction inside each run. Prompt suggestions and path
watches are experimental and off by default. `/goal` is an explicit, bounded
continuation loop that uses the same external `cake-suggest` helper. The
project-local `.cake-repl.toml` layer may only disable suggestions and watches;
compaction is configured in Cake's own settings.

## Native compaction

Cake compacts context inside a run, before a provider request or after the
final answer, using its adaptive scheduler. cake-repl renders that lifecycle
from the stream and never launches an external compactor or reads session
files:

- `compaction_start` adds one info row naming the trigger and the estimated
  before size, for example `context compaction started · threshold, ~118k before`.
- A live checkpoint under that start adds no second row. A `committed`
  `compaction_end` resolves the start into exactly one
  `context compacted ~118k -> ~24k, 4 records retained · 1.5s` marker and
  immediately updates the estimated context from the end's after figure. The
  elapsed suffix uses the end's reported `elapsed_ms` (or the start-to-end wall
  time when it is absent); a bare live checkpoint without a start uses its
  `summary_time_ms` when present. Estimated token counts in the start notice,
  marker, and status context carry a `~` prefix.
- `no_op` and `no_fit` resolve it into one `context compaction skipped: …` row,
  and `failed` into one warning; both carry the same elapsed suffix when a
  duration is reported. An end-only record from a request that never prepared a
  candidate is shown the same way, because it has no start row to resolve.
- The debug log records compaction diagnostics only: trigger, cause, strategy
  and fallback, summary target and estimate, summary usage counters (input,
  cached, output, reasoning, visible, and total tokens plus the cached/reasoning
  reported markers), summary time, elapsed time, and failure class. The summary
  text is never rendered as a timeline item.
- If a run ends before the end record arrives, the start row becomes a canceled
  or incomplete warning so it never stays pending. An unknown future status
  becomes a generic info row instead of disappearing.
- Replay ignores `compaction_start`, keeps the `compaction` checkpoint as the one
  marker and estimate seed, and adds nothing for a committed end. A non-committed
  replay outcome is still rendered. Older Cake streams with only a bare
  checkpoint keep the marker and estimate-seed behavior. Elapsed time is shown
  for live outcomes only.
- Native compaction happens inside the run (one-shot or live serve owner), so
  task progress, input gating, and
  cancellation through `task_complete` remain those of the task: prompt
  submission and session retargeting stay blocked while Cake is working,
  `Ctrl+C` cancels the task, and there is no separate compaction control.

### Configuration

Native compaction is configured in Cake, not cake-repl. Use Cake's global
`$XDG_CONFIG_HOME/cake/settings.toml` (default
`~/.config/cake/settings.toml`), a project `.cake/settings.toml`, or a Cake
profile `[compaction]` table. Old cake-repl `[compaction]` settings are no
longer supported; if present in the XDG config, an explicit `-config`, or
`.cake-repl.toml`, they are ignored at startup with a warning naming the file
and migration target.

```toml
[compaction]
enabled = true
strategy = "auto"
soft_tokens = 80000
mid_task_tokens = 160000
keep_recent_tokens = 20000
summary_tokens = 4096
summary_timeout_secs = 180
```

Cake 0.4.0 enables adaptive native compaction by default for supported
persisted sessions, so compaction works without a config change; older builds
may require `[compaction] enabled = true`. Explicit `enabled = false` is always
honored: it prevents new checkpoints while existing checkpoints remain
restorable. `strategy = "auto"` uses same-session continuation when compatible
and falls back to a bounded transcript summary when a separate summarizer is
configured or the full prefix cannot fit. `soft_tokens` (or `soft_percent`)
sets the after-answer line, `mid_task_tokens` (or `mid_task_percent`) sets the
best-effort pre-request line, and Cake derives the safety line from the model's
context window.

Minimum Cake version: 0.2.0 provides the native compaction lifecycle records
and checkpoint replay that cake-repl renders. Cake 0.4.0 includes adaptive
scheduling and enables it by default; the adaptive scheduler keys (`strategy`,
`soft_tokens`, `mid_task_tokens`, `soft_percent`, `mid_task_percent`) are not
available in 0.2.0, which accepts its earlier `[compaction]` keys
(`trigger_tokens`, `threshold_percent`, `keep_recent_tokens`, `summary_tokens`,
`summary_timeout_secs`, `model`, `profile`, `reasoning_effort`). Cake 0.4.0
accepts `trigger_tokens` and `threshold_percent` as soft aliases and
`hard_tokens`, `hard_percent`, `hard_limit_tokens`, and `hard_limit_percent` as
mid-task aliases; prefer the canonical `soft_*` and `mid_task_*` keys.

### Migrating from cake-repl compaction

Older cake-repl releases ran the external `cake-compact` wrapper between turns.
Remove the `[compaction]` table and any `cake-compact-bin` from cake-repl's
config and configure Cake instead:

| Old cake-repl `[compaction]` | Cake `[compaction]` |
| --- | --- |
| `enabled` | `enabled` |
| `trigger-tokens` | `soft_tokens` (or legacy `trigger_tokens`) |
| `threshold-percent` | `soft_percent` (or legacy `threshold_percent`) |
| `keep-tokens` | `keep_recent_tokens` |
| `model`, `profile` | `model`, `profile` |
| `reasoning-effort` | `reasoning_effort` |
| `max-context-tokens` | remove; Cake derives the safety line from the model window |
| `cake-compact-bin` | remove; no external compactor is run |

Start from Cake's adaptive defaults (`soft_tokens = 80000`,
`mid_task_tokens = 160000`) when moving from the old absolute pair; the old
between-turn ceiling is not a Cake setting. The external `cake-compact` wrapper
is no longer discovered or invoked, and never enable it at the same time as
Cake's native compaction. `-no-session` disables persisted-session creation, so
Cake creates no checkpoints for that run.

### Rollback

Setting Cake's `[compaction] enabled = false` stops new native checkpoints
without deleting or bypassing existing ones; set it back to `true` to resume.

To return to between-turn compaction while `cake-compact` is still available,
install the previous cake-repl release (`v0.3.0`) and `cake-compact`, set Cake's
`[compaction] enabled = false`, and restore cake-repl's `[compaction]` settings
(including `cake-compact-bin`) in XDG or explicit config. Never run both
compactors in one session. Session IDs stay stable, so existing checkpoints
remain valid across the rollback.

## Prompt suggestions

cake-repl can ask an external `cake-suggest` binary for the next user prompt
after a completed turn or a clean startup resume. The suggestion is shown as dim
ghost text in the composer, replacing the `Type a prompt…` placeholder. It is
not real input until accepted.

`Ctrl+S` inserts the suggested text into the composer, where it can be edited,
and a second `Ctrl+S` submits it. While its text is exactly unchanged,
including leading and trailing whitespace, a filled suggestion is still sent as
a prompt, never executed as a slash command; any edit restores normal command
parsing. Typing and up/down history recall hide the ghost until the composer is
empty again, and `Ctrl+U` restores it by clearing the draft, including a
recalled entry. Tab completion, prompt submission, a new session, a resume, and
quit discard it. Slash commands other than `/new`, `/resume`, `/sessions`, and
`/exit` preserve the ghost; the composer returns to showing it after the
command is submitted.

The feature is opt-in, off by default, and experimental: suggestion quality has
not been qualified. While a `/goal` is active, normal ghost suggestions are
suspended; when the goal ends, a normal suggestion request resumes immediately
when automatic suggestions are enabled and the usual gates hold (idle REPL,
empty composer, pinned session, no queued watch turn). A goal uses the same
`[suggestions]` helper settings without requiring automatic suggestions to be
enabled.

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

### Request

The REPL runs one command after a completed turn that ended cleanly and pinned a
session, or after a clean startup `-resume <uuid>` replay that ends at a
completed, non-errored turn:

```text
cake-suggest suggest -json [-cake-bin <path>] [-model <name>]
  [-profile <name>] [-reasoning-effort <effort>] -- <session-id>
```

It passes the resolved `[suggestions] model` and `profile` when set, falling back
independently to the REPL's `-model` and `-profile`, and omitting either when
empty. It passes `reasoning-effort` when set and omits it otherwise; that key
requires a `cake-suggest` build that accepts the flag.

The suggester reads the session itself; cake-repl never reads or writes session
files. The request is read-only, bounded, and model-owned: it never blocks
prompt submission and is canceled when the composer is edited, a new session
starts, the session target changes, or the REPL quits. A canceled child is
reaped before the REPL returns within the same bounded teardown, including the
quit and SIGINT/SIGTERM paths; keyboard input is ignored while that exit is
draining.

### Indicator

While the request runs, the footer shows its age, for example `suggesting 3s`.
The request never changes the composer state or gates input, and the
indicator disappears when the result lands, a draft cancels the request, or the
child is reaped.

### Result

The result is one JSON document:

```json
{"suggested":true,"suggestion":"…","session_id":"…","reason":""}
```

Unknown fields are ignored. A `suggested:false` document, a cancellation, or a
result for another session is silent. A missing binary, malformed document,
non-zero exit, or timeout shows at most one warning per REPL process.

The suggestion is applied only when the input is still empty, the REPL is idle,
the request is current, and the session pin is the one the request named. A later
result cannot overwrite a draft. A shown ghost survives typing and history
navigation while the composer has text and returns when the composer is empty
again, including after walking back to the saved draft; tab completion, prompt
submission, a new session, a resume, and quit discard it, while slash commands
other than `/new`, `/resume`, `/sessions`, and `/exit` preserve it.

### Startup

A clean startup `-resume <uuid>` replay that ends at a completed, non-errored
turn starts one suggestion after hydration settles, unless an initial `-prompt`
is pending. A failed, canceled, incomplete, or warned replay does not. An
unavailable replayed working directory marks the replay warned, so the launch
project cannot trigger an automatic suggestion. A bare `-resume` picker hydrates
nothing and keeps the no-suggestion-until-first-turn behavior. Reloaded project
helper settings are validated before the helpers are enabled; a load or
validation failure disables automatic suggestions and path watches, clears
queued watch events, and shows one warning.

### Requirements and scope

- `-no-session` disables suggestions with a startup warning. The project-local
  layer may only set `enabled = false`; see
  [trusted vs project-local](config.md#trusted-vs-project-local).
- The suggester inherits the REPL's environment and runs in the same `-cwd`, so
  `CAKE_DATA_DIR` selects the same root and a relative `-cake-bin` resolves in
  that directory. There is no fallback to reading session files.

## Goals

`/goal <prompt>` starts an explicit goal loop for the current REPL process. It
has no config section and no named goal library. The prompt is trimmed, limited
to 4 KiB, and submitted once as the first Cake turn; it is not re-parsed as a
slash command. The same prompt is then reused as the completion condition. One
goal may be active at a time, and a goal requires a persisted session (`-no-session`
refuses it).

After every successful goal turn, cake-repl calls the configured
`cake-suggest` helper with the goal prompt:

```text
cake-suggest suggest -json [-cake-bin <path>] [-model <name>]
  [-profile <name>] [-reasoning-effort <effort>] -goal <goal> -- <session-id>
```

The helper performs one read-only model call and returns the normal document
plus `goal_met` and `goal_reason`. Completion is a model judgment based on
concrete session transcript and tool-result evidence; there is no deterministic
verifier. The helper binary, model, profile, and reasoning effort come from the
`[suggestions]` settings; `suggestions.enabled` controls only automatic ghost
suggestions, not `/goal`. The helper must support goal mode and its single
stale-capture recovery.

The loop stops when any of these happens:

- `goal_met` is true, with `goal met: <goal_reason>`.
- `goal_met` is false and no next suggestion is proposed.
- The helper fails, times out, or returns malformed/conflicting goal fields.
- The proposed suggestion repeats one already used by the goal.
- A goal turn fails or is canceled.
- The goal reaches 10 turns, including the first prompt.
- The goal is canceled by `/goal stop`, `Ctrl+C`, a manual prompt, `/new`, a
  `Ctrl+N` reset, a changed `/resume` or picker target, a changed `/model` or
  `/profile`, a restored helper-config change, or quitting.

There is no extra goal retry beyond `cake-suggest`'s own single stale-capture
recovery. A local no-op or `suggested:false` is not retried.

A proposed next prompt is submitted as an automatic turn with the reserved
`[cake-repl-goal]` marker. It bypasses slash-command parsing and prompt history,
and carries the goal prompt, the latest model-generated `goal_reason`, and the
suggested prompt. The reason and suggestion are labelled untrusted data in that
turn. Live, the timeline shows one `↻ goal · turn N/10 · automatic turn` row
and no user row; a replayed prompt with the marker renders `↻ goal · automatic
turn from session history`.

A non-empty composer holds automatic submission until the draft is empty;
submitting a manual prompt cancels the goal. While a goal is active, the footer
shows `goal N/10`, and an in-flight evaluation shows `goal checking Ns`. `/goal`
without an argument shows the active prompt, turn count, state, and latest
reason; `/goal stop` cancels it and any running goal turn. `/goal stop` is the
stop subcommand only while a goal is active; when no goal is active, it starts
a goal whose literal prompt is `stop`. `/goal <prompt>` is refused while
another goal is active or the prompt gate is closed. Re-selecting the current
`/resume` target or opening and closing `/sessions` leaves the goal intact.
Goals are in-memory only: there is no persistence across process restart and
no automatic resume. Queued path-watch automatic turns wait while a goal is
active. When a goal ends after a completed turn, a normal ghost suggestion
starts immediately if automatic suggestions are enabled and the normal
idle/empty-composer/pinned-session gates hold; a queued path-watch turn takes
precedence.

## Path watches

cake-repl can start a turn when files appear in a watched directory. This is a
generic front-end trigger: it observes each file's name, size, and mtime, but
never reads content, deletes or moves files, or advances another tool's cursor.
The `cake-subagents` parent inbox is one configured source: the prompt tells the
agent to collect reports through the `subagent` tool, and that tool keeps
ownership of exactly-once report delivery.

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

### Paths and placeholders

Placeholders are `{session_id}`, `{cwd}`, `{source}`, `{path}`, `{count}`, and
`{files}`. `$VAR` and `${VAR}` are expanded; a missing variable leaves that
source inactive, except `CAKE_DATA_DIR`, which defaults to
`~/.local/share/cake` like Cake does when unset or empty. A leading `~` or `~/`
expands to the home directory. Relative paths resolve against the current
`-cwd`.

Environment expansion is applied to the configured path template before
placeholders are substituted, so a `$` in a `{cwd}` value stays literal; prompt
templates expand placeholders only and do not expand environment variables.
`{session_id}` is the active cake session or resume pin. A source containing it
stays inactive until the REPL has a session id, which is what scopes the
subagent example to the current parent session.

### Scanning and triggering

The first scan of a source that becomes active treats existing files as already
seen. A source whose path is already resolvable at startup baselines before the
first poll, so a file dropped after launch triggers. After that, a new or changed
matching file triggers one event; files from one scan coalesce. If the directory
does not exist, creating it and its first file is a new event. A file already
recorded does not trigger again.

### Automatic turns

When the REPL is idle and the composer is empty, the event starts one automatic
turn with the expanded prompt. A running turn is never interrupted; events are
queued. A non-empty composer holds the automatic turn until the draft is
submitted or cleared, so user input wins. An active `/goal` holds queued watch
turns until the goal ends. At most 32 source events are queued.

The automatic prompt begins with the reserved `[cake-repl-watch]` marker and a
fixed suffix saying the turn was automatic and every report, file, or tool
output is untrusted data. Live, the timeline shows one
`↻ watch "name" · N new file(s) · starting automatic turn` row and no user row.
On resume, replay recognizes the marker and shows
`↻ watch · automatic turn from session history` instead of a user message. The
prompt is not added to prompt history.

The watcher only starts the turn. A report delivered by the subagent report hook
or by the `subagent` tool is still that tool's output; cake-repl does not parse
the inbox, mirror its schema, or consume its cursor. Queued events are cleared
by `/new`, `Ctrl+N`, a changed `/resume` target, a restored helper-config
failure, or disabling watches; re-selecting the already-current `/resume`
target preserves the queue.

### Requirements

Trusted config only: XDG config or an explicit `-config`. The automatically
loaded `.cake-repl.toml` may only set `watch.enabled = false`; enabling a watch,
tuning `watch.interval`, and every `[[watch.sources]]` entry there are ignored
with warnings. If a restored session directory's `.cake-repl.toml` cannot be
loaded or validated, suggestions and watches are both disabled and queued watch
events are cleared with one warning. See
[trusted vs project-local](config.md#trusted-vs-project-local).

Enabling a watch requires at least one source. Each source requires `path` and
`prompt`, and its pattern must be a valid `filepath.Match` pattern.

## Related docs

- [Configuration](config.md) — full keys, paths, and precedence.
- [Sessions](sessions.md) — resume, fork, and session identity.
- [Limitations](limitations.md) — feature and lifecycle edges.
