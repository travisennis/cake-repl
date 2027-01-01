# Architecture

`cake-repl` is a single-binary Go terminal REPL (Bubble Tea TUI) that drives the
external [`cake`](https://github.com/travisennis/cake) CLI as an engine. It
keeps one long-lived `cake serve --session new|<uuid> --stdio` owner per
conversation, reading serve control frames and the same task-scoped stream-json
records a one-shot run emits. When `serve` is unavailable or unsupported for
the run (`-no-session`, an initial `--fork`, an older cake, an unsupported
`ready` protocol/version or missing feature), each submitted prompt spawns one
`cake --output-format stream-json` subprocess and renders its NDJSON event
stream live instead. Assistant `message_delta` records accumulate in a reusable
byte buffer and update one in-progress timeline item, materializing and
re-rendering it at most once per Update; the completed `message` replaces it
and remains authoritative. A `message_aborted` record removes a partial item
when cake retries or discards the response that produced it. When startup receives `-resume <uuid>` or
`-fork [<uuid>]`, a read-only replay stream hydrates the local timeline before
the first prompt; the fork form hydrates the source session for display only and
never adopts or pins it. A bare `-resume` opens a picker of this directory's
sessions instead, and hydrates nothing until one is chosen; a bare `-fork`
resolves this directory's newest session with the read-only listing and forks
that exact id. Cake compacts context inside each run; cake-repl renders that
native compaction lifecycle and checkpoint markers, and a completed turn may
ask the external `cake-suggest` binary for the next prompt and show it as ghost
text in the composer. `/goal <prompt>` runs an explicit bounded goal loop:
`cake-repl` submits the prompt once, asks `cake-suggest -goal <prompt>` after
each successful turn, and automatically continues only until the model reports
completion or another stop condition fires.

## System boundary: cake is an external process

The only contract with cake is its **command-line interface and its stream-json
NDJSON output**. cake-repl must never:

- link to cake internals or import cake source,
- read or write cake's session files,
- parse cake's human-readable text output, or
- duplicate cake's agent loop.

It communicates only through:

- `cake --output-format stream-json` (NDJSON records on stdout, one-shot and
  fallback path),
- `cake <shared flags> serve --session new|<uuid> --stdio` (long-lived
  conversation owner: NDJSON serve control frames plus task-scoped stream-json
  records, with `prompt`, `interrupt`, `mcp_reconnect`, and `shutdown` client
  frames),
- `cake --output-format stream-json replay <uuid>` for read-only transcript
  hydration of a resume target or a fork source,
- `cake sessions list --json` for read-only session listing (versioned JSON
  envelope, including the optional session display title), and `cake sessions
  list --json --session <UUID>` for the active session's title lookup, with a
  full-listing fallback for older cake builds,
- `cake trust --status --json` for the read-only startup project-trust check
  (versioned diagnostic document),
- `--resume <uuid>` session selection, with initial `--fork [<uuid>]` support and
  a bare `--resume` selecting the session interactively at startup, while a
  bare `--fork` resolves its source with `cake sessions list --json`,
- `--no-session`, `--model` / `--profile` pass-through flags,
- `--add-dir <dir>` read-only sandbox directories (repeatable),
- `--toolbox <dir>` user-defined tool directories (repeatable),
- `--sandbox <policy>` (default `workspace-write-interactive`, not cake's
  `workspace-write`), `--tools <names>` / `--no-tools`,
- `--no-skills` / `--skills <names>`, and `--system-prompt <path>`,
- `--` to terminate flag parsing before the prompt argument.

The `--fork` path is also the one-shot fallback when a resumed run is refused
by cake's exit-3 context-mismatch preflight, so the conversation continues
under a new session id instead of stopping at the error.

One non-cake executable is part of the boundary: the opt-in prompt suggester
`cake-suggest suggest -json … [-goal <goal>] -- <session-id>`. It is read-only
and returns one suggestion document (with optional `goal_met`/`goal_reason` in
goal mode); the REPL never reads a session file and never parses the
suggester's human output. It starts after a completed turn, once native
compaction inside that turn has finished before `task_complete`. cake-repl does
not run or discover `cake-compact`; compaction is Cake's in-run responsibility.

`Ctrl+N` also runs the system `git` binary directly through
`internal/childproc` for its local worktree preflight and
`git switch --no-overwrite-ignore master`. It never asks cake to run git,
never fetches or resets, and never reads session files.

This boundary is the project's reason to exist. Changes that cross it are out of
scope unless the cake contract itself has changed. See
[`docs/guardrails/cake-integration-and-stream-json.md`](docs/guardrails/cake-integration-and-stream-json.md).

## Module map

```
cmd/cake-repl/main.go    Entry point: flag parsing, validation, Bubble Tea program startup.
cmd/cake-repl/appearance.go  `-theme` startup resolution, runtime tmux/`COLORFGBG` fallbacks, and native-query eligibility.
cmd/cake-repl/background_*.go  Platform startup terminal-background probe (OSC 11 query, termios, nonblocking read).
cmd/cake-repl/init.go    `init` command: writes the commented default XDG config file.
cmd/cake-repl/suspend.go Terminal release/restore around an external SIGTSTP and SIGCONT resume notification (POSIX).
internal/config/         TOML config-file loading and the default-config template for REPL startup defaults.
internal/childproc/      POSIX session boundary, shared child outcome classification and output buffers, and process-level shutdown registry.
internal/cake/           cake-as-engine: subprocess lifecycle + stream-json decoding.
  events.go              Typed live and replay event structs and the Event interface (the wire schema).
  parser.go              Forward-compatible one-pass JSON scanning, ParseLine dispatch, and the reusable NDJSON line reader.
  schema/stream-json-1.schema.json  Vendored Cake stream-json/1 schema (development oracle).
  schema/ORIGIN.json     Source, tag, commit, path, and SHA-256 provenance for the vendored schema.
  runner.go              Start/Replay: subprocess lifecycle, group cancellation, stderr tail, ParseError events.
  serve.go               Serve protocol: control frames, ParseServeLine type dispatch, Serve process client (prompt/interrupt/shutdown).
  trust.go               ReadTrustStatus: bounded read-only project trust-status client and envelope decoding.
  process_unix.go        Process-group signals and POSIX suspend hooks.
  process_windows.go     Windows process fallbacks.
  registry.go            Live/replay run registry for suspend coordination.
internal/suggest/        External prompt suggester: one documented subprocess and its result document.
  suggest.go             Args, Suggest: bounded subprocess lifecycle + document decoding.
internal/watch/          Generic path-watch tracker for opt-in automatic turns.
  watch.go               Source paths, first-scan baseline, new-file events, prompt expansion.
internal/programstatus/  OSC 7501 record formatting and ordered, TTY-gated emission.
  programstatus.go       Record syntax, message normalization, base64, cursor-neutral writes.
internal/app/            Bubble Tea state machine (the REPL itself).
  model.go               Model struct, layout, viewport wiring.
  composer.go            Composer scroll window: wrapped-row measurement, cursor follow, and crop.
  timeline.go            Timeline owner: items, cached rendered rows and flat lines, cap trim, invalidate, scroll window, dirty state.
  update.go              Event/key/command handling (the Update loop).
  session.go             sessionState: pure run-mode state machine.
  serve.go               Session owner lifecycle: handshake validation, prompt correlation, interrupt, fallback, retirement.
  mcp.go                 Owner-scoped MCP server status warnings, coalescing, and explicit reconnect action.
  native_compaction.go   Native in-run compaction lifecycle and estimate rendering.
  commands.go            Slash-command parsing + HelpText.
  completion.go          Tab completion for slash commands.
  keys.go                Key bindings.
  history.go             In-memory prompt history.
  sessions.go            /sessions browser state, rows, and layout.
  title.go               Active-session title lookup, first-turn polling, and selection.
  trust.go               Startup project-trust probe result and advisory warning.
  git.go                 Ctrl+N Git worktree preflight, modal branch prompt, and local master switch.
  theme.go               Theme selection state, `/theme` resolution, native background query, light/dark notifications, and appearance invalidation.
  suggestion.go          Prompt suggestion request lifecycle, result validation, ghost text, and warning budget.
  goal.go                Explicit bounded goal loop: `/goal` state, automatic turns, completion checks, stop rules, and status.
  watch.go               Path-watch tick, coalescing queue, and automatic-turn start.
  view.go                Top-level View composition.
internal/ui/             Pure rendering: timeline, status line, tool blocks, theme.
internal/version/        Binary version plus embedded revision and commit time.
```

Dependency direction is one-way: `app` depends on `cake`, `suggest`, `watch`,
`childproc`, `programstatus`, and `ui`; `cake`, `suggest`, `watch`,
`programstatus`, and `ui` depend on neither `app` nor each other. `cake` and
`suggest` also use the leaf `internal/childproc` package for the shared session
boundary, process outcome classification, and bounded stdout/stderr buffers.
`watch` is a pure filesystem tracker and `programstatus` is a pure formatter and
best-effort stdout emitter. Keep it that way.

## Architectural invariants

- **Engine isolation.** All cake interaction lives in `internal/cake`. `app`
  consumes typed events, `cake.Run`, and `cake.Serve`; it never shells out to
  cake directly.
- **Session owner lifecycle.** One long-lived `cake ... serve --session
  new|<uuid> --stdio` process is the conversation owner. Its `ready` frame must
  name protocol `cake-serve`, version 1, a non-empty `session_id`, and a
  `features` array containing `prompt_cancelled`; `resumed` and the session id
  must match the request, and `cwd` must canonically match the working
  directory (after a startup resume's stored-directory restore, when allowed).
  A protocol, version, or missing-feature mismatch falls back to one-shot and
  disables serve for the process; a ready identity or cwd mismatch fails the
  turn and retires the owner without sending the prompt. The ready session id
  announces the session and is pinned when the turn ends. Each turn sends one
  `prompt` frame with a per-owner `pN` id; `prompt_accepted`, `queued`,
  `prompt_cancelled`, `serve_error`, `task_start.prompt_id`, and
  `task_complete` correlate to it, including validation errors that omit
  `prompt_id` before acceptance; `task_start` and `task_complete` must name
  the announced session id. The records between `task_start` and
  `task_complete` are the ordinary stream-json records; `idle` closes the turn
  with its terminal outcome (`success`, `error`, or `interrupted`). `Ctrl+C`
  sends an `interrupt` frame and keeps the owner usable. Quit, `/new`, `Ctrl+N`
  after its branch check or question resolves (including an ineligible check;
  `Esc` leaves the owner running), a different `/resume` target, and a
  `/model` or `/profile` change retire the owner with a `shutdown` frame, close
  stdin, and fall back to cancel/kill after a short deadline; the admission
  gate refuses prompts and retargets while an owner is stopping, including a
  canceled handshake whose owner is being stopped. An owner that exits
  mid-turn settles the turn as a failure and is never retried automatically,
  except that an interrupted `task_complete` that already settled the task as
  canceled keeps that outcome; a fatal error or startup failure before the
  prompt is sent follows the one-shot fallback. The owner is
  registered with the process registry and suspend coordination, and its raw
  stdout lines go only to the debug log. Owner-scoped `mcp_server_status` and
  `mcp_reconnect_result` frames publish only safe server, state, reason, and
  optional hint fields: healthy and deferred servers stay quiet, unavailable
  servers coalesce into one warning per server, and notices clear on recovery
  or owner retirement. `mcp_reconnect` is sent only by an explicit user action
  to a current ready owner that advertises it, at most one request at a time,
  and never pauses a turn or replays work.
- **Forward-compatible decoding.** Unknown event types decode to `Unknown` and
  unknown fields are ignored, so a newer cake never breaks the stream. Malformed
  lines surface as synthetic `ParseError` events; the stream keeps flowing. The
  vendored `internal/cake/schema/stream-json-1.schema.json` is a development
  oracle, not a runtime gate; dispatch on `type` first because serve control
  frames follow the separate `cake-serve/1` contract and must not be validated
  as stream records.
- **Replay stays read-only.** Startup `-resume <uuid>` or `-fork [<uuid>]`
  hydrates the timeline from cake's supported replay stream before accepting a
  new prompt. Replay runs in a separate hydration state, so it does not appear
  as a live task; failures warn and preserve the explicit `--resume <uuid>`
  next-run pin or the pending fork. Unless `-cwd` was explicit, a resumed
  replay's `session_meta.working_directory` replaces the invocation directory
  before the first prompt, and the startup trust probe waits for that choice.
  Fork-source hydration is display-only: it must not adopt the source id, task
  id, model, profile, stored run controls, or context measurement, must not
  replace the working directory, and must not pin the source session, so the
  first prompt remains the fresh `--fork` invocation the flag asked for. The
  pending fork fields are consumed when that first fresh turn starts and are
  cleared by `/new`, `Ctrl+N`, or a changed `/resume` target; only fresh runs
  receive them. A bare `-resume` never reaches this path: it opens the session
  picker, which runs only the read-only session listing, so no replay runs
  before the first prompt. A session containing a context checkpoint renders
  one `compaction` marker at the record's physical position and never expands
  the checkpoint's retained tail into duplicate timeline items.
- **Session listing is read-only.** `cake sessions list --json` is invoked only
  from `internal/cake`, with the same working directory as a live prompt, to list
  that directory's sessions. The active session's title lookup uses the
  targeted `--session <UUID>` form so it reads one session file instead of
  scanning the directory; it decodes the same envelope, treats a missing or
  uninspectable row as absent, and falls back once to the full streaming listing
  when an older cake exits 3 for a validated UUID (remembered per binary for the
  process, never decided by parsing stderr). It is informational (list, select,
  and read a session's display title, never mutate), decodes forward-compatibly
  — a missing `title` from an older cake leaves the working-directory fallback —
  and degrades to an empty or warning state on any failure rather than a fatal
  error. It is also a model-owned, cancellable operation: closing or replacing
  the browser, replacing or clearing the active-session title target, and
  quitting cancel the in-flight request, a superseded result is dropped by
  request identity, and `ListSessions` bounds its teardown with `WaitDelay` so
  a stuck helper cannot hang the REPL. The browser opens from `/sessions` and
  from the startup picker a bare `-resume` requests, which lists through this
  same operation, shows `title` when nonempty (otherwise `first_prompt`), and
  pins the chosen session through the `/resume <uuid>` transition, seeding the
  selected summary's known title and `title_state` without another listing. A
  seeded provisional `fallback` title with `title_state: generating` remains
  eligible for a post-turn lookup; `-no-session` clears any seeded title and
  skips lookup. The active session's
  title is refreshed when a resume target is selected or its stored directory
  is restored. The targeted title lookup uses the bounded `childproc.Execute`
  path for its one-row response; the legacy fallback streams the listing and
  cancels it once the target session row is found, without retaining or
  debug-logging unrelated sessions. During a new session's first turn the lookup
  starts after the streamed user message is observed, so a fallback prompt
  preview appears as soon as the prompt is saved and keeps refreshing while
  `title_source` is `fallback` and `title_state` is `generating`, including after
  a short turn under a live serve owner. It stops when the title is `generated`
  or `manual` or `title_state` is not `generating` (unknown future values are
  final), on a target change, a lookup failure, or exit; a cake without
  `title_state` keeps the bounded 20-second legacy poll covering cake's
  15-second title-generation timeout. Every request is model-owned and
  cancellable, superseded results are dropped by request identity, and title
  lookup failures are debug-log-only and never add timeline warnings.
- **Project trust preflight is read-only and advisory.** At startup, one
  `cake trust --status --json` call reads cake's versioned diagnostic document
  for the configured working directory, deferred for a startup resume until
  replay, a serve `ready` frame, or the first one-shot prompt settles the
  directory. When the result arrives, an
  `untrusted`, `changed`, `invalid`, or unrecognized state appends one warning
  naming the authority-bearing files (or changes), canonical project root, and
  the `cake trust` command; duplicate authority paths/keys and changed
  paths/change labels are collapsed in first-seen order. `trusted` and
  `not_required` are silent. The probe
  never writes a trust record and never blocks input, so it normally warns
  before the first prompt but an immediate submission can arrive first. Any
  probe failure is debug-log-only, so an older cake, a non-zero exit, malformed
  output, or a timeout cannot break startup. It is skipped when
  `CAKE_TRUST_PROJECT=1` or `CAKE_PROJECT_CONFIG=off` makes live prompts
  independent of the project's persistent trust record.
- **Timeline state has one owner.** `internal/app/timeline.go` owns the
  structured items, their cached rendered rows, the render width, and the dirty
  flag. Append, insert, remove, trim, rerender, invalidate, and clear are the
  only mutations, so the rows and items cannot drift apart: once a width is
  known, `len(rendered) == len(items)`. Width changes and resolved appearance
  changes rebuild every cached row through the timeline-owned invalidation
  path; `/clear` and a new session drop both slices; a global tool-output mode
  change re-renders only tool rows. Timeline also owns the flattened line
  cache, the viewport scroll offset, and follow-bottom state; the viewport is
  a separate renderer that receives only an owned copy of the visible window,
  including on height/width changes. `PgUp`/`PgDn` and vertical wheel scrolling
  move that owner offset, while a shift-wheel still falls back to the
  viewport. Rendering itself stays in side-effect-free `internal/ui`, which
  takes data in and returns strings.
- **Composer scrolling is app-owned.** `internal/app/composer.go` keeps the
  textarea tall enough to render every display row and crops the visible window
  itself, so the wheel moves the composer window without moving the text cursor.
  Display rows are counted directly from the draft with the textarea's grapheme
  word-wrap rules, and the cursor's display row comes from its current line
  info; the visible model is untouched. The textarea's own viewport stays at the
  top because the app sizes it beyond the wrapped content, so its reposition
  step returns to the top; the app crops the visible window and moves its own
  offset. Any text or cursor change re-reveals the cursor. Wheel hit-testing is
  alternate-screen only because the inline frame has no fixed screen origin.
- **Pending tool calls hold stable blocks.** `pendingCalls` maps a cake call id
  to the `*ui.ToolBlock`, not a timeline index. Trimming, insertion, removal,
  and cap eviction move the item slice; they cannot retarget a late function
  output. A call whose block leaves the timeline is dropped, so its late output
  appends a standalone block.
- **Sanitize at the render boundary.** `ui.RenderItem` and `ui.StatusLine`
  strip terminal control sequences from stream content before styling it, so
  no timeline item kind can write escapes to the terminal and width math stays
  honest. Assistant markdown is scrubbed twice on purpose: glamour unescapes
  HTML character references while rendering (`&#7;`, `&#27;[2J`), so the
  decoded output is scrubbed again before it leaves the boundary — Ascii keeps
  no sequences, and a color profile keeps only the reviewed, rendition-only SGR
  that carries the theme's styling. Empty or whitespace-only input and the
  plain-text fallback used when the Markdown renderer is unavailable or errors
  are sanitized as well. GFM table blocks are rendered in `internal/ui` from
  the goldmark table AST with the same theme styles and then pass through the
  same scrub and hyperlink steps as glamour output. After that scrub,
  `ui.RenderMarkdown` adds generated OSC 8 hyperlinks around complete
  standalone visible `http(s)` URLs, one per
  wrapped line segment, so a URL glamour hard-wraps across a plain or
  blockquote continuation remains openable; fragments of longer tokens or link
  labels stay plain, trailing prose punctuation stays outside the link, the
  link text is always the URL's own rendered characters, and stream content
  still cannot supply an escape. Sanitization works on a copy; `internal/app`
  and the debug log keep the raw bytes.
- **Session state is a pure state machine.** `sessionState` (in `session.go`)
  decides the next run mode with no I/O, which is what makes the
  hijack-prevention behavior testable. Once a run announces a session id it
  pins future prompts to `--resume <session-id>`, whether the run succeeded,
  failed, was canceled, or ended before a completion record. No-session-ID
  completion leaves the current mode unchanged; the REPL has no latest-session
  fallback. Two field invariants are encoded rather than only documented: a
  `RunResume` target always carries a non-empty `ResumeID` while `RunFresh`
  carries none, and a non-empty `AnnouncedID` always equals `SessionID`. Replay
  hydration may name `SessionID` alone, which is display identity without pin
  eligibility. A fresh run also keeps its creation controls so a follow-up
  turn can replay them when the engine does not report a stored `run_config`.
  Replay records whether `run_config` was present and whether a stored profile
  is a known empty selection. See
  [`docs/guardrails/session-and-security.md`](docs/guardrails/session-and-security.md).
- **Lifecycle state is typed and generation-scoped.** The model owns one
  private state per operation (run, replay, suggestion, goal evaluation,
  browser, exit). Run, replay, suggestion, goal evaluation, and listing requests
  move through only idle, in-flight, and draining phases; success, no-op,
  failure, and cancellation are completion outcomes, and ghost text is
  presentation. The
  browser has one presentation phase (closed, loading, ready, empty, error) that
  derives whether the overlay is open, whether a row is selectable, and which
  body renders, while its listing request keeps the same identity and drain
  tracking. Run, replay, suggestion, and serve requests carry the session
  generation of the target they started for; `/new`, Ctrl+N, and a `/resume`
  or browser pick that changes the target advance it. Session listing and Git
  helpers carry their own request sequences instead (the Git helpers also
  snapshot the working directory). A generation mismatch suppresses late
  events and results but never skips settling the request, so a resource-busy
  drain keeps prompt submission and session retargeting closed until the child
  is reaped. Run and replay are resource-busy; a canceled replay stays so until
  reaped, while suggestion and session-listing drains never gate. One
  admission source and one presentation derivation serve submit, slash
  commands, Ctrl+C, the title, status line, and composer. See
  [`docs/guardrails/session-and-security.md`](docs/guardrails/session-and-security.md).
- **Config is loaded at startup and refreshed once for a restored cwd.**
  Config files set stable REPL defaults before the TUI starts, using hardcoded
  defaults < XDG config < project-local config < CLI flags. The automatic
  project-local `.cake-repl.toml` is read from the startup working directory
  (`-cwd`, or the launch directory when omitted). The automatic project-local
  layer cannot set `cake-bin`: that key is ignored with a startup
  warning, so executable selection comes only from XDG config, explicit
  `-config`, or `-cake-bin`. Session-specific values stay outside the persisted
  config shape. A fresh prompt passes the resolved defaults to cake. Once the
  target is a resume, only explicitly set run controls are passed; cake restores
  `session_meta.run_config` and the stored working directory, so config-derived
  model/profile and the hardcoded sandbox default do not override the session.
  If a session created in this process has no reported `run_config`, its
  creation controls are replayed on a follow-up turn; that keeps an older cake
  binary on the same sandbox and profile. `cake-repl init` writes the XDG
  config file exclusively from the commented template and never overwrites an
  existing file. `config.DefaultPaths` uses only an absolute `XDG_CONFIG_HOME`,
  falling back to an absolute home directory's `.config`; the XDG layer is
  absent when neither is available, and an explicit empty `-config` is
  rejected. A startup resume that restores the working directory reloads and
  validates that directory's safe `.cake-repl.toml` helper opt-outs before
  suggestions or automatic watch turns can start; a load or validation failure
  disables both helpers, clears queued watch events, and adds one warning. Old
  cake-repl `[compaction]` settings are ignored with a startup warning pointing
  to Cake's settings. A relative `CAKE_DATA_DIR` is frozen
  against the startup run directory before replay, so both children use one
  store. The `theme`/`-theme` choice resolves before the TUI starts to an
  explicit light, dark, or neutral appearance plus an optional queried
  background RGB; startup terminal probing stays in `cmd/cake-repl`, and
  `internal/ui` renders purely from that state. At runtime
  `/theme [auto|light|dark]` changes the selected mode in `internal/app`
  without restarting the session. Forced modes stay pinned and send no
  background or mode query, but their `View` carries the palette's terminal
  background and foreground (`ui.Theme.TerminalBackground` and
  `TerminalForeground`), which Bubble Tea applies as OSC 11/10 and resets on
  exit and suspend (then re-applies on resume from the last `View`);
  `Model.themeForced` tracks that state. `auto` re-resolves on `/theme auto`
  and resume (`SIGCONT`), with no periodic polling and no focus-regain trigger,
  and focus reporting stays off. When eligible outside tmux with a non-ASCII
  profile, a runtime refresh sends Bubble Tea v2's `RequestBackgroundColor`
  command and consumes `BackgroundColorMsg` from Bubble Tea's input handling
  without releasing the terminal or opening `/dev/tty`; requests are tagged
  with mode and sequence so stale replies cannot override a newer selection,
  the RGB is converted and validated for the weighted-luma threshold and
  TrueColor surface, and no reply leaves the current appearance unchanged.
  Leaving a forced mode for `auto` sends a raw OSC 111/110 reset ahead of the
  `RequestBackgroundColor` query (Bubble Tea flushes command output before the
  renderer frame) and marks the request in `Model.themeAutoAfterForced`; if it
  times out, the non-query resolver supplies the appearance instead of leaving
  the forced palette on a reset terminal. A 2031 report or resume that arrives
  while an `auto` query is pending sets `Model.themeRefreshQueued` and starts
  one follow-up refresh when the in-flight query resolves or times out, rather
  than cancelling and restarting the query. When `auto` is selected on an
  eligible terminal, `internal/app` sends one DECRQM request for DEC mode 2031.
  A recognized mode enables mode 2031 and sends the `CSI ? 996 n` report
  request; Bubble Tea's input decoder consumes `CSI ? 997 ; 1 n` and
  `CSI ? 997 ; 2 n` as ultraviolet events that only trigger a fresh
  `RequestBackgroundColor` command, never as a palette choice or rendered
  text. Unrecognized, permanently reset, or unanswered probes leave the
  existing paths with no polling, and reports never enter input, the timeline,
  or SGR. The owned mode is cleared after `ReleaseTerminal` and before the
  process stops, and after the program exits; it is restored on an `auto`
  resume without adding a second background query, and its ownership is
  shared through `TerminalNotifications`. tmux, `COLORFGBG`,
  probe-suppressed, and no-color paths resolve immediately. `ui.NewTheme`
  exposes the light/dark terminal canvas colors and, for the TrueColor user
  surface, derives from the queried RGB only when it matches the resolved
  appearance and the derived color keeps that luma classification, otherwise
  using the palette's light/dark surface. A changed
  appearance rebuilds
  `Model.theme`, textarea styles, the Markdown cache key, and every cached
  timeline row through the timeline invalidation path, preserving the composer
  and viewport. `-no-color` remains neutral and styling-free.
- **Program status is model-owned and out-of-band.** The model owns the current
  OSC 7501 state and a monotonic sequence, including the `blocked:kind=question`
  record while the branch-switch confirmation is open; `internal/programstatus`
  owns record syntax, `msg` normalization, base64 encoding, the stdout TTY gate,
  and best-effort ordered writes. Reports are cursor-neutral, never enter the
  timeline, status line, session records, stream-json, or redirected output,
  and the emitter's sequence check drops a stale transition so an older write
  cannot replace a newer state. After `SIGCONT`, the model bumps the sequence
  and re-emits the unchanged current state, including a blocked question's
  `msg`, so a status lost at the shell prompt is recovered. The terminal title
  remains a separate surface.
- **One mutating cake run at a time.** Submitting while a task runs is rejected;
  the model tracks at most one live session owner (or one one-shot `*cake.Run`
  when serve is not used) and one active turn at a time. The read-only
  project-trust probe and session listing are separate bounded diagnostics;
  neither mutates a session or reads session files. Native compaction runs
  inside that single cake process, so there is no second writer or separate
  compaction gate.
- **`Ctrl+N` Git branch preflight is app-owned and local-only.** Before
  resetting, `Ctrl+N` inspects the active working directory's worktree through
  `internal/app/git.go` and `childproc.Execute` under bounded contexts; it
  never goes through cake or reads session files. Only a clean non-`master`
  worktree (detached HEAD included) with a local `master` and no in-progress
  operation opens a modal status-line question; other results fall through to
  the ordinary reset. The prompt, cancellation, and switch are model-owned:
  `Ctrl+N` remains cancellable while checking, the modal swallows other keys
  and paste, and an accepted switch stops active run, serve, or replay work,
  waits for those children to exit, re-checks eligibility, and runs a local
  `git switch --no-overwrite-ignore master` (refusing instead of replacing an
  ignored file). An in-flight suggestion that finishes while Git is pending is
  not shown, and canceling the check with `Esc` resumes held pending work.
  Failure or a failed re-check keeps the current session and shows the error;
  the Git helpers register with the process registry for unobserved-exit
  teardown.
- **Prompt suggestions are opt-in, post-turn, and never gate input.** After a
  completed turn that pins a session, one model-owned `cake-suggest` request may
  run through `internal/suggest`; native compaction for that turn has already
  finished before `task_complete`. It is read-only, bounded by a context
  timeout, and canceled by any composer use, a new session, a retarget, or
  quit. It does not start while a goal is active or while a goal evaluation
  request is draining; when a goal ends after a completed turn, one normal
  request starts immediately if eligible. While it is in flight, the status
  line appends its whole-second age as a background indicator (`suggesting 3s`),
  refreshed from the spinner tick;
  the composer state and hint stay unchanged because the request never gates
  input. Its model/profile resolve from `[suggestions]` first and then the
  effective turn selection (an explicit `/model`/`/profile`, or the replayed
  session value on resume); reasoning effort comes from `[suggestions]` when
  set. A replayed `run_config` with no profile is a known empty selection, not
  a fallback to config. A replay whose working directory is unavailable is
  marked warned, so hydration cannot start an automatic suggestion in the
  launch project. A result is applied only while the request identity, session
  pin, idle state, and empty composer still match and no Git check, question,
  or switch is pending. It appears as dim
  placeholder ghost text rather than editable input. `Ctrl+S` inserts the ghost
  into the composer; a second `Ctrl+S` submits it as an ordinary prompt with
  slash-command parsing bypassed while the composer value is exactly unchanged
  (including whitespace), so model output cannot execute a command. Slash
  commands other than `/new`, `/resume`, `/sessions`, and `/exit` preserve a
  shown ghost; tab completion, prompt submission, a new
  session, a retarget, and quit discard it. `-no-session` disables the feature,
  and the untrusted project-local config layer can only disable it.
- **Goals are explicit, bounded, model-judged, and in-memory.** `/goal <prompt>`
  accepts one trimmed prompt up to 4 KiB, starts it once as the initial turn
  without slash parsing, and reuses it as the completion condition; no config
  section or named goal list exists. After each successful goal turn, one
  model-owned `cake-suggest -goal <prompt>` request evaluates completion and
  proposes the next prompt in one read-only model call. The loop continues only
  when every check passes: a turn succeeds, a pinned session exists, the helper
  returns valid required `goal_met`/`goal_reason` fields, `goal_met` is false, a
  non-repeating suggestion exists, and the 10-turn cap (including the first
  prompt) is not reached. Automatic turns use the existing empty-composer/idle
  automatic-turn path with record=false, bypass slash parsing and prompt
  history, and start with `[cake-repl-goal]`; the prompt carries the goal, the
  latest model-generated `goal_reason`, and the suggested prompt, labelling the
  model-generated fields untrusted. Live rendering uses one `KindGoal` row and
  replay recognizes the marker. A manual prompt, `/goal stop`, `Ctrl+C`, a
  session/model/profile/helper-config change, or quitting cancels the goal and
  the goal evaluation child; a non-empty composer holds automatic submission
  rather than interrupting evaluation. Normal ghost suggestions are suspended
  while a goal is active and start immediately when the goal ends if eligible;
  queued path watches wait while a goal is active. Goal state never crosses
  process restart and is never resumed automatically.
- **Compaction is Cake-owned, in-run, and in place.** Cake's `[compaction]`
  settings drive adaptive compaction inside the cake process; cake-repl never
  discovers or runs `cake-compact`, has no compaction settings, and never reads
  session files. Old `[compaction]` settings in cake-repl config are ignored
  with a startup warning pointing to Cake's settings; explicit Cake
  `[compaction] enabled = false` prevents new checkpoints while existing
  checkpoints remain restorable. The REPL renders the native lifecycle from
  the stream: one start row, at most one checkpoint marker, and one outcome or
  marker after the end; replay keeps the checkpoint as the single marker and
  estimate seed. Estimated token counts in the start notice, marker, and
  status context carry a `~` prefix. A live committed checkpoint or end seeds
  the estimated status context. A live committed, skipped, or failed end
  appends its elapsed wall time when reported (`compaction_end.elapsed_ms`, or
  `summary_time_ms` for a bare checkpoint); trigger, cause, strategy and
  fallback, summary target and estimate, summary usage counters, elapsed time,
  and failure class stay in the debug log, and the summary text is never
  rendered. A start interrupted by run end becomes a canceled or incomplete
  warning. Native compaction runs inside the active task, so progress, input
  gating, and cancellation stay tied to the task through `task_complete`.
- **Path watches are generic, trusted, and non-consuming.** An opt-in
  `[watch]` table maps one or more directory sources to prompt templates. On a
  poll tick, `internal/watch` lists matching entries and emits one coalesced
  event for new or changed names; it never reads file contents, moves files,
  or advances another tool's cursor. The first scan of a source that becomes
  active records existing entries as seen; a source whose path contains
  `{session_id}` stays inactive until the session id exists. The app queues at
  most 32 source events, starts one automatic turn only while idle and the
  composer is empty, and never interrupts a running turn. A queued event waits
  through a user turn, and a queued watch event suppresses starting a new
  prompt suggestion, so user input wins. A queued watch event also waits while
  a goal is active. `/new`, `Ctrl+N`, a changed `/resume`
  target, or disabling watches clears the queue; re-selecting the
  already-current `/resume` target leaves it intact. The automatic prompt
  carries the reserved `[cake-repl-watch]` marker and an untrusted-data suffix;
  live rendering uses one `KindWatch` provenance row rather than a user row,
  and replay recognizes the marker so resumed history does not present the
  automatic prompt as a user message. The feature has no subagent schema or
  cursor coupling: the subagent inbox is one configured source, and its report
  hook or tool owns delivery. Only XDG
  config or an explicit `-config` may define sources or enable/tune the
  feature; the automatic project-local layer may only disable it. The watcher
  runs no subprocess and scans directories in the update loop.
- **Child processes are detached from the REPL terminal.** On POSIX, every live
  prompt or session owner, replay, session listing, project-trust probe,
  prompt suggestion or goal evaluation, and `Ctrl+N` Git check or switch helper
  starts in its own session with
  `SysProcAttr{Setsid: true}` (one helper in `internal/childproc`), so the child
  has no controlling terminal and `/dev/tty` fails with `ENXIO`. Windows is a
  no-op and claims no equivalent boundary. Start failure is fail-closed, and
  tools that need a terminal now fail rather than prompt over the REPL.
- **Graceful cancellation.** Cancel sends SIGTERM to the child leader. A
  REPL-owned timer fires at the grace deadline and sends SIGKILL to the detached
  process group unless `cmd.Wait` has already reaped it; `cmd.WaitDelay` is one
  second later as a redundant PID-only fallback. A serve owner's retirement
  first writes `shutdown` and closes stdin, then cancels through the same path
  after three seconds. The run's process lifecycle is one typed phase
  (`starting`, `running`, `cancel-requested`, `reaped`), advanced atomically by
  the start, cancellation callback, and `Wait` goroutine; the shared
  `childproc.Command` owns the grace timer that sends SIGKILL to the detached
  process group if cancellation's SIGTERM has not been reaped and stops it on
  reap, with `cmd.WaitDelay` as the later PID-only fallback. Reaping is
  terminal, so a later stop, continue, or group signal is a no-op. Cancellation
  is classified from whether `cmd.Cancel` successfully signaled the process
  and, on POSIX, whether the process was signal-terminated—not from `ctx.Err`—so
  a late Ctrl+C cannot relabel a finished run.
- **Unobserved-exit teardown.** `Run.Done` and `Serve.Done` close when the child
  is reaped, independently of whether its result was delivered. `main` owns a
  process-level `childproc.Registry` and the app registers every child operation
  in it, so `Model.CancelRunning` and the panic path both cancel and wait on the
  same reaping signals under one deadline. A panic in `Update` or `View` returns
  no model, but `main` still shuts the registry down before exiting; a missed
  deadline is reported and exits non-zero.
- **The terminal is handed back before the process stops.** A catchable external
  SIGTSTP is handled in `cmd/cake-repl`: under the suspend gate, the terminal is
  released, each tracked live, session-owner, or replay engine group is stopped
  with SIGSTOP, and the REPL's own group is stopped; a run that registers during
  the stop is paused as it registers. After SIGCONT the engine groups are
  continued, the terminal is re-acquired through Bubble Tea's `RestoreTerminal`,
  which re-applies the last `View`'s alt screen, mouse reporting, cursor, title,
  bracketed paste, and keyboard enhancements, and the same signal notifies the
  model so an `auto` appearance re-resolves the background on resume. An owned
  DEC mode 2031 subscription is cleared after the terminal is released and
  before the process group stops, and restored on resume; it is also cleared
  after `Program.Run` returns when still owned. Runtime auto appearance queries
  use Bubble Tea's native background request and never release the terminal.
  The read-only listing and project-trust probe are not tracked. Nothing else
  in the model changes, so the conversation survives, and the engine is paused
  rather than killed. Inline mode parks the suspension on the alternate screen.
  See [`docs/guardrails/session-and-security.md`](docs/guardrails/session-and-security.md).

## Related docs

- [`README.md`](README.md) — front door and compatibility tables.
- [`docs/sessions.md`](docs/sessions.md) — resume, fork, picker, and lifecycle.
- [`docs/features.md`](docs/features.md) — compaction, suggestions, and watches.
- [`docs/config.md`](docs/config.md) — config paths, shape, and precedence.
- [`docs/limitations.md`](docs/limitations.md) — user-impacting limits.
- [`CONTRIBUTING.md`](CONTRIBUTING.md) — setup, commands, style, verification.
- [`AGENTS.md`](AGENTS.md) — agent routing.
- [`docs/guardrails/`](docs/guardrails/) — agent-facing rules by risk surface.
