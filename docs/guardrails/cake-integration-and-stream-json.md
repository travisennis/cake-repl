# Guardrail: cake integration and stream-json

**Scope.** Read before changing anything in `internal/cake/` (events, parser,
runner), the cake CLI arguments built in `Options.Args`, or how `internal/app`
consumes cake events. This is the project's core external contract.

## Compatibility surfaces

- **cake invocation.** Live prompts run as `cake --output-format stream-json`
  with optional `--resume <uuid>`, `--no-session`, `--model` / `--profile`,
  optional repeated `--add-dir <dir>` and `--toolbox <dir>`, and a
  `--sandbox <policy>` that defaults to `workspace-write-interactive`;
  `--tools <names>` / `--no-tools`, `--no-skills` /
  `--skills <names>`, and `--system-prompt <path>`. An initial fresh prompt
  may additionally use `--fork [<uuid>]`; once cake reports the forked session
  ID, later prompts use only its pinned `--resume <uuid>`. A resumed run that
  cake refuses with its exit-3 context-mismatch preflight is retried exactly
  once as `--fork <uuid>` with the same prompt; the fork is a fresh invocation,
  so it carries the fresh-session controls plus an explicit model and any known
  stored profile rather than the resume pass-through omissions. The retry
  never runs for a canceled run, `-no-session`, or a non-mismatch exit 3. When
  the target is a resume, cake-repl omits every pass-through flag that was not
  explicitly set; cake restores the session's stored `session_meta.run_config`
  and working directory. Empty pass-through values are omitted in every
  invocation, including empty repeated `--add-dir` and `--toolbox` entries, so
  they behave as unset. The hardcoded `-sandbox` default and config-derived
  model/profile are fresh-session defaults only. A session created in this
  process keeps its creation controls and replays them on a follow-up turn
  until a replay reports
  a stored `run_config`, so an older engine does not change sandbox or profile
  on turn two. Read-only startup
  resume hydration runs the separate `cake --output-format stream-json replay
  <uuid>` command with no prompt. The same command hydrates a `-fork` source at
  startup, and that hydration is presentation-only: it must not pin the source,
  move the run mode to resume, or adopt the source's id, task id, model,
  profile, stored run config, context usage, or working directory, so the first
  prompt remains a fresh `cake --fork [<uuid>]` invocation. A bare `-fork`
  resolves this working directory's newest session with the permitted
  `sessions list --json` invocation at startup and passes that exact UUID to
  `--fork`, so the hydrated history is the fork source. The pending fork fields
  are consumed when the first fresh turn starts and are cleared by `/new`,
  `Ctrl+N`, or a changed `/resume` target; only fresh runs receive them. The
  other permitted invocations are the read-only, informational
  `cake sessions list --json`, run
  with the same working directory as a live prompt, for the session browser and
  bare `-fork` resolution; the targeted `cake sessions list --json --session
  <UUID>` for the active session's display title; and the read-only `cake trust
  --status --json` startup preflight described below. `--` must stay so a
  prompt beginning with `-` is never parsed as a flag.
- **Serve protocol (`cake serve`).** A live conversation uses one long-lived
  `cake <shared flags> serve --session new|<uuid> --stdio` owner through
  `internal/cake/serve.go`; one-shot `--output-format stream-json` remains the
  path for `-no-session`, an initial `--fork`, and every fallback. The owner
  receives the same pass-through flags as a one-shot run (model, profile,
  `--add-dir`, `--toolbox`, sandbox, tools, skills, system prompt) before
  `serve`, no `--output-format`, and exactly one `--session` value (`new` or the
  pinned UUID). Its stdout is NDJSON mixing serve control frames with the
  task-scoped stream-json records. Dispatch on `type` before validating:
  `ready`, `idle`, `prompt_accepted`, `queued`, `prompt_cancelled`,
  `serve_error`, `mcp_server_status`, and `mcp_reconnect_result` decode as
  serve frames (the `cake-serve/1` contract) and are never fed to the
  stream-json record decoder; every other `type` goes through
  `ParseLine`, so unknown stream records still decode to `Unknown` and unknown
  fields are ignored. The `ready` frame must name protocol `cake-serve`, version
  1, a non-empty `session_id`, and a `features` array containing
  `prompt_cancelled`; `resumed` must be false for fresh and true with the
  matching `session_id` for a resume; `cwd` must canonically match the working
  directory, except that a startup resume may adopt the stored directory
  first; a later retarget, `/new`, or `Ctrl+N` clears that permission. A
  protocol, version, or missing-feature mismatch selects the one-shot fallback
  and disables serve for the process; an owner that exits before `ready` with
  no fatal `serve_error` (an older cake without `serve`) does the same. An
  identity or cwd mismatch fails the turn and retires the owner without
  sending the prompt. Client
  frames are `{"type":"prompt","id":"pN","content":...}`,
  `{"type":"interrupt"}` (omit `keep_queue`; the REPL never queues a second
  prompt), `{"type":"mcp_reconnect","server":...}` only on explicit user
  action to the current ready owner when `ready.features` advertises
  `mcp_reconnect`, and `{"type":"shutdown"}` followed by closing stdin. At
  most one `mcp_reconnect` is in flight, and a nonfatal `serve_error` with
  `request_type: "mcp_reconnect"` rejects that explicit action. A failed
  `mcp_reconnect` write stops the owner and settles any active task as a
  failure instead of abandoning the turn; a task already being canceled keeps
  its canceled outcome and warning while still showing the write error.
  Prompt ids are per owner and correlate `prompt_accepted`, `queued`,
  `prompt_cancelled`, `serve_error`, `task_start.prompt_id`, and `task_complete`;
  a validation error may omit `prompt_id` (Cake's current frame errors carry
  none for a rejected prompt frame), so an error with `request_type: "prompt"` or an
  `invalid_prompt`/`invalid_image`/`invalid_json`/`invalid_frame` code while
  the prompt is sent and not yet accepted correlates to that prompt. `task_start`
  carries an optional `prompt_id` naming the serve frame that started the task
  (absent in one-shot runs). Task
  records between `task_start` and `task_complete` are the ordinary stream-json
  records; `task_start.session_id`, `task_complete.session_id`, and task
  `task_id` consistency is enforced, and
  `idle` closes the boundary with `success`, `error`, or `interrupted`. An
  interrupted `task_complete` renders as canceled, never as a task failure;
  an owner exit after that record also settles canceled.
  `mcp_server_status` publishes one visible enabled server's `server`, `state`,
  safe `reason`, and optional configured `hint` after `ready` and on change,
  including during an active task. Render only those fields: never server
  stderr, credentials, or server-supplied text. `ready` and `deferred` stay
  quiet, repeated failures for one server coalesce into one warning, and
  recovery, owner retirement, or replacement clears it. `mcp_reconnect_result`
  is the one terminal answer to the explicit request; a failed reconnect keeps
  the warning visible and a successful one clears it. Without the
  `mcp_reconnect` feature or a live owner, explain external repair and restart
  and send no frame; never retry automatically, run a hint, handle OAuth, open
  a browser, pause a turn, or replay work.
  `Ctrl+C` sends `interrupt` and keeps the owner; quit, `/new`, `Ctrl+N`, a
  retarget, and a `/model` or `/profile` change retire it with `shutdown`,
  close stdin, and cancel/kill after a three-second deadline. Prompts and
  retargets are refused while an owner is stopping. An owner exit mid-turn is
  a failure and is never retried automatically, except that an interrupted
  `task_complete` keeps its canceled outcome; a fatal startup `serve_error`
  before the prompt is sent waits for the owner to exit, falls back to one-shot
  for that prompt without replaying unknown work, and leaves serve enabled so
  a resumed context mismatch reaches the exit-3 fork retry and the next prompt
  can start an owner on the forked session. `-no-session` stays one-shot; an
  initial `--fork` is one-shot for its first prompt and later prompts serve the
  forked session id. A prompt the user canceled, discarded, or is exiting over
  never starts a fallback one-shot, and the one-shot starts only after the
  owner is reaped so it never races the session lock; a canceled handshake that
  ends in an unsupported `ready` or fatal startup error stops the owner and
  keeps the prompt gate closed until it is reaped too. Raw owner
  stdout lines go only to `-debug-log`, where each line is newline-terminated
  before later diagnostics; malformed lines become `ParseError` events like any
  stream. The one-shot runner uses the same debug-line framing.
- **Context-mismatch fork fallback.** `Result.ContextMismatch` is the one
  place that reads cake's human text: exit code 3, no cancellation or process
  error, the stderr marker
  `Session context mismatch: context for session `, and no
  `--strict-context-drift`. Exit code 3 alone is not a trigger (it also covers
  invalid flags, models, and configuration), and the strict-drift message is
  excluded because it reports a user-requested check. If cake rewords the
  message the fallback does not run and the ordinary exit-3 error is shown.
  The fork source is the resume target of the failed invocation, and the retry
  records no second user timeline row and no second history entry.
- **stream-json schema.** The typed events in `events.go` (`task_start`,
  `session_meta`, `prompt_context`, `message`, `message_delta`, `message_aborted`,
  `reasoning`, `function_call`, `function_call_output`, `hook_event`,
  `skill_activated`, `mcp_tools_activated`, `task_complete` + `usage`,
  `turn_usage` + `usage`, `compaction`, `compaction_start`, `compaction_end`,
  and `replay_error`) mirror
  cake's wire format. The vendored contract is
  `internal/cake/schema/stream-json-1.schema.json`, with provenance in
  `ORIGIN.json` (source, tag, commit, path, SHA-256). It is a development
  oracle, not a runtime gate, and serve control frames must never be validated
  against it. `message_delta`
  updates one live assistant item; `message_aborted` removes a partial item
  that never became a completed `message`. The completed `message` remains
  authoritative, and replay never emits either transient record.
  Field names and JSON tags are the contract; do not rename or repurpose them to
  match cake's output. `session_meta` carries `working_directory`, the optional
  model identity (`model` is the provider model ID, `model_config` the
  `[[models]]` entry name), and the optional stored `run_config`. A present
  `run_config` makes restore support authoritative; an absent profile inside it
  is a known empty selection, not a fallback to config. `task_start` gains the
  same optional model pair with cake#664, and `task_complete` decodes it ahead
  of any cake that reports it there. The status line uses the reported identity
  as soon as `task_start` arrives, including during a fresh turn.
  `prompt_context` carries `role`, `content`, and `timestamp`;
  `skill_activated` carries `session_id`, `task_id`, `timestamp`, `name`, and
  `path`; `mcp_tools_activated` carries `tools`. `hook_event` decodes the full
  schema field set, including `source_file`, `fail_closed`, `stdout`, `source`,
  `call_id`, and `tool_input_summary`.
- **Per-turn usage (`turn_usage`).** Live and replayed streams emit a
  `turn_usage` record for every main-agent provider attempt that reports usage;
  summary and compaction attempts are not streamed as context measurements. It
  carries `session_id`, `task_id`, `turn`, `usage` (`input_tokens`,
  `output_tokens`, `total_tokens`, plus optional `input_tokens_details` and
  `output_tokens_details`), optional `attempt`/`terminal_class` on retried or
  failed attempts, optional `usage_presence`, `model`, `response_model`,
  `provider_request_id`, `timestamp`, and optional `context_window` /
  `remaining_context_tokens` when the model configures a window and the usage
  is complete. A first successful attempt omits `attempt` and
  `terminal_class`. `task_complete.usage` stays the task aggregate and must
  never be read as the current context. For the status line, only a complete
  record is a measurement: `usage_presence` must be absent (a legacy complete
  record) or `complete`, a record with no positive input count is ignored, and
  the newest complete record wins, including its window. The app clears the
  measurement whenever the session target changes or resets; it never reads
  cake session files for the figure.
- **Context compaction (`compaction`).** Replay emits one `compaction` record
  at its physical position when a session has a context checkpoint. The typed
  event decodes the record's identity and metadata, including the fields the
  marker and estimate read: the `retained` count and `estimated_input`, plus
  `cause`, `strategy`, `strategy_fallback`, `summary_target_tokens`,
  `estimated_summary_tokens`, `summary_usage`, and `summary_time_ms` for
  diagnostics and elapsed. `trigger`, `summary_instruction_version`,
  `summary_instruction_provenance`, a bounded first line of `summary`, and
  `model` are decoded for the event contract and are not rendered. The
  retained tail's messages, reasoning, and tool payloads are never retained on
  the event or rendered as timeline items, and one record never expands into
  duplicate transcript entries. The record decodes field by field (its wire
  names are documented on the type; it has no struct tags) so an unknown or
  malformed optional field keeps the record and the rest of its marker instead
  of breaking the stream. The app appends exactly one `KindInfo` marker such as
  `context compacted ~118k -> ~24k, 4 records retained`; estimated token counts
  carry the `~` prefix. Replay seeds the status context from
  `estimated_input.after_tokens`, and a live committed checkpoint
  or `compaction_end` seeds the same `ContextUsage` figure. A bare live
  `compaction` record without a start also seeds it and appends `summary_time_ms`
  as elapsed when present. Either way it is visibly
  marked estimated, and a newer complete `turn_usage`, replayed after the
  checkpoint or reported by a live turn, replaces it.
- **Native compaction lifecycle (`compaction_start`, `compaction_end`).** Cake
  runs compaction inside the one-shot process or live serve owner; the REPL
  only renders the stream records. Decode both field by field with unknown
  fields ignored, including `cause`, `strategy`, `strategy_fallback`,
  `estimated_before_tokens`, `estimated_after_tokens`,
  `estimated_reduction_tokens`, `summary_target_tokens`,
  `estimated_summary_tokens`, `summary_instruction_provenance`, `elapsed_ms`,
  `failure_class`, and `reason`. A
  live `compaction_start` adds one info row naming the trigger and estimated
  before size with the `~` prefix; a checkpoint under that start adds no second
  row; a `committed`, `no_op`, `no_fit`, or `failed` end resolves it into
  exactly one outcome row, and a live bare checkpoint keeps the marker/estimate
  behavior. A live outcome row appends ` · <elapsed>` when `elapsed_ms` is
  positive (or the start-to-end wall time when absent); a bare checkpoint uses
  `summary_time_ms`. Trigger, cause, strategy and fallback, summary target and
  estimate, summary usage counters, elapsed time, and failure class go only to
  the debug log; the summary text is never rendered.
  Replay ignores `compaction_start`, keeps the checkpoint as the single marker
  and estimate seed, and adds nothing for a committed end. Native compaction
  happens during the task, so run progress, input gating, and cancellation stay
  tied to the task through `task_complete`; the REPL never starts, pauses, or
  resumes compaction, never launches an external writer, and never reads or
  writes session files. See [cli-and-user-output.md](cli-and-user-output.md)
  and [features.md](../features.md#native-compaction) for rendered forms and
  configuration.
- **Compaction configuration and version.** cake-repl has no compaction config
  keys and does not discover or invoke `cake-compact`. Native compaction is
  configured in Cake's `[compaction]` settings; old cake-repl `[compaction]`
  settings are ignored with a startup warning pointing to Cake's settings.
  Explicit Cake `[compaction] enabled = false` is honored (no new checkpoints,
  existing checkpoints restorable). The REPL renders native lifecycle records
  on Cake 0.2.0 or newer; Cake 0.4.0 enables adaptive scheduling by default for
  supported persisted sessions. Never enable an external compactor and native
  compaction for one session. A relative `CAKE_DATA_DIR` is resolved against the
  startup run directory before replay starts, so a later cwd restoration cannot make
  replay and the live turn read different stores.
- **External suggester (`internal/suggest`).** The opt-in prompt suggester is
  invoked only as
  `cake-suggest suggest -json [-cake-bin <path>] [-model <name>] [-profile <name>]
  [-reasoning-effort <effort>] [-goal <goal>] -- <session-id>`. `-goal` is
  passed only for an active goal loop. It is read-only. The
  `-model`/`-profile` values resolve from `[suggestions]` first and then
  independently from the turn selection; `-reasoning-effort` is passed only
  when `suggestions.reasoning-effort` is set; goal mode uses the same resolved
  helper settings even when automatic suggestions are disabled. Exactly one
  JSON document is decoded field by field (`suggested`, `suggestion`,
  `session_id`, `reason`, and, in goal mode, `goal_met`, `goal_reason`) with
  unknown fields ignored. Exit 0 with a document is the only success shape;
  `suggested:false` is a silent no-op in normal mode. With `-goal`, both
  `goal_met` and a non-empty `goal_reason` are required; `goal_met:true` requires
  `suggested:false`, and a missing, malformed, or conflicting goal document is
  an output failure (the helper exits nonzero with no stdout, and cake-repl
  stops the goal with a warning if one is seen). The REPL accepts the
  suggestion only when the document's `session_id` matches the request, the
  request identity is current, the session pin is unchanged, the REPL is idle,
  and the composer is empty. A shown ghost survives typing and returns when the
  composer is empty again; tab completion, prompt submission, a new session, a
  resume, and quit discard it, while slash commands other than `/new`,
  `/resume`, `/sessions`, and `/exit` preserve it. A
  request starts after a completed turn (native compaction for that turn has
  already finished before `task_complete`). The text is sanitized,
  whitespace-collapsed to one line, and bounded before it becomes placeholder
  ghost text. `Ctrl+S` fills the composer with
  that text without submitting; a second `Ctrl+S` submits it. While the
  composer value is exactly unchanged (including whitespace), submit bypasses
  slash-command parsing; editing it restores normal parsing. A clean startup
  `-resume <uuid>` hydration ending at a completed, non-errored turn starts one
  request after the replay is reaped. A normal request also starts immediately
  when an active goal ends after a completed turn and the normal gates hold
  (including after `goal_met`), rather than waiting for another turn.
  Cancellation is silent when the child is signal-terminated; a child that exits
  non-zero on its own after the cancel is a failure. A missing binary, non-zero
  exit, malformed document (including a missing required `suggested` field), or
  timeout warns at most once per REPL process. The process uses the same
  subprocess discipline as a cake run: model-owned context, SIGTERM then
  `WaitDelay`, bounded stdout/stderr, `internal/childproc` isolation, and a
  content-free debug-log line. Its model/profile resolve from `[suggestions]`
  first and then the effective turn selection: an explicit `/model`/`/profile`,
  or the replayed session value on resume. Quit and the unobserved-exit teardown
  drain an in-flight request, so its canceled child is reaped before the REPL
  returns.
  It never reads or writes a session file.
- **Goal loop (`/goal`).** `/goal <prompt>` accepts one trimmed prompt up to
  4 KiB and starts it once as the first turn without slash-command parsing; no
  config section or named goal list exists. One goal may be active at a time;
  `-no-session` refuses one. After each successful goal turn, one read-only
  `cake-suggest -goal <goal>` call evaluates completion and proposes the next
  prompt. The loop continues only while the turn succeeds, a pinned session
  exists, the session id matches, the helper returns valid required goal fields,
  `goal_met` is false, a non-repeating suggestion exists, and the 10-turn cap
  (including the first prompt) is not reached. A `goal_met:true` result stops
  with `goal met: <goal_reason>`; no suggestion, helper failure, malformed or
  conflicting fields, a repeated suggestion, a failed/canceled turn, or the cap
  stops the goal. There is no extra goal retry beyond the helper's single
  stale-capture recovery. `goal_reason` is sanitized one-line and bounded.
  Subsequent automatic turns use the existing `startTurn(..., record=false)`
  path, bypass slash parsing and prompt history, start with the reserved
  `[cake-repl-goal]` marker, and carry the goal, latest `goal_reason`, and
  suggested prompt with the model-generated fields labelled untrusted. A
  non-empty composer draft holds automatic submission; normal ghost suggestions
  are suspended while the goal is active and resume immediately when it ends if
  the normal request gates hold (including after `goal_met`), while queued
  path-watch turns wait while the goal is active and take precedence over a new
  suggestion.
  `/goal` shows active status, `/goal stop` cancels, and a manual prompt,
  `Ctrl+C`, `/new`, `Ctrl+N` reset, a changed `/resume`/picker target, a
  `/model`/`/profile` change, a restored helper-config change, or quitting also
  cancels the goal and its evaluation child. The goal evaluation child uses the
  same bounded child lifecycle and registry drain as a prompt suggestion. Goal
  state is in-memory only: it never survives process restart and is never
  resumed automatically. Live automatic turns use one `KindGoal` row; replay
  recognizes the marker and renders the goal provenance row instead of a user
  message.
- **Engine isolation.** No reading cake session files, no parsing cake's
  human-readable output, no importing cake internals. The CLI (NDJSON streams
  and the versioned `sessions list --json` (including the `--session <UUID>`
  form) and `trust --status --json` envelopes) is the only contract; it is
  invoked only from `internal/cake`.
  Replay failures are structured `replay_error` records and non-zero exits:
  input errors use exit 3; corrupt, unsupported-format, and permission errors
  use exit 1. Older cake binaries that do not support replay must degrade to a
  non-fatal warning. The opt-in path watcher is front-end state only: it lists
  directory entries and starts an ordinary app turn; it never invokes cake,
  reads a cake session file, or consumes another tool's inbox.
- **Read-only session listing.** `cake sessions list --json` returns the
  envelope `{schema_version, command, status, summary, data.sessions[]}` where
  each session carries `session_id`, `first_prompt`, and `timestamp` (cake 0.1.0,
  `schema_version` 1), and a newer cake also returns `title`, `title_source`
  (`manual`, `generated`, or `fallback`), and `title_state` (`generating` or
  `final`). The Cake 0.4.0 release has the older shape: it omits all three
  title fields and rejects `--session` with exit 3, so it exercises the
  working-directory fallback and the legacy full-listing path. Decode it
  forward-compatibly: ignore unknown fields and a newer `schema_version`,
  treat a missing `title` as unavailable so an older cake keeps the
  working-directory fallback, and treat an unknown future `title_state` value
  as final. It is informational
  only — list, select, and read a session's display title, never mutate —
  and any non-zero exit, malformed JSON, or unsupported envelope degrades to
  an empty, fallback, or warning state, never a fatal error. The listing is
  a model-owned operation: closing or replacing the browser and quitting cancel
  it, a superseded result is dropped by request identity, and `ListSessions`
  bounds its teardown with `WaitDelay` so a stuck helper, or a descendant
  holding the inherited stdout pipe, cannot hang the REPL. The active-session
  title lookup is the same read-only operation with its own request identity:
  it cancels on a retarget, `/new`, `Ctrl+N`, or quit, drops superseded
  results, and a failure is debug-log-only with no timeline warning. It first
  runs `cake sessions list --json --session <UUID>` through the bounded
  `childproc.Execute` path, so the response is one row and unrelated sessions
  are never scanned; a missing session is an empty success. An exit 3 for a
  validated UUID means an older
  cake rejected the `--session` flag, so the lookup retries once with the full
  `sessions list --json` streaming listing and remembers that binary for the
  process; never parse cake's stderr to decide. The legacy path streams the
  listing and cancels the helper as soon as it has decoded the target session
  row, so unrelated sessions are not retained or debug-logged. It decodes
  `title`, `title_source`, and `title_state`: a `fallback` title is usable only
  when `first_prompt` is present, and a `generated` or `manual` title is final.
  A startup resume, restored directory, or `/resume` uses one lookup, while a
  picker selection seeds the summary title and `title_state` without another
  invocation; a provisional `fallback` + `generating` seed remains eligible for
  a post-turn lookup. During a
  new session's first turn the lookup starts after the streamed user message is
  observed, so the session and prompt exist, and a prompt preview appears as
  soon as it is readable. Subsequent requests repeat while `title_source` is
  `fallback` and `title_state` is `generating`, including after the turn ends
  under a live serve owner, and stop when `title_source` is not `fallback`,
  `title_state` is not `generating` (unknown future values are final), the
  target changes, the REPL exits, or the lookup fails. A cake without
  `title_state` keeps the bounded legacy poll: it stops on a final title, turn
  end, target change, or the 20-second window covering cake's 15-second
  title-generation timeout. A found session with neither `title` nor
  `title_source` (an older cake) stops the poll. Every request stays cancellable
  and tracked like the single lookup. `-no-session` clears any seeded title,
  persists no title, and skips lookup. The browser shows a session's `title`
  when nonempty and falls back to `first_prompt`.
- **Project trust preflight.** The startup probe is one read-only
  `cake trust --status --json` invocation through `internal/cake`, with the
  configured `-cake-bin`, the same `-cwd` and environment as a live prompt, a
  1 MiB stdout cap, an 8 KiB stderr tail, group cancellation, a 3-second
  `WaitDelay`, and a 10-second context deadline. It never writes a trust record
  and never runs `cake trust`. Decode the diagnostic document's `data.state`,
  `project_root`, `authority[].path`, `authority[].keys`, `changes[]`, and
  `invalid_reason`; ignore unknown fields and a newer `schema_version`. A
  missing or empty `state` is malformed output. `trusted` and `not_required`
  are silent; `untrusted`, `changed`, `invalid`, and any unrecognized state
  append one advisory timeline warning when the probe returns, normally during
  startup before the first prompt. For a startup `-resume` without an explicit
  `-cwd`, the probe is deferred until replay restores the stored directory or a
  serve `ready` frame supplies it (or the first one-shot prompt starts in the
  invocation directory). It names the
  state, deduplicated authority or changes (first-seen order, empty entries
  skipped, distinct changes for one path joined), canonical project root, and
  the `cake trust` command. The warning never gates input, so an immediate
  submission can arrive first. Any probe failure — non-zero exit,
  older cake without the subcommand, malformed JSON, or timeout — is
  debug-log-only and never a timeline item or startup failure. Skip the probe
  when `CAKE_TRUST_PROJECT=1` or `CAKE_PROJECT_CONFIG=off` is set because the
  live prompt does not depend on the project's persistent trust record;
  `trust --status` always inspects the project regardless of those variables.
  Each canonical project root,
  including a linked worktree, has its own record.

## Verification focus

- `just ci` for every change.
- The parser and runner encode cake's stream contract. Verify a change by
  driving the REPL against a real `cake` and, when the stream shape changed,
  exercising the affected commands by hand (`serve --session new --stdio` with
  stdin closed and no prompt, `replay <uuid>`, `sessions list --json`,
  `sessions list --json --session <UUID>`, `trust --status --json`, or an
  external `cake-suggest`).
- There is no fixture harness. When a failure mode needs a fake engine, write a
  temporary script outside the repository and do not commit it. For serve,
  drive a fake engine through tmux: ready validation, three prompts on one
  owner, interrupt without process exit, queued cancellation, rejection with
  and without `prompt_id`, setup failure, mid-turn exit, fallback modes
  (missing `serve`, bad protocol/version, missing feature, bad ready), new
  session retirement and old-UUID resume, `/model` change against the owner's
  options, startup resume, startup context-mismatch falling back to the exit-3
  fork retry, unknown record types/fields, `-no-session`, `-fork`, and exit
  while active. Also confirm a canceled, discarded, or exiting handshake starts
  no one-shot, the fallback one-shot starts only after the owner exits, a
  canceled handshake whose stopped owner lingers refuses the next prompt until
  exit, and an
  older cake whose stderr lacks a known phrase still stays one-shot. For the
  serve MCP frames, drive a fake owner through status frames and explicit
  reconnect: repeated and unchanged failures coalesce, a failed reconnect
  remains visible, recovery clears the warning, one in-flight request rejects
  a second, owner replacement clears pending state and cannot target the old
  server, a reconnect write failure with an active task settles it as a failure
  while an idle write failure only reports the error, a write failure during
  cancellation keeps the canceled warning and also shows the error, unknown
  frame types are ignored, an owner without `mcp_reconnect` sends no request
  and explains external repair and restart, and one-shot stderr still renders.
- Validate serve control frames against Cake's published
  `docs/schemas/cake-serve-1.schema.json` and stream records against the
  vendored `internal/cake/schema/stream-json-1.schema.json` with an out-of-tree
  script. Dispatch on `type` first: control frames use the serve contract and
  are never validated against `$defs/record`; stream records validate as
  `live_record`, `replay_record`, or `record`. Record the result in the
  handoff; validation is a development oracle, not a runtime gate.
- For the trust preflight, confirm startup stays silent on a probe failure,
  warns only for a successful document with an attention state, and a startup
  resume probes once for the adopted `ready` directory when replay did not
  restore it.
- For native compaction, verify success, failure, cancellation, and resume with
  offline streams and confirm no external compactor is invoked. For the
  suggester, confirm each failure class is contained and no request needs a
  model call unless you are explicitly testing a live call.
- For goals, drive a fake cake engine and fake goal-capable `cake-suggest` from
  a temporary script outside the repository: verify the first prompt is not
  slash-parsed, goal mode passes `-goal` and makes one call per successful turn,
  `goal_met:true` stops, no suggestion/failure/malformed/repeated suggestion/
  failed turn/10-turn cap stop, the `[cake-repl-goal]` automatic turn bypasses
  slash parsing and history, the goal/reason/suggestion context is present and
  labelled untrusted, a composer draft holds submission, `/goal stop`, `Ctrl+C`,
  a manual prompt, session/model/profile/helper changes cancel the goal, normal
  ghost suggestions and watch turns are held while a goal is active, an
  eligible normal ghost suggestion starts as soon as the goal ends (including
  after `goal_met`), and restart loses the goal. No real model call is required.
- When a change touches decoding, say in the handoff whether a real-cake round
  trip was run or the coverage is unknown.
- For the targeted session listing, exercise a real cake build that supports
  `--session` and a temporary legacy shim outside the repository (the Cake
  0.4.0 release serves as the real legacy build and rejects the flag):
  `--session` is passed, one row decodes, a missing session yields not-found
  without a warning, an unreadable target yields warning-empty, and an exit 3
  for a validated UUID falls back once to the full listing and stops retrying
  for that process; an invalid UUID does not fall back.

## Common failure modes

- **Retrying an unknown serve outcome.** Never resend a prompt after an owner
  exits mid-turn or reports a fatal error; settle the turn as a failure and pin
  the announced session so the next prompt starts a new owner with `--session
  <id>`. Only a pre-prompt startup or protocol/version/feature failure may fall
  back to one-shot.
- **Falling back early, after cancellation, or by reading stderr.** A fallback
  from an unsupported `ready` or fatal startup `serve_error` starts its one-shot
  only after the owner exits, so it cannot race the session lock. A prompt the
  user canceled, discarded with `Ctrl+N`, or is exiting over while the owner
  starts never runs one-shot. Detect an older cake without `serve` by an owner
  exiting before `ready` with no fatal `serve_error`; never scan cake's stderr
  text for a subcommand phrase.
- **Correlating serve errors only by `prompt_id`.** Cake's rejected-prompt
  validation errors can omit `prompt_id`; match `request_type: "prompt"` or a
  validation code while the prompt is sent and not yet accepted, or a
  rejection leaves the turn stuck.
- **Feeding control frames to the stream decoder.** Dispatch on `type` first;
  `ready`, `idle`, `prompt_accepted`, `queued`, `prompt_cancelled`,
  `serve_error`, `mcp_server_status`, and `mcp_reconnect_result` must never
  decode as `Unknown` or a record parse error.
- **Auto-reconnecting or leaking MCP state.** Never send `mcp_reconnect`
  without an explicit user action and the advertised feature, never send a
  second request while one is in flight, and never carry status, notices, or a
  pending reconnect across an owner replacement. Display only the safe status
  fields, coalesce duplicate failures, and keep healthy or deferred servers
  quiet.
- **Abandoning an active turn on a failed MCP reconnect write.** Stop the
  owner and settle an active turn as a failure carrying the write error, or
  preserve an in-progress cancellation with its warning and the write error;
  never leave the owner marked stopping so exit handling discards the turn.
- **Killing the owner on Ctrl+C.** Send `interrupt`; quit, new session, and
  retarget send `shutdown` and wait for the owner to exit instead of leaving
  two owners competing for one session lock.
- **Rendering compaction diagnostics.** Keep strategy, trigger, cache, and cost
  diagnostics in the debug log and show only the elapsed suffix on the outcome
  row; never render the summary text.
- **Breaking forward compatibility.** Unknown event types must decode to
  `Unknown` and unknown fields must be ignored — do not turn an unrecognized
  `type` into a hard error. A newer cake must never break the stream.
- **Dropping malformed lines silently.** Invalid JSON lines become synthetic
  `ParseError` events; the reader keeps going. Don't abort the stream on one bad
  line, and don't use `bufio.Scanner` (long tool-output lines overflow it).
- **Forking on every exit 3.** Only the exit-3 context-mismatch marker may
  start the one-shot fork retry. A generic input error, a canceled run, a
  strict-drift failure, or `-no-session` must keep the ordinary error and pin.
  The retry itself is a fresh run, so it must never retry again; the resume
  operation key, not the fork source, gates eligibility.
- **Falling back on every targeted lookup exit 3.** Only an exit 3 for a
  validated session UUID may select the full-listing title lookup, and that
  fallback is one retry remembered per binary for the process; an invalid UUID
  keeps its error, and the legacy lookup's exit 3 never falls back again.
- **Treating fork hydration as a resume.** `-fork [<uuid>]` replays the source
  session only to render it. Its `session_meta`, `task_start`, `task_complete`,
  `turn_usage`, and `compaction` records must not set the session pin, run
  mode, model, profile, stored run controls, context measurement, or working
  directory; the first prompt is still `--fork`, and no post-hydration
  suggestion may start because the forked session has no id yet. A bare `-fork`
  resolves its source once, with the read-only listing, and forks that id
  instead of leaving cake to choose a different latest session at prompt time.
- **Mislabeling cancellation.** Cancellation is derived by the shared
  `childproc.Classify` from whether `cmd.Cancel` successfully signaled the
  process (the run's cancel-requested phase) plus signal-terminated process
  status on POSIX, not from `ctx.Err`,
  so a late Ctrl+C cannot relabel a finished run. Preserve that ordering.
- **Making the trust preflight authoritative or fatal.** A probe failure, an
  older cake without `trust`, or malformed output must never block startup or
  prompt submission, and the probe must never write a trust record. Only a
  successful document with an attention state may add a warning.
- **Unbounded memory.** stderr is kept as a bounded tail
  (`childproc.TailBuffer`); tool output is truncated for display and retained
  with the existing per-result
  ceiling. Replay uses the same limits; don't accumulate full streams in memory.
- **Mistaking a successful decode for forward compatibility.** A record type
  cake added last week decodes to `Unknown` by design and fails nothing. A
  passing manual run is not evidence about a newer cake: when a change touches
  decoding, say in the handoff whether a real-cake round trip was run or the
  coverage is unknown.
- **Reading cumulative usage as context.** `task_complete.usage` sums the whole
  task, so its input count grows past any single context window. The status
  context segment reads only the newest complete `turn_usage` record's input
  tokens; never derive it from the completion aggregate.
- **Reintroducing an external compactor or a second writer.** cake-repl must
  not discover, invoke, or configure `cake-compact`; Cake owns compaction inside
  the run. Old cake-repl `[compaction]` settings must be ignored with a clear
  warning, and the REPL must not read session files or decide compaction
  triggers.
- **Duplicating or leaving pending a native compaction row.** A start resolves
  into exactly one outcome row when its end arrives; a committed live
  checkpoint adds no second row under an active start, and a start that is
  interrupted before its end becomes a canceled or incomplete warning.
- **Treating a suggestion as user input.** A suggestion is model output derived
  from session content. Submit it as an ordinary prompt, never through
  `ParseCommand`, or a transcript can execute a slash command. Apply it only
  when the composer is empty and the request/session identity still matches; a
  late result must never overwrite a draft. Goal automatic turns use the same
  rule and keep the marker and untrusted model-generated context.
- **Trusting or extending a goal loop.** `goal_met`/`goal_reason` are model
  judgments and untrusted text, never a deterministic verifier. Never retry a
  goal suggestion beyond the helper's one stale-capture recovery, never execute
  the proposed prompt as a slash command, never submit over a composer draft,
  and never persist or resume goal state across processes.
- **Reading session files for a suggestion.** The suggester owns that read. The
  REPL passes the pinned session id and consumes one document; it never opens
  the session file or reconstructs the transcript from the timeline.

## Related docs

- [`../../ARCHITECTURE.md`](../../ARCHITECTURE.md) — system boundary and invariants.
- [`session-and-security.md`](session-and-security.md) — run-mode + secrets.
- [`cli-and-user-output.md`](cli-and-user-output.md) — how events render.
