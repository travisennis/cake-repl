# Features

Between-turn context compaction, prompt suggestions, and path watches are
experimental and off by default. Cake's native in-run compaction is independent
and enabled by cake.

The project-local `.cake-repl.toml` layer may only disable between-turn
compaction, suggestions, and watches. It cannot select executables or enable or
tune them; see
[trusted vs project-local](config.md#trusted-vs-project-local).

## Native compaction

Cake compacts context inside a run, before a provider request, independently of
the external between-turn compactor. cake-repl renders that lifecycle from the
stream:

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

## Between-turn compaction

cake-repl can compact context between prompts. After a successful turn whose
newest context measurement reaches the configured trigger, it runs the external
`cake-compact` binary, which summarizes retired history and appends an in-place
checkpoint to the same cake session. The session id does not change, so the next
prompt resumes the same session; replay still shows the raw transcript plus one
`context compacted …` marker.

The feature is opt-in, off by default, and experimental: summary quality has not
been qualified. This between-turn path is separate from Cake's native in-run
compaction. A single invocation can still grow past the configured lines before
cake-repl gets control back; the next prompt is the first opportunity to
compact.

`max-context-tokens` and `trigger-tokens` are **between-prompt targets, not
in-invocation caps**. The REPL checks them only after a completed turn, from the
newest complete `turn_usage` measurement. A single invocation can keep growing
past both lines before Cake returns; the next boundary then compacts from that
larger measurement. The measured gap is in
[compaction overshoot](compaction-overshoot.md).

### Absolute mode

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

- The REPL fires when the newest complete `turn_usage` input figure reaches
  `trigger-tokens`. It does not subtract a percentage headroom. This check runs
  only after a completed turn; it is not a live cap during one invocation.
- `cake-compact` receives that same effective line as `-threshold-tokens`; the
  ceiling itself is never passed. The compactor re-checks the session and
  compacts only when it agrees.
- A no-op resolves the start notice with an explicit
  `context compaction skipped: …` row instead of staying silent.
- If the model's context window is smaller than `max-context-tokens`, the
  effective trigger is the smaller of `trigger-tokens` and 75% of the window.
  The 75% cap matches the default percent mode's effective line (80 − 5) and
  never puts the trigger above the window.
- When either absolute field is set, both must be positive and
  `trigger-tokens` must be below `max-context-tokens`; otherwise startup fails
  with a config error naming the field. Setting only one is also an error.

### Percent fallback

Without the two absolute fields, the percent fallback applies: the REPL fires
five percentage points below `threshold-percent`, and `cake-compact` receives
`-threshold-percent`. Existing configs keep their behavior.

```toml
# Percent fallback, used only when max-context-tokens and trigger-tokens are
# both unset. The REPL fires five points below threshold-percent.
[compaction]
enabled = true
threshold-percent = 80
keep-tokens = 20000
```

### Timeline

A compaction announces itself as soon as it starts: the timeline gains a
`context compaction started · Ctrl+C cancels` row, the composer and status line
read `compacting <elapsed>` with whole seconds, the composer footer names
`Ctrl+C cancel · Ctrl+N new session`, and the terminal title carries the
`[compacting]` prefix.

Prompt submission is rejected, and `/new`, `/resume`, and `/sessions` are
refused until the child is reaped. `Ctrl+C` cancels the child; `/exit` cancels
and then exits; `Ctrl+N` cancels and starts a new session. The elapsed display is
driven by the spinner the REPL already runs, so it adds no second timer and
stops when the operation ends.

When the result arrives, the start row is resolved into exactly one outcome row
at the end of the timeline (`Ctrl+N` instead clears the timeline and discards
the old result):

- On success the status context becomes the compactor's estimate (`~24k/200k`)
  until a newer complete measurement replaces it, and the row reads
  `context compacted 118k -> 24k, 4 records retained`.
- A failure, cancellation, or non-in-place result keeps the current session and
  context figure and shows one warning.
- A no-op shows the explicit skip row unless the start row is already gone
  (`Ctrl+N`, `/clear`, or the `-max-timeline-items` cap).

The REPL never reads or writes cake session files. `after_tokens` is an estimate
that excludes fixed request overhead, so the first post-compaction status can
read lower than the next provider input; a later complete `turn_usage` replaces
it.

### Requirements and scope

- `-no-session` disables compaction with a startup warning. The project-local
  layer may only disable it; see
  [trusted vs project-local](config.md#trusted-vs-project-local).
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
cake's own reasoning default in effect. These keys are trusted-only; see
[trusted vs project-local](config.md#trusted-vs-project-local).
`reasoning-effort` requires a `cake-compact` build that supports
`-summarizer-reasoning-effort`.

## Prompt suggestions

cake-repl can ask an external `cake-suggest` binary for the next user prompt
after a completed turn or a clean startup resume. The suggestion is shown as dim
ghost text in the composer, replacing the `Type a prompt…` placeholder. It is
not real input until accepted.

`Ctrl+S` inserts the suggested text into the composer, where it can be edited,
and a second `Ctrl+S` submits it. While its text is unchanged and still in the
composer, a filled suggestion is still sent as a prompt, never executed as a
slash command; editing it restores normal command parsing. Typing and up/down
history recall hide the ghost until the composer is empty again, and `Ctrl+U`
restores it by clearing the draft, including a recalled entry. Tab completion,
submit, a new session, a resume, and quit discard it.

The feature is opt-in, off by default, and experimental: suggestion quality has
not been qualified.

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

While the request runs, the status line names it beside the current operation
with its whole-second age, for example `[ idle · suggesting 3s ]` or
`[ <spinner> compacting 4s · suggesting 3s ]` when an automatic compaction
overlaps. The request never changes the composer state or gates input, and the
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
again, including after walking back to the saved draft; explicit draft or
session actions discard it.

### Startup and compaction overlap

A clean startup `-resume <uuid>` replay that ends at a completed, non-errored
turn starts one suggestion after hydration settles. A failed, canceled,
incomplete, or warned replay does not. An unavailable replayed working directory
marks the replay warned, so the launch project cannot trigger an automatic
suggestion. A bare `-resume` picker hydrates nothing and keeps the
no-suggestion-until-first-turn behavior. Reloaded project helper settings are
validated before either helper is enabled; invalid thresholds or reasoning
effort disable both with one warning.

A suggestion starts alongside an automatic context compaction from the same turn
instead of waiting for the compactor. Cake replay is read-only and tolerates a
trailing partial record, so the suggester safely reads the pre-checkpoint
transcript or a compacted prefix. A result that arrives while compaction still
gates the composer is held and applied once the compactor settles, only if the
composer is still empty and the session pin matches. The REPL does not start a
second suggestion after compaction. `Ctrl+C` while compaction runs cancels only
the compactor; the held suggestion can still appear after the canceled
compaction settles.

### Requirements and scope

- `-no-session` disables suggestions with a startup warning. The project-local
  layer may only set `enabled = false`; see
  [trusted vs project-local](config.md#trusted-vs-project-local).
- The suggester inherits the REPL's environment and runs in the same `-cwd`, so
  `CAKE_DATA_DIR` selects the same root and a relative `-cake-bin` resolves in
  that directory. There is no fallback to reading session files.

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
source inactive. A leading `~` or `~/` expands to the home directory. Relative
paths resolve against the current `-cwd`.

Environment expansion is applied to the configured template before placeholders
are substituted, so a `$` in a `{cwd}` value stays literal. `{session_id}` is
the active cake session or resume pin. A source containing it stays inactive
until the REPL has a session id, which is what scopes the subagent example to
the current parent session.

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
submitted or cleared, so user input wins. At most 32 source events are queued.

The automatic prompt begins with the reserved `[cake-repl-watch]` marker and a
fixed suffix saying the turn was automatic and every report, file, or tool
output is untrusted data. Live, the timeline shows one
`↻ watch "name" · N new file(s) · starting automatic turn` row and no user row.
On resume, replay recognizes the marker and shows
`↻ watch · automatic turn from session history` instead of a user message. The
prompt is not added to prompt history.

The watcher only starts the turn. A report delivered by the subagent report hook
or by the `subagent` tool is still that tool's output; cake-repl does not parse
the inbox, mirror its schema, or consume its cursor.

### Requirements

Trusted config only: XDG config or an explicit `-config`. The automatically
loaded `.cake-repl.toml` may only set `watch.enabled = false`; enabling a watch,
tuning `watch.interval`, and every `[[watch.sources]]` entry there are ignored
with warnings. See [trusted vs project-local](config.md#trusted-vs-project-local).

Enabling a watch requires at least one source. Each source requires `path` and
`prompt`, and its pattern must be a valid `filepath.Match` pattern.

## Related docs

- [Configuration](config.md) — full keys, paths, and precedence.
- [Sessions](sessions.md) — resume, fork, and session identity.
- [Limitations](limitations.md) — feature and lifecycle edges.
