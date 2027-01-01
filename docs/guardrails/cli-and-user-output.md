# Guardrail: CLI, commands, and user output

**Scope.** Read before changing CLI flags (`cmd/cake-repl/main.go`), slash
commands or help text (`internal/app/commands.go`), key bindings
(`internal/app/keys.go`, `internal/app/update.go`), or terminal rendering
(`internal/ui/`).

## Compatibility surfaces

- **CLI flags.** `-cake-bin`, `-fork [<uuid>]`, `-resume [<uuid>]`,
  `-prompt <text>`,
  `-no-session`, `-model`, `-profile`, `-tools <names>`, `-no-tools`,
  `-add-dir <dir>` (repeatable), `-toolbox <dir>` (repeatable),
  `-sandbox <policy>`, `-no-skills`, `-skills <names>`,
  `-system-prompt <path>`, `-cwd`, `-inline`, `-theme <auto|light|dark>`,
  `-no-color`, `-debug-log`, `-history-file`, `-config <path>`, `-no-config`,
  `-output-limit <n>`,
  `-max-timeline-items <n>`, `-tool-color`, `-version`. Names, defaults, and
  validation (mutually exclusive `-fork`/`-resume`, mutually exclusive
  `-config`/`-no-config`, uuid shape, non-negative `-output-limit` and
  `-max-timeline-items`, positional args rejected except the `init` command)
  are user-facing. The cake pass-through flags must stay
  aligned with the cake contract. `-fork` applies to the initial fresh
  prompt; later prompts use the pinned session when one is reported. It also
  replays the source session's visible history at startup, and that hydration
  is display-only: it never adopts the source identity, model, profile,
  context, or working directory, and never pins the source. A bare `-fork`
  resolves the newest session for the working directory with the read-only
  listing and forks that exact id, so the history shown is the history forked.
  A resume refused with
  the exit-3 context-mismatch preflight is separately retried once as
  `--fork <source>`, which does not change the `-fork` flag's meaning. A bare
  `-resume` names no session: it opens the startup session picker (below)
  instead of hydrating or pinning, so the two optional-value flags share one
  parse path.
  `-sandbox` defaults to
  `workspace-write-interactive`, not cake's own `workspace-write`, because a
  REPL is interactive. That default applies to a fresh session; on a resumed
  target an unset `-sandbox` is omitted so cake restores the session's stored
  policy. An explicit empty value is omitted too and is treated as unset, so it
  cannot clear a stored policy.
  `-prompt <text>` submits one initial prompt once the TUI is initialized (the
  first layout) and the prompt admission gate allows it: startup replay has
  settled and the startup session picker is closed. It uses the normal submit
  path (history, user timeline item, and slash-command parsing); whitespace-only
  text is ignored. While it is pending, the post-hydration suggestion is skipped.
  It is not a config key and never appears in the exit resume hint.
  `-version` prints the release version followed by the embedded
  `vcs.revision` and `vcs.time` when available; a dirty build is marked
  `(modified)`.
- **`init` command.** `cake-repl init` is the only accepted positional
  argument. It writes the commented starter to the default XDG config path,
  creates missing parent directories, and exits. Exclusive creation means an
  existing file, directory, or symlink at the target is reported and left
  untouched, and a failed write removes only the file it created. The file is
  owner-only (0600) and a created directory is 0750. It never loads, edits, or
  merges an existing config. `-config` and `-no-config` are rejected with
  `init`, and every other flag must precede it. If the default path cannot be
  resolved from an absolute `XDG_CONFIG_HOME` or an absolute home directory's
  `.config`, `init` fails with `cannot determine the config directory`. The
  written template is a fully commented reference of the config shape below and
  changes no behavior until edited.
- **Config file shape.** TOML config supports only stable REPL defaults:
  `cake-bin`, `model`, `profile`, `theme`, `output-limit`,
  `max-timeline-items`, `tool-color`, the opt-in `[suggestions]` table (`enabled`,
  `cake-suggest-bin`, `model`, `profile`, `reasoning-effort`), and the opt-in
  `[watch]` table (`enabled`, `interval`, and `sources[]` with `name`, `path`,
  `pattern`, `prompt`). Cake's native compaction is not configured in
  cake-repl: old `[compaction]` tables in XDG config, an explicit `-config`, or
  `.cake-repl.toml` are ignored with a startup warning pointing to Cake's
  settings. Merge order is hardcoded defaults < XDG config < project-local
  config < CLI flags, except `cake-bin`: the automatically loaded
  `.cake-repl.toml` is read from the startup working directory (`-cwd`, or the
  launch directory when omitted), and its `cake-bin` key is ignored with a plain
  startup warning naming the file and key, even with `-no-color`. Executable
  precedence is hardcoded `cake` < XDG/explicit `-config` < `-cake-bin`
  (including trusted relative paths). The same untrusted layer cannot enable
  suggestions, set `suggestions.cake-suggest-bin`, or select
  `suggestions.model`/`suggestions.profile`/`suggestions.reasoning-effort`;
  each is ignored with a warning, while `enabled = false` still applies. The
  same rule covers `watch.enabled = true`, `watch.interval`, and
  `[[watch.sources]]`; the automatic project-local layer may only disable
  watches. A watch source requires `path` and `prompt`; `pattern` defaults to
  `*`; `interval` is a duration between 250ms and 1h and defaults to `1s`.
  `path` expands `{session_id}`, `{cwd}`, `$VAR`/`${VAR}`, and a leading `~`;
  a missing environment variable leaves that source inactive. The first scan
  of an active source records existing entries as seen. Only XDG config or an
  explicit `-config` may define sources, enable watches, or tune the interval.
  Explicit `-config` may select the project file; `-no-config` skips file
  values and warnings. An explicit empty `-config ""` is rejected with
  `-config requires a non-empty path` instead of being treated as unset.
  `config.DefaultPaths` accepts only an absolute `XDG_CONFIG_HOME`, falls back
  to an absolute home directory's `.config`, and leaves the XDG layer absent
  when neither resolves. Suggestions use the same provenance rule;
  Session-specific values, including `/model`/`/profile` selections, must stay
  out of config. Goal mode has no config keys and no named goal list; it uses
  the trusted `[suggestions]` helper binary/model/profile/effort settings
  without requiring `suggestions.enabled`. `output-limit` and
  `max-timeline-items` must be zero or greater; negative effective values are
  rejected after config and CLI merging.
  The `init` template lists every key commented out and is
  behavior-preserving. If a startup resume restores a directory whose
  `.cake-repl.toml` fails to load or validate, both automatic suggestions and
  path watches are disabled, queued watch events clear, and one warning is
  added without aborting the resume.
- **Slash commands.** `/help`, `/exit` `/quit` `/q`, `/new`, `/resume <uuid>`,
  `/sessions`, `/session [copy]`, `/goal [<prompt>]`, `/goal stop`,
  `/model [<name>|default]`, `/profile [<name>|default]`,
  `/theme [auto|light|dark]`, `/mcp reconnect <server>`, `/clear`. Keep parsing,
  behavior, and names stable.
  `/help`, `/exit`/`/quit`/`/q`, `/new`, `/clear`, and `/sessions` take no
  arguments; extra arguments return `usage: <entered-name>` rather than being
  ignored.
  `/goal <prompt>` starts an explicit in-memory goal loop with the trimmed
  prompt (4 KiB max) as its first turn; the prompt is never re-parsed as a slash
  command, and one goal may be active at a time. `/goal` with no argument shows
  active status, and `/goal stop` cancels the active goal and any turn running
  for it; both work while a turn runs. `/goal stop` is the stop subcommand only
  while a goal is active; when no goal is active, it starts a goal whose literal
  prompt is `stop` (case preserved). `/goal <prompt>` requires the prompt gate
  and is refused while a goal is active, a task or replay is active, or the
  session browser is open.
  `/new`, `/resume`, `/sessions`, `/model`, and `/profile` require an idle REPL
  (no live or draining run or replay); a manual prompt, `/new`, a `Ctrl+N`
  reset, a changed `/resume` or picker target, a changed `/model`/`/profile`,
  or a restored helper-config change cancels an active goal. `Ctrl+N` remains
  the cancel-and-reset operation during an active run or hydration once its Git
  branch check or question resolves (`Esc` at the question leaves the run,
  hydration, and active goal untouched), and `/exit` cancels either before
  exiting. `/mcp reconnect <server>` is available while idle or during a task;
  it sends at most one explicit reconnect request to the current ready
  owner when it advertises `mcp_reconnect`, never queues or retries, and never
  starts, pauses, or resumes a turn. `/model` and `/profile`
  omit the argument to show the current value, take one name to set it for the
  next prompt, and take `default` to clear it; an empty quoted argument is
  invalid. `/theme` works while idle or busy and never restarts the session or
  clears the timeline. With no argument it reports the selected mode and
  resolved appearance (`theme: auto (light)`, `theme: light`, `theme: dark`);
  one mode sets the selection for the current REPL without writing config.
  Forced `light`/`dark` stays pinned across resume and sends no mode or
  background query, but its `View` sets the terminal background and foreground
  from the palette (Bubble Tea emits OSC 11/10 and resets them on exit and
  suspend), so `/theme dark` and `/theme light` change the canvas as well as
  the palette. `/theme` with `auto` resets those terminal colors with raw OSC
  111/110 ahead of the background query and re-resolves now, and while the
  selected mode is `auto` a resume after suspend (`SIGCONT`) starts a fresh
  resolution; there is no periodic polling and no focus-regain refresh
  (`View.ReportFocus` stays false). When eligible outside tmux with a
  non-ASCII profile, `/theme auto` and SIGCONT refresh send one Bubble Tea
  `RequestBackgroundColor` query through its input handling and consume
  `BackgroundColorMsg`; the request is tagged with mode and sequence so stale
  replies cannot override a newer selection, its color is converted to
  `ui.RGB`, classified with the weighted-luma threshold, and retained for the
  `TrueColor` user surface. No reply leaves the current appearance unchanged,
  except that leaving a forced mode for `auto` falls back to the non-query
  resolver instead of keeping the forced palette on a reset terminal; tmux,
  `COLORFGBG`, probe-suppressed, and neutral paths resolve immediately. The
  runtime query runs in a command without releasing Bubble Tea's terminal,
  opening `/dev/tty`, or cancelling its input reader; raw response bytes never
  reach rendered output. When `auto` is selected on a native-query-eligible
  terminal, one DECRQM query tests DEC mode 2031; recognized modes enable
  mode 2031 and request `CSI ? 996 n`. Bubble Tea's decoder turns
  `CSI ? 997 ; 1 n` (dark) and `CSI ? 997 ; 2 n` (light) into events;
  cake-repl treats either only as a trigger for a fresh
  `RequestBackgroundColor` query, never as the palette. A report or resume
  that arrives while an `auto` query is pending queues one follow-up refresh
  after the in-flight query resolves or times out rather than cancelling it.
  Reports never reach input, the timeline, or SGR. Unrecognized, permanently
  reset, or unanswered mode probes leave the existing paths with no polling.
  Owned mode 2031 is disabled after the suspend terminal release and before
  the process stops, and after the program exits, and restored on an `auto`
  resume without a second background query. Forced modes trigger no mode or
  background query. A resolved appearance change rebuilds `Model.theme`,
  updates the textarea's focused and blurred prompt/placeholder styles,
  invalidates the Markdown renderer through its appearance cache key, and
  re-renders every cached timeline row (including offscreen rows) through the
  timeline owner's invalidation path, preserving the viewport offset and
  composer value/cursor; an asynchronous change never clears a composer draft
  or the timeline. `-no-color`/`NO_COLOR` still resolve neutral and stay
  styling-free; queried RGB is validated before use and raw response bytes
  never render. A model-requested quit, such as `/exit`, is not blocked by a
  pending background query. A canceled child still gates prompt submission
  and session retargeting until it has been reaped.
- **Key bindings.** `Enter` (newline), `Ctrl+S` (insert a shown suggestion
  when the input is empty; otherwise submit), `Ctrl+C`
  (cancel/quit), `Ctrl+N` (new session), `Ctrl+U` (clear input), `Ctrl+O` (cycle
  tool detail through intent only, arguments, truncated output, and full output,
  starting from intent only), `Ctrl+Y` (copy the last assistant response's raw markdown to the system clipboard), `Up`/`Down` (history), `PgUp`/`PgDn`
  (scroll). The mouse wheel scrolls the timeline, or the composer when the
  pointer is over it in the alternate screen. Timeline scrolling moves the
  app-owned window offset by one viewport height or the configured wheel delta;
  the viewport widget receives only an owned copy of the visible lines, so
  scrolling never hands it the full transcript. `Ctrl+C` cancels an active goal
  or running task, cancels hydration and exits, and quits only when idle;
  `Ctrl+N` cancels a run or hydration and starts a new session. A goal remains
  through a `Ctrl+N` Git check or question and is canceled when the reset or
  switch proceeds. Before resetting, `Ctrl+N` runs a
  cancellable, bounded Git check of the active working directory (the same
  external `git` contract as the app's other helpers, never through cake). For
  a clean worktree whose branch is not `master` (detached HEAD included), with
  a local `master` branch and no merge, rebase, cherry-pick, revert, or bisect
  in progress, it opens a modal status-line question instead of resetting at
  once: `y` switches with a local `git switch --no-overwrite-ignore master`
  and then applies the new-session reset, `n` applies the reset on the current
  branch, and `Esc` cancels `Ctrl+N` leaving the session and any active task or
  hydration untouched. `--no-overwrite-ignore` makes a conflicted ignored file
  a switch error instead of a silent replacement. Other keys and paste are
  swallowed while the question is open. Ineligible checks and errors fall back
  to the ordinary reset; a cwd change during the check re-runs it. A pending
  check keeps the running task or hydration alive, does not start suggestions
  or watches, and does not show an in-flight suggestion that finishes while
  Git is pending; it is canceled by `Ctrl+C`, `Esc`, or `Ctrl+S` with a draft
  or shown suggestion (`Ctrl+C` and `Ctrl+S` then do their ordinary action,
  while `Esc` cancels only the check and resumes held prompt, suggestion, and
  watch starts); other typing proceeds. Accepting `y` while busy cancels and
  waits for the active run, serve owner, or replay child before switching,
  re-checks eligibility, and keeps the current session (with the error) when
  the switch is refused or fails. Prompt submission and retargeting are gated
  while a Git check, question, or switch is pending. `/new` never runs this
  check. A canceled run remains
  resource-busy until its result is settled. While the `/sessions` browser is open its keys are modal:
  `Up`/`Down`, `PgUp`/`PgDn`, and `Home`/`End` move the selection, `Enter`
  resumes the highlighted session, and `Esc`, `q`, or `Ctrl+C` close it.
  Tab-completion state resets on input edits, paste, history recall, clearing,
  submission, new session or resume, and turn start; a stale completion index
  is discarded instead of indexing past its matches.
- **Session browser.** `/sessions` opens an idle-only overlay that replaces the
timeline: a navigable list of this directory's past sessions from the read-only
`cake sessions list --json` command (
[`cake-integration-and-stream-json.md`](cake-integration-and-stream-json.md)).
A bare `-resume` opens the same browser at startup, before the first prompt and
with no hydration: the picker is the startup form of the browser, sharing its
listing, keys, and selection transition. It is idle by construction (a startup
prompt submitted while it is open is consumed by the browser keys, never run),
and the startup listing is model-owned and cancellable exactly like the one
`/sessions` starts.
Each row shows a shortened session id, a relative age, and the sanitized first
prompt; `Enter` pins the next prompt to the selected session through the same
path as `/resume <uuid>`, seeding its summary title and `title_state`, and
`Esc` or `q` closes the list without action. A provisional `fallback` +
`generating` picker seed remains eligible for a post-turn title refresh; a
`-no-session` run seeds no title and skips lookup. The overlay is modal: while
open it consumes keys before the composer, and it keeps
the timeline's height so the composer and status line do not move. Loading,
empty ("no sessions in <dir>"), and failure states render in place of the list
and the hint offers only `esc close`; a selectable list adds the move and Enter
hints. A listing failure is never fatal and never blocks input. `-no-color`
renders it in plain text like every other surface.
- **Startup resume.** `-resume <uuid>` first invokes the read-only
  `cake --output-format stream-json replay <uuid>` command. It hydrates the
  visible timeline before the first prompt; failures show a warning and keep
  the explicit resume pin usable. The replayed `session_meta.working_directory`
  replaces the invocation directory unless `-cwd` was explicit, and the
  startup trust probe waits for that choice. A clean hydration that ends at a
  completed, non-errored turn starts one prompt suggestion when the feature is
  enabled; a failed, canceled, incomplete, or warned replay does not. A bare
  `-resume` hydrates nothing: it opens the startup session picker, pins nothing
  until a row is picked, and leaves the REPL fresh when the picker is closed.
  On a resumed target, cake-repl passes only the run controls that were
  explicitly set on the command line or changed with `/model`/`/profile`; cake
  restores the session's stored `run_config` (profile, sandbox policy, resolved
  `--add-dir`/`--toolbox`/`--mcp-config` paths, tool and skill selections, an
  explicit `--system-prompt` path, and `--no-runtime-context`) and the stored
  working directory. The hardcoded sandbox default and config-derived
  model/profile are fresh-session defaults only. For a session created in this
  process, the creation controls are retained and replayed on a follow-up turn
  until a replay reports a stored `run_config`; an older cake binary keeps the
  same sandbox and profile instead of falling back to config. Restoring the
  directory also reloads and validates its safe `.cake-repl.toml` helper
  opt-outs before the replay can start a suggestion or an automatic watch turn.
  A load or validation failure disables both automatic suggestions and path
  watches, clears queued watch events, and adds one warning without aborting
  the resume. An unavailable replayed working directory marks the hydration
  warned and suppresses an automatic suggestion. A relative `CAKE_DATA_DIR` is
  resolved against the startup run directory before replay, so replay and the
  live turn use the same store after cwd restoration. Empty pass-through values
  are omitted and behave as unset, so they cannot clear a stored choice; start
  a new session to change it permanently. Suggestions use the same effective
  model/profile as the resumed turn, not config defaults. A stored
  `run_config` with no profile is a known empty selection, not a reason
  to fall back to the config profile. The command `main` prints on exit echoes only the
  front-end controls needed to reproduce the REPL (`-config <path>` or
  `-no-config`, `-cake-bin` when it was explicit, and `-cwd` when it was
  explicit) plus any pass-through flag that was an explicit override. A plain
  `-resume <id>` is therefore the normal hint. Display-only flags (`-inline`,
  `-theme`, `-no-color`, `-debug-log`, `-history-file`, `-output-limit`,
  `-max-timeline-items`, and `-tool-color`) are never emitted; boolean display
  flags do not consume the following token while the hint is reconstructed.
  When `/model` or `/profile` changed the selection, the hint replaces any
  startup `-model`/`-profile` flag with the effective selection (`-model <name>`
  / `-profile <name>`, or an explicit `-model ''` / `-profile ''` after
  `default`) so a pasted hint cannot restore a startup or config-supplied value;
  with no selection command, the startup controls are echoed unchanged. Hint
  arguments are shell-quoted; a leading `=` is quoted so zsh equals-expansion
  cannot rewrite the pasted command.
- **Startup project-trust check.** During startup, one read-only
  `cake trust --status --json` probe inspects the effective working directory:
  the configured `-cwd`, or the session's stored working directory once a
  startup resume restores it. When it returns, an `untrusted`, `changed`,
  `invalid`, or unrecognized state adds one
  warning naming the state, authority-bearing files or changes, canonical
  project root, and the `cake trust` command that resolves it. Duplicate
  authority paths/keys and changed paths/change labels are collapsed in
  first-seen order, empty entries are skipped, and distinct changes for one
  path are joined. `trusted` and `not_required` are silent. The warning is
  advisory and never gates input, so it normally appears before the first
  prompt but an immediate submission can arrive first. A non-zero exit, an
  older cake without the command, malformed output, or a timeout is
  debug-log-only. The probe is skipped when
  `CAKE_TRUST_PROJECT=1` or `CAKE_PROJECT_CONFIG=off` is set, because live
  prompts do not depend on the project's persistent trust record. The probe
  never writes the trust
  record or runs `cake trust`. See
  [cake-integration-and-stream-json.md](cake-integration-and-stream-json.md) and
  [session-and-security.md](session-and-security.md).
- **Output rendering.** Timeline item kinds, status line, tool-block format, and
  markdown rendering for assistant messages. User items render as a full-width
  `You` block with an amber `▌` gutter on every row; prompt text stays sanitized
  plain text, not Markdown. Under ANSI-256 and TrueColor the block paints a
  subtle adaptive light/dark surface across the frame width; ANSI-16 renders
  the amber gutter and `You` without a surface, and `-no-color` keeps the
  uncolored `▌ You` and gutter as the structural cue. Assistant items render as
  `Cake` sections, and assistant Markdown stays selectable without a gutter.
  The composer prompt and the user gutter/`You` share an amber accent. `Cake`
  and the model name use teal. Tool names and live activity use violet, with
  bold for the live activity.
  Appearance is resolved separately from color capability by `-theme` or config
  `theme` (`auto`, `light`, or `dark`; default `auto`; invalid values fail at
  startup), and `/theme [auto|light|dark]` changes it during the session
  without restarting it. An asynchronous appearance change never clears a
  composer draft or the timeline. A forced choice stays pinned; `auto`
  re-resolves on `/theme auto` and suspend resume, without polling. In `auto`,
  inside tmux cake-repl reads tmux's detected client theme and does not send an
  OSC query; startup outside tmux queries the terminal background with OSC 11,
  and either startup path falls back to `COLORFGBG` when unknown. An unknown
  result resolves to a neutral
  terminal-palette appearance (default foreground, ANSI colors, bold/underline,
  no hardcoded RGB or filled surfaces), never dark by assumption. Light and
  dark palettes give every `ui.Theme` semantic role explicit per-profile
  values; muted theme roles use explicit colors for full-color profiles and
  faint only as the ANSI-16 fallback, while Markdown muted roles use the ANSI
  muted color in ANSI-16. Markdown and Chroma styles are generated from the
  resolved palette, and the Markdown renderer cache key includes appearance;
  a runtime appearance change rebuilds the theme, composer prompt/placeholder
  styles, Markdown cache, and every cached timeline row through the timeline
  owner's invalidation path. In TrueColor, a queried background derives the
  user-message surface only when it matches the resolved appearance and the
  derived color keeps that luma classification; otherwise the theme uses the
  palette's light or dark surface, so a light palette never keeps a dark
  user-message block and a known appearance always keeps a fill. ANSI-256
  always uses the palette's light/dark surface for those appearances, while
  ANSI-16 and neutral omit it. Forced `light`/`dark` also
  set the terminal background and foreground from the palette through `View`,
  so the canvas and user-message fill match the palette; `auto` leaves the
  terminal canvas alone. `-no-color` and a non-empty `NO_COLOR` win and
  emit no styling, including for runtime `/theme` changes. Query-derived RGB is
  strictly validated before any SGR is generated; raw terminal response bytes
  are never embedded in output. Runtime `/theme auto` and SIGCONT refreshes
  outside tmux and with a non-ASCII profile use Bubble Tea's
  `RequestBackgroundColor` command and `BackgroundColorMsg` through its input
  handling; the terminal is not released or `/dev/tty` opened, forced modes
  send no mode-2031 or background query, and no reply leaves the current
  appearance unchanged (except the forced-to-`auto` timeout fallback). With
  `auto` on a native-query-eligible terminal, DEC mode 2031 light/dark reports
  are decoded through Bubble Tea's input path and only trigger the same native
  background query; they never select a palette from the OS preference or
  appear in output. Reporting is enabled only after a DECRQM mode check
  recognizes the mode, and is cleared on suspend or exit when owned.
  The project and primary shortcut are bold. Separators and secondary hints are
  dim. Expanded tool output uses the terminal's normal intensity by default.
  A live reasoning event briefly changes the activity to `Thinking` until the
  next event. Replay omits this activity and reasoning payloads stay hidden.
  A path-watch trigger renders as one `↻` info-styled row,
  `watch "name" · N new file(s) · starting automatic turn`, never as a user
  row. A resumed user message beginning with the reserved `[cake-repl-watch]`
  marker renders as `↻ watch · automatic turn from session history` instead of
  a user row. A goal automatic turn renders as one `↻ goal · turn N/10 ·
  automatic turn` info-styled row and no user row; a resumed user message
  beginning with `[cake-repl-goal]` renders as `↻ goal · automatic turn from
  session history`. Goal status is also available as a multi-line `/goal` info
  row (state, turn count, prompt, latest reason). Pending tool headers show
  `(running)` until the call settles.
  Successful tasks leave a short duration in the conversation. Failures retain
  their reason. Session IDs, next-run details and full completion statistics
  are available through `/session`.

  The footer shows project, model and context on the left and available keys
  on the right. Unsaved and pending-fork modes, an active goal's turn count
  (`goal N/10`), and a background suggestion's or goal evaluation's elapsed
  time (`suggesting 3s`, `goal checking 3s`) are shown when applicable. Fit
  complete fields to terminal cells, preserving the primary action and
  exceptional modes first, then the model and context fields before truncating
  the project/title label. The
  displayed model uses the reported model configuration name or provider
  identity, falling back to the selected model. The context
  field is cake's newest complete main-agent `turn_usage` measurement, rendered
  compactly as `132k/1M` (the attempt's input tokens over the configured
  window) or as a bare `132k` when the model configures no window. Partial usage
  records are ignored, the field is omitted when no complete measurement or
  checkpoint estimate exists, and a new session, resume switch, or
  `/model`/`/profile` change clears it so a stale figure never crosses into
  another session's or model's status line. A replayed `compaction` record and
  a live committed native checkpoint or `compaction_end` seed the field from
  the after figure (a bare live checkpoint uses its `after_tokens`); either is
  prefixed with `~` (for example `~24k/200k`) because it is an estimate rather
  than a provider measurement, and it excludes fixed request overhead, so the
  first post-compaction status can read lower than the next provider input. A
  newer complete `turn_usage`, replayed after the checkpoint or reported by a
  live turn, replaces it. Each checkpoint also adds exactly one `i` info marker
  at its physical timeline position, for example
  `context compacted ~118k -> ~24k, 4 records retained`, and never expands the
  checkpoint's retained tail into duplicate conversation or tool items. A live
  native compaction first shows one
  `context compaction started · <trigger>, ~<before> before` notice whose
  estimated token count carries the same `~` prefix; a
  checkpoint under that notice adds no second row, and a `committed`,
  `no_op`/`no_fit`, or `failed` end resolves it into one outcome row (the
  marker above, an explicit `context compaction skipped: …` row, or a
  warning). A live outcome row appends ` · <elapsed>` when the end reports
  `elapsed_ms` (or the start-to-end wall time when absent), for example
  `context compacted ~118k -> ~24k, 4 records retained · 1.5s`; a bare live
  checkpoint uses `summary_time_ms`. Trigger, cause, strategy, fallback,
  summary usage, elapsed, and failure-class diagnostics stay in `-debug-log`,
  and the summary text is never rendered. A start interrupted before its end
  becomes a canceled or incomplete warning. No start notice may outlive its
  operation.

  A single divider separates the conversation from the input. One blank row
  separates the input from the status line. The composer
  grows from one to eight display rows as the draft wraps. Activity replaces
  the empty input while busy and moves onto the divider when a draft is
  visible. Running tasks show whole seconds on spinner ticks.
  When a prompt suggestion is showing, the empty composer renders it as dim
  placeholder ghost text and the footer reads
  `Ctrl+S insert suggestion · type to hide`; the textarea value stays empty,
  so typing inserts only the user's characters. Typing and history recall hide
  the ghost and clearing the composer restores it, including after walking back
  to the saved draft; tab completion, prompt submission, a new session, a
  resume, and quit discard it. `Ctrl+N` keeps a shown ghost through its Git
  check and question; an in-flight suggestion that finishes while Git is
  pending is not shown. The reset discards the ghost and cancels the request,
  while `Esc` at the question or canceling the check leaves a shown ghost in
  place. Slash commands other than `/new`, `/resume`, `/sessions`, and `/exit`
  preserve the ghost across submission. `Ctrl+S` fills the composer with the
  suggestion instead of submitting it, and a second `Ctrl+S` submits. The
  filled text remains ordinary input: while its composer value exactly matches
  the filled text (including leading and trailing whitespace), submit bypasses
  slash-command parsing, and any edit restores normal command parsing. The
  ghost itself is never parsed as a slash command. Pasted, recalled, or
  programmatically loaded composer text is capped cumulatively at 1,000 logical
  lines and 1 MiB across paste, history, and programmatic loads; paste accounts
  for the existing draft, and truncation is rune- and line-safe with a warning
  for paste and suggestion fill. While a goal is active, normal prompt
  suggestions are neither started nor shown; when the goal ends after a completed
  turn, a normal suggestion starts immediately if eligible. Queued path-watch
  turns wait while a goal is active, a non-empty composer holds the goal's next
  automatic turn, and submitting a manual prompt cancels the goal.
  The footer's left metadata shows the project directory (joined with the
  session title when known), model, context usage, mode, and background
  activity. The primary shortcut and exceptional modes are fitted first, then
  model and context, and the project/title label uses the remaining cells: an
  oversized title truncates with `…` while keeping the project name, the
  title is dropped before the project name, and only a budget narrower than
  the project name itself truncates it.
  The footer advertises only
  actions the current gate accepts: send and newline while idle;
  `Ctrl+C cancel · Ctrl+N new session` while a task is in flight;
  `Ctrl+N new session` while one drains;
  `Ctrl+C exit` while a session owner is stopping (`stopping session`);
  `Ctrl+C exit · Ctrl+N new session` during history hydration; the browser's
  move, resume, and close keys while it is open; and a wait notice while
  exiting. During the `Ctrl+N` Git check the status line reads
  `checking git worktree…`; the modal branch question replaces the metadata
  with `branch <name> is clean — switch to master for the new session?`
  (`detached HEAD is clean — …` when detached) and the right-aligned
  `y switch · n stay · esc cancel`; while a switch is pending it reads
  `switching to master…`. Those status lines are sanitized single-line text
  that truncate the question before the key hints and render plain under
  `-no-color`. While the TUI is running, the terminal
  title is `<session title> | cake` when the active session has a title, or
  `cake: <working directory>` otherwise, using the directory selected by
  `-cwd`, a restored resume directory, or the startup directory by default,
  with the home directory prefix shortened to `~` in the fallback.
  The title carries a spinner frame while a task is in flight (the composer's
  spinner frame, advancing on the same tick), `[loading]` while
  history hydrates, `[stopping]` while a canceled run, replay, or retiring
  session owner drains,
  `[browsing]` while the session browser is open, and `[exiting]` while the
  REPL waits for children to exit;
  idle has no marker. The title never
  names a state the REPL has left: `View` declares it on every frame from the
  current presentation state, so Bubble Tea applies it on transitions and
  renderer restarts, and `main` writes the idle title sequence — carrying the
  last known session title — once the program returns, which covers the exits
  the model never observes (SIGINT, SIGTERM, a recovered panic). That sequence
  is written only to a terminal, never into redirected output.
  The session title comes from the optional `title`, `title_source`, and
  `title_state` fields of the read-only `cake sessions list --json` listing: an
  older cake omits them and keeps the working-directory title and first-prompt
  picker preview. The active-session lookup reads only that session with
  `cake sessions list --json --session <UUID>`; a cake without `--session`
  (exit 3 for the validated UUID) falls back once to the full listing for the
  process. The lookup is model-owned and cancellable; it runs when a resume
  target is selected or its stored directory is restored, and the first turn of
  a new session polls it after the streamed user message is observed: a
  fallback title from the first prompt appears as soon as the prompt is
  persisted, and the lookup keeps refreshing while `title_source` is `fallback`
  and `title_state` is `generating`, including across a turn end under a live
  serve owner. It stops when a generated or manual title arrives, `title_state`
  is no longer `generating` (unknown future values are final), the target
  changes, the lookup fails, or the REPL exits; a cake without `title_state`
  keeps the older bounded poll that stops at turn end or the 20-second window
  covering cake's 15-second title-generation timeout. A picker selection seeds
  the known summary title and `title_state` without another listing; a
  provisional `fallback` + `generating` seed remains eligible for a post-turn
  lookup, while `-no-session` clears any seeded title and skips lookup. `/new`,
  `Ctrl+N`, and a retarget clear or replace the title immediately, and a lookup
  failure stays debug-log-only with no timeline warning.
  `-no-color` /
  the Ascii color profile must keep producing usable ASCII output. Markdown
  renders via glamour with compact REPL-themed headings, quotes, links, code,
  and emphasis, except GFM table blocks, which `internal/ui` renders locally
  from the goldmark table AST through lipgloss so they can carry row rules.
  Tables keep the theme's inline cell styles and footer link behavior, use a
  bold accent header under color profiles, and draw a muted rule under the
  header and between every pair of data rows. Under the ASCII profile the
  header is plain, table glyphs are `-`/`+`/`|`, other emphasis uses text
  markers, and all ANSI is stripped. Under a color profile,
  each visible ASCII `http(s)` URL that appears as a complete standalone token,
  including one wrapped in markdown emphasis, is wrapped in a generated OSC 8
  hyperlink naming that same URL, so a URL glamour hard-wraps across lines is
  openable from every visible fragment and the terminal's link preview shows
  the full destination. Wrapped fragments continue across direct newlines and
  blockquote decorations; trailing prose punctuation and brackets stay outside
  links. A visible URL that is a prefix or suffix of a longer token, or text
  with non-ASCII URL characters, stays unlinked; a markdown link is linked only
  when its visible label is the standalone URL itself. Brackets and
  fragment markers (`(`, `)`, `#`, `{`, `}`, `^`, `|`) end the URL only when the
  source does not resume URL text after them. Markdown fallback output and empty
  input are sanitized before return, and the Ascii profile emits no hyperlinks.

  Tool-block headers
  (tool name plus argument summary) wrap to the terminal width instead of
  truncating, with continuation lines indented under the argument column; long
  single tokens (e.g. paths and bash commands) hard-wrap so the full content
  stays visible. Multi-line bash commands show their first and last non-empty
  lines joined by an ellipsis, so setup lines (`cd`, `export`) never hide the
  actual payload. When the arguments include an `intent` string, the header
  shows that sentence instead. At the arguments level and above, every tool
  that has an intent keeps its technical summary as a dim second line; the
  intent-only level shows the header alone. Intent is collapsed to one line,
  capped at 160 cells, and sanitized with the rest of the header. Calls without
  intent show the summary in the header at every level, and their extra summary
  lines (for example `Edit` previews) appear from the arguments level up.
  All timeline and status-line text is sanitized before styling: ANSI escape
  sequences are stripped, tabs expand to the next eight-column stop, and
  remaining C0/C1 controls are dropped, so tool output renders as plain text
  without its own colors. Assistant markdown is scrubbed a second time after
  glamour renders it, because decoding unescapes HTML character references
  (`&#7;`, `&#27;[2J`) into exactly those controls; the rendered markdown keeps
  only the reviewed SGR that carries the theme's styling, and `-no-color`
  strips it all. Generated OSC 8 hyperlinks are added only after that scrub, in
  the narrow form this guardrail defines: http(s) destinations, and link text made of
  the URL's own visible characters. This is the default and cannot be turned off
  implicitly. The one exception is the opt-in `-tool-color` (config
  `tool-color`, default false): tool *output* blocks then keep SGR (`CSI... m`)
  sequences whose parameters are in a reviewed set, with embedded resets
  followed by the enclosing style so the theme does not bleed; every other
  escape family and every other item kind stay stripped, and `-no-color` /
  `colorprofile.ASCII` (`-no-color` or a non-empty `NO_COLOR`) forces stripping
  regardless. Note that cake runs tools with
  piped stdout, so only commands that force color (`git diff --color`,
  `rg --color=always`) emit SGR at all. See
  [`session-and-security.md`](session-and-security.md).
  Argument detail and tool output are hidden by default: a tool call shows its
  header only. `Ctrl+O` cycles every tool block through four session-wide
  detail modes: intent only (default), arguments, truncated output, and full
  output, in the cycle order intent only → arguments → truncated → full →
  intent only; from the intent-only start the first press shows arguments and
  the second shows truncated output. Truncated mode caps output at the
  configured output limit (default 2000 bytes) on rune boundaries.
  Independently, at most the first 1 MiB of any single tool result is
  *retained* for the session, cut at ingest with the same "… truncated (N bytes
  total)" marker, so one oversized result cannot pin tens of MB of memory.
  Full mode ignores the output limit and shows everything retained (including
  the ingest-cut marker when bytes were dropped). It renders the retained text
  without padding each line to the panel width, so the cached form stays
  proportional to the retained payload instead of growing by terminal width ×
  lines; interior blank lines stay blank and no content is dropped. The current
  mode also applies to tool blocks added later and survives `/clear`. Only tool
  items are re-rendered on toggle; cached non-tool renders and the viewport
  scroll offset are preserved. A failed tool's message lives in its output, so
  the intent-only and arguments modes hide it until the user cycles output on;
  the stream has no error flag and its text must not be parsed.
  `Ctrl+Y` copies the raw markdown source of the most recent `KindAssistant`
  timeline item (skipping trailing tool/completion items) to the system
  clipboard via the platform helper: `pbcopy` on macOS, `xclip`/`xsel` on
  Linux, `clip` on Windows. The copy is user-initiated and one-shot, so raw
  stream content leaves the REPL only on an explicit keypress, never
  automatically. The outcome is reported as a timeline item: an info notice
  with the copied character count on success, a warning when no assistant
  response exists yet, or an error when the clipboard helper fails.
  `/session copy` uses the same helper and reporting to copy the full session
  UUID instead, so the id can be reused for `-resume`/`-fork` while the status
  line and timeline keep the shortened form (a warning when the REPL knows
  neither a reported session id nor a resume pin yet).
- **Live session output.** A serve owner drives the timeline like a one-shot
  run: task records between `task_start` and `task_complete` render the same
  rows, and `idle` settles the turn. A queued prompt appends one info row
  `prompt queued (position N, depth M)`. A rejected prompt appends
  `cake serve rejected prompt (<code>): <message>` and leaves the owner usable;
  a fatal error, ready identity/cwd error, or owner exit appends the generated
  failure row and retires the owner. An interruption appends the usual
  `canceled` warning, never `task failed`. A draining canceled task
  (`stopping task`, hint `Ctrl+N new session`) takes precedence over a retiring
  owner; once the run settles, the stopping owner shows `stopping session` with
  hint `Ctrl+C exit` and title marker `[stopping]`, and prompts and retargets
  are refused until it exits. Live compaction rows and
  their elapsed suffix follow the rules above; diagnostics stay in the debug
  log and summary text is never rendered. MCP server status is quiet for
  `ready` and `deferred`; an `unavailable` server renders one warning
  `MCP server "<name>" unavailable (<reason>) · <hint> · /mcp reconnect <name>`
  (or the external-repair-and-restart wording when the owner does not
  advertise `mcp_reconnect`) containing only the safe server, state, reason,
  and optional hint from the control frame. Repeated failures for one server
  coalesce into that row; an explicit request appends ` · reconnecting…`, a
  failed reconnect stays visible, and recovery or owner retirement clears it.
  A rejected `mcp_reconnect` appends `MCP reconnect rejected (<code>): <message>`;
  no request is sent without a live ready owner and the advertised feature.
  A failed `mcp_reconnect` write reports `cake serve: sending mcp_reconnect:`
  with the write error and stops the owner. An active task settles as a failure
  with `; active task stopped`; a task already being canceled keeps its
  `canceled` outcome and warning and still shows the write error.
  Fallback to one-shot is silent, and the fallback turn's answer renders
  normally. `-no-color` keeps all of these readable.
- **Terminal status reports.** On a terminal, cake-repl emits OSC 7501
  Program Status Protocol revision 0.4 root records with `app=cake-repl` on
  every report, no `id`, `state` first, `kind=question` paired with `blocked`,
  and `ESC \` termination: `idle` once at startup and immediately on user
  cancel or when a branch-switch confirmation is answered with no turn active
  (draining stays `idle`), `working` when a live turn starts and throughout
  internal retries or when a branch-switch confirmation is answered during an
  active turn, `done` after a settled successful turn, `error` after a settled
  failure with a generated `msg`, and `blocked` with `kind=question` while the
  branch-switch confirmation is open, carrying the generated question as
  `msg`. There is no `permission` or `auth` kind, `clear`, `progress`, `title`,
  or feature detection query. `msg` is generated text only, never raw prompt,
  assistant, tool, stream, or captured stderr content; control characters and
  whitespace runs collapse to one space, the ends are trimmed, text is
  shortened on a UTF-8 boundary to 2048 decoded bytes, standard-base64 encoded
  as one line, and omitted when empty. Reports need no flag or config, are best-effort, and
  never enter session records, stream-json, redirected output, or rendered UI.
  The existing `stdoutIsTerminal` gate in `main` is the only enablement; writes
  go to stdout through a `tea.Cmd` emitter, are cursor-neutral so alt-screen and
  `-inline` frames stay intact, and carry a model-owned sequence so a stale
  state cannot overwrite a newer one. A SIGCONT resume bumps the sequence and
  re-emits the unchanged current record, including a blocked question's `msg`,
  so a working or blocked state lost at the shell prompt is recovered without
  a state transition. The branch-switch confirmation is the
  only non-turn state that reports (`blocked` with `kind=question`); history
  hydration, stopping drains, the browser, suggestions, goal evaluation,
  exiting, and turn-less exits emit no spurious outcome. The terminal title and
  `main`'s exit title reset stay separate and never emit a status report.
- **Live-region width margin.** The live region — viewport, composer, session
  browser, confirmation line, and status line — renders into a frame width two
  columns narrower than the terminal (`frameSafetyColumns` in
  `internal/app/model.go`) so a glyph the terminal measures wider than
  `charmbracelet/x/ansi` (a text-default emoji such as U+261D is one cell to
  x/ansi and two cells to utf8proc-based terminals) cannot wrap a row and leave
  stale output behind. Nothing is written while the app is idle; there is no
  periodic whole-frame repaint, and resize or layout changes rebuild the frame
  from the current model through the timeline invalidation path.
- **Inline rendering.** `-inline`  omits the alternate screen and
  renders the live region below the terminal height, so recent terminal
  history stays visible above the REPL. The timeline viewport is capped
  (at most `inlineViewportMax` rows and at most half the terminal), and once
  the program returns `main` erases the composer rows — TTY-guarded, like the
  title reset — so the timeline region, the resume message, and the shell
  prompt are adjacent. The alternate screen remains the default. Mouse
  reporting stays on, so the wheel scrolls the timeline and terminal history is
  reachable through the terminal's own scrollback keys. Composer wheel
  scrolling is alternate-screen only: the inline frame has no fixed screen
  origin, so a wheel position cannot be mapped to the composer. An external suspend
  parks the suspension on the alternate screen, so the shell's own
  job-control output never lands in the live region and the resumed frame is
  rewritten in place; the consequence is that shell output produced while the
  REPL is stopped is discarded on resume, and the resumed frame can sit above
  blank rows when the window grew while stopped.

## Verification focus

- `just ci` for any change to flags, commands, key bindings, or render kinds.
- For a path-watch change, drive the REPL with a temporary watched directory,
  a temporary explicit `-config`, and a fake or real cake engine: assert the
  first-scan baseline, an idle automatic turn, a report arriving during a run
  is queued without interruption, a composer draft holds the auto-turn, the
  timeline shows `↻` and no user row, and a `-resume` replay of a marked
  prompt renders the watch provenance row.
- For a goal-loop change, drive the REPL with a fake cake engine and a fake
  goal-capable `cake-suggest` script from a temporary directory outside the
  repository: verify `/goal <prompt>` submits the trimmed prompt once without
  slash parsing; each successful turn calls the helper once with `-goal` and
  the pinned session id; `goal_met:true`, no suggestion, a repeated suggestion,
  a helper failure or timeout, malformed or conflicting goal fields, a failed
  or canceled turn, and the 10-turn cap each stop the loop; automatic turns
  start with `[cake-repl-goal]`, include the goal, latest reason, and suggested
  prompt with untrusted labels, bypass slash parsing and prompt history,
  render one `↻ goal` row, and replay as the goal provenance row; a composer
  draft holds submission until cleared; `/goal` status, `/goal stop`, `Ctrl+C`,
  a manual prompt, `/new`, a `Ctrl+N` reset, a changed `/resume` target, a
  `/model`/`/profile` change, a restored helper-config change, and quit cancel
  the goal; normal ghost suggestions and queued watch turns are held while a
  goal is active, and an eligible normal ghost suggestion starts as soon as the
  goal ends (including after `goal_met`); `-no-session` refuses goal mode; the
  footer shows `goal N/10` and `goal checking Ns`; and restarting the process
  loses the goal. No real model call is required.
- For live-session output, drive a fake serve engine through tmux and capture
  the idle/working/stopping states, a queued row, a rejected prompt, an
  interrupted turn, a mid-turn owner exit, and a compaction row with elapsed;
  confirm summary text never renders and `-no-color` stays readable. Include
  MCP status frames: healthy or deferred servers stay quiet, repeated
  failures coalesce, explicit reconnect shows pending and either keeps the
  warning on failure or clears it on recovery, a rejected reconnect renders
  its code, owner replacement clears pending and warning state, and an older
  owner explains external repair and restart without sending a frame. Confirm
  a reconnect write failure settles an active task as a failure, a write failure
  during cancellation keeps the canceled warning and also shows the error, and
  a successful reconnect after the warning was trimmed from a bounded timeline
  leaves unrelated rows intact.
- For UI/output changes, capture a terminal screenshot for the handoff with the
  [`drive-tui`](../../.agents/skills/drive-tui/SKILL.md) skill: it launches the
  built binary in a headless tmux pane, so the procedure is repeatable.
- For appearance/theme changes, capture forced `light`, `dark`, `auto`, and
  unknown/neutral appearance under TrueColor, ANSI-256, ANSI-16, and
  `-no-color`, including an OSC 11 response when probing changes. For live
  switching, capture `/theme auto|light|dark` with existing timeline rows and a
  composer draft, plus SIGTSTP/SIGCONT resume under `auto`: forced modes must
  issue no mode-2031 or background query but must set OSC 10/11 from the
  palette and reset them (OSC 110/111) on exit, on suspend, and before an
  `/theme auto` background query; a forced or unknown-background theme must
  fill the user-message block with the palette surface rather than omitting it
  or keeping the other appearance's surface, an auto change must re-render
  cached rows and composer styles without clearing the draft, a runtime auto
  query must issue one native OSC 11 query without releasing or re-acquiring
  the alternate screen or opening `/dev/tty` (a SIGCONT resume still
  re-acquires the terminal through `RestoreTerminal`), a no-reply query must
  leave the appearance unchanged except that leaving a forced mode falls back
  to the non-query resolver, raw OSC response bytes must not appear in
  rendered output, one clean refresh must follow resume, overlapping 997
  reports must leave one query in flight with one queued follow-up, and no
  focus-report enable sequence (`\x1b[?1004h`) is emitted. Also verify DEC mode
  2031 (DECRQM): a
  recognized reply emits `\x1b[?2031h` and `\x1b[?996n`, while an
  unrecognized, permanently reset, or unanswered reply emits neither and never
  polls; `\x1b[?997;1n` and `\x1b[?997;2n` trigger one fresh background query
  and never enter input, the timeline, or SGR; an owned mode is cleared on
  suspend and exit and restored on `auto` resume without an extra background
  query. Also verify a forced startup mode issues no background or mode query
  (but sets its terminal colors), that `-no-color` emits neither OSC 10/11 nor
  SGR, that an idle session polls no queries, and that the startup `/dev/tty`
  probe with a descriptor above `FD_SETSIZE` resolves without a panic.
- For inline-mode changes, drive the real binary in a terminal at 80x24 and
  after a resize: check that history stays visible above the region, that the
  region respects the cap, and that exit leaves the timeline region and no
  composer rows. The capture is the evidence.
  Use the `drive-tui` skill for the mechanics, and pre-fill the pane with output
  before launching so there is history above the region to check.
- For terminal-ownership or suspend changes, drive both render modes through an
  external SIGTSTP and `fg` — idle, with a run in flight, and with the
  branch-switch question open — and capture the resumed frame plus the pane's
  termios and `#{mouse_any_flag}` before, during, and after. Confirm each resume
  emits a fresh OSC 7501 record for the current state, including the blocked
  question's `msg`. The resumed frame must show one composer, one status line,
  and the conversation, and `Up` must recall history rather than echo `^[[A`.
- Manually sanity-check with `just run -no-color` when touching theming.

## Common failure modes

- **Serve output drift.** Keep serve control outcomes aligned with the
  timeline: accepted and queued prompts show `prompt queued (position N, depth
  M)` once, a rejected prompt is an error row while the owner stays usable, an
  interrupted turn is `canceled` not `task failed`, an owner exit is a failure
  row, and a stopping owner shows `stopping session` with `Ctrl+C exit` once no
  draining task state is showing. Keep
  compaction elapsed on the outcome row and diagnostics in the debug log. MCP
  warnings use only safe server/state/reason/hint text, coalesce per server,
  show the pending indicator while an explicit request is in flight, clear on
  recovery or owner replacement, and never advertise or send reconnect without
  the advertised feature. A failed reconnect write reports the write error,
  settles any active task as a failure, preserves an in-progress cancellation
  while still showing the error, and never abandons the turn.
- **Docs drift.** Flags and config behavior must agree across `README.md`,
  `docs/config.md`, `docs/features.md`, this guardrail, and `AGENTS.md`. Slash
  commands and key bindings must agree across `README.md`, the `HelpText`
  constant in `commands.go`, and `AGENTS.md`/routing. Update the applicable
  surfaces together.
- **Coupling a watch to one tool's inbox.** A path watch observes only names,
  sizes, and mtimes. Do not read file contents, parse a report schema, delete
  or move files, or advance a tool's cursor in cake-repl; that duplicates the
  owner's delivery and can lose or replay reports. The subagent inbox is one
  configured source, not a hard dependency. Start the configured turn and let
  the tool or its hook deliver.
- **Starting a watch turn over user input.** Start only while idle, with an
  empty composer, no live or draining run or replay, and no active goal. Queue
  a busy arrival and never interrupt the running turn; a draft holds the
  automatic turn, and queued watch turns wait while a goal is active. Skipping
  these gates spends quota and takes control away from the user.
- **Extending a goal loop past its bounds.** Keep goal state in memory only:
  never persist it, resume it automatically, or run it in a background or
  headless host. Keep the 10-turn cap including the first prompt, stop on helper
  failure, timeout, malformed or conflicting goal fields, no suggestion, a
  repeated suggestion, or a failed or canceled turn, and never add a goal retry
  beyond `cake-suggest`'s single stale-capture recovery. Submit only a validated
  suggestion, never execute model-generated text as a slash command, never
  submit over a composer draft, and label the model-generated reason and
  suggestion untrusted. Never re-parse the `/goal <prompt>` prompt as a command.
  Refuse goal mode under `-no-session` or without a helper executable, and never
  fall back to reading session files. Suspend normal ghost suggestions and hold
  watch turns while a goal is active, resume an eligible normal suggestion
  immediately when the goal ends (including after `goal_met`), and make every
  cancellation path (manual prompt, `/goal stop`, `Ctrl+C`,
  session/model/profile/helper change, quit) cancel and drain the goal
  evaluation child.
- **Color assumptions.** Don't hardcode escape codes; go through `internal/ui`
  theme/lipgloss so `-no-color` (`colorprofile` ASCII) still works. Resolve
  appearance explicitly from the resolved `colorprofile.Profile` rather than
  relying on lipgloss background detection or assuming dark when unknown. Keep
  the user surface to ANSI-256/TrueColor and preserve the gutter and `You`
  without color; the surface must follow the resolved palette in every
  non-neutral full-color profile (derive from a matching queried background or
  use the palette surface), never stay dark under a light palette or drop out
  when forced. Runtime
  appearance changes must update `Model.theme`, both textarea styles, the
  Markdown cache, and every cached timeline row through the timeline owner's
  invalidation path; never perform terminal I/O from Update/View, use Bubble
  Tea's `RequestBackgroundColor` command for runtime auto refresh, and keep a
  pending reply from overriding a newer selection. Forced modes stay pinned and
  send no mode-2031 or background query, but set the terminal background and
  foreground through Bubble Tea's `View`; reset those colors with raw OSC
  110/111 ahead of any `auto` background query and fall back to the resolver
  when that query times out. Only `auto` re-resolves on `/theme auto` and
  resume, never on focus events (`View.ReportFocus` stays false); queue a
  follow-up refresh instead of cancelling an in-flight query.
  When adding terminal light/dark notifications, use Bubble Tea's input
  decoding rather than a second reader, treat `997` values only as re-query
  triggers, probe mode 2031 before enabling it, never poll, clear an owned
  mode after releasing the terminal for suspend (before stopping) and on exit,
  and never turn the reported OS preference into a palette or SGR.
- **Width/layout regressions.** The timeline owner keeps the items and their
  cached renders in step; width changes rebuild every row, `/clear` and a new
  session drop both, and `Ctrl+O` re-renders only tool rows. Don't bypass the
  owner.
- **Truncation surprises.** Respect rune-safe truncation; never cut mid-rune.
- **Mistaking a build for proof that output is right.** Nothing here drives
  the program, a real terminal, or a real cake stream automatically. For a
  rendering change, the evidence is the capture or the driven session named
  above, plus a note on what was not exercised.

## Related docs

- [`cake-integration-and-stream-json.md`](cake-integration-and-stream-json.md) — event source.
- [`session-and-security.md`](session-and-security.md) — `/new` `/resume`, `-debug-log`.
- [`../config.md`](../config.md) — config keys and precedence.
- [`../features.md`](../features.md) — compaction, suggestions, goals, watches.
- [`../../README.md`](../../README.md) — the front door these mirror.
