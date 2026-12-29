# Agent Instructions

## Project

`cake-repl` is a single-binary Go terminal REPL (Bubble Tea TUI) that drives the
external [`cake`](https://github.com/travisennis/cake) CLI as an engine: it keeps
one long-lived `cake serve --session new|<uuid> --stdio` owner per conversation
and renders its control frames and stream-json task records live, falling back
to one `cake --output-format stream-json` process per prompt when serve is
unavailable or unsupported for the run. A startup `-resume <uuid>` or `-fork
[<uuid>]` also uses cake's read-only `replay <uuid>` stream to hydrate the
visible timeline; a fork source is hydrated for display only and is never
pinned. A bare `-resume` opens a picker of this directory's sessions instead,
and a bare `-fork` resolves this directory's newest session and forks that id.

Compatibility surfaces — preserve unless the task explicitly changes them:

- **cake contract**: run cake only as the long-lived
  `cake <shared flags> serve --session new|<uuid> --stdio` owner or in
  stream-json one-shot output mode with the documented live session, fork,
  no-session, model, profile, tools, no-tools, add-dir, toolbox, sandbox,
  no-skills, skills, and system-prompt flags, or the supported read-only
  `replay <uuid>`, `sessions list --json [--session <UUID>]`, and
  `trust --status --json` commands; never read cake session files, parse its
  human text, or import its internals. The one human-text exception is the
  exit-3 context-mismatch preflight marker that selects the one-shot `--fork`
  retry. A validated session UUID and `sessions list --json --session <UUID>`
  exiting 3 selects the full-listing title lookup once and remembers that
  binary for the process; an invalid UUID never triggers the fallback.
  Dispatch serve frames on `type` before validating: control frames (`ready`,
  `prompt_accepted`, `queued`, `prompt_cancelled`, `serve_error`,
  `mcp_server_status`, `mcp_reconnect_result`) are serve frames and never reach
  the stream-json record decoder, while unknown types stay `Unknown` and
  unknown fields are ignored. Require a `cake-serve` v1 `ready` with the
  `prompt_cancelled` feature. Publish only safe MCP server status fields
  (server, state, reason, optional hint), coalesce repeated failures, keep
  healthy or deferred servers quiet, and clear notices on recovery or owner
  retirement. Send `mcp_reconnect` only on explicit user action to the current
  owner when it advertises `mcp_reconnect`, at most one request at a time;
  never request automatically, run a hint, handle OAuth, open a browser, pause
  a turn, or replay work. Without reconnect support, explain external repair
  and restart. `-no-session` stays one-shot
  and an initial `--fork` runs one-shot only for its first prompt; an older
  cake without `serve` (owner exits before `ready` with no fatal `serve_error`)
  or an unsupported `ready` disables serve and stays one-shot for the process.
  A fatal startup `serve_error` before the prompt is sent waits for the owner
  to exit and falls back for that prompt only, leaving serve available for the
  exit-3 fork retry's next prompt. A canceled, discarded, or exiting turn never
  falls back to one-shot; a canceled handshake that ends in an unsupported
  `ready` or fatal startup error stops the owner and refuses the next prompt
  until it exits. `Ctrl+C` sends `interrupt` without killing the
  child; quit, `/new`, `Ctrl+N`, a different `/resume` target, and a
  `/model`/`/profile` change retire the owner with `shutdown` and wait for it
  to exit. Never auto-retry an unknown outcome; a mid-turn owner exit settles
  as a failure and the next prompt starts a new owner on the pinned session.
  The startup trust probe is advisory: it decodes only cake's versioned
  diagnostic document, never writes a trust record, and is silent on any
  failure.
- **compaction contract**: context compaction is Cake's in-run responsibility.
  The REPL never discovers, configures, or runs `cake-compact` and has no
  `[compaction]` config keys; old `[compaction]` settings in XDG, explicit, or
  project-local cake-repl config are ignored with a warning pointing to Cake's
  settings. Decode `compaction`, `compaction_start`, and `compaction_end`
  forward-compatibly and render the native lifecycle without reading session
  files; task progress, input gating, and cancellation stay tied to the task
  through `task_complete`. Under a live serve owner the same records arrive
  between `task_start` and `task_complete`; render the reported elapsed time on
  the result row and keep trigger, cause, strategy, fallback, summary usage,
  elapsed, and failure-class diagnostics in the debug log, never rendered
  summary text. Explicit Cake `[compaction] enabled = false` is
  honored because the REPL never initiates compaction.
- **suggestion contract**: the opt-in after-turn suggester is run only through
  `internal/suggest` as
  `cake-suggest suggest -json [-cake-bin …] [-model …] [-profile …]
  [-reasoning-effort …] -- <session-id>`, and only its one JSON document is
  decoded. It is read-only, never gates input, and its result may populate the
  composer only while the request and session identities still match and the
  composer is empty. The resolved `[suggestions] model` / `profile` values are
  passed through, falling back independently to the turn selection;
  `reasoning-effort` is passed only when set. The request starts after a
  completed turn, after native compaction has finished before `task_complete`.
  While the request is in flight, the footer shows `suggesting <n>s` on the
  existing spinner tick. The composer stays available. `Ctrl+S` inserts the
  ghost into the composer and never submits it; a second `Ctrl+S` submits the
  filled text, which bypasses slash-command parsing only while the text remains
  in the composer unedited. Typing and history recall hide the ghost and
  clearing the composer restores it; completion, prompt submission, retarget,
  and quit discard it, while slash commands other than `/new`, `/resume`,
  `/sessions`, and `/exit` preserve it. A clean startup `-resume <uuid>`
  hydration ending at a completed turn starts one suggestion unless an initial
  `-prompt` is pending. Only
  trusted config may enable it, select the executable, or tune its model or
  effort; the automatic project-local layer may only disable it.
- **stream-json schema** (`internal/cake/events.go`, `internal/cake/schema/stream-json-1.schema.json`): decode forward-compatibly; the vendored schema is a development oracle, not a runtime gate.
- **CLI flags, the `init` command, and config shape**, mirrored in `README.md`,
  `docs/config.md`, and the guardrails.
- **Slash commands and key bindings**, mirrored in `README.md` and `HelpText`.
  `/model` and `/profile` are idle-only, apply to the next prompt, and use
  `default` to clear. `/mcp reconnect <server>` is the explicit MCP reconnect
  action; it requires a live owner that advertises `mcp_reconnect` and never
  starts or resumes a task.
- **Session run-mode behavior**, mirrored in `docs/sessions.md` and the session
  guardrail, which prevents session hijack.
- **Secrets**: raw stream content goes only to the debug log, written
  owner-only at creation (an existing file's permissions are not narrowed).
- **The Go MSRV and the pinned lint, vulnerability, and release tools**;
  `go.mod` and `.mise.toml`/`mise.lock` are the authority for the versions.

## Operating Loop

1. Classify the request before editing. Direct code, CLI, docs, and repository
   work starts immediately.
2. Select the route below, load only its docs, and state both before editing.
3. Decide whether the work edits repository files. Read-only work — audits,
   research, recommendations, backlog grooming — stays on the current branch
   with no branch or commit. If edits are needed, create the branch immediately
   before the first edit: `just branch <type>/<slug>`, or a linked worktree
   beside another agent for parallel work. (Release prep is the exception and
   commits to `master`.)
4. Preserve compatibility unless explicitly changed; edit surgically, then
   build, format, and lint according to risk.
5. There is no test suite. Do not add one.

Specialized workflow docs override this file when they conflict.

When choosing build, lint, verification, or commit-prep commands, read
[`CONTRIBUTING.md`](CONTRIBUTING.md) — it is the canonical command catalog.

## Verification: no tests

This repository does not write, keep, or run tests. Do not create `_test.go`
files, test fixtures, testdata, benchmarks, or test-only helpers. Do not run
`go test`, coverage, or any test harness. If you encounter a test while working
in a file, delete it rather than updating it.

Verify a change with:

- `mise exec -- just fmt-check`
- `mise exec -- just vet`
- `mise exec -- just lint`
- `mise exec -- just deadcode`
- `mise exec -- just build`

Report the exact commands you ran and anything you could not run, and why.

## Workflow Routing

### cake Integration And Stream-JSON

Use for `internal/cake/`, the serve owner lifecycle, `internal/suggest/`, cake
CLI arguments, the external suggester contract, native compaction events, or
event consumption.

Consult:

- [cake integration and stream-json](docs/guardrails/cake-integration-and-stream-json.md),
  for the engine, stream, native compaction, and suggester contracts and the
  decoding rules — this is the core external contract.
- [`ARCHITECTURE.md`](ARCHITECTURE.md), for engine isolation, replay hydration,
  and the module map.

Decode forward-compatibly; never cross the engine boundary.

### CLI, Slash Commands, And Output

Use for flags, slash commands, key bindings, or `internal/ui/` rendering.

Consult:

- [CLI, commands, and user output](docs/guardrails/cli-and-user-output.md), for
  flag, slash-command, key-binding, and rendering expectations.
- [`CONTRIBUTING.md`](CONTRIBUTING.md), for the commands that verify the change.

Keep `-no-color` usable.

### Sessions, Security, And Subprocess Lifecycle

Use for the run-mode state machine, session-owner and subprocess lifecycle,
native compaction lifecycle and cancellation, or the debug log.

Consult:

- [Sessions, security, and subprocess lifecycle](docs/guardrails/session-and-security.md),
  for the state machine, cancellation, and what may be written to disk.

Preserve session-hijack prevention and never leak raw stream content.

### Core Runtime, UI, And Implementation Quality

Use for `internal/app` logic, `internal/watch` path tracking, `internal/ui`
rendering, and code style.

Consult:

- [`ARCHITECTURE.md`](ARCHITECTURE.md), for the module map, the one-way
  dependency direction, and the architectural invariants.
- [`CONTRIBUTING.md`](CONTRIBUTING.md), for code style.

Keep `internal/ui` side-effect-free and the one-way dependency direction intact.
Keep Go source and the `justfile` comment-free; only machine directives remain.
Record a durable decision in the code, `README.md`, `ARCHITECTURE.md`, or the
owning guardrail where it belongs. Do not create ADRs or separate decision
records. Do not file a GitHub issue for a workaround; fix it in the same change.

### Dependencies, Build, CI, And Release

Use for `go.mod`, the `justfile`, workflows, `.goreleaser.yaml`, or linters.

Consult:

- [Dependencies, build, CI, and release](docs/guardrails/dependencies-build-ci-release.md),
  for dependency, tool-pinning, and release policy.
- [`CONTRIBUTING.md`](CONTRIBUTING.md), for the build and release commands.

Keep pinned tool versions and the Go MSRV consistent across `go.mod`,
`.mise.toml`, `mise.lock`, docs, and CI.

### Documentation

Use for doc work, or when behavior, config, architecture, or compatibility
changes require doc updates.

Consult:

- [Documentation](docs/guardrails/documentation.md), for the impact matrix that
  says which surfaces require which doc updates.
- [`README.md`](README.md), the front door and compatibility tables.
- [`docs/sessions.md`](docs/sessions.md), [`docs/features.md`](docs/features.md),
  [`docs/config.md`](docs/config.md), and [`docs/limitations.md`](docs/limitations.md),
  the detailed user guides.

Keep `README.md`, `HelpText`, the detailed docs, guardrails, and routing in
sync; move detailed rules into the right guardrail or user guide rather than
growing this file.

### Agent Instructions And Skills

Use for changes to this file, `.agents/skills/`, or any other prose whose
purpose is to change how an agent behaves.

Consult:

- [Agent-facing instructions](docs/guardrails/agent-instructions.md), for the
  evidence a behavior-shaping edit requires.

## Repository Rules

- Do not create ADRs, decision logs, or other separate decision records. State
  durable decisions in the code, `README.md`, `ARCHITECTURE.md`, or the owning
  guardrail. Do not use GitHub issues as a backlog: fix the work now, or ask
  before deferring it.
- Work happens on a feature branch: one branch per task, cut from an up-to-date
  `master`, with commits made freely on the branch; hand off the fully
  committed branch for review. Read-only work stays on the current branch.
  Release prep is the exception and commits to `master`. See
  [Commit Workflow](CONTRIBUTING.md#commit-workflow).
- Do not push, merge, or delete a branch unless explicitly asked.
- Assume uncommitted changes may belong to the user (e.g. untracked `review.md`,
  `plan.md`).
- Do not revert, overwrite, or clean files you did not intentionally change.
- Inspect `git status --short` before broad edits.
- Report relevant remaining changes before handoff.
- Future work and unresolved questions belong in the response or the issue
  tracker, not in new durable records.

## Handoff

End with the route you took and the documents you loaded, what changed, the
exact checks you ran, remaining risks or skipped checks, and actionable next
steps. For commits, include the branch name and whether it is fully committed,
the commit hashes, the worktree status, and any leftover modified, deleted, or
untracked files.
