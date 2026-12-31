# Known limitations

These are user-impacting limits. The full behavior lives in
[sessions](sessions.md), [features](features.md), and
[configuration](config.md).

## Compatible cake builds

Startup `-resume <uuid>` and `-fork [<uuid>]` history hydration require a cake
binary that supports `replay`; if replay is unavailable, cake-repl shows a
warning and still lets you continue the session or fork.

A bare `-fork` also needs `sessions list --json`; without it, cake-repl warns and
cake resolves the latest session at the first prompt. The session picker —
`/sessions`, and a bare `-resume` at startup — needs a cake binary that supports
`sessions list --json`; without it the picker shows a non-fatal warning and the
prompt stays available. Session titles in the terminal title and footer need a
cake whose `sessions list --json` includes `title`; an older cake keeps the
working-directory title and the first-prompt picker preview. A cake that also
reports `title_state` lets the REPL stop first-turn title polling as soon as
generation finishes; an older cake keeps the bounded 20-second poll and stops
at turn end. Targeted single-session title lookup needs `sessions list --json
--session <uuid>`; an older cake that rejects the flag falls back to the full
listing for that process, so polling still works but scans every session.
The Cake 0.4.0 release is affected: its `sessions list --json` rows contain
only `session_id`, `first_prompt`, and `timestamp`, and it rejects `--session`
with exit 3. With that release, cake-repl keeps the working-directory title
and first-prompt picker preview and uses the full-listing fallback for title
polling. A newer Cake build supplies the title fields and targeted lookup;
generated titles additionally require `[sessions] generate_titles = true` in
Cake's settings.

The startup project-trust warning needs `trust --status --json`; with an older
cake the preflight is silent and the first prompt still reports cake's exit-3
trust error as a generic run failure.

Goal mode (`/goal <prompt>`) needs a persisted cake session and a `cake-suggest`
build that accepts `-goal`, reports `goal_met` and `goal_reason`, and fails
closed on missing or conflicting goal fields. `-no-session` refuses goal mode.
Goal completion is model-judged rather than verified by a command; the loop
stops after 10 turns (including the first prompt), when a turn fails, no next
suggestion is proposed, the suggestion repeats, the helper fails, or the goal is
canceled. Goals are in-memory only: they do not survive process restart and are
never resumed automatically.

Native compaction lifecycle rendering needs Cake 0.2.0 or newer. Cake 0.4.0
includes the adaptive scheduler and enables it by default for supported
persisted sessions; the adaptive keys (`strategy`, `soft_tokens`,
`mid_task_tokens`) are not available in 0.2.0.

A long-lived `cake serve --stdio` owner needs a Cake build with `serve`,
protocol version 1, and the `prompt_cancelled` feature. `-no-session` stays
one-shot, an initial `--fork` runs one-shot for its first prompt, and an older
build or an unsupported `ready` frame keeps later prompts one-shot for that
REPL process. A fatal startup error before the prompt is sent falls back to a
one-shot run for that prompt only, after the owner exits. While an owner is
alive it holds the
session's exclusive lock, so another `cake --resume <uuid>` for that session
fails until the owner stops, and prompts and retargets are refused until a
stopping or canceled owner exits; the REPL sends text-only prompts and does not
use `serve` image attachments. An owner that exits mid-turn is reported as a
failure and is not retried automatically, except that an interrupted
`task_complete` already settled as canceled keeps that outcome. The next prompt
starts a new owner on the pinned session. A `Ctrl+C` before the owner's `ready`
frame cancels the turn when the handshake ends or the owner exits, but a
handshake that never completes keeps draining until `Ctrl+N` or `/exit` stops
the owner.

An owner that advertises `mcp_reconnect` publishes safe MCP server status and
accepts an explicit `/mcp reconnect <server>` for one unavailable server with
its preserved startup definition. Older owners and one-shot runs have no live
status or reconnect: repair the server externally and restart or run again.
Reconnect never changes configuration, environment, trust, or tool selection,
and never rewrites a prompt, replays a tool call, handles OAuth, or opens a
browser. One-shot failures keep their ordinary stderr output in the failure
row.

## Tool detail and memory

Tool detail starts at the intent level: each tool call shows only its header —
the model's optional `intent` sentence, or the argument summary when the call has
no intent — with no argument detail or output.

`Ctrl+O` cycles the session-wide mode through intent only, arguments, truncated
output, and full output, then back. From the intent-only start, the first press
shows the technical argument summary as a dim second line. Argument detail and
output are hidden until requested, so a failed tool is quiet until you reveal its
output.

Truncated mode caps output at 2,000 bytes, cut on rune boundaries (configurable
via `-output-limit` or config file). Independently of that display limit, the
REPL bounds what one tool *result* pins: it retains at most the first 1 MiB
(1,048,576 bytes) of the result's raw bytes, and a larger result is replaced at
ingest with an owned copy of that prefix plus a `… truncated (N bytes total)`
line, so it cannot pin tens of MB of memory — including a short prefix followed
by megabytes of newlines.

`Ctrl+O` full mode shows everything that was retained (including that marker); a
result of 1 MiB or less is retained verbatim. Full mode renders that retained
text without padding short lines to the panel width, so its rendered form stays
proportional to the result instead of growing with the terminal width.

This ceiling applies to tool-result output only: assistant and user message text
and tool arguments are kept whole per entry and are not capped, while reasoning
payloads are discarded. The composer briefly shows `Thinking` during a live turn.

## Timeline and history bounds

The timeline keeps every entry by default (`-max-timeline-items` defaults to no
limit). This is deliberate: the ceiling above bounds what one tool result pins,
truncated mode is capped by `-output-limit`, and full mode's rendered form stays
proportional to the retained result, while trimming entries by default would
silently drop scroll-back history. Message text and tool arguments remain
unbounded per entry, so a session that streams very large messages still grows;
set `-max-timeline-items` to bound how many entries are kept.

`-history-file` stores one JSONL record per submission, capped at 1 MiB per
record. A larger submission — for example a huge paste that begins with `/` — is
dropped with a content-free warning rather than written, so it cannot make the
next startup fail. If an oversized record is already in the file, startup loads
every other entry and warns that the record was skipped. Malformed `\x02` JSON
records are skipped with a content-free warning instead of surfacing as prompts,
and an incomplete read keeps the valid entries before the error and warns
without exposing content; a failed read never rewrites the file.

Paste and programmatic composer loads are capped cumulatively at 1,000 logical
lines and 1 MiB: a paste counts the existing draft, while replacement loads are
bounded too. Overflow is truncated on a rune and line boundary; paste and a
filled suggestion that must be shortened show a warning. This keeps an
accidental large paste from growing the draft without bound.

## Terminal output

Terminal control sequences are stripped from everything cake sends before it is
drawn, so a command's own ANSI colors are not shown and tabs expand to
eight-column stops. That includes what markdown decoding would otherwise
introduce: character references such as `&#7;` or `&#27;[2J` are removed from
rendered assistant messages before they are drawn.

This is deliberate and is the default: tool output is the stdout of arbitrary
commands, and escape sequences there could clear the screen, write your
clipboard, or forge hyperlinks. Pass `-tool-color` (or set `tool-color = true` in
the config file) to keep SGR color in tool output blocks; SGR only sets
rendition, so it cannot do any of those things, and every other escape family,
and every item kind other than tool output, stays stripped. `-no-color` still
forces plain output.

Only tools that force color emit SGR here, because cake runs them with piped
stdout: `git diff --color` and `rg --color=always` do, a bare `rg` or `eza` does
not. Assistant markdown is the one place the REPL writes a non-SGR escape of its
own: under a color profile, each visible ASCII `http(s)` URL is wrapped in a
generated OSC 8 hyperlink naming that same URL, so a link glamour wraps across
lines can still be opened from any fragment, and the terminal's link preview
shows the full destination. The sequence is generated after sanitization from
the URL text itself, never passed through from the stream, and `-no-color` emits
none. Only a complete standalone visible ASCII URL is linked: a URL that is
only a prefix or suffix of a larger token, or text with non-ASCII URL
characters, stays plain. Trailing prose punctuation and brackets stay outside
links, wrapped URL fragments link across plain or blockquote continuations, and
markdown fallback output is sanitized. The raw bytes are still recorded when
`-debug-log` is set.

Hook events are shown only when they deny, stop, or fail; successful hook noise
is hidden (recorded in the `-debug-log` file when one is set).

## Interaction and isolation

One prompt run at a time; submitting while a task runs is rejected. The
read-only project-trust probe is a separate cake invocation and may overlap a
replay or prompt; it never mutates a session or reads session files.

On macOS and Linux, every live prompt or session owner, replay, session
listing, active-session title lookup, project-trust probe, prompt suggestion or
goal evaluation, and `Ctrl+N` Git check or switch helper runs in its own
session with no
controlling terminal, so a tool that
opens `/dev/tty` fails with a device error instead of changing the REPL's
terminal modes. Tools that require a terminal — `sudo`, an SSH passphrase
prompt, `gh auth login`, or an editor that opens `/dev/tty` — therefore fail.
Windows has no equivalent boundary and claims no isolation. Startup is
fail-closed: if the child cannot be started detached, the run fails rather than
falling back to an unisolated child.

A terminal hangup or an abrupt REPL death can leave a detached one-shot cake
process running until it finishes; a detached serve owner exits on the stdin
end-of-file when the REPL dies. Normal quit sends `shutdown` to a serve owner
and waits for it to exit, Ctrl+C cancels a one-shot child or interrupts an
owner without closing it, SIGTERM cancels a one-shot child or shuts an owner
down, and an in-flight prompt
suggester or goal evaluation is canceled and reaped before the REPL returns. A
suspend pauses
tracked live runs, serve owners, and replays; session listing, active-session
title lookup, the project-trust probe, the prompt suggester, goal evaluation,
and the `Ctrl+N` Git helpers are not suspend-tracked and can continue through
the stop. Starting
a new session or changing the resume target waits for the old owner to exit
before the next prompt is accepted.

## Context compaction

Context compaction is handled by Cake inside a run and configured in Cake's
settings, not cake-repl. cake-repl renders the native lifecycle and never
invokes an external compactor. See
[native compaction](features.md#native-compaction) for configuration and
migration.

The compaction estimate is heuristic and excludes fixed request overhead;
estimated token counts in the start notice, marker, and status context are
marked with `~`, and the next complete `turn_usage` replaces the estimated
status figure. A compaction that a user cancels or that fails after its append
may already have changed the session. Explicit `enabled = false` in Cake's
`[compaction]` prevents new checkpoints while existing checkpoints remain
restorable.

## Path watches

Path watches are polled only while the REPL runs; they do not survive exit and
do not watch recursively. Files already present when a source first becomes
active are treated as seen, so a report hook or tool call owns them. An
automatic turn is an ordinary metered cake run: it queues behind a busy turn,
waits while the composer is non-empty, waits while a goal is active, and can be
stopped with Ctrl+C.

## Goals

An active goal is an ordinary metered Cake conversation. Its automatic turns
use the existing automatic-turn path with the reserved `[cake-repl-goal]`
marker, bypass slash-command parsing and prompt history, and are held while the
composer has a draft. `/goal <prompt>` accepts one prompt up to 4 KiB after trimming;
`/goal stop` works while a turn runs and cancels the active goal and any turn
running for it. A manual prompt, `Ctrl+C`, a session/model/profile/helper-config
change, and `/new` or a `Ctrl+N` reset also cancel it. Opening `/sessions` or
re-selecting the current resume target does not. Normal ghost suggestions are
suspended while a goal is active and resume immediately when the goal ends if
automatic suggestions are enabled and the usual gates hold; queued path watch
turns wait while a goal is active. There is no background or headless goal
host, no persistence, and no deterministic goal verifier.

## Suspension and inline mode

Suspension recovery covers catchable stop signals. Because the stop uses
SIGSTOP, the shell reports the resumed job as `suspended (signal)`; continuing it
in the background (`bg`) puts the REPL back in charge of the terminal while the
shell still holds it, exactly as Bubble Tea's own suspend behaves; a bare
SIGSTOP, or the REPL dying while it is stopped, cannot release the terminal
first, so recover with `fg` or reset the terminal (`reset`, `stty sane`).

`-inline` keeps the transcript in the REPL's own viewport rather than the
terminal scrollback, so terminal search and copy do not reach it, and the live
region is capped (at most about half the window), so a long conversation is
scrolled with `PgUp`/`PgDn`. Mouse reporting stays on, so the wheel scrolls the
timeline and terminal history is reachable through the terminal's own scrollback
keys (Shift+PgUp / Shift+wheel, terminal-dependent). Composer wheel scrolling is
alternate-screen only: the inline frame has no fixed screen origin, so a wheel
position cannot be mapped to the composer and the wheel keeps scrolling the
timeline.

## Related docs

- [Sessions](sessions.md) — resume, fork, and lifecycle.
- [Features](features.md) — compaction, suggestions, goals, and watches.
- [Configuration](config.md) — paths and precedence.
