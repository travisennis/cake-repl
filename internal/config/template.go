package config

const DefaultConfigTemplate = `# cake-repl config, created by cake-repl init.
#
# Loaded from $XDG_CONFIG_HOME/cake-repl/config.toml (default:
# ~/.config/cake-repl/config.toml). A project-local .cake-repl.toml in the
# working directory overrides these values, except that the automatically
# loaded project file cannot select cake-bin or enable or tune suggestions or
# watches. Command-line flags override both files.
#
# Every setting is optional and commented out below; this file changes nothing
# until you uncomment a value.

# Path to the cake binary (default: "cake").
# cake-bin = "cake"

# Default model and profile passed through to cake. /model and /profile change
# only the current REPL session and are never written back here.
# model = "gpt-4"
# profile = "fast"

# Terminal appearance: "auto" detects the terminal background, "light" and
# "dark" force a palette (default: "auto"). -no-color and NO_COLOR win.
# theme = "auto"

# Truncate tool output after this many bytes, cut on rune boundaries.
# output-limit = 2000

# Maximum number of timeline entries to keep (default: no limit).
# max-timeline-items = 200

# Keep ANSI color in tool output instead of stripping it.
# tool-color = false

# Context compaction runs inside Cake itself. Configure Cake's [compaction]
# table in $XDG_CONFIG_HOME/cake/settings.toml (or a project .cake/settings.toml);
# set enabled = false there to disable native compaction. cake-repl no longer
# runs the external cake-compact wrapper.

# Ask the external cake-suggest binary for the next user prompt after a
# completed turn (default: off).
# [suggestions]
# enabled = false
# cake-suggest-bin = "cake-suggest"
# model = "deepseek-flash-low"
# profile = "suggestion"
# reasoning-effort = "low"

# Start a turn when files appear in a watched directory (default: off).
# [watch]
# enabled = false
# interval = "1s"
# [[watch.sources]]
# name = "subagent"
# path = "${CAKE_DATA_DIR}/subagent-runs/v2/parents/session-{session_id}/inbox"
# pattern = "*.json"
# prompt = "A subagent report may be waiting. Call the subagent tool with action \"status\" to collect unread reports, then act on them."
`
