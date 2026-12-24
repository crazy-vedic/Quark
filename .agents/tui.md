# TUI

The interactive terminal UI is built with bubbletea (Elm architecture: Model / Update / View) in `internal/tui/`.

## Core Files

| File | Role |
|---|---|
| `model.go` | State struct, initialization, mode constants |
| `update.go` | Message handling, state transitions |
| `view.go` | Rendering (lipgloss styling) |
| `theme.go` | Model-owned semantic styles and widget styling |
| `request_editors.go` | URL, method, headers, body editing |
| `params_editor.go` | Query param editor (reuses the header pair editor; URL is the source of truth for enabled params) |
| `header_toggle.go` | Switching request headers on and off; disabled ones live in `Params.disabled_headers`, not `Headers` |
| `method_editor.go` | Typed HTTP method input (`edit_method`): validation, commit, cancel |
| `path_editor.go` | Path param editor: one row per `:name` URL segment, values stored in `Params.path_values` |
| `body_form_editor.go` | Body type cycling (`Y`) and the form-urlencoded field editor (reuses the header pair editor state) |
| `auth_editor.go` | Auth type/config editing |
| `env_mode.go` | Environment variable management |
| `list_viewport.go` | Scrollable list component |
| `interfaces.go` | Narrow interfaces for executor, searcher, importer |
| `test_api.go` | Test-only helpers exported for harness; behind the `quarktest` build tag so release builds omit it |
| `request_tabs.go` | Request tabs: parking and loading a tab's state, routing async messages to their tab, saving and restoring open tabs |
| `request_tab_bar.go` | Tab bar layout, rendering and clicks; the unsaved edits question |
| `openapi_import.go` | OpenAPI import dialog: path prompt, then a scrollable result with every warning |
| `mouse.go` | Normal-mode mouse hit-testing and handlers |
| `mouse_fragments.go` | Tells a typed `[` from a piece of a split mouse report |
| `layout.go` | Shared pane geometry for view + mouse |
| `key_hints.go` | Contextual key hints: current context, ranking, fitting to a width |
| `key_hint_sets.go` | The registered hints of every pane, modal and field editor |
| `key_hint_usage.go` | Counts hinted actions, freezes the hint order, schedules saves |
| `pane_resize.go` | User pane sizes: clamping, size keys, border drag, saving |
| `overflow_debug.go` | Visual overflow detection + `--debug` logging |

## Mouse Support

Enabled via `tea.WithMouseCellMotion()` in `launchTUI`. Mouse is active only in
**normal mode** (overlay modes stay keyboard-only).

| Area | Mouse behavior |
|---|---|
| Request tab bar | Click shows a tab, `×` or middle click closes it, `+` opens an empty one, `‹` `›` go to the neighbour |
| Sidebar | Click select/expand; middle click or ctrl+click opens a request in a new tab; wheel scroll |
| Border between panes | Drag to resize; a click without moving focuses the pane |
| Request pane | Method badge, URL, send, editors, body wheel |
| Response pane | Tab bar clicks (Body/Headers/Raw); wheel cycles execution history; history popup row clicks when viewing older runs |

## Model Structure

The TUI model holds:

- **Navigation:** selected collection, request, sidebar scroll offset
- **Panes:** sidebar (collections/requests), request editor, response viewer (find `f`, jq filter `|`; the filter runs in a tea.Cmd and stale results are dropped by sequence number)
- **Modes:** normal, search, help, import, env, schedule, auth editing, jump (labels on focus targets from `jump_mode.go`; state in `Model.jump`, targets computed when the mode opens)
- **Execution state:** in-flight request, last result, temp file path
- **UI state:** error messages, tmux warning flag, search query/results

Constructed via `tui.New(tui.Deps{...})` — all dependencies injected from `launchTUI` in `main.go`.

### Request tabs

`Model`'s request, editor and response fields always hold the shown tab. The
other tabs are parked in `m.tabs`: `parkTab` moves the fields there and `loadTab`
moves them back. Rules for new code:

- State that belongs to one request goes into `requestTab`, `parkTab` and
  `loadTab`. Create its widgets in `newRequestEditor`, `newPairEditor` or
  `newResponseState`: bubbles widgets share pointers with their copies, so a new
  tab must not start from a copy.
- A message that belongs to a tab embeds `tabTag` and has a case in `tagTabMsg`.
  `updateTabs` tags every command's result, runs a message for another tab with
  that tab loaded, and passes messages of closed tabs to `discardTabMessage`,
  which must free what they hold. Set the tag by hand when the message comes out
  of a callback, as in `external_editor.go`.
- Use `m.paneHeight()`, not `m.height`, for pane geometry. The tab bar takes the
  top row when several tabs are open; `View` adds it and `handleMouse` takes it
  off the mouse position. A border drag keeps its press relative to the panes.
- Dialogs, the viewer, saves, the pager, imports and pane sizes belong to the
  program, not to a tab. The shown tab can close under an open dialog, so a
  dialog keeps what it shows (`viewer.body`, a `HoldTempFile`) and does not read
  `m.response` later.
- End the program with `m.quit()`, which asks about unsaved edits and running
  saves. `ReleaseResponses` frees the response files of all tabs and dialogs.
- `config.SaveOpenTabs` runs after an update that changed the open tabs.

## Dependencies (`tui.Deps`)

The store satisfies multiple interfaces:

```go
Lister, Reader, Writer, ColWriter          // collections + requests
ExecutionReader                             // history
EnvReader, EnvWriter, ActiveEnvStore       // environments
Scheduler                                   // scheduled runs
Executor        RequestExecutor              // HTTP dispatch
Searcher        RequestSearcher              // fuzzy search
Importer        CurlImporter                 // cURL parse
PostmanImporter PostmanImporter              // Postman import
OpenAPIImporter OpenAPIImporter              // OpenAPI import
Config          config.Config
Resolver        *keybindings.Resolver
Ctx             context.Context              // signal-aware
DebugLog        *os.File
ConfigDir       string
```

## Modes

| Mode | Enter | Exit | Purpose |
|---|---|---|---|
| Normal | (default) | — | Browse, edit, run requests |
| Search | `s` | Esc | Fuzzy search across requests |
| Help | `?` | `q` or Esc | Keybinding reference |
| Import | import key | Esc | Paste cURL command |
| Postman import | `I` (sidebar) | Esc | Path of a collection file or export directory |
| OpenAPI import | `O` (sidebar) | Esc | Path of an OpenAPI 3.x or Swagger 2.0 document, then the import result |
| Env | `e` | Esc | Manage environment variables |
| Schedule | schedule key | Esc | View/manage scheduled runs |
| Unsaved edits | closing a tab or quitting with unsaved edits in a tab | Enter / Esc | Drop the edits, or go back |
| Overdue runs | startup, when runs are overdue | Enter / Esc | Run, skip, or defer runs that were due before launch |
| Auth editor | auth key | Esc | Configure request auth |
| Cookie editor | cookies key (`K`) | Esc | Edit the request's Cookie header as name/value rows (header editor in cookie mode) |
| WebSocket | send a `ws://`/`wss://` request | Esc (closes the session) | Message log, send text, scroll (`internal/tui/websocket.go`) |
| Extraction editor | `V` (request pane) | Esc | Edit extraction rules |
| Assertion editor | `A` (request pane) | Esc | Edit response assertions |
| Script editor | `J` (request pane) | Esc | Edit pre-request and post-response scripts (Tab switches, Ctrl+S saves) |
| Collection settings | `o` (sidebar) | Esc | Edit a collection's default auth and headers; `s` saves |
| Save body | `w` (response pane or viewer) | Esc | Save the response body to a file (`save_body.go`) |
| Options editor | options key (`O`) | Esc | Timeout, redirects, proxy and TLS verify (`options_editor.go`) |

Exact keys are configurable — see keybindings section.

## Keybindings (`internal/keybindings/`)

| File | Purpose |
|---|---|
| `defaults.go` | Default action→key map |
| `actions.go` | Action name constants |
| `entries.go` | Grouped listing for help/CLI |
| `resolver.go` | Resolve key press → action |
| `modes.go` | `Mode` / `Pane` constants passed to `Resolver.Resolve` (`ModeNormal`, `ModeSearch`, ..., `PaneSidebar`, ...) |
| `hints.go` | Key labels for hints (aliases, platform names) |
| `usage.go` | Load and save the key usage counts (`key-usage.json`) |

User overrides stored in `config.toml` `[keybindings]` section. Managed via `quark keybindings` CLI commands (not in-TUI).

`keybindings.NewResolver(cfg.Keybindings)` passed to TUI at launch.

## Key Hints

The status bar, the pane hint lines and the modal footers share one component.
A **hint context** names what has the keyboard: a pane (`request`), a modal
(`env`) or a field editor (`headers`), plus an optional sub-state (`env.edit`).
`Model.hintContext()` returns it.

Ranking: `Required` hints first (save, cancel, close, and `?` in normal mode),
then the actions used most in that context, then `Rank` and listed order. Hints
that do not fit are left out whole. Required ones lose their brackets, then use
short key names (`↵`, `^S`), before anything is cut.

To add hints:

- **New action in an existing context:** add one line to its set in `hintSets`
  (`key_hint_sets.go`). Global normal-mode keys go in the `ctxGlobal` set.
- **New modal:** add one line to `modeHintContexts`, add its set to `hintSets`,
  and draw `m.modalHints(innerWidth)` in its view, or `m.modalHintRow` if the
  view budgets one row for hints.
- **New field editor:** add one line to `fieldHintContexts` and its set. The
  request pane draws the hints, so the editor draws none itself.
- **A state with other keys** (for example a row being edited): name it in
  `hintSubState` and add a `"<context>.<state>"` set.

`hintItem` fields: `Actions` are keybinding names, so remapped keys are shown.
Use `Keys` for fixed keys, and `When` to hide an action that would do nothing.
`TestHintSets_AreComplete` reads the `modeID` and `requestField` constants from
`model.go`, so it fails for any modal or editor without hints, and for an unknown
action name.

A key press counts when it matches an available hint of the current context.
Only the context and action names are kept, never the key or typed text. The
order is refreshed when a pane, modal or editor is entered and stays frozen
until then. The counts are read once in `tui.New`, saved at most once a minute
in a `tea.Cmd`, and saved again by `Model.SaveKeyUsage` at exit. Rendering does
no disk IO. `[ui] track_key_usage = false` turns counting off.

The request pane shows the open editor's keys. When it is too short for that
(`requestHintMinRows`), the status bar shows them instead.

## Response Rendering

- JSON bodies: syntax-highlighted via `internal/highlight` (Chroma → ANSI), using the resolved theme's syntax style
- JSON folding in the viewer: `jsonFolds` (`json_fold.go`) indexes the highlighted lines once
  and selects the visible rows through `scrollableTextCache.wrap`, so a fold does not
  re-highlight or re-wrap the body. While it exists, `viewerState.matches` holds body lines,
  not rows. `setBody` drops it
- Large/streamed bodies: read from temp file path
- `text/event-stream` responses: shown event by event while live (`streamBatchMsg`, `internal/tui/sse_stream.go`); the history list is hidden during the stream
- Binary content: must NOT render raw (BUG-002) — shows placeholder instead
- Status line: method, URL, status code, timing

Theme selection is available through the search command palette (`s`, then
`> theme`). Moving through themes previews them without saving; Enter writes
`[ui].theme`, Esc restores the prior theme. Theme styles are owned by each
`Model`; avoid package-global styles when adding views. Response formatting
caches are invalidated while preserving scroll position on theme changes.

## Execution Flow

1. User triggers run (Enter or run keybinding)
2. Model sends execute message
3. `RequestExecutor.Execute(ctx, req)` called asynchronously (tea.Cmd)
4. Result message updates response pane. The live status line appends
   `ExecuteResult.Timing.Compact()` (DNS/connect/TLS/TTFB/download) only when
   it fits the pane's inner width, so it never wraps and steals a body row.
5. Old temp file cleaned up on new response (BUG-007). A reader that outlives the
   response (open viewer, running save) takes `exec.HoldTempFile(path)`, and
   `Cleanup` then deletes the file on the last release

`Model.shownResponseBody()` (`response_body.go`) returns the received bytes of the run on
screen. History stores a prefix, so it uses the live result when
`ExecuteResult.ExecutionID` matches the selected entry; check `truncated()` otherwise.

Context from `Deps.Ctx` propagates cancellation on SIGINT.

## Schedule in TUI

TUI has an in-app timer that checks for due scheduled runs (unlike CLI which requires `schedule run-due`). Missed runs may show retry warnings.

On startup, runs already due (overdue while Quark was closed) are not fired.
`startupScheduleCmd` (`overdue_runs.go`) lists them and opens the
`overdueRunsMode` prompt: **Run all now**, **Skip** (claim then mark
`cancelled`), or **Decide later** (Esc; IDs go into `Model.deferredRuns`, stay
pending in the DB, and the timer and `executeDueScheduledRunsCmd` skip them for
the rest of the session). Keys come from the search-modal bindings
(`search_up`/`search_down`/`search_select`/`search_cancel`). Runs that become due
while the TUI is open still fire from the timer as before.

## External Editor

Config `ui.editor` (default `$EDITOR`, fallback `vim`) for editing the request
body in an external editor. In the body editor, `body_external_editor`
(default `Ctrl+O`) writes the current text to a temp file (`.json` for JSON
content types, `.xml`/`.html`/`.yaml`/`.graphql`/`.txt` otherwise), runs the
editor via `tea.ExecProcess` (`external_editor.go`; the command is split with
shell-style quoting, so `code --wait` works), then loads the file back into
the editor and deletes it. The result is **not** saved until the user saves the
body; it is dropped if the user left the body editor or switched requests.
Tests swap the runner with `Model.WithSyncExecProcess()`.

## Response Pager

`response_pager` (default `o`, `pager.go`) opens the shown body in `ui.pager` (default
`$PAGER`, fallback `less` or `more`). A `tea.Cmd` writes a private temp copy, then
`tea.ExecProcess` runs the pager on it and the copy is removed when it exits. The copy never
holds raw control characters, and bodies with NUL bytes or invalid UTF-8 are refused
(BUG-002). Bubble Tea leaves mouse reporting off after a child process, so
`handlePagerDone` turns it on again.

## Test Harness (`internal/tuitest/harness.go`)

Used by `tests/e2e/tui/` for model-level tests:

- Temp store setup and request seeding
- Fake and real executors
- Model construction with defaults
- Key/message driving helpers
- Rendered view assertions

Production TUI code stays in `internal/tui/`; harness is separate to keep production package focused.

## Regression Tests (BUG-NNN)

Known UX bugs tracked as **BUG-NNN** IDs (not literal TODO/FIXME comments).
Most live in `internal/tui/update_test.go`; overflow height checks are in `view_test.go`.

| ID | Issue | Source ref |
|---|---|---|
| BUG-001 | `editingURL` not cleared on import modal Escape | `update_test.go` |
| BUG-002 | Binary content must not render raw | `view.go` |
| BUG-003 | Double "invalid URL:" prefix | `executor.go`, `update_test.go` |
| BUG-004 | Stub keys showed no feedback | `update_test.go` |
| BUG-007 | Old streamed temp file not cleaned up | `view.go`, `update_test.go` |
| BUG-008 | "No results" before search; search cancel on Esc | `update.go`, `view.go`, `update_test.go` |
| BUG-009 | `q` in help mode closes help (not quit) | `update_test.go` |
| BUG-010 | tmux/GNU screen Ctrl+w warning on startup | `model.go`, `view.go` |
| BUG-011 | Sidebar scroll offset for long lists | `model.go` |

When fixing TUI bugs, add/update tests with the BUG-NNN reference (prefer `update_test.go`).

## Visual Overflow Reporting

If a normal-mode render still exceeds the terminal **height or width** after clipping,
the status bar shows `Visual Overflow; Please check --debug logs` and a detailed
`VISUAL OVERFLOW` block is written to `/tmp/quark_debug_logs/debug.log` (when `--debug`
is set). There is no automatic layout rewrite — report occurrences with the debug log
attached.

Layout notes: density tiers auto-select from terminal size (or `--dim`):
- **wide** (≥80×18): side-by-side 3 panes; sidebar shrinks 26→20→14→10
- **narrow**: vertical stack of sidebar → request → response
- **tiny**: single focused pane (`1`/`2`/`3` switch); status shows `[tiny]`
- **absurd** (&lt;24×8): “Terminal too small” screen

User pane sizes (`Model.panes.sizes`, `[ui]` in config.toml) are applied in
`currentLayout` by `applyPaneSizes`. It clamps to minimum sizes on every call and
never stores the clamped value, so growing the terminal restores the preference.
Always read geometry from `currentLayout`, not `layoutFor`. A border drag
(`Model.panes.drag`) owns all mouse events until it ends: on release, a key, a
terminal resize, a new press, motion without the button, or when a modal is
open. config.toml is written when a drag ends or `paneSaveDelay` after the last
size key; `FlushPaneSizes` covers quitting before that.

`truncate` uses display columns (`lipgloss.Width`), not byte length. Force a tier
with `quark --dim wide|narrow|tiny|absurd` (ignores size for mode selection).

## TUI vs CLI Gaps

- Postman and OpenAPI import: `--on-duplicate` and `--collection-name` are CLI only; the TUI always imports a taken name as a numbered copy
- Keybinding changes: CLI only (`keybindings set`)
- `env active`: CLI persists active env used by both TUI and `quark run`
- WebSocket sessions: TUI only. `quark run` rejects `ws://` and `wss://` URLs

See also: [cli-commands.md](cli-commands.md), [http-execution.md](http-execution.md), [testing.md](testing.md), [caveats.md](caveats.md).
