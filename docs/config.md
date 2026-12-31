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
nonzero. If no absolute config directory can be resolved, init fails with
`cannot determine the config directory`.

`init` is the only accepted positional command. It always writes the XDG path.
Use `-config <path>` on a normal run to load a different file. `-config` and
`-no-config` are rejected with `init`, every flag must precede it, and on a
normal run an explicit empty `-config ""` is rejected with `-config requires a
non-empty path`.

## Paths

Config files are loaded from two locations. Project-local values take precedence
over XDG-level values.

| Path | Priority |
| --- | --- |
| `$XDG_CONFIG_HOME/cake-repl/config.toml` (default: `~/.config/cake-repl/config.toml`) | lower |
| `.cake-repl.toml` in the working directory | higher |

The startup working directory is `-cwd <path>` when provided, otherwise the
directory where `cake-repl` was launched. The automatic project-local
`.cake-repl.toml` is read from that directory.

An absolute `XDG_CONFIG_HOME` selects the XDG path. When it is unset or
relative, cake-repl uses an absolute home directory's `.config`; if neither is
available, the XDG layer is absent rather than resolved against the working
directory.

Pass `-config <path>` to use a single custom config file instead of the default
paths. Pass `-no-config` to skip config file loading entirely. `-config` and
`-no-config` are mutually exclusive, and an explicit empty `-config ""` is
rejected.

When a startup resume restores the session's working directory and the default
config paths are in use, the safe helper opt-outs in that directory's
`.cake-repl.toml` replace the startup working directory's helper opt-outs. An
explicit `-cwd` prevents that restore, so the startup project file remains in
use. If the restored file cannot be loaded or validated, automatic suggestions
and path watches are both disabled, queued watch events are cleared, and one
warning is shown; the resume itself continues.

## Trusted vs project-local

For helper settings, the automatically loaded `.cake-repl.toml` is an untrusted
project layer: it may only disable helpers, and it cannot select executables,
enable or tune helpers, or select a metered helper's model, profile, or
reasoning effort.

- `cake-bin` is ignored with a plain startup warning naming the file and key.
- `compaction` is not supported in cake-repl anymore. Any `[compaction]` table
  there (including `enabled`, `cake-compact-bin`, thresholds, and summarizer
  keys) is ignored with a warning; configure native compaction in Cake's
  settings instead.
- `suggestions` may only set `enabled = false`. Enabling it, setting
  `cake-suggest-bin`, and selecting `suggestions.model`, `suggestions.profile`,
  or `suggestions.reasoning-effort` are ignored with warnings. That restriction
  also protects `/goal`, which uses the same helper binary/model/profile/effort
  settings.
- `watch` may only set `enabled = false`. `watch.enabled = true`,
  `watch.interval`, and `[[watch.sources]]` are ignored with warnings.

XDG config or an explicit `-config` supplies the trusted values. Explicitly
selecting `.cake-repl.toml` with `-config` allows its `cake-bin`, suggestion,
and watch values. `-no-config` skips file values and these warnings. Old
`[compaction]` settings in any cake-repl config file are ignored with a clear
startup warning pointing to Cake's settings.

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

# Terminal appearance: auto detects the terminal background; light and dark
# force a palette (default: auto). -no-color and NO_COLOR disable styling.
theme = "auto"

# Truncate tool output after this many bytes, cut on rune boundaries
# (default: 2000; must be zero or greater)
output-limit = 5000

# Maximum number of timeline entries to keep (default: no limit; must be zero
# or greater)
max-timeline-items = 200

# Keep ANSI color in tool output instead of stripping it (default: false).
# Only tools that force color (`git diff --color`, `rg --color=always`) emit it.
tool-color = true

# Context compaction is configured inside Cake's settings.toml; cake-repl has
# no compaction settings and never runs cake-compact.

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

# There is no [goal] config section or named goal list. `/goal <prompt>` uses
# the [suggestions] helper binary/model/profile/effort settings and does not
# require suggestions.enabled to be true.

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

## Appearance

`theme` accepts `auto`, `light`, or `dark` and defaults to `auto`; `-theme`
overrides the config value. In `auto`, cake-repl resolves the appearance from
the terminal background, not the operating system appearance. Inside tmux it
first reads tmux's detected client theme and does not send an OSC query;
outside tmux startup queries the terminal background with OSC 11. If either
startup path is unknown, it falls back to `COLORFGBG`. If detection is still
unknown, it uses a neutral terminal-palette appearance with default
foreground, ANSI colors, bold/underline, and no filled surfaces instead of
assuming dark.

`-theme` and config `theme` select the startup appearance. `/theme [mode]`
changes it for the current REPL without restarting the session or clearing the
timeline, and does not write the config file; `/theme` with no argument shows
the selected mode and resolved palette (for example `theme: auto (light)`). A
forced `light` or `dark` stays pinned until changed and sends no query. A
forced mode also sets the terminal background and foreground through Bubble
Tea's `View` (`#FFFFFF` and `#24211E` for light, `#171512` and `#E6DFD7` for
dark), including at startup, so the canvas and palette change together;
Bubble Tea resets those terminal colors on exit and suspend, and `/theme auto`
resets them before its background query. If that reset-to-auto query gets no
reply before the timeout, the appearance falls back to the non-query resolver
(tmux, `COLORFGBG`, then neutral) rather than leaving the forced palette on a
reset terminal.
`/theme auto` starts a fresh background resolution now, and while the mode is
`auto` a resume after suspend re-resolves the background; there is no periodic
polling. At runtime, outside tmux with a non-ASCII profile, the eligible query
is sent through Bubble Tea's `RequestBackgroundColor` command and decoded from
its input stream without releasing the terminal; a reply updates light/dark and
the TrueColor background, while no reply leaves the current appearance
unchanged. A report that arrives while an `auto` query is already pending
queues one follow-up query instead of cancelling the in-flight request, so an
overlapping or stale report cannot drop the latest resolution. When `auto` is
selected on such a terminal, cake-repl also tests DEC mode 2031 with one
DECRQM query; if recognized, it enables mode 2031 and
requests the current light/dark report (`CSI ? 996 n`), then consumes
`CSI ? 997 ; 1 n` (dark) and `CSI ? 997 ; 2 n` (light) reports through Bubble
Tea's input handling. A report only triggers a fresh background query and is
never trusted as the palette or shown in input or rendered output.
Unrecognized, permanently reset, or unanswered mode probes do not enable
reporting and leave the existing startup, resume, and `/theme` paths unchanged,
with no polling. Reporting is disabled after the terminal is released for a
suspend and before cake-repl stops, and on exit when cake-repl enabled it, and
restored on an `auto` resume while the usual background query runs. Forced
modes trigger no mode or background query, and tmux, `COLORFGBG`,
probe-suppressed, and no-color paths resolve immediately as at startup. A
resolved appearance change rebuilds the theme, composer styles, Markdown
renderer cache, and every cached timeline row, including offscreen rows,
without disturbing the viewport or composer text. Queried RGB is
validated before use and raw responses never reach rendered output.

Light and dark palettes give every semantic role explicit values, and Markdown
and syntax-highlighted code blocks are generated from the resolved palette.
In TrueColor, the user-message surface is derived from a queried background
when that background matches the resolved appearance and the derived color
keeps the same light/dark classification; otherwise it uses the palette's
light or dark surface, so a light palette never keeps a dark user-message
block. ANSI-256 uses the palette's light or dark surface for those appearances,
ANSI-16 uses faint for muted theme roles
and the ANSI muted color for Markdown roles, and the neutral appearance omits
the fill. `-no-color` and a non-empty `NO_COLOR` environment variable disable
styling and take priority over `theme`, including runtime `/theme` changes.
Invalid `theme` and `/theme` values are rejected. Both XDG and project-local
config may set `theme`.

## Merge order

Hardcoded defaults < XDG config < project-local config < CLI flags.

`output-limit` and `max-timeline-items` must be zero or greater; negative
effective values after config and CLI merging are rejected.

For `cake-bin`, precedence is hardcoded `cake` < XDG/explicit `-config` file <
`-cake-bin`; the automatic project-local layer is excluded. The same exclusion
applies to enabling or tuning suggestions and watches, as described in
[trusted vs project-local](#trusted-vs-project-local). Trusted relative
executable paths keep their usual resolution.

A CLI flag always wins over the same value in the config file. Cake invocation
controls such as `-fork`, `-no-session`, `-toolbox`, `-sandbox`, `-tools`,
`-no-tools`, `-no-skills`, `-skills`, and `-system-prompt` are startup-only CLI
flags and are not persisted in the config file.

`model`, `profile`, and `theme` remain stable config defaults; `/model`,
`/profile`, and `/theme` change only the current REPL session and are not
written back.

## Related docs

- [Features](features.md) — compaction, suggestions, goals, and watches.
- [Sessions](sessions.md) — resume, fork, and run controls.
- [CLI guardrail](guardrails/cli-and-user-output.md) — agent-facing config
  invariants.
