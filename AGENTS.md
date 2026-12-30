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

- **cake contract** — the live `serve --session new|<uuid> --stdio` owner,
  one-shot stream-json runs, and the read-only `replay`, `sessions list`, and
  `trust --status` commands; never read cake session files, parse its human
  text, or import its internals. See the
  [cake integration and stream-json](docs/guardrails/cake-integration-and-stream-json.md)
  guardrail for the invocation, serve frames, replay, and trust preflight, and
  the [sessions and security](docs/guardrails/session-and-security.md) guardrail
  for run modes, owner lifecycle, and MCP reconnect.
- **compaction contract** — Cake-owned in-run native compaction; see the
  [cake integration and stream-json](docs/guardrails/cake-integration-and-stream-json.md)
  guardrail for the decoded records and native lifecycle, and
  [features](docs/features.md) for the user-facing behavior.
- **suggestion contract** — the opt-in external `cake-suggest` integration;
  see the
  [cake integration and stream-json](docs/guardrails/cake-integration-and-stream-json.md)
  guardrail for the request, result, and composer rules.
- **stream-json schema** (`internal/cake/events.go`,
  `internal/cake/schema/stream-json-1.schema.json`) — decode
  forward-compatibly; the vendored schema is a development oracle, not a
  runtime gate.
- **CLI flags, the `init` command, and config shape** — mirrored in
  [`README.md`](README.md), [`docs/config.md`](docs/config.md), and the
  [CLI guardrail](docs/guardrails/cli-and-user-output.md).
- **Slash commands and key bindings** — mirrored in [`README.md`](README.md)
  and `HelpText`; the
  [CLI guardrail](docs/guardrails/cli-and-user-output.md) owns their behavior.
- **Session run-mode behavior** — mirrored in
  [`docs/sessions.md`](docs/sessions.md) and the
  [session guardrail](docs/guardrails/session-and-security.md), which prevents
  session hijack.
- **Secrets** — raw stream content goes only to the debug log; the
  [session guardrail](docs/guardrails/session-and-security.md) owns the file
  mode and redaction rules.
- **The Go MSRV and pinned lint, vulnerability, and release tools** —
  `go.mod` and `.mise.toml`/`mise.lock` are the authority for the versions; the
  [dependencies guardrail](docs/guardrails/dependencies-build-ci-release.md)
  owns the policy.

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

Specialized workflow docs override this file when they conflict.

When choosing build, lint, verification, or commit-prep commands, read
[`CONTRIBUTING.md`](CONTRIBUTING.md) — it is the canonical command catalog.

## Verification: no tests

This repository does not write, keep, or run tests. Do not create `_test.go`
files, test fixtures, testdata, benchmarks, or test-only helpers. Do not run
`go test`, coverage, or any test harness. If you encounter a test while working
in a file, delete it rather than updating it.

Use the canonical commands and verification expectations in
[`CONTRIBUTING.md`](CONTRIBUTING.md#verification-expectations), and report the
exact commands you ran and anything you could not run, and why.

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
- Future work and unresolved questions belong in the response, not in new
  durable records.

## Handoff

End with the route you took and the documents you loaded, what changed, the
exact checks you ran, remaining risks or skipped checks, and actionable next
steps. For commits, include the branch name and whether it is fully committed,
the commit hashes, the worktree status, and any leftover modified, deleted, or
untracked files.
