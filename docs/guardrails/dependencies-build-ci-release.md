# Guardrail: dependencies, build, CI, and release

**Scope.** Read before changing `go.mod`/`go.sum`, `.mise.toml`/`mise.lock`, the
`justfile`, GitHub workflows (`.github/workflows/`), `.goreleaser.yaml`,
`.golangci.yml`, or `.pre-commit-config.yaml`.

## Compatibility surfaces

- **Go version (MSRV).** Module targets `go 1.27.5`; docs state Go `1.27.5`+.
  `.mise.toml` pins the same exact Go for local and CI use. Keep `go.mod`,
  `.mise.toml`, `mise.lock`, `README.md`, and the contributor guide consistent
  if you change it. Raising it is a user-visible decision.
- **Pinned tool versions.** `golangci-lint`, `govulncheck`, `deadcode`, and
  `goreleaser` are pinned in `.mise.toml` and resolved in `mise.lock`. Bump the
  manifest, regenerate the lockfile with `mise lock`, and commit both; never
  edit `mise.lock` by hand or rely on a host-installed version. The tools use
  mise's `go:` backend, so their lock-time verification comes from the Go
  checksum database. `deadcode` pins `golang.org/x/tools/cmd/deadcode`: a dev
  analysis tool with no separate workflow pin, and never a `go.mod`
  dependency. `benchstat` is deliberately outside this set: it is an
  optional developer tool for reading `just bench` output, no CI job uses it,
  and neither `.mise.toml` nor `just install-tools` installs it.
- **Developer host tools.** `tmux` is how the
  [`drive-tui`](../../.agents/skills/drive-tui/SKILL.md) skill drives the REPL for
  a terminal capture. It is a host prerequisite for that skill only: not a pinned
  tool, not a `go.mod` dependency, and no CI job uses it — the same standing as
  `benchstat`.
- **Dependency surface.** The runtime stack is the charmbracelet ecosystem
  (`charm.land/bubbletea/v2`, `charm.land/bubbles/v2`,
  `charm.land/lipgloss/v2`, `charm.land/glamour/v2`) plus
  `github.com/charmbracelet/colorprofile` for terminal capability detection.
  Prefer the standard library; add dependencies deliberately and keep
  `go mod tidy` clean.
- **Release artifacts.** `.goreleaser.yaml` defines build targets; releases are
  cut by pushing a `v*` tag. The binary version is injected via ldflags into
  `internal/version`.

## Verification

- Install the pinned toolchain with `mise install --locked`.
- After any dependency change: `mise exec -- just tidy-check` and
  `mise exec -- just vuln`.
- After workflow/release-config change: `mise exec -- just release-check`
  (goreleaser check + snapshot build).
- Always finish with `mise exec -- just ci` — it is the same gate CI runs. Plain
  `just ci` enters mise itself and checks the lockfile.

## Common failure modes

- Bumping `.mise.toml` without regenerating and committing `mise.lock`, so
  `mise install --locked` keeps the old versions or fails.
- Running a tool-using `just` recipe without mise, so the host binary shadows
  the pinned one and local results differ from CI.
- Adding a step to `ci:` without adding its tool to `.mise.toml` and
  `mise.lock`, so the gate passes locally and fails in CI on a missing binary.
- Leaving `go.mod`/`go.sum` untidy (`tidy-check` fails in CI).
- Introducing a dependency flagged by `govulncheck`.
- Changing the Go version in `go.mod` or `.mise.toml` only.

## Related docs

- [`../../CONTRIBUTING.md`](../../CONTRIBUTING.md) — command catalog, release steps.
