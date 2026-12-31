# Guardrail: sessions, security, and subprocess lifecycle

**Scope.** Read before changing the run-mode state machine
(`internal/app/session.go`), subprocess start/cancel (`internal/cake/runner.go`),
or anything touching `-debug-log` or what is written to disk/terminal.

The user-facing walkthrough is [`../sessions.md`](../sessions.md); this guardrail
owns the invariants that walkthrough must not contradict.

## Compatibility surfaces

- **Executable selection.** Automatically loaded project-local `.cake-repl.toml`
  (from the startup working directory: `-cwd`, otherwise the launch directory)
  cannot set `cake-bin`; ignore the key and warn at startup using plain text
  that names the file and key without echoing the executable value. XDG config,
  explicit `-config` (including the project file), and `-cake-bin` remain
  allowed sources. Key presence is matched case-insensitively to agree with the
  TOML decoder, so `Cake-Bin` is ignored too.

- **Sandbox policy default.** Live invocations pass
  `--sandbox workspace-write-interactive` unless the user overrides `-sandbox`.
  This is a deliberate escalation over cake's own `workspace-write` default
  because the REPL is interactive: `workspace-write-interactive` adds the macOS
  capabilities that let a command launch and automate other applications. An
  explicit empty `-sandbox ""` omits the flag, letting cake resolve its own
  policy from `CAKE_SANDBOX` or its settings. On a resumed target the flag is
  omitted only when cake reports a stored `run_config`; a fresh session created
  in this process retains its creation sandbox and profile for follow-up turns
  when an older engine cannot restore them.

- **Config scaffolding is explicit and exclusive.** `cake-repl init` writes
  only the default XDG config path, creating missing parent directories. It
  uses exclusive creation, so an existing file, directory, or symlink is
  reported and left untouched, and a failed write removes only the file it
  created. The created file is owner-only (0600) and a created directory is
  0750. It never rewrites an existing config or writes a project-local file.

- **Session pinning (security boundary).** Once a session id has been
  announced, `sessionState` pins future prompts to `--resume <session-id>`
  (one-shot) or `--session <session-id>` (live owner).
  This prevents another cake process that creates a newer session in the same
  cwd from **hijacking** the conversation. The pin applies on success, failure,
  and cancellation alike: cake writes a resumable session file in every case,
  so the next submission must not accidentally start a fresh session and orphan
  the work. If a task reports no session id, the current run mode remains
  unchanged; the REPL never selects an unrelated latest session.
- **Live session owner (security boundary).** When Cake supports `serve`, one
  long-lived `cake ... serve --session new|<uuid> --stdio` process owns the
  conversation. The `ready` frame is validated before a prompt is sent:
  `cake-serve` version 1, non-empty `session_id`, `features` present with
  `prompt_cancelled`, `resumed`/`session_id` matching the request, and a
  canonically matching `cwd` (a startup `-resume` may restore the stored session
  directory first; a later `/resume` target, `/new`, or a completed `Ctrl+N`
  reset clears that permission). An invalid or unsupported `ready` must never
  receive a prompt: protocol/version/missing-feature mismatch selects the
  one-shot fallback and
  disables serve for the process; an owner that exits before `ready` with no
  fatal `serve_error` (an older cake without `serve`) does the same; an identity
  or cwd mismatch fails the turn and retires the owner. The ready `session_id`
  announces the session and is pinned when the turn ends, preserving hijack
  prevention. One owner serves at most one turn at a time; the REPL never sends
  a second prompt while a turn is active. Prompt ids (`pN` per owner) correlate
  accepted, queued, cancelled, rejected, and completed outcomes, with the
  validation-error fallback for errors that omit `prompt_id` before acceptance.
  `task_start` and `task_complete` must name the announced session id; a
  mismatch fails the turn as a protocol error and retires the owner.
  `Ctrl+C` sends an `interrupt` frame and keeps the owner usable; retiring
  (quit, `/new`, `Ctrl+N` once its branch check or question resolves, a
  different `/resume` target, or a `/model`/`/profile` change) sends `shutdown`,
  closes stdin, and cancels/kills the group after three seconds. A `/model` or
  `/profile` change retires only when the resulting next-prompt options differ
  from the owner's startup options, so re-selecting
  the owner's value keeps it. Prompts and retargets stay refused while a
  stopping owner is unreaped, like a draining run. An owner that exits mid-turn
  settles as a failure and is never retried automatically, except that an
  interrupted `task_complete` already marked canceled keeps that outcome. A
  fatal startup `serve_error` before the
  prompt is sent waits for the owner to exit and falls back to one-shot for that
  prompt only, leaving serve enabled so a resumed context mismatch reaches the
  existing exit-3 fork retry. A prompt the user canceled, discarded, or is
  exiting over while the owner starts never starts a fallback one-shot; the
  fallback one-shot starts only after the owner is reaped, so it never races the
  session lock. A canceled handshake that ends in an unsupported `ready` or
  fatal startup error also stops the owner and keeps prompts and retargets
  refused until it is reaped. The owner is registered with the process registry and suspend
  coordination, shares the detached child terminal boundary, and raw owner
  stdout lines go only to `-debug-log`.
- **Live MCP status and reconnect are owner-scoped.** `mcp_server_status` and
  `mcp_reconnect_result` decode as serve control frames and round only safe
  server, state, reason, and optional configured hint fields; server stderr,
  environment values, and credentials never reach notifications or logs added
  by the REPL. Healthy (`ready`) and unstarted (`deferred`) servers stay quiet.
  Unavailable servers coalesce per name into one warning. `/mcp reconnect
  <server>` sends one `mcp_reconnect` frame only to the current ready owner
  when its `ready` advertises `mcp_reconnect`, with at most one request in
  flight; it never starts or pauses a task, runs a hint, handles OAuth, opens
  a browser, or replays work. A nonfatal `serve_error` carrying
  `request_type: "mcp_reconnect"` is shown as a rejection. Recovery clears the warning, and
  owner retirement or replacement clears status, pending state, and notices so
  a stale server or owner can never be targeted; an owner without the feature
  explains external repair and restart and receives no frame. A failed
  `mcp_reconnect` write stops the owner and settles any active task as a
  failure rather than abandoning it; when cancellation was already in progress,
  the canceled outcome and warning are preserved and the write error is shown.
- **Prompt history is bounded and self-healing.** `-history-file` (when set)
  stores one JSONL record per submission — the `\x02` prefix, a JSON-encoded
  prompt, and a newline — keeps the file at `0o600` by creation, appends with
  `O_APPEND`, and retains consecutive-duplicate suppression and the
  1,000-entry retained-load cap. A record is capped at 1 MiB: the reader's
  buffer is fixed at that bound, a submission whose record would exceed it is
  dropped rather than written (with a content-free warning that never echoes the
  prompt), and an oversized record already in the file is drained and skipped at
  load with a content-free warning, keeping the valid records before and after
  it. Malformed `\x02` JSON-string records (including `null` or an unparsable
  value) are skipped and counted in a content-free warning instead of surfacing
  a control-prefixed prompt; legacy unprefixed lines still load. An incomplete
  read keeps the valid entries before the error and adds a content-free warning.
  A failed read never truncates the file; the load-time rewrite still happens
  only after a complete read.
- **Session hydration.** Startup `-resume <uuid>` launches the read-only cake
  replay command before accepting a new prompt. Ordered replay events hydrate
  the local timeline; metadata restores known session/task ids, and replayed
  user messages are rendered because no prompt was submitted by the REPL.
  Hydration is not a live task, so it never renders as running. While its
  replay child is live, the composer names `loading history`; if `Ctrl+N`
  cancels it (after `y`, `n`, or an ineligible check falls through), the gate
  stays closed and the composer shows `stopping history` until the child is
  reaped. The branch check or question can appear while hydration runs; `Esc`
  at either leaves hydration running. A replayed
  `compaction` checkpoint renders one timeline marker and seeds the status
  context from its `estimated_input.after_tokens`; estimated token counts in
  the marker and status context are marked with `~`. A newer complete
  `turn_usage`, replayed or live, replaces it. A replay failure
  or unsupported cake binary produces a warning and leaves the explicit
  `--resume <uuid>` pin unchanged so the user can continue. When the replay
  restores the session's working directory, the safe helper opt-outs in that
  directory's `.cake-repl.toml` are loaded and validated before a suggestion or
  automatic watch turn can start. A malformed or invalid restored project file
  disables both automatic suggestions and path watches, clears queued watch
  events, and adds one warning; it never aborts the resume. An unavailable
  stored working directory marks hydration warned, so
  the launch project cannot start an automatic suggestion in its place. A
  pending `-prompt` submits only after hydration settles (or its replay fails)
  and suppresses the post-hydration suggestion while it waits.
- **`Ctrl+N` Git branch check.** Before resetting, `Ctrl+N` probes the active
  working directory's Git worktree through the shared `childproc.Execute`
  boundary under bounded contexts, never through cake and never by reading
  session files. The probe is asynchronous and model-owned (status line
  `checking git worktree…`), registered with the process registry, and
  canceled by `Ctrl+C`, `Esc`, or `Ctrl+S` with a draft or shown suggestion:
  `Ctrl+C` and `Ctrl+S` then apply that key's ordinary cancel/exit, fill, or
  submit action, while `Esc` cancels only the probe and resumes held prompt,
  suggestion, and watch starts. The pending probe itself leaves an active run
  or hydration alone, and a cwd change re-runs it. Only a clean worktree (`git
  status --porcelain` empty: staged, unstaged, and untracked changes count,
  ignored files do not) on a branch other than `master` (detached HEAD
  included), with local `refs/heads/master` present and no merge, rebase,
  cherry-pick, revert, or bisect in progress, opens the modal status-line
  question (`y` switch, `n` start the new session on the current branch, `Esc`
  cancel `Ctrl+N` untouched; every other key and paste is swallowed). The
  question can appear while a task or hydration runs. On `y`, the model stops
  active work (a live run, serve turn or retiring owner, or replay), waits for
  the associated children to exit, re-checks the worktree, and only then runs
  local `git switch --no-overwrite-ignore master` (never fetch, pull, reset,
  or another mutation) before the new-session reset; `--no-overwrite-ignore`
  refuses instead of replacing an ignored file. An idle ready serve owner
  stays alive until the switch succeeds so a failure leaves it usable. A
  refused re-check or switch failure appends the error and keeps the current
  session instead of resetting. Ineligible probes and probe errors fall
  through to the ordinary reset. Prompt submission and session retargeting
  are refused while a check, question, or switch is pending; suggestion and
  watch starts are held, and an in-flight suggestion result that finishes
  while Git is pending is not shown; `/new` never runs the check.
- **Fork-source hydration is display-only.** `-fork [<uuid>]` replays the
  session that will be forked so its transcript is visible, but nothing from
  that session becomes current state: the source session and task ids, model,
  profile, stored run controls, context measurement, and working directory stay
  unset, no pin is taken, and no post-hydration suggestion starts because the
  forked session has no id yet. The first prompt remains a fresh
  `cake --fork [<uuid>]` invocation, and a replay failure leaves that pending
  fork unchanged. `/new`, `Ctrl+N`, and a changed `/resume` target clear the
  pending fork fields (`Fork` and `ForkID`); the first fresh turn consumes both
  when it starts, and only fresh run options receive them. A bare `-fork`
  resolves this directory's newest session with
  the read-only listing before hydration and forks that exact id; a listing
  failure warns, starts no replay, and leaves cake's own bare `--fork`
  resolution to the first prompt.
- **Startup session picker.** A bare `-resume` names no session, so it hydrates
  nothing: no replay is started and no pin is set. It opens the same idle
  browser `/sessions` opens, and the pick takes the `/resume <uuid>` transition,
  so a pin appears only after the user selects a row. Closing the picker leaves
  the REPL at `RunFresh`. The startup listing is the same model-owned,
  cancellable, `WaitDelay`-bounded operation as a `/sessions` listing,
  and a failed listing is a non-fatal warning that leaves the prompt usable. A
  pending `-prompt` waits for the picker to close, then submits on the picked
  session or the fresh session after dismissal. A picked row seeds its summary
  title and `title_state`; a provisional `fallback` + `generating` title
  remains eligible for a post-turn lookup, while `-no-session` seeds nothing
  and skips lookup.
- **Project trust preflight is read-only and advisory.** During startup, one
  `cake trust --status --json` probe inspects the effective working directory,
  which a startup `-resume <uuid>` may replace with the session's stored
  `working_directory` (or a serve `ready` frame may adopt for that startup
  resume when replay did not restore it). The probe waits for that choice: when
  replay does not restore the stored directory, it runs once after `ready`
  supplies the directory (or when the first one-shot prompt starts in the
  invocation directory). When it
  returns, an `untrusted`, `changed`, `invalid`, or unrecognized state appends
  one warning naming the authority-bearing files or changes, canonical project
  root, and the `cake trust` command; duplicate authority paths/keys and changed
  paths/change labels are collapsed in first-seen order, empty entries are
  skipped, and distinct changes for one path are joined. `trusted` and
  `not_required` are silent.
  The probe never writes a trust record, never runs `cake trust`, and never
  gates input, so it normally warns before the first prompt but an immediate
  submission can arrive first. Any probe failure is debug-log-only, so an older
  cake binary or malformed output cannot break startup. It is skipped when
  `CAKE_TRUST_PROJECT=1` or `CAKE_PROJECT_CONFIG=off` makes live prompts
  independent of the project's persistent trust record. The command uses the
  shared child boundary, a 10-second
  context deadline, group cancellation, and the process-level registry.
- **Native compaction is Cake-owned and in-run.** Cake's `[compaction]` settings
  control adaptive compaction; cake-repl has no compaction table and never
  discovers or invokes `cake-compact`. Old `[compaction]` keys in XDG config, an
  explicit `-config`, or `.cake-repl.toml` are ignored at startup with a
  warning naming the migration target. Cake's explicit
  `[compaction] enabled = false` is honored (no new checkpoints, existing
  checkpoints restorable). The REPL renders `compaction_start`,
  `compaction_end`, and `compaction` checkpoints: a start adds one info row, a
  checkpoint under it adds no second row, and the end resolves it into exactly
  one outcome or marker. A live committed checkpoint or end seeds the
  estimated status context; a replayed checkpoint does the same. Estimated
  token counts in the start row, marker, and status context are prefixed with
  `~`. Live committed, skipped, and failed outcomes append the reported elapsed
  time (`compaction_end.elapsed_ms`, or the start-to-end wall time when absent;
  a bare checkpoint uses `summary_time_ms`); trigger, cause, strategy and
  fallback, summary target and estimate, summary usage counters, elapsed time,
  and failure class go to the debug log only, and the summary text is never
  rendered. Native compaction runs inside the one-shot process or live serve
  owner, so task progress,
  input gating, and cancellation stay tied to the task through
  `task_complete`: prompt submission and retargeting remain refused while the
  run is active, Ctrl+C cancels or interrupts the task, and there is no
  separate compaction gate or manual compaction control. If a run ends before
  the end record arrives, the start becomes a canceled or incomplete warning.
  Never enable an
  external compactor and native compaction for one session. See
  [cake-integration-and-stream-json.md](cake-integration-and-stream-json.md)
  for the stream and configuration contract.
- **Prompt suggestions are an opt-in read-only external operation.** The
  `[suggestions]` table (disabled by default) lets a completed, clean turn ask
  `cake-suggest suggest -json … -- <session-id>` for the next user prompt. The
  request starts after a completed turn; native compaction for that turn has
  already finished before `task_complete`. The request is model-owned, bounded
  by a 60-second context timeout, and never gates prompt submission. While it
  runs, the status line appends a background indicator with its whole-second
  age (for example `suggesting 3s`); the indicator never changes the composer
  state, and it disappears when the result is reaped or a draft cancels the
  request. Its `-model`/`-profile` resolve from `[suggestions]` first and then
  independently from the turn selection; its `-reasoning-effort` comes from
  `[suggestions]` when set and is otherwise omitted. Its result is applied only
  while the request identity, session pin, idle state, and empty composer all
  still match, and it is shown as dim placeholder ghost text, not as the
  textarea value. `Ctrl+S` inserts the ghost into the composer as editable text
  and never submits by itself; a second `Ctrl+S` submits the filled text as an
  ordinary prompt with slash-command parsing bypassed only while the composer
  value exactly matches the filled text (including leading/trailing
  whitespace). Any edit restores normal parsing. Typing
  and history recall hide the ghost but keep it, and clearing the composer
  (including `Ctrl+U`, a recalled entry, or walking back to the saved draft)
  restores it; completion, submit, `/new`, `/resume`, `/sessions`, quit, and an
  unobserved exit discard the ghost and cancel the request. `Ctrl+N` runs its
  Git check first: a shown ghost survives the check and question, an in-flight
  suggestion that finishes while Git is pending is not shown, and when the
  reset runs (`n`, a successful `y`, or an ineligible check) it discards the
  ghost and cancels the request; `Esc` at the check or question leaves a shown
  ghost in place. A clean startup `-resume <uuid>` hydration that ends at a
  completed, non-errored turn starts one suggestion after the replay child is
  reaped; a
  failed, canceled, incomplete, or warned replay does not. An in-flight child
  stays tracked after invalidation; only one suggestion request runs at a time,
  and quit or an unobserved exit waits for the canceled child to be reaped
  within the same bounded teardown before the program returns. The exit is
  already in progress, so further keyboard input is ignored while it drains. A
  signal-terminated cancellation and a `suggested:false` result are silent; a
  child that exits non-zero on its own after the cancel is a failure that
  shares the warning budget, as are a missing binary, malformed document
  (including a missing required `suggested` field), non-zero exit, and timeout.
  The suggester runs on the same child terminal boundary with the same SIGTERM
  and `WaitDelay` bound, a 64 KiB stdout cap, an 8 KiB stderr tail, and a
  content-free debug-log line; it never reads or writes a session file from
  cake-repl. `-no-session` disables the feature with a startup warning, and the
  automatically loaded project-local config cannot enable it, select
  `cake-suggest-bin`, or select
  `suggestions.model`/`suggestions.profile`/`suggestions.reasoning-effort`; it
  may only disable it. Normal suggestion requests do not start while a goal is
  active or while a goal evaluation request is draining; when a goal ends or a
  draining evaluation settles after a completed turn, one starts immediately
  if the normal gates hold, including after `goal_met`. Goal mode shares the
  same helper binary, model, profile, and reasoning-effort settings without
  requiring `suggestions.enabled`; `-no-session` refuses `/goal` too.
- **Goals are explicit, in-memory, bounded, and model-judged.** `/goal <prompt>`
  trims the prompt, rejects anything over 4 KiB, and requires a configured
  `cake-suggest` executable and a persisted session (`-no-session` refuses it).
  One goal may be active at a time; there is no `[goal]` config section, no
  named goal, no background or headless host, no persistence across process
  restart, and no automatic resume. The prompt is submitted once as the first
  turn through the normal user-prompt path (history and user row) without
  slash-command parsing and is reused as the completion condition. After every
  successful goal turn with a pinned session id, one read-only
  `cake-suggest ... -goal <goal> -- <session-id>` request evaluates completion
  and proposes the next prompt in a single model call, using the same bounded
  child lifecycle, 60-second timeout, registry tracking (`goal suggestion`),
  terminal isolation, and silent cancellation as prompt suggestions. There is
  no extra goal retry beyond `cake-suggest`'s own single stale-capture recovery.
  The loop continues only when the turn succeeded, the helper returned valid
  required `goal_met`/`goal_reason` fields and a matching session id, `goal_met`
  is false, `suggested` is true, the normalized suggestion is non-empty and not
  repeated, and the 10-turn cap (including the first prompt) is not reached. It
  stops on `goal_met:true` (with `suggested:false`), no suggestion, helper
  failure or timeout, malformed or conflicting fields (including `goal_met:true`
  with `suggested:true`), a repeated suggestion, a failed or canceled turn, the
  cap, or cancellation. `goal_reason` is sanitized one-line and bounded before
  display or reuse as untrusted model-generated context. Subsequent automatic
  turns use `startTurn(..., record=false)`, bypass slash parsing and prompt
  history, begin with the reserved `[cake-repl-goal]` marker, and include the
  goal, latest `goal_reason`, and suggested prompt with the model-generated
  fields labelled untrusted; live rendering uses one `KindGoal` row and replay
  recognizes the marker. A non-empty composer holds automatic submission
  without canceling an in-flight evaluation; submitting a manual prompt cancels
  the goal first. `/goal` with no argument reports state, turn count, prompt,
  and latest reason; `/goal stop` cancels the goal and any running goal turn. A
  manual prompt, `/goal stop`, `Ctrl+C`, `/new`, a `Ctrl+N` reset (after its Git
  check or question resolves; `Esc` leaves the goal intact), a changed
  `/resume` or picker target (a same-target `/resume` and opening or closing
  `/sessions` preserve it), a changed `/model` or `/profile`, a restored
  helper-config reload, or quitting cancels the goal and its evaluation child.
  Normal ghost suggestions are suspended while a goal is active and resume
  immediately after the goal ends if eligible (including after `goal_met`);
  queued path-watch turns wait while a goal is active and take precedence over
  a normal suggestion.
- **Path watches are opt-in, trusted, and non-consuming.** The `[watch]` table
  starts an automatic cake turn when a configured directory gains a new or
  changed matching file. The watcher is an in-process poll over
  `os.ReadDir`; it never reads file contents, moves or deletes entries,
  advances a subagent inbox cursor, or spawns a child. Each source's first
  scan records existing entries as seen, so a report hook or tool call owns
  those; a source whose path contains `{session_id}` stays inactive until the
  session exists. At most 32 source events are coalesced in memory. An
  automatic turn starts only while idle with an empty composer and no live or
  draining run, replay, or active goal; it never interrupts a turn, waits
  behind a submitted user turn, and is suppressed while a watch event is
  queued so a prompt suggestion cannot compete. `/new`, `Ctrl+N`, a changed
  `/resume` target, or disabling watches clears the queue; re-selecting the
  already-current `/resume` target preserves it. The automatic prompt starts
  with the reserved `[cake-repl-watch]` marker and an untrusted-data suffix;
  live rendering uses a `KindWatch` row, replay recognizes the marker, and the
  prompt is not written to prompt history. Only XDG config or an explicit
  `-config` may enable or tune watches or define sources; the automatic
  project-local `.cake-repl.toml` may only set `watch.enabled = false`, and
  `enabled = true`, `interval`, and every source there are ignored with a
  warning. Source paths, names, patterns, and prompt templates are never read
  from an untrusted project layer. The feature has no subagent schema or
  cursor dependency; the subagent parent inbox is one configured source, and
  that tool or its hook still owns delivery.
- **Unobserved-exit shutdown.** `main` owns a process-level
  `childproc.Registry`; the app registers the live run or session owner, a
  startup replay that may still be starting, the project-trust probe, the
  suggester or goal evaluation, the `Ctrl+N` Git check and switch helpers, and
  every session-listing helper as they start. `Model.CancelRunning` delegates to
  that registry when it is wired, and `main` shuts it down after `p.Run` returns
  even when Bubble Tea returned no model after an Update or View panic. It
  cancels every child, then waits for each to be reaped under one five-second
  deadline. It waits on reaping channels rather than result messages, so a dead
  Update loop cannot strand a child; a run whose event buffer is full stops
  delivering events and keeps draining stdout so cancellation can still reach
  `Wait`. A child that misses the deadline is named on stderr and makes the
  process exit non-zero. Normal quit paths continue to drain their own results.

- **Run-mode transitions.** `RunFresh` → (a run that announced a session id,
  at `task_start` or completion, whatever its outcome) → `RunResume`; `/new`
  resets to fresh; `Ctrl+N` checks the worktree first and, once its branch
  check or question resolves (`n`, `y` after a successful switch, or an
  ineligible check), resets to fresh, clears the timeline, and cancels and
  drains an active run without letting its late events or cancellation restore
  the old session pin; `Esc` at the check or question cancels only the `Ctrl+N`
  attempt and leaves the run and session untouched. The new session generation
  suppresses those side effects, while the draining run keeps prompt submission
  and session retargeting gated until its result is settled; `/resume` sets
  the next mode explicitly. A bare `-resume`
  starts at `RunFresh` and only the picked row moves it to `RunResume`. An initial
  `--fork` is consumed by its first fresh prompt (both fork fields clear only
  when that turn starts, and only fresh run options receive them), then the
  resulting session is pinned with `--resume`; `/new`, `Ctrl+N`, and a changed
  `/resume` target clear a pending fork. Its startup history hydration never
  moves the mode to resume or pins the source. The same flag is the one-shot
  fallback for a resumed run that cake refuses with the exit-3 context-mismatch
  preflight:
  the retry repeats the same prompt without a second user timeline row or
  history entry, and the pin stays on the old target until the fork announces
  its own id. A canceled run, a non-mismatch exit 3, and `-no-session` never
  retry. The retry is a fresh invocation, so it uses the fresh-session run
  controls, an explicit model, and a known stored profile; cake does not
  restore a stored `run_config` on a fork.
  **Retargeting drops the identity of the session left behind.**
  `/resume <uuid>` and the `/sessions` browser's `Enter` are one
  shared transition: when the target actually changes, the reported session id,
  task id, announced id, and reported model are cleared, so `/session`, `/session copy`, and the exit hint can only name
  the session the next prompt continues. Until the new target reports an id of
  its own, `/session copy` and the exit hint fall back to the pinned target. Re-selecting the already current target is
  a no-op that keeps the reported identity and model; `/session`'s `last:` line
  stays as the previous run's labeled history — it is display only and can
  never pin. A same-target `/resume` also preserves queued watch events and
  an active goal; `/new`, `Ctrl+N`, and a changed target clear the queue and
  cancel the goal. **Active-run
  restriction:** prompt submission and `/new`, `/resume`, `/sessions`, `/model`,
  and `/profile` are rejected while a task is in flight
  or draining, with distinct in-flight and drain warnings, and while a retiring
  session owner is unreaped. Only `/session`,
  `/help`, `/clear`, `/exit`, `/goal` (status or stop; `/goal <prompt>` needs
  the prompt gate), and `/mcp reconnect <server>` remain available during a
  run; the prompt and retarget gates open only when the canceled child is
  reaped. A pending
  `Ctrl+N` Git check, question, or switch likewise refuses prompt submission
  and session retargeting; the check can run while a task or replay is active,
  and accepting `y` stops and waits for it before switching.
  **Serve retirement:** `/new`, `Ctrl+N`, a different `/resume` target, and a
  changed `/model` or `/profile` retire an owner with `shutdown`; `Ctrl+N` and
  an active retarget discard the turn's remaining events. A `Ctrl+N` branch
  prompt appears first: `y` retires the owner and waits for it before
  switching to `master`, `n` takes the ordinary reset on the current branch,
  and `Esc` leaves the owner running. The next prompt
  starts a new owner with `--session new`, the new target, or the pinned
  session id as appropriate.
  **Encoded field invariants:** a `RunResume` target always carries a
  non-empty `ResumeID` while `RunFresh` carries none (the constructor normalizes
  a mismatched pair, and `UseResume` ignores an empty id), and a non-empty
  `AnnouncedID` always equals `SessionID`. Only `OnServeReady`, `OnTaskStart`,
  and `OnTaskComplete` announce an id; replay hydration may set `SessionID`
  alone, which is display identity without pin eligibility, and fork-source
  hydration sets neither.
  Keep session transitions pure and I/O-free so they stay testable.
- **Turn selection.** `/model` and `/profile` set the model and profile the next
  prompt passes to cake. The startup `-model`/`-profile` or config values
  initialize the selection, and `default` clears it to cake's own resolution.
  The selection is runtime state: it persists across `/new`, `Ctrl+N`, and
  `/resume`, is never written to config, and is idle-only under the active-run
  restriction above. On resume, a stored `run_config` is the session's
  selection. A stored profile that is absent is a known empty selection: the
  config profile is not used by the live turn, `/profile`, or suggestions.
  Changing the selection drops the reported session model and context figure so
  the status line reflects the new selection until the next
  run reports its own. The status model uses cake's reported identity for the
  active turn, including the first fresh turn, rather than waiting for the
  session to switch to resume mode. The exit hint emits the current selection
  instead of the startup `-model`/`-profile` flags once a selection command ran,
  using an explicit empty value (`-model ''` / `-profile ''`) for a cleared
  selection so resuming cannot reload a config-supplied value; without a
  selection command, the startup controls stay unchanged.
- **Secret handling.** Raw stream lines may contain prompts, tool output, and
  secrets. They go **only** to `-debug-log` (opened `0o600`; the mode applies
  at creation — an existing file's permissions are not narrowed), never to the
  timeline or stdout. Each raw stdout line is newline-terminated before later
  diagnostics are written, even when the stream ends without a final newline,
  so a diagnostic cannot be appended to an unterminated record. Do not add
  logging that leaks raw stream content elsewhere. The one exception is an
  explicit user action: `Ctrl+Y` copies the raw (unsanitized) markdown of the
  most recent assistant response to the
  system clipboard on request, and never automatically. The copy runs as a
  command, off the single Update loop, with the text snapshotted at the
  keypress, so a slow or stuck platform helper cannot freeze cancel, quit, the
  spinner, or stream consumption; `/session copy` shares the same path. Pasting
  it into a terminal can reintroduce escaped content, so the user owns that
  risk.
- **Terminal-injection defense (security boundary).** Stream content is
  attacker-influenceable: tool output is the stdout of arbitrary commands and
  the contents of arbitrary files. `ui.Sanitize` strips ANSI escape sequences,
  expands tabs, drops the remaining C0/C1 controls and DEL, and replaces
  invalid UTF-8. It is applied unconditionally at the render boundary
  (`ui.RenderItem`, `ui.StatusLine`) so `CSI 2J`, `OSC 52`, and `OSC 8` cannot
  reach the terminal from any item kind. Newline is the only preserved control
  character. There is no implicit opt-out: the only exception is the explicit
  `-tool-color` flag, which lets `ui.SanitizeToolOutput` keep reviewed SGR
  (graphics-only) sequences in tool output blocks and nothing else, and is
  forced off under the Ascii profile. Separately, `ui.RenderMarkdown` generates
  its own OSC 8 hyperlinks for visible `http(s)` URLs in assistant messages,
  after the scrub and only in the narrow form this guardrail defines; stream
  content still cannot supply one.
- **Assistant markdown is decoded after sanitization (security boundary).**
  Glamour unescapes HTML character references while rendering, so numeric
  references such as `&#7;`, `&#13;`, or `&#27;[2J` introduce C0 controls and
  whole escape sequences after the render boundary's `ui.Sanitize` pass. The
  rendered markdown is therefore scrubbed again before it can leave
  `ui.RenderMarkdown`: the Ascii profile keeps no sequences at all, and a color
  profile keeps only the reviewed, rendition-only SGR that carries the theme's
  styling, through the same policy as `-tool-color`. Never rewrite the markdown
  source to close this hole — glamour does not decode inside fenced code blocks
  or link destinations, so a source pass would corrupt code samples. Generated
  OSC 8 links are added after this scrub, so they cannot be confused with a
  decoded stream sequence.
- **Child terminal boundary (POSIX).** Every live prompt or session owner,
  replay, session listing, project-trust probe, prompt suggestion or goal
  evaluation, and `Ctrl+N` Git check or switch helper starts in its own session
  with no controlling terminal (`SysProcAttr{Setsid: true}`
  in `internal/childproc`), so a child that opens `/dev/tty` gets `ENXIO`
  instead of prompting over or changing the REPL. One helper serves every spawn
  site; `Replay` inherits it through `Start`. Windows is a no-op and claims no
  equivalent boundary. Start failure is fail-closed: do not add a pty fallback
  or an opt-out.
- **Process lifecycle.** One mutating cake run or session owner at a time,
  including while replay
  hydration is active. The read-only project-trust probe and session listing are
  separate bounded diagnostics; neither mutates a session or reads session
  files. Cancel sends SIGTERM to the leader; a
  REPL-owned timer sends SIGKILL to the detached process group at the grace
  deadline if `cmd.Wait` has not reaped it, and `cmd.WaitDelay` is one second
  later as a PID-only fallback (kill outright on Windows). The `Run` process
  lifecycle is one typed phase (`starting`, `running`, `cancel-requested`,
  `reaped`); reaping is terminal, so a later stop, continue, or group signal is
  a no-op. The shared `childproc.Command` arms the grace timer after a
  successful SIGTERM, sends SIGKILL to the detached process group if `cmd.Wait`
  has not reaped it, and stops the timer on reap. The serve owner uses the same
  phase and grace-kill path; retirement writes `shutdown` and closes stdin
  first, then cancels after a three-second deadline, and an unobserved exit
  cancels it through its `Done` channel. `Registry.suspended` remains a
  two-state coordination flag rather than a phase: it only answers whether a
  suspend cycle is active. stderr is retained as a bounded tail for error
  display. The read-only session listing and active-session title lookup are
  model-owned too: they are canceled when the browser closes or the title
  target changes, when they are replaced, on quit, and
  by `main`'s teardown for an exit the Update loop never observed. During a
  new session's first turn the title lookup starts after the streamed user
  message is observed and polls the same read-only listing while `title_source`
  is `fallback` and `title_state` is `generating`, including across a turn end
  under a live serve owner. It stops on a final title, a `title_state` other
  than `generating`, a target change, a lookup failure, or quit; a cake without
  `title_state` keeps the bounded 20-second legacy poll and stops at turn end.
  The active-session title lookup first runs the targeted `sessions list --json
  --session <UUID>` through the bounded `childproc.Execute` path; an exit 3 for
  a validated UUID marks that binary unsupported for the process and falls back
  once to the streaming full-listing lookup, which cancels its group as soon as
  it has the matching session row, without retaining or debug-logging unrelated
  rows, and every individual lookup keeps the same cancellable, tracked
  lifecycle.
  `ListSessions`
  cancels by killing the listing's group outright and bounds teardown with
  `WaitDelay` (a hard kill — the listing has no state to flush), so a stuck
  helper, or a descendant holding the inherited stdout pipe, cannot hang the REPL.
  The startup project-trust probe follows the same read-only pattern: it is
  registered with the process-level registry, kills its group on cancellation,
  has a 10-second context deadline, and bounds teardown with `WaitDelay`.
  The prompt suggester and goal evaluation use the same lifecycle with a 64 KiB
  stdout cap and an 8 KiB stderr tail; their cancellation is silent. The REPL
  drains an in-flight suggestion or goal evaluation on quit and on the
  unobserved-exit teardown, so the canceled child is reaped before the process
  returns. Both also share the session boundary, so they cannot reach the
  REPL's terminal. Suspend coordination does not cover them: a suspend does not
  stop a running suggester or goal evaluation, which are bounded by their own
  cancellation paths. A goal evaluation is also canceled when the goal is
  stopped or canceled by a manual prompt, a session/model/profile change, a
  helper-config reload, or quitting. The `Ctrl+N` Git check and switch helpers use the same
  session boundary and bounded child lifecycle (10-second probe, 15-second
  re-check and switch, immediate group kill); the process registry cancels and
  awaits them on quit and unobserved-exit teardown, and they are not
  suspend-tracked.
- **Terminal ownership across a suspend (security boundary).** The REPL owns raw
  input, the cursor, mouse reporting, and (by default) the alternate screen, so
  it must never stop or exit without giving them back. An external, catchable
  SIGTSTP is handled in `cmd/cake-repl/suspend.go`: the terminal is released
  (`ReleaseTerminal`) under the suspend gate before anything stops, each
  tracked live, session-owner, or replay engine group is
  stopped with SIGSTOP (`Registry.StopAll`), and then the REPL's own group is
  stopped (SIGTSTP cannot be re-raised once `signal.Notify` has taken it; only
  `Registry.StopAll` reaches the detached engine, and the self-stop then stops
  the REPL's own group). A run that registers while the registry is suspended
  is paused by `Registry.Add`, closing the window before the self-stop. After
  SIGCONT the engine groups are continued (`Registry.ContinueAll`), then the
  terminal is re-acquired through Bubble Tea's `RestoreTerminal`, which
  re-applies the last `View`'s alt screen, mouse reporting, cursor, title,
  bracketed paste, keyboard enhancements, and terminal background/foreground
  colors (a forced appearance is reset when the renderer releases the
  terminal and re-applied here) before `TerminalResumedMsg` is
  delivered; Bubble Tea v2 reapplies the mouse mode from the last `View`, so no
  separate mouse re-enable helper is needed. The same SIGCONT delivery sends
  `TerminalResumedMsg` to the model, so an `auto` appearance re-resolves the
  background without polling and the current OSC 7501 status is re-emitted with
  a fresh sequence so `working` or `blocked` survives the shell prompt. Runtime
  auto background queries use Bubble Tea's
  `RequestBackgroundColor` command and `BackgroundColorMsg` through its input
  handling; they do not take the suspend gate, release the terminal, cancel the
  input reader, or open `/dev/tty`, and a pending query does not block quitting.
  An owned DEC mode 2031 light/dark subscription is disabled after
  `ReleaseTerminal` and before the group stops so the shell does not receive
  its reports, and an `auto` resume restores it after `RestoreTerminal`;
  `main` also clears it after `Program.Run` returns when still owned. Bubble
  Tea's `RestoreTerminal` does not restore this mode because it is outside the
  last `View`.
  A release that fails abandons the cycle before either stop and leaves the REPL
  running rather than stopping with raw mode still enabled. The short-lived
  read-only listing, title lookup, project-trust probe, prompt suggester, and
  goal evaluation are not tracked; they cannot touch the terminal but can
  continue through a suspend within their own cancellation and timeout bounds.
  Inline mode parks the suspension on the alternate screen so the shell's own
  output cannot land in the live region.
  Uncatchable SIGSTOP and a REPL killed while stopped are best-effort and
  documented, never implied.
- **Replay isolation.** Replay is read-only and must not alter the session run
  mode or create a new session. It stays independent of a live serve owner:
  `cake replay` takes no session lock, and serve control frames never enter the
  stream-json record decoder. Its late events are discarded after `Ctrl+N`,
  and a canceled replay is drained before another cake process starts. While
  hydration is live, a prompt or retarget is refused with
  `waiting for session history to load…` / `wait for session history to load
  first`. After `Ctrl+N` stops applying records, the gate stays closed and names
  the drain with `waiting for canceled session history to exit…` / `wait for
  canceled session history to exit first` until the reaped result arrives. The
  typed replay phase owns both states; the drain is not a live session lock, but
  no prompt or session retarget may start a cake process before it settles.

## Verification focus

- `just ci` for any change to the run-mode state machine, session-owner or
  subprocess lifecycle, prompt suggestion or goal lifecycle, native compaction
  rendering, or debug log.
- Drive the REPL against a real `cake` and watch the transitions by hand: a
  live turn that succeeds and one that fails both pin the session to resume; a
  failure without a session id does not advance the target; `Ctrl+N` stops
  applying records and rejects a prompt or retarget until the drain settles.
- For serve, drive a fake engine through tmux: ready validation and rejection,
  three prompts on one owner, interrupt keeping the child, queued cancellation,
  rejected prompts with and without `prompt_id`, setup failure, mid-turn exit
  settling as failure without retry, fallback modes (including an owner exiting
  before `ready` without a fatal `serve_error` and without a known stderr
  phrase), new-session retirement and old-UUID resume, `/model` change against
  the owner's options, startup resume, startup context mismatch falling back to
  the exit-3 fork retry, active exit, and unknown records and fields. Confirm a
  canceled, discarded, or exiting handshake starts no one-shot, the fallback
  starts only after the owner exits, a canceled handshake holds the gate until
  its stopped owner is reaped, a mismatched `task_start`/`task_complete`
  session id fails the turn, the debug log holds raw owner stdout, and no
  timeout leaves a live owner behind. For the MCP control frames, confirm
  healthy and deferred statuses stay quiet, duplicate failures coalesce, an
  explicit reconnect shows pending and keeps or clears the warning on failure
  or recovery, a rejected reconnect shows its code, owner replacement clears
  notices and pending state without targeting the old server, unknown frames
  remain compatible, an owner without `mcp_reconnect` receives no request and
  explains external repair and restart, one-shot stderr remains visible, and a
  failed `mcp_reconnect` write stops the owner and settles an active task as a
  failure, with a write failure during cancellation preserving the canceled
  warning while also showing the error.
- For native compaction, verify success, failure, cancellation, and resume with
  offline streams, including start/end pairing, skipped/no-fit and failed
  outcomes, an interrupted start warning, a bare checkpoint estimate, and a
  replayed checkpoint marker. Confirm no external compactor is invoked and old
  cake-repl `[compaction]` settings warn clearly.
- `just vuln` (govulncheck) when changing dependencies that touch process or I/O.
- Terminal behavior around a suspend needs a driven session in
  [cli-and-user-output.md](cli-and-user-output.md), in both render modes,
  including an owned DEC mode 2031 subscription cleared before the stop and
  restored for an `auto` resume, and a fresh OSC 7501 record re-emitted for the
  current state after resume.
- For path watches, drive the REPL with a temporary watched directory and an
  explicit `-config`: confirm first-scan baseline, an idle automatic turn, a
  busy arrival queued without interruption, a non-empty composer holding the
  turn, and no report content read or cursor advanced by cake-repl. A replay
  of a marked automatic prompt must render the watch provenance row.
- For goals, drive the REPL with a fake cake engine and a fake goal-capable
  `cake-suggest` from a temporary script outside the repository (no real model
  call): confirm one helper call per successful turn with `-goal` and the
  pinned session id; the 10-turn cap including the first prompt; stops on
  `goal_met:true`, no suggestion, repeated suggestion, helper failure/timeout,
  malformed or conflicting fields, and failed/canceled turns; automatic turns
  use `record=false`, bypass slash parsing and prompt history, include labelled
  untrusted goal context, and replay as the goal provenance row; a composer
  draft holds submission; every cancellation path (`/goal stop`, `Ctrl+C`,
  manual prompt, `/new`, `Ctrl+N` reset, changed `/resume`/`/model`/`/profile`,
  restored helper change, quit) cancels the goal and drains the evaluation
  child; normal suggestions and watch turns are suspended/held while the goal
  is active, and a normal suggestion starts immediately when the goal ends
  (including after `goal_met`); `-no-session` refuses `/goal`; goal state is
  absent after a restart.

## Common failure modes

- **Retrying an unknown owner outcome or skipping the stopping gate.** A serve
  owner that exits mid-turn or reports a fatal error settles the turn as a
  failure; never resend the prompt. The one exception is an interrupted
  `task_complete` that already settled canceled, which keeps that outcome when
  the owner exits. Only protocol/version/missing-feature
  mismatches (which disable serve), an owner that exits before `ready` without a
  fatal `serve_error`, and a fatal startup `serve_error` before the prompt is
  sent fall back to one-shot; the latter starts only after the owner is reaped
  and never for a canceled, discarded, or exiting turn. Refuse prompts and
  retargets until a retiring owner is reaped so two owners never race for one
  session lock; a canceled handshake whose owner is stopped keeps the owner
  tracked until it is reaped rather than clearing it early.
- **Sending or retaining a stale MCP reconnect.** Never send `mcp_reconnect`
  without explicit user action and the advertised feature, never send a second
  request while one is in flight, and clear status, notices, and pending state
  when the owner retires or is replaced. Show only safe status fields; never
  surface server stderr, environment values, or credentials in notifications
  or new log lines. A failed write stops the owner and never abandons an active
  turn; a cancellation already in progress keeps its warning and still shows
  the write error.
- **Sending a prompt to a rejected owner.** Validate `ready` protocol, version,
  `features`, `resumed`/`session_id`, and canonical `cwd` before the first
  prompt; an identity or cwd mismatch retires the owner without sending a
  prompt.
- **Correlating serve errors only by `prompt_id`.** Cake can omit `prompt_id`
  on a rejected prompt validation error; match `request_type: "prompt"` or a
  validation code while the prompt is sent and not yet accepted.
- **Reintroducing the hijack.** Selecting an unrelated latest session after a
  completion that did not report a session id, instead of leaving the current
  run mode unchanged or requiring an explicit `/resume`.
- **Presenting the session left behind as the current one.** Retargeting without
  clearing the previous reported identity, so `/session`,
  `/session copy`, or the exit hint keeps naming session A after the user chose
  session B — copy and the exit hint must export the pinned target, never the
  session the REPL left.
- **Orphaning a session.** Leaving the run mode at `RunFresh` after a failure
  that reported a session id, so the user's next prompt silently starts a new
  session and abandons everything the failed run wrote.
- **Presenting a compaction estimate as a measurement.** Rendering an
  estimated compaction token count (in the start row, marker, or status
  context) without the `~` qualifier, or keeping the footer estimate after a
  newer complete `turn_usage` has replaced it.
- **Reintroducing a second writer or compaction gate.** Never discover or run
  `cake-compact` and never hold a separate compaction operation: native
  compaction runs inside Cake's run (one-shot or live owner), and active-turn
  gating covers it through `task_complete`.
- **Leaving a native compaction start unresolved.** A live start must resolve
  into exactly one outcome or marker: a checkpoint under it adds no second row,
  an end resolves it, and an interrupted start becomes a canceled or incomplete
  warning. A committed replay checkpoint stays the single marker.
- **Ignoring old compaction config silently.** Any `[compaction]` table in XDG
  config, an explicit `-config`, or `.cake-repl.toml` must warn clearly and be
  ignored; never map it into helper behavior or let a project file enable/tune
  helpers. Key presence must be matched case-insensitively, as TOML decoding
  does.
- **Letting a project file start metered turns.** The automatically loaded
  `.cake-repl.toml` may only disable path watches. `watch.enabled = true`,
  `watch.interval`, and `[[watch.sources]]` must be ignored with warnings; a
  cloned repository must not be able to start model turns or point the REPL at
  arbitrary directories. Key presence must be matched case-insensitively, as
  the TOML decoder does.
- **Consuming or parsing a watched inbox.** Advancing a subagent cursor,
  deleting or moving inbox files, or decoding its report schema in cake-repl
  duplicates the owner's delivery and can lose or replay reports. The watch
  emits a path-change event; it does not read the file.
- **Starting an automatic turn over the user.** A watch event must not
  interrupt a run, bypass the idle/composer gate, start while the session
  browser is open, or start while a goal is active. Queue it and let the
  user's submitted turn finish first. A goal automatic turn must honor the same
  idle/empty-composer and Git/browser gates, hold while a draft is present, and
  never interrupt a turn or cancel an in-flight evaluation from typing.
- **Persisting or over-trusting a goal loop.** Keep goal state in memory only;
  never write it to disk, resume it automatically, or move it into a
  background/headless host. Never retry a goal evaluation beyond
  `cake-suggest`'s single stale-capture recovery, never execute model-generated
  reason or suggestion text as a slash command, never submit over a draft, and
  always label the model-generated context untrusted. Enforce the 10-turn cap,
  fail closed on missing/conflicting/malformed goal fields or a session-id
  mismatch, stop on a repeat/failed/canceled turn, and cancel plus drain the
  evaluation child through every cancellation path. Refuse `/goal` under
  `-no-session` or with no helper executable, and never fall back to reading
  session files.
- **Leaking secrets.** Sending raw stream lines to the timeline, stdout, or a
  world-readable file; widening `-debug-log` permissions.
- **Reopening terminal injection.** Adding a render path that bypasses
  `ui.RenderItem`/`ui.StatusLine`, or an implicit opt-out that lets stream
  escapes through. `-tool-color` is the one reviewed exception, and only for
  SGR in tool output; widen it to other item kinds or other escape families and
  it becomes this failure mode. Relying on glamour to discard escapes is not a
  defense.
- **Persisting an unreadable or misleading prompt-history record.** Writing an
  entry larger than the history reader's buffer, so the next startup cannot
  read the file, or replacing the bounded reader with an unbounded one. Keep the
  writer and reader on the same 1 MiB record bound and drain-and-skip oversized
  records instead. Skip malformed `\x02` JSON records with a content-free
  warning, warn without exposing content on an incomplete read, and never
  rewrite the file after a failed read.
- **Leaving restored helpers enabled after a failed reload.** A malformed or
  invalid restored `.cake-repl.toml` must disable both automatic suggestions
  and path watches, clear queued watch events, and add one warning; never abort
  the resume or let either helper start from stale settings.
- **Trusting the input pass to cover decoded markdown.** `ui.Sanitize` runs on
  the markdown source, but glamour unescapes character references while
  rendering, so the rendered output needs its own scrub; removing that scrub
  (or replacing it with `ansi.Strip`, which leaves bare C0 bytes) reopens the
  hole.
- **Cancellation races.** Treating a finished run as canceled because Ctrl+C
  arrived late — classify with the shared `childproc.Classify` from the
  `cmd.Cancel` flag plus signal-terminated process status on POSIX, not the
  context. `runner.go` shows how the atomic phase preserves ordering.
- **Zombie / runaway processes.** Removing the group-kill timer or the later
  `WaitDelay` fallback, or allowing more than one concurrent run. For the
  read-only session listing or title lookup, the same applies to its group
  cancellation, `WaitDelay` bound, and model-owned cancellation: dropping any
  lets a slow helper keep running after the browser closes, the title target
  changes, or the REPL exits.
- **Engine terminal corruption.** Dropping the `Setsid` helper, applying it
  after `Start`, or adding a pty fallback lets a child reopen `/dev/tty` and
  change modes, read input, or write over the frame. Do not treat a detached
  child as a general sandbox; descendants can still call `setpgid` or `setsid`
  themselves, and Windows console handles remain reachable.
- **Stopping or exiting with the terminal still owned.** Stopping before
  releasing raw mode, the cursor, mouse reporting, or the alternate screen;
  leaving an owned DEC mode 2031 light/dark subscription enabled across a
  suspend or exit;
  assuming `RestoreTerminal` restores modes outside the last `View` (in
  Bubble Tea v2 it re-applies the last `View`'s alt screen, mouse reporting,
  cursor, title, bracketed paste, and keyboard enhancements);
  stopping with SIGTSTP after the runtime has taken it, which is swallowed;
  killing the engine instead of pausing it with the process group; or letting a
  shell's job-control output land in the live region because the suspension was
  not parked on the alternate screen in inline mode.

## Related docs

- [`../sessions.md`](../sessions.md) — user-facing session guide.
- [`../../ARCHITECTURE.md`](../../ARCHITECTURE.md) — invariants.
- [`cake-integration-and-stream-json.md`](cake-integration-and-stream-json.md) — flags and stream.
- [`cli-and-user-output.md`](cli-and-user-output.md) — `-debug-log` flag, session commands.
