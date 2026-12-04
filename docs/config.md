# Configuration

`cake-repl` runs without a config file. Persistent defaults can be set in TOML;
CLI flags override config values.

To create the optional starter at
`$XDG_CONFIG_HOME/cake-repl/config.toml` (default:
`~/.config/cake-repl/config.toml`), run:

```sh
cake-repl init
```

The command creates missing parent directories and writes a commented reference
of every supported key, so the file changes no behavior until edited. If the
file already exists, init reports the conflict, writes nothing, and exits
nonzero.

`init` is the only accepted positional command. It always writes the XDG path.
Use `-config <path>` on a normal run to load a different file. `-config` and
`-no-config` are rejected with `init`, and every flag must precede it.

## Paths

Config files are loaded from two locations. Project-local values take precedence
over XDG-level values.

| Path | Priority |
| --- | --- |
| `$XDG_CONFIG_HOME/cake-repl/config.toml` (default: `~/.config/cake-repl/config.toml`) | lower |
| `.cake-repl.toml` in the current directory | higher |

Pass `-config <path>` to use a single custom config file instead of the default
paths. Pass `-no-config` to skip config file loading entirely. `-config` and
`-no-config` are mutually exclusive.

When a startup resume restores the session's working directory and the default
config paths are in use, the safe helper opt-outs in that directory's
`.cake-repl.toml` replace the invocation directory's helper opt-outs.

## Trusted vs project-local

The automatically loaded `.cake-repl.toml` is an untrusted project layer. It
may only disable helpers; it cannot select executables, enable or tune helpers,
or select a metered helper's model, profile, or reasoning effort.

- `cake-bin` is ignored with a plain startup warning naming the file and key.
- `compaction` may only set `enabled = false`. Enabling it, setting
  `cake-compact-bin`, tuning `threshold-percent`, `keep-tokens`,
  `max-context-tokens`, or `trigger-tokens`, and selecting
  `compaction.model`, `compaction.profile`, or `compaction.reasoning-effort`
  are ignored with warnings.
- `suggestions` may only set `enabled = false`. Enabling it, setting
  `cake-suggest-bin`, and selecting `suggestions.model`, `suggestions.profile`,
  or `suggestions.reasoning-effort` are ignored with warnings.
- `watch` may only set `enabled = false`. `watch.enabled = true`,
  `watch.interval`, and `[[watch.sources]]` are ignored with warnings.

XDG config or an explicit `-config` supplies the trusted values. Explicitly
selecting `.cake-repl.toml` with `-config` allows its `cake-bin`, compaction,
suggestion, and watch values. `-no-config` skips file values and these warnings.

## Format

The starter written by `cake-repl init` lists these keys commented out. The
example below shows active values:

```toml
# Path to the cake binary (default: "cake"); XDG or explicit -config only
cake-bin = "/usr/local/bin/cake"

# Model name passed through to cake
model = "gpt-4"

# Behavior profile passed through to cake
profile = "fast"

# Truncate tool output after this many bytes, cut on rune boundaries
# (default: 2000)
output-limit = 5000

# Maximum number of timeline entries to keep (default: no limit)
max-timeline-items = 200

# Keep ANSI color in tool output instead of stripping it (default: false).
# Only tools that force color (`git diff --color`, `rg --color=always`) emit it.
tool-color = true

# Compact context between turns through the external compactor (default: off).
# Trusted config only; see "Trusted vs project-local" above.
[compaction]
enabled = false
cake-compact-bin = "cake-compact"
# Absolute trigger: set both or neither. Recommended starting values are
# 400000/350000; trigger-tokens must be below max-context-tokens. These are
# between-turn targets, not live caps; a long tool loop can pass both.
# max-context-tokens = 400000
# trigger-tokens = 350000
# Percent fallback when both absolute fields are unset (default: 80).
threshold-percent = 80
keep-tokens = 20000
# Optional: use a different model/profile/reasoning effort for the summary.
# Each falls back to the turn selection or cake's default. Trusted config only.
# model = "deepseek-flash-max"
# profile = "summary"
# reasoning-effort = "low"

# Ask the external cake-suggest binary for the next user prompt after a
# completed turn (default: off). Trusted config only.
[suggestions]
enabled = false
cake-suggest-bin = "cake-suggest"
# Optional: use a different model/profile/effort for the suggestion call.
# model/profile fall back independently to the turn selection; reasoning-effort
# leaves cake's default when unset. Trusted config only.
# model = "deepseek-flash-low"
# profile = "suggestion"
# reasoning-effort = "low"

# Start a turn when files appear in a watched directory (default: off).
# Trusted config only.
[watch]
enabled = false
interval = "1s"
# [[watch.sources]]
# name = "subagent"
# path = "${CAKE_DATA_DIR}/subagent-runs/v2/parents/session-{session_id}/inbox"
# pattern = "*.json"
# prompt = "A subagent report may be waiting. Call the subagent tool with action \"status\" to collect unread reports, then act on them."
```

## Merge order

Hardcoded defaults < XDG config < project-local config < CLI flags.

For `cake-bin`, precedence is hardcoded `cake` < XDG/explicit `-config` file <
`-cake-bin`; the automatic project-local layer is excluded. The same exclusion
applies to enabling or tuning compaction, suggestions, and watches, as described
in [trusted vs project-local](#trusted-vs-project-local). Trusted relative
executable paths keep their usual resolution.

A CLI flag always wins over the same value in the config file. Cake invocation
controls such as `-fork`, `-no-session`, `-toolbox`, `-sandbox`, `-tools`,
`-no-tools`, `-no-skills`, `-skills`, and `-system-prompt` are startup-only CLI
flags and are not persisted in the config file.

`model` and `profile` remain stable config defaults; `/model` and `/profile`
change only the current REPL session and are not written back.

## Related docs

- [Features](features.md) — compaction, suggestions, and watches.
- [Sessions](sessions.md) — resume, fork, and run controls.
- [CLI guardrail](guardrails/cli-and-user-output.md) — agent-facing config
  invariants.
