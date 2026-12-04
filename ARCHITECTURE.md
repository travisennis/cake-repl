# Architecture

`cake-repl` is a single-binary Go terminal REPL (Bubble Tea TUI) that drives the
external [`cake`](https://github.com/travisennis/cake) CLI as an engine. Each
submitted prompt spawns one `cake --output-format stream-json` subprocess and
renders its NDJSON event stream live. Assistant `message_delta` records update
one in-progress timeline item; the completed `message` replaces it and remains
authoritative. A `message_aborted` record removes a partial item when cake
retries or discards the response that produced it. When startup receives `-resume <uuid>` or
`-fork [<uuid>]`, a read-only replay stream hydrates the local timeline before
the first prompt; the fork form hydrates the source session for display only and
never adopts or pins it. A bare `-resume` opens a picker of this directory's
sessions instead, and hydrates nothing until one is chosen; a bare `-fork`
resolves this directory's newest session with the read-only listing and forks
that exact id. When opted in, a completed turn over its context
threshold is followed by one external `cake-compact` run that appends an
in-place checkpoint to the same session, and a completed turn may
also ask the external `cake-suggest` binary for the next prompt and show it as
ghost text in the composer.

## System boundary: cake is an external process

The only contract with cake is its **command-line interface and its stream-json
NDJSON output**. cake-repl must never:

- link to cake internals or import cake source,
- read or write cake's session files,
- parse cake's human-readable text output, or
- duplicate cake's agent loop.

It communicates only through:

- `cake --output-format stream-json` (NDJSON records on stdout),
- `cake --output-format stream-json replay <uuid>` for read-only transcript
  hydration of a resume target or a fork source,
- `cake sessions list --json` for read-only session listing (versioned JSON
  envelope),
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

One non-cake executable is also part of the boundary: the opt-in
`cake-compact compact -json -threshold … <session-id>` compactor. The REPL never
passes `-fork`, never reads or writes the session file, and decodes only the
one-document result.
A second opt-in external executable is the prompt suggester:
`cake-suggest suggest -json … -- <session-id>`. It is read-only and returns one
suggestion document; the REPL never reads a session file and never parses the
suggester's human output. It starts alongside an automatic compaction and reads
through cake's read-only replay stream, which tolerates the compactor's
concurrent append.

This boundary is the project's reason to exist. Changes that cross it are out of
scope unless the cake contract itself has changed. See
[`docs/guardrails/cake-integration-and-stream-json.md`](docs/guardrails/cake-integration-and-stream-json.md).

## Module map

```
cmd/cake-repl/main.go    Entry point: flag parsing, validation, Bubble Tea program startup.
cmd/cake-repl/init.go    `init` command: writes the commented default XDG config file.
cmd/cake-repl/suspend.go Terminal release/restore around an external SIGTSTP (POSIX).
internal/config/         TOML config-file loading and the default-config template for REPL startup defaults.
internal/childproc/      POSIX session boundary, shared child outcome classification and output buffers, and process-level shutdown registry.
internal/cake/           cake-as-engine: subprocess lifecycle + stream-json decoding.
  events.go              Typed live and replay event structs and the Event interface (the wire schema).
  parser.go              ParseLine: one NDJSON line -> typed Event (forward-compatible).
  runner.go              Start/Replay: subprocess lifecycle, group cancellation, stderr tail, ParseError events.
  trust.go               ReadTrustStatus: bounded read-only project trust-status client and envelope decoding.
  process_unix.go        Process-group signals and POSIX suspend hooks.
  process_windows.go     Windows process fallbacks.
  registry.go            Live/replay run registry for suspend coordination.
internal/compact/        External compactor: one documented subprocess and its result document.
  compact.go             Args, Compact: bounded subprocess lifecycle + document decoding.
internal/suggest/        External prompt suggester: one documented subprocess and its result document.
  suggest.go             Args, Suggest: bounded subprocess lifecycle + document decoding.
internal/watch/          Generic path-watch tracker for opt-in automatic turns.
  watch.go               Source paths, first-scan baseline, new-file events, prompt expansion.
internal/app/            Bubble Tea state machine (the REPL itself).
  model.go               Model struct, layout, viewport wiring.
  composer.go            Composer scroll window: display-row measurement, cursor follow, and crop.
  timeline.go            Timeline owner: items, cached rendered rows, cap trim, dirty state.
  update.go              Event/key/command handling (the Update loop).
  session.go             sessionState: pure run-mode state machine.
  compaction.go          Between-turn trigger and ceiling policy, gate, and compactor result handling.
  commands.go            Slash-command parsing + HelpText.
  completion.go          Tab completion for slash commands.
  keys.go                Key bindings.
  history.go             In-memory prompt history.
  sessions.go            /sessions browser state, rows, and layout.
  trust.go               Startup project-trust probe result and advisory warning.
  watch.go               Path-watch tick, coalescing queue, and automatic-turn start.
  view.go                Top-level View composition.
internal/ui/             Pure rendering: timeline, status line, tool blocks, theme.
internal/version/        Binary version plus embedded revision and commit time.
```

Dependency direction is one-way: `app` depends on `cake`, `compact`,
`suggest`, `watch`, `childproc`, and `ui`; `cake`, `compact`, `suggest`,
`watch`, and `ui` depend on neither `app` nor each other. `cake`, `compact`,
and `suggest` also use the leaf `internal/childproc` package for the shared
session boundary, process outcome classification, and bounded stdout/stderr
buffers. `watch` is a pure filesystem tracker. Keep it that way.

## Architectural invariants

- **Engine isolation.** All cake interaction lives in `internal/cake`. `app`
  consumes typed events and `cake.Run`; it never shells out to cake directly.
- **Forward-compatible decoding.** Unknown event types decode to `Unknown` and
  unknown fields are ignored, so a newer cake never breaks the stream. Malformed
  lines surface as synthetic `ParseError` events; the stream keeps flowing.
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
  first prompt remains the fresh `--fork` invocation the flag asked for. A bare
  `-resume` never reaches this path: it opens the session picker, which runs
  only the read-only session listing, so no replay runs before the first
  prompt. A session containing a context checkpoint renders one `compaction`
  marker at the record's physical position and never expands the checkpoint's
  retained tail into duplicate timeline items.
- **Session listing is read-only.** `cake sessions list --json` is invoked only
  from `internal/cake`, with the same working directory as a live prompt, to list
  that directory's sessions. It is informational (list and select, never
  mutate), decodes forward-compatibly, and degrades to an empty or warning state
  on any failure rather than a fatal error. It is also a model-owned, cancellable
  operation: closing or replacing the browser and quitting cancel the in-flight
  listing, a superseded result is dropped by request identity, and `ListSessions`
  bounds its teardown with `WaitDelay` so a stuck helper cannot hang the REPL.
  The browser opens from `/sessions` and from the startup picker a bare
  `-resume` requests, which lists through this same operation and pins the
  chosen session through the `/resume <uuid>` transition.
- **Project trust preflight is read-only and advisory.** At startup, one
  `cake trust --status --json` call reads cake's versioned diagnostic document
  for the configured working directory. When the result arrives, an
  `untrusted`, `changed`, `invalid`, or unrecognized state appends one warning
  naming the authority-bearing files (or changes), canonical project root, and
  the `cake trust` command; `trusted` and `not_required` are silent. The probe
  never writes a trust record and never blocks input, so it normally warns
  before the first prompt but an immediate submission can arrive first. Any
  probe failure is debug-log-only, so an older cake, a non-zero exit, malformed
  output, or a timeout cannot break startup. It is skipped when
  `CAKE_TRUST_PROJECT=1` or `CAKE_PROJECT_CONFIG=off` makes live prompts
  independent of the project's persistent trust record.
- **Timeline state has one owner.** `internal/app/timeline.go` owns the
  structured items, their cached rendered rows, the render width, and the dirty
  flag. Append, insert, remove, trim, rerender, and clear are the only
  mutations, so the rows and items cannot drift apart: once a width is known,
  `len(rendered) == len(items)`. Width changes rebuild explicitly; `/clear` and
  a new session drop both slices; a global tool-output mode change re-renders
  only tool rows. The viewport is a separate widget that receives the joined
  payload once per Update. Rendering itself stays in side-effect-free
  `internal/ui`, which takes data in and returns strings.
- **Composer scrolling is app-owned.** `internal/app/composer.go` keeps the
  textarea tall enough to render every display row and crops the visible window
  itself, so the wheel moves the composer window without moving the text cursor.
  Display rows and the cursor row are measured on a copy of the textarea; the
  visible model is untouched. The textarea's own viewport stays at the top: when
  an edit grows the content past its height, the composer is re-set from its
  value with the cursor restored before the height is raised. Any text or cursor
  change re-reveals the cursor. Wheel hit-testing is alternate-screen only
  because the inline frame has no fixed screen origin.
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
  that carries the theme's styling. After that scrub, `ui.RenderMarkdown` adds
  generated OSC 8 hyperlinks around visible `http(s)` URLs, one per wrapped
  line segment, so a link glamour hard-wraps remains openable; the link text is
  always the URL's own rendered characters and stream content still cannot
  supply an escape. Sanitization works on a copy; `internal/app` and the debug
  log keep the raw bytes.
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
  private state per operation (run, replay, compaction, suggestion, browser,
  exit). Run, replay, compaction, suggestion, and listing requests move through
  only idle, in-flight, and draining phases; success, no-op, failure, and
  cancellation are completion outcomes, and ghost text is presentation. The
  browser has one presentation phase (closed, loading, ready, empty, error) that
  derives whether the overlay is open, whether a row is selectable, and which
  body renders, while its listing request keeps the same identity and drain
  tracking. Every child request carries the session generation of the
  target it started for; `/new`, Ctrl+N, and a `/resume` or browser pick that
  changes the target advance it. A generation mismatch suppresses late events
  and results but never skips settling the request, so a resource-busy drain
  keeps prompt submission and session retargeting closed until the child is
  reaped. Run, replay, and compaction are resource-busy; a canceled replay
  stays so until reaped, while suggestion and session-listing drains never
  gate. One admission source and one presentation derivation serve submit,
  slash commands, Ctrl+C, the title, status line, and composer. See
  [`docs/guardrails/session-and-security.md`](docs/guardrails/session-and-security.md).
- **Config is loaded at startup and refreshed once for a restored cwd.**
  Config files set stable REPL defaults before the TUI starts, using hardcoded
  defaults < XDG config < project-local config < CLI flags. The automatic
  project-local layer cannot set `cake-bin`: that key is ignored with a startup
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
  existing file. A startup resume that restores the
  working directory reloads and validates that directory's safe
  `.cake-repl.toml` helper opt-outs before suggestions or compaction can start.
  A relative `CAKE_DATA_DIR` is frozen against the startup run directory before
  replay, so both children use one store.
- **One mutating cake run at a time.** Submitting while a task runs is rejected;
  the model tracks a single live `*cake.Run`. The read-only project-trust probe
  and session listing are separate bounded diagnostics; neither mutates a
  session or reads session files. The external
  compactor is separate but serialized with the live run: it starts only after
  a completed turn, and while it runs the model refuses prompts and
  session-target changes until the child has exited and been reaped.
- **Prompt suggestions are opt-in, post-turn, and never gate input.** After a
  completed turn that pins a session, one model-owned `cake-suggest` request may
  run through `internal/suggest`, concurrently with an automatic compaction. It
  is read-only, bounded by a context timeout, and canceled by any composer use,
  a new session, a retarget, or quit. While it is in flight, the status line
  appends its whole-second age as a background indicator (`idle · suggesting
  3s`), refreshed from the spinner tick; the composer state and hint stay
  unchanged because the request never gates input. Its model/profile resolve
  from `[suggestions]` first and then the effective turn selection (an explicit
  `/model`/`/profile`, or the replayed session value on resume); reasoning
  effort comes from `[suggestions]` when set. A replayed `run_config` with no
  profile is a known empty selection, not a fallback to config. A replay whose
  working directory is unavailable is marked warned, so hydration cannot start
  an automatic suggestion in the launch project. A result is applied only
  while the request identity, session pin, idle state, and empty composer all
  still match; one that arrives while compaction gates the composer is held and
  applied after the compactor settles. It appears as dim placeholder ghost text
  rather than editable input. `Ctrl+S` submits the ghost as an ordinary prompt;
  slash-command parsing is bypassed so model output cannot execute a command.
  `-no-session` disables the feature, and the untrusted project-local config
  layer can only disable it.
- **Compaction is opt-in, between-turns, and in place.** A completed turn whose
  newest complete `turn_usage` figure reaches the configured trigger starts one
  model-owned `cake-compact` subprocess through `internal/compact`. Absolute
  mode uses `max-context-tokens` as a quality ceiling and `trigger-tokens` as
  the line; the effective trigger is capped at 75% of the model window when the
  window is below the ceiling, and only that trigger (never the ceiling) is
  passed as `-threshold-tokens`. Without the absolute fields the legacy percent
  fallback keeps its five-point headroom and passes `-threshold-percent`.
  Exactly one threshold mode reaches the compactor. While it runs, the timeline
  shows one start notice, the status line and composer carry its elapsed
  seconds, and the composer names Ctrl+C; the start notice is resolved into one
  outcome row when the child is reaped. The compactor re-checks the session and
  decides; a `compacted:false` result resolves the notice with an explicit skip
  row. Only a document that says `compacted:true` and `in_place:true` with the
  pinned session id is applied: the REPL keeps `ResumeID`, appends one shared
  marker, and seeds the status context from `after_tokens` as an estimate. A
  failure, cancellation, or other result keeps the session and figure and
  warns. The REPL never reads session files; `-no-session` disables the
  feature; the untrusted project-local config layer cannot enable it, choose
  its executable, or tune any threshold, including the absolute fields.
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
  prompt suggestion, so user input wins. The automatic prompt carries the
  reserved `[cake-repl-watch]`
  marker and an untrusted-data suffix; live rendering uses one `KindWatch`
  provenance row rather than a user row, and replay recognizes the marker so
  resumed history does not present the automatic prompt as a user message. The
  feature has no subagent schema or cursor coupling: the subagent inbox is one
  configured source, and its report hook or tool owns delivery. Only XDG
  config or an explicit `-config` may define sources or enable/tune the
  feature; the automatic project-local layer may only disable it. The watcher
  runs no subprocess and scans directories in the update loop.
- **Child processes are detached from the REPL terminal.** On POSIX, every live
  prompt, replay, session listing, project-trust probe, opt-in compaction, and
  prompt suggestion starts in its own session with
  `SysProcAttr{Setsid: true}` (one helper in `internal/childproc`), so the child
  has no controlling terminal and `/dev/tty` fails with `ENXIO`. Windows is a
  no-op and claims no equivalent boundary. Start failure is fail-closed, and
  tools that need a terminal now fail rather than prompt over the REPL.
- **Graceful cancellation.** Cancel sends SIGTERM to the child leader. A
  REPL-owned timer fires at the grace deadline and sends SIGKILL to the detached
  process group unless `cmd.Wait` has already reaped it; `cmd.WaitDelay` is one
  second later as a redundant PID-only fallback. The run's process lifecycle is
  one typed phase—starting, running, cancel-requested, grace-armed,
  group-killed, reaped—advanced atomically by the start, cancellation callback,
  grace timer, and `Wait` goroutine. Reaping is terminal, so a later stop,
  continue, or group signal is a no-op. Cancellation is classified
  from whether `cmd.Cancel` successfully signaled the process and, on POSIX,
  whether the process was signal-terminated—not from `ctx.Err`—so a late
  Ctrl+C cannot relabel a finished run.
- **Unobserved-exit teardown.** `Run.Done` closes when the child is reaped,
  independently of whether its result was delivered. `main` owns a
  process-level `childproc.Registry` and the app registers every child operation
  in it, so `Model.CancelRunning` and the panic path both cancel and wait on the
  same reaping signals under one deadline. A panic in `Update` or `View` returns
  no model, but `main` still shuts the registry down before exiting; a missed
  deadline is reported and exits non-zero.
- **The terminal is handed back before the process stops.** A catchable external
  SIGTSTP is handled in `cmd/cake-repl`: the terminal is released, each tracked
  live or replay engine group is stopped with SIGSTOP, and the REPL's own group
  is stopped; a run that registers during the stop is paused as it registers.
  After SIGCONT the engine groups are continued before the modes
  Bubble Tea's `RestoreTerminal` leaves off are written and the terminal is
  re-acquired. The read-only listing and project-trust probe are not tracked.
  Nothing in the model
  changes, so the conversation survives, and the engine is paused rather than
  killed. Inline mode parks the suspension on the alternate screen.
  and [`docs/guardrails/session-and-security.md`](docs/guardrails/session-and-security.md).

## Related docs

- [`README.md`](README.md) — front door and compatibility tables.
- [`docs/sessions.md`](docs/sessions.md) — resume, fork, picker, and lifecycle.
- [`docs/features.md`](docs/features.md) — compaction, suggestions, and watches.
- [`docs/config.md`](docs/config.md) — config paths, shape, and precedence.
- [`docs/limitations.md`](docs/limitations.md) — user-impacting limits.
- [`CONTRIBUTING.md`](CONTRIBUTING.md) — setup, commands, style, verification.
- [`AGENTS.md`](AGENTS.md) — agent routing.
- [`docs/guardrails/`](docs/guardrails/) — agent-facing rules by risk surface.
