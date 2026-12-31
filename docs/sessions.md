# Sessions, resume, and fork

`cake-repl` starts a fresh cake session unless a startup flag or slash command
selects another. This guide covers startup modes, history hydration, session
pinning, the picker, status-line identity, and terminal lifecycle.

Agent-facing invariants stay in
[sessions, security, and subprocess lifecycle](guardrails/session-and-security.md).

## Startup modes

| Mode | Startup | First prompt |
| --- | --- | --- |
| Fresh | `cake-repl` | new cake session |
| Resume | `-resume <uuid>` | replay visible history, then `--resume <uuid>` |
| Resume picker | `-resume` | pick a session, then resume it |
| Fork | `-fork [<uuid>]` | replay visible history, then `--fork [<uuid>]` |
| Fork latest | `-fork` | resolve this directory's newest session, then fork it |

`-fork` and `-resume` are mutually exclusive in both forms.

### Initial prompt

`-prompt <text>` submits one prompt as soon as the TUI is initialized and any
startup hydration or session picker has finished. It uses the normal submit
path: the text is added to prompt history, rendered as a user message, and a
leading slash command runs as a command. With `-resume <uuid>` or `-fork`, the
prompt waits for replay to settle. With the bare `-resume` picker, it waits for
the picker to close and then submits on the picked session (or the fresh session
when the picker is dismissed). `-prompt` is startup-only, empty or whitespace
input is ignored, and the exit hint does not repeat it.

### Fresh start

A fresh start uses no session flag. Once cake reports a session id, future
prompts are pinned to that session (`--resume <id>` in a one-shot run,
`--session <id>` for a live owner), so another cake process creating a newer
session in the same directory cannot hijack the conversation.

If a task succeeds or fails without reporting a session id, the current run mode
is left unchanged. The REPL never selects an unrelated latest session.

A run that ends before completing — canceled, a nonzero exit, a wait error, or a
stream that closes mid-task — is still pinned to the session id it announced.
The next prompt continues the session the run left behind instead of orphaning
it.

### Resume hydration

When started with `-resume <uuid>`, cake-repl first invokes cake's read-only
`cake --output-format stream-json replay <uuid>` command and hydrates the
visible timeline from its ordered events.

Replay metadata is not shown as transcript text. Replayed user and assistant
messages, tools, and completion records are shown. Unless
`-cwd` was explicit, the replayed `session_meta.working_directory` replaces the
invocation directory before the first prompt, so the session's project wins
over where the resume command was typed.

Replay failures, including an older cake binary without replay support, show a
non-fatal warning. The input remains available, and the first new prompt still
resumes the session as a live owner with `--session <uuid>`, or as a one-shot
`--resume <uuid>` run when serve is not used.

### Fork hydration

`-fork [<uuid>]` hydrates the visible timeline the same way, from the session
that will be forked. That hydration is display-only:

- It never adopts the source session's id, task id, model, profile, stored run
  controls, or context measurement.
- It never replaces the invocation working directory.
- It never pins the source session.
- It never starts the post-hydration prompt suggestion, because the forked
  session does not exist yet.

The first prompt is still a fresh `cake --fork [<uuid>]` invocation, and the id
it reports is pinned for later prompts. A bare `-fork` resolves the newest
session for the invocation directory with the read-only
`cake sessions list --json` at startup and forks exactly that id, so the history
shown is the history forked. When the listing fails, the prompt stays available
with a startup warning and cake resolves the latest session itself at the first
prompt. The pending fork is consumed when that first fresh prompt starts; `/new`,
`Ctrl+N`, and a changed `/resume` target clear it, and only fresh runs receive it.
Later prompts are pinned to the forked session id and use the live serve owner
(`--session <id>`) when serve is available.

### Run controls on resume

A fresh prompt uses the effective startup run controls. Once the target is a
resume, cake-repl passes only the run controls that were explicitly set on the
command line or changed with `/model`/`/profile`; cake restores the rest from
the session's stored `run_config`.

Config-derived model and profile defaults therefore apply to new sessions, not
to a resumed session. For a session created in this process, the creation
controls are retained and used for a follow-up turn until a replay reports a
stored `run_config`; an older cake binary therefore keeps the same sandbox and
profile on turn two instead of falling back to config defaults.

### Sandbox

A fresh session passes `--sandbox workspace-write-interactive` unless
`-sandbox` overrides it. This is a deliberate escalation over cake's own
`workspace-write` default because a REPL is interactive and this profile adds
the macOS capabilities that let a command launch and automate other
applications.

Pass another policy (`read-only`, `workspace-write`,
`workspace-write-interactive`, or `danger-full-access`). On a resumed session,
an unset `-sandbox` is omitted so cake restores the stored policy; an explicit
policy overrides it. An explicit empty value is treated as unset and cannot
clear a stored policy.

### Exit-3 fork retry

If cake refuses a resumed prompt because the session's stored context identity
no longer matches the current system prompt, tool catalog, sandbox, or project
root, it exits with input error 3 before running. cake-repl then retries that
same prompt once as `cake --fork <session-id>`, which seeds a new session from
the old transcript.

The timeline shows one warning before the retry, the prompt is not duplicated,
and the new session id cake reports is pinned for later prompts. The retry is a
fresh invocation, so it uses the fresh-session run controls instead of a stored
`run_config`. A canceled run, a different exit-3 failure, and `-no-session` do
not retry.

With a live serve owner the context mismatch fails owner startup before
`ready` (Cake checks the stored context while preparing the runtime). The REPL
falls back to a one-shot `--resume` run for that prompt, which triggers the
same exit-3 fork retry; the next prompt then starts an owner on the forked
session id.

## Live session owner

When cake supports `serve --stdio`, the first prompt starts one long-lived
`cake ... serve --session new --stdio` process for the conversation; a resumed
session starts `--session <uuid>` instead. The REPL validates the owner's
`ready` frame before using it:

- protocol `cake-serve`, version 1, and a `features` array that includes
  `prompt_cancelled`; a protocol, version, or missing-feature mismatch falls
  back to one-shot and keeps later prompts one-shot for this REPL process.
- `session_id` is non-empty and becomes the announced session id; `resumed` is
  false for a fresh session and true with the exact requested id for a resume,
  and `task_start`/`task_complete` must name that id (a mismatch fails the turn
  and retires the owner).
- `cwd` canonically matches the REPL working directory (a startup resume may
  restore the session's stored working directory first). An identity or
  directory mismatch fails the turn and retires the owner without sending the
  prompt.

Each prompt is sent as a `prompt` frame with a per-owner id (`p1`, `p2`, …).
The REPL correlates `prompt_accepted`, `queued`, `prompt_cancelled`,
`serve_error`, `task_start.prompt_id`, and `task_complete` with that prompt and
renders the stream-json task records between `task_start` and `task_complete`;
`idle` closes the turn with its terminal outcome. One owner runs one prompt at
a time; the REPL never submits a prompt while a turn is active.

- **Interrupt.** `Ctrl+C` sends an `interrupt` frame instead of killing the
owner. The interrupted task is reported as canceled and the same owner stays
ready for the next prompt. A `Ctrl+C` before the owner's `ready` frame settles
as canceled when the handshake finishes or the owner exits; a handshake that
never completes keeps the turn draining until `Ctrl+N` or `/exit` stops the
owner.
- **Queued and rejected prompts.** If the owner reports a prompt queued, the
timeline shows `prompt queued (position N, depth M)` and `Ctrl+C` still cancels
it. A non-fatal `serve_error` that rejects an unaccepted prompt settles the
turn with `cake serve rejected prompt (<code>): <message>` and leaves the owner
usable; a non-fatal error after acceptance (for example `task_setup_failed`)
is recorded and settles on the following `idle` with
`cake serve error (<code>): <message>`. A fatal error or an owner that exits
mid-turn settles the turn as a failure and retires the owner; the next prompt
starts a new owner on the pinned session id. An unknown outcome is never
retried automatically.
- **MCP server status and reconnect.** After `ready`, an owner publishes
`mcp_server_status` for each visible enabled MCP server; healthy (`ready`) and
unstarted (`deferred`) servers stay quiet. An `unavailable` server adds one
compact warning naming the safe server, reason, and optional configured hint,
and repeated failures for the same server update that row instead of adding
duplicates. `/mcp reconnect <server>` sends one explicit `mcp_reconnect` frame
to the current ready owner only when its `ready` advertises `mcp_reconnect` and
no request is already in flight; the warning shows `reconnecting…` while it
runs, and a failed result leaves it visible. Success clears the warning and
restores the server's tools for the next safe turn boundary. A rejected request
shows `MCP reconnect rejected (<code>): <message>`. The REPL never sends
reconnect automatically, runs a hint, handles OAuth, opens a browser, pauses a
turn, or replays failed work; the hint is display-only. Status, pending
requests, and warnings belong to the current owner and clear on recovery,
retirement, or replacement. Without an advertised `mcp_reconnect`,
`/mcp reconnect` sends nothing and explains external repair and restart;
one-shot runs have no live status or reconnect, so repair the server
externally and run again. A connection loss can arrive while the REPL is
idle or a task is active; reconnecting does not pause or cancel the task.
If the `mcp_reconnect` write itself fails, the REPL stops the owner and
reports the write error, settling an active task as a failure; when the task
was already being canceled, it keeps the `canceled` warning and outcome and
still reports the write error. If the owner exits after an interrupted
`task_complete` already settled the task as canceled, that canceled outcome is
preserved instead of being replaced by an owner-exit failure.
- **New session.** `/new` and `Ctrl+N` retire the owner with a `shutdown`
frame, close its stdin, and wait for it to exit. The next prompt requests
`--session new`. The old session remains resumable by its UUID through
`/resume <uuid>`, the session picker, or a later `-resume <uuid>`. While an old
owner is still stopping, prompt submission and session retargeting are refused
with a wait warning until it exits. `Ctrl+N` also runs the working directory's
Git branch check before resetting; see
[`Ctrl+N` branch check](#ctrln-branch-check).
- **Retargeting and turn selection.** Changing the resume target with
`/resume` or the browser, or changing `/model` or `/profile`, retires an idle
owner so the next prompt starts an owner with the new inputs and the pinned
session id (`--session <id>`). Re-selecting the current session keeps the
owner. `/model` and `/profile` remain idle-only.
- **Quit and exit.** Quitting writes `shutdown` and waits for the owner to exit
(falling back to cancel/kill after a short deadline). A serve owner is stopped
and continued across an external suspend like any other engine child.
- **Fallback.** `-no-session` is always one-shot, and an initial `--fork` uses
one-shot for that prompt before later prompts serve the forked session. A cake
binary without `serve` (the owner exits before `ready` without a fatal
`serve_error`), an unsupported `ready` protocol/version, or a missing
`prompt_cancelled` feature disables serve and keeps later prompts one-shot for
this REPL process. A fatal `serve_error` before the prompt is sent (for example
a resumed context mismatch) waits for the owner to exit and runs that prompt
one-shot without disabling serve; the exit-3 fork retry above then pins the
forked session for the next owner. A prompt the user canceled, discarded, or
interrupted while the owner was starting never falls back; when a canceled
handshake ends in an unsupported `ready` or a fatal startup error, the owner is
stopped and prompts and retargets stay refused until it exits. History
hydration for `-resume` and `-fork` remains the read-only `replay` stream.

## Status line

### Model identity

The status-line model comes from the stream when cake reports one. Replay
hydration reads `session_meta.model_config`, falling back to
`session_meta.model`; a newer cake reports the same optional identity on
`task_start`.

Until then the current `/model` selection is shown, initialized from
`-model`/config, which is also what an older cake keeps showing. A new session,
a switch to a different `-resume` target, or a `/model`/`/profile` change drops
the reported identity.

### Context measurement

The status-line context segment comes from cake's per-turn `turn_usage` stream
record, in live runs and replay hydration alike. It shows the newest complete
main-agent measurement's input tokens against the configured window
(`132k/1M`), or the bare token count when the model configures no window.

Partial usage records are ignored. An older cake that emits no record leaves the
segment out entirely. A new session, a different `-resume` target, or a
`/model`/`/profile` change clears the measurement until the next run reports its
own.

When replay hydrates a session containing a `compaction` record, that
checkpoint's `estimated_input.after_tokens` seeds the segment and is prefixed
with `~` (`~24k/200k`) because it is cake's estimate, not a provider
measurement. The checkpoint marker's before and after figures are estimates
too, for example `context compacted ~130k -> ~34k, 19 records retained`. A live
committed native compaction seeds the same estimate from its
`compaction_end` after figure. A newer complete `turn_usage` replaces it,
whether replay emits it after the checkpoint or a later live turn reports it.

## Switching sessions

### `/new`, `/model`, and `/profile`

`/new` clears local session state and retires the session owner; the next
prompt starts fresh once the old owner exits. `/new` also cancels an active
`/goal`.

`/model` and `/profile` set the model and profile used by the next prompt. The
startup `-model`/`-profile` or config values initialize the selection; `default`
clears a value to cake's own resolution. The selection survives `/new`,
`Ctrl+N`, and `/resume` until changed, and both commands require an idle REPL.
Changing the value retires an idle session owner so the next prompt starts an
owner with the new selection and cancels an active `/goal`.

`Ctrl+N` clears the timeline and local session state and cancels an active
`/goal` when the reset proceeds. If a task is running, it is canceled and its
remaining events are discarded. Prompt submission and
`/new`, `/resume`, `/sessions`, `/model`, and `/profile` stay refused until the
canceled child is reaped, so the next cake process cannot race it. Prompt
history, the current input draft, and the current `/model`/`/profile` selection
are preserved. `/new` requires an idle REPL and never inspects Git; `Ctrl+N`
also checks the working directory's Git worktree as described next.

### `Ctrl+N` branch check

Before resetting, `Ctrl+N` inspects the Git worktree containing the REPL's
active working directory (`-cwd`, or a resumed session's restored directory).
When the worktree is clean, the current branch is not `master` (a detached
HEAD counts as not `master`), a local `master` branch exists, and no merge,
rebase, cherry-pick, revert, or bisect is in progress, the status line asks:

`branch feat/x is clean — switch to master for the new session?` `y switch · n stay · esc cancel`

`y` switches to `master` with a local `git switch --no-overwrite-ignore
master`, then starts the new session; the cleared timeline shows `Switched to
master` and `New session`. `--no-overwrite-ignore` makes Git refuse the switch
instead of replacing an ignored file, and a refusal is shown as a switch error
that keeps the current session. `n` starts the new session on the current
branch without switching. `Esc` cancels `Ctrl+N` and leaves the current session,
any running task or hydration, and any active goal untouched. All other keys
and pasted text are ignored while the question is open. A goal remains active
through the check and question; choosing `y` or `n`, or an ineligible check that
falls through to the reset, cancels it.

The check is skipped silently (falling back to the ordinary `Ctrl+N` reset)
when the directory is not a Git worktree, the current branch is `master`, no
local `master` branch exists, a Git operation is in progress, `git status
--porcelain` reports staged, unstaged, or untracked changes (ignored files do
not count toward cleanliness, and the switch still protects them), or the
check fails. The check and switch never fetch, pull, or reset.

The check runs without blocking input or a running task. The status line shows
`checking git worktree…` while it runs; typing continues into the draft.
`Ctrl+C` and `Ctrl+S` with a draft or shown suggestion cancel a pending check
and then do their usual cancel/exit or submit/fill action; `Esc` cancels only
the pending check and resumes any pending prompt, suggestion, or watch start.
If a task or hydration is still running when `y` is chosen, `Ctrl+N` cancels
it, waits for the child to exit, re-checks the worktree, and only then
switches. If the worktree is no longer clean, the switch fails (for example,
`master` is checked out in another worktree), or Git refuses to replace an
ignored file, the error appears in the timeline, the current session stays in
place, and the new-session reset does not run. While the switch is pending the
status line shows `switching to master…`, and prompt submission and session
retargeting are refused until it finishes.

### `/resume` and `/sessions`

`/resume <uuid>` applies to the next prompt; once it succeeds, later prompts
stay pinned to the same session. Choosing a different session — through
`/resume` or the `/sessions` browser's `Enter` — retires an idle session owner
and drops the reported identity of the session you left (its session id, task
id, and reported model), so the
next-run field in `/session`, `/session copy`, and the exit hint
name the session the next prompt continues rather than the one you came from.

Until that session reports an id of its own, `/session copy` and the exit hint
use the pinned id you chose. Re-selecting the current session keeps its
identity, and `/session`'s `last:` line still shows how the previous run ended.
Re-selecting the current target also preserves queued watch events and an
active `/goal`; `/new`, `Ctrl+N`, and a changed target clear the queue and
cancel the goal. Opening or closing `/sessions` without choosing leaves the
current goal intact. Restoring the session directory reloads its safe
`.cake-repl.toml` helper opt-outs; if that file is malformed or invalid,
automatic suggestions and path watches are disabled, queued watch events are
cleared, and one warning is shown without aborting the resume. A restored
helper-config change also cancels an active goal.

`/sessions` opens a navigable list of this directory's past sessions: a short
id, a relative age, and the session title when cake reports one (otherwise the
first prompt), read from the supported, read-only
`cake sessions list --json` command. Arrow keys and `PgUp`/`PgDn` move the
selection; `Enter` resumes the highlighted session exactly like
`/resume <uuid>` (it pins the next prompt and does not replay history), using
the title and `title_state` already shown on the selected row without another
listing; a provisional `fallback` + `generating` title remains eligible for a
post-turn refresh. `Esc` or `q` closes the list without action.

Closing or reopening the browser stops a listing that is still loading, so a
slow helper never keeps running after you are done with it, and a prompt typed
after closing is submitted normally. A missing or older cake binary, or
malformed output, shows a non-fatal warning. Like `/new`, `/resume`, `/model`,
and `/profile`, it requires an idle REPL.

### Startup picker

A bare `-resume` opens the same picker at startup, before the first prompt and
with no hydration: nothing is replayed and no session is pinned until you pick a
row. `Enter` pins the next prompt to the highlighted session exactly like
`/resume <uuid>`, seeds its title and `title_state`, and leaves a provisional
`fallback` + `generating` title eligible for a post-turn refresh; `-no-session`
seeds no title and skips title lookup. `Esc` or `q` leaves the REPL idle and
fresh so the next prompt starts a new session. `-resume <uuid>` keeps the
replay-and-pin startup path above, and `-fork` stays mutually exclusive with
`-resume` in both forms.

### Active-run restriction

`/goal <prompt>`, `/new`, `/resume`, `/sessions`, `/model`, and `/profile` are
rejected while a task or startup replay is running or draining; `/goal` and
`/goal stop` for an active goal still work. Finish or cancel it first
(Ctrl+C), or use `Ctrl+N` to cancel and start a new session, answering its
branch question first when one appears; the retarget stays refused until the
canceled child has been reaped. The same wait applies while a retiring session
owner is still stopping or a `Ctrl+N` branch switch is pending. `Ctrl+N` can
show its branch question while a task is running; choosing `y` waits for the
canceled child before switching.

## Project trust

At startup cake-repl starts the read-only `cake trust --status --json` command
once. When it returns, an untrusted, changed, or invalid `.cake/` snapshot, or
an unrecognized trust state, adds a warning to the timeline naming the state,
the authority-bearing files (or changes), the canonical project root, and the
`cake trust` command that resolves it. Duplicate authority paths/keys and
changed paths/change labels are collapsed in first-seen order, empty entries
are skipped, and distinct change labels for one path are joined.

Trusted projects and projects with no authority-bearing configuration are
silent. The probe never writes a trust record and never gates input, so the
warning normally appears before the first prompt but an immediate submission can
arrive first. It does not run when `CAKE_TRUST_PROJECT=1` or
`CAKE_PROJECT_CONFIG=off` makes live prompts independent of the project's
persistent trust record.

An older cake without the command, a non-zero exit, malformed output, or a
timeout is silent apart from the debug log. Each worktree or canonical project
root has its own record, so run `cake trust` in the root the warning names. For
a startup resume without an explicit `-cwd`, the probe waits for the
working-directory choice: when startup replay does not restore the session's
stored directory, it runs once for the directory a live owner's `ready` frame
adopts (or for the invocation directory when the first prompt runs one-shot).

## Exit hint

On exit, cake-repl prints the command that resumes the session. A plain
`-resume <id>` is enough: cake restores the session's stored run choices —
profile, sandbox policy, resolved `--add-dir`/`--toolbox`/`--mcp-config` paths,
`--tools`/`--no-tools`, `--skills`/`--no-skills`, an explicit
`--system-prompt` path, and `--no-runtime-context` — and the session's stored
working directory.

Restoring that directory also reloads its safe `.cake-repl.toml` helper
opt-outs before automatic suggestions or watches can start. A malformed or
invalid restored project file disables both helpers, clears queued watch
events, and shows one warning without aborting the resume. A relative
`CAKE_DATA_DIR` is frozen against the startup run directory before replay, so
the replay and the live prompt use the same store.

The hint therefore echoes only the front-end controls needed to reproduce the
REPL (`-config <path>` or `-no-config`, `-cake-bin` when it was explicit, and
`-cwd` when it was explicit) plus any pass-through flag that was explicitly set
as an override. Display-only startup flags (`-inline`, `-no-color`,
`-theme`, `-debug-log`, `-history-file`, `-output-limit`, `-max-timeline-items`,
and `-tool-color`) are never echoed; boolean display flags do not consume the
flag that follows them.

Config-derived model and profile defaults are not echoed and are ignored on
resume unless set explicitly. When `/model` or `/profile` changed the selection
during the run, the hint emits that selection instead of the startup flags —
`-model <name>` / `-profile <name>`, or an explicit `-model ''` / `-profile ''`
after `default` — so a pasted hint reproduces the replaced or cleared value and
does not reload a config-supplied one. With no selection command, the startup
controls are echoed unchanged. An empty pass-through value is omitted when
cake is invoked, so `-tools ''` and `-system-prompt ''` behave as unset and
cannot clear a stored choice; start a new session to change it permanently.
Suggestions use the same effective model/profile as the resumed turn, not
config defaults. A resumed session whose stored `run_config` has no profile
keeps no profile; the config profile is not a fallback there, and `/profile`
reports cake's default.

## Clipboard

`Ctrl+Y` copies the raw markdown source of the most recent assistant message to
the system clipboard. The REPL uses the platform helpers: `pbcopy` on macOS,
`xclip`/`xsel` on Linux, and `clip` on Windows. If no assistant message has
arrived yet, or the clipboard helper is unavailable, the timeline shows a brief
notice instead.

`/session copy` copies the current cake session's full UUID to the same
clipboard, so the id can be reused with `-resume` or `-fork` without noting it
down. Use `/session` to inspect the reported id and next-run target.

## Terminal and lifecycle

### Title

While running, cake-repl sets the terminal title to `<session title> | cake`
when the active session has a title, and to `cake: <working directory>`
otherwise. A home-directory prefix is shortened to `~` in the fallback; other
paths stay absolute. A marker prefixes that title while an operation is active:

- a spinner frame for a task.
- `[loading]` for history hydration.
- `[stopping]` for a canceled child or a retiring session owner that is still
  draining.
- `[browsing]` for the session browser.
- `[exiting]` while the REPL waits for children to exit.

Idle has no marker, so an unfocused window or a tab still shows whether the REPL
is busy. The `-cwd` flag selects that working directory; otherwise cake-repl uses
the directory where it was started. Relative `-add-dir` paths resolve against
that working directory, and cake ignores paths that do not exist or are not
directories.

The title comes from the optional `title`, `title_source`, and `title_state`
fields of the read-only `cake sessions list --json` listing. The active-session
lookup asks for just that session with `cake sessions list --json --session
<uuid>`, so polling does not scan every session; an older cake that rejects the
flag falls back to the full listing for the rest of the process. cake-repl
refreshes it when a resume target is selected or its stored directory is
restored, and during a new session's first turn it polls the listing after the
streamed user message is observed so a fallback preview appears immediately and
is replaced when generation finishes. The poll continues while `title_source`
is `fallback` and `title_state` is `generating`, including after a short turn
ends in a long-lived serve owner, and stops when the title becomes `generated`
or `manual` or `title_state` is no longer `generating`; a target change, lookup
failure, or quit also cancels it. A cake without `title_state` keeps the older
bounded poll, which stops at turn end or 20 seconds after the prompt is
observed. A picker selection uses the title and `title_state` from the listing
immediately; a provisional `fallback` + `generating` seed stays eligible for a
post-turn lookup, while `-no-session` clears any seeded title and skips lookup.
`/new`, `Ctrl+N`, and a retarget clear or replace the previous session's title
immediately. A cake that does not report titles keeps the working-directory
title. The Cake 0.4.0 release does not report the title fields and rejects
targeted `--session` lookups with exit 3, so it keeps that fallback and scans
the full listing. A newer Cake build reports the title fields and supports
targeted lookup; automatic title generation is configured in Cake's settings
with `[sessions] generate_titles = true`. The footer's leftmost field shows
`<project> | <title>` when the title is known, truncated to fit, and
`<project>` otherwise.

### Program status

On a terminal, cake-repl reports its state with the [Program Status
Protocol](https://www.superlogical.com/rex/docs/build/program-status) (OSC 7501,
revision 0.4), as a root record with `app=cake-repl` on every report and no
`id`, `title`, or `progress`:

- `idle` once at startup and immediately when the user cancels a running turn;
  the canceled child may keep draining, but the status stays `idle`.
- `working` when a live turn starts and while it is active, including across
  the internal context-mismatch fork retry.
- `done` when the turn settles successfully.
- `error` when the turn settles as a failure. Its `msg` is the short generated
  reason the REPL shows (for example `cake exited with code 2`), never stream,
  prompt, tool, or captured stderr content.
- `blocked` with `kind=question` while the branch-switch confirmation is open,
  with the generated question as `msg`. Answering it reports `idle`, or
  `working` if a turn is still active; a following turn replaces that with its
  own state.

After a suspend resumes (`SIGCONT`), the current record is re-emitted with a
fresh sequence, including the blocked question's `msg`, so a terminal that lost
its status at the shell prompt recovers `working` or `blocked` without a state
change.

History hydration, stopping drains, the session browser, suggestions, goal
evaluation, and exit are not turn outcomes and emit no `done` or `error`; a
turn-less exit emits no extra report. cake-repl sends no `clear` or `progress`
report, no `permission` or `auth` kind, and no feature-detection query. Reports
are best-effort, need no setting, and are written only to stdout when stdout is
a terminal: redirected output, session records, stream-json events, and
rendered timeline or status UI never carry them. `msg` values are generated
text only, collapsed to single spaces, trimmed, shortened on a UTF-8 boundary
to the protocol's 2048-byte decoded limit, and base64-encoded; empty messages
are omitted. The terminal title is independent and unchanged.

Rex 1.0.1 and the Herdr app (Herdr.app using herdr-core) consume these records
natively and expose the root `app=cake-repl` status. The standalone `herdr` TUI
CLI is a separate product whose 0.9.5 release ignores OSC 7501; other terminals
that ignore it discard the sequence.

### Alternate screen and inline mode

By default cake-repl renders in the alternate screen, which restores the
terminal's previous contents on exit but hides them while the REPL runs.

`-inline` renders below the terminal height instead: recent terminal history
stays visible above the REPL, the timeline is capped to a bounded region (at
most about half the window), and exiting erases the composer and status rows so
the timeline region, the resume message, and the shell prompt sit next to each
other. The alternate screen stays the default.

### Suspend

An external stop signal — `kill -TSTP <pid>` from another shell, or any
equivalent — no longer strands the terminal. cake-repl releases the terminal
before it stops and re-owns it when `fg` resumes it, so the shell keeps a usable
prompt while the REPL is stopped and the resume restores raw input, cursor,
mouse, and screen modes and repaints the same conversation: prompt history, the
timeline, and the composer are all still there. When the appearance mode is
`auto`, cake-repl disables an owned DEC mode 2031 light/dark subscription after
releasing the terminal and before stopping, restores it on resume, and
re-detects the terminal background once; a forced `light` or `dark` stays
pinned, with its terminal background and foreground reset for the stop and
re-applied from the last `View` on resume. On resume cake-repl also re-emits
its current OSC 7501 status with a fresh sequence so the terminal recovers a
`working` or `blocked` state hidden by the shell prompt.

A cake run that was in flight is paused with the REPL rather than killed, and
its output arrives after the resume. In `-inline` mode the suspension happens on
the alternate screen, so anything you run in the shell while the REPL is stopped
is not kept once you return to it.

## Related docs

- [Configuration](config.md) — paths, precedence, and the trusted layer.
- [Features](features.md) — compaction, suggestions, goals, and watches.
- [Limitations](limitations.md) — compatibility and lifecycle edges.
- [Sessions guardrail](guardrails/session-and-security.md) — agent invariants.
