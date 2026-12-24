# User Guide

How each Quark feature behaves, for users and for agents that need the
user-facing contract. The [README](../README.md) is the short version;
[cli-commands.md](cli-commands.md) is the full CLI reference.

Keys below are the defaults. Remap them under `[keybindings]` in `config.toml`,
or run `quark keybindings list` to see yours.

- [Installation Options](#installation-options)
- [Shell Completion](#shell-completion)
- [Updates](#updates)
- [Configuration](#configuration)
- [Feature Notes](#feature-notes)
- [Resize Panes](#resize-panes)
- [Sending Requests From the CLI](#sending-requests-from-the-cli)
- [Request history](#request-history)
- [Save a response body](#save-a-response-body)
- [Fold JSON in the response viewer](#fold-json-in-the-response-viewer)
- [Open a response body in a pager](#open-a-response-body-in-a-pager)
- [Edit a body in your own editor](#edit-a-body-in-your-own-editor)
- [Cookies](#cookies)
- [Headers](#headers)
- [Query parameters](#query-parameters)
- [Path parameters](#path-parameters)
- [Request body types](#request-body-types)
- [Per-request Options](#per-request-options)
- [HTTP Methods](#http-methods)
- [File-backed request values](#file-backed-request-values)
- [Collections](#collections)
- [Extract values from responses](#extract-values-from-responses)
- [Assertions](#assertions)
- [Run a collection as tests](#run-a-collection-as-tests)
- [Scripts](#scripts)
- [Import a cURL command in the TUI](#import-a-curl-command-in-the-tui)
- [Import From Postman](#import-from-postman)
- [Import From Bruno](#import-from-bruno)
- [Import From Insomnia](#import-from-insomnia)
- [Import an OpenAPI Document](#import-an-openapi-document)
- [Export a Collection](#export-a-collection)
- [Export and Import Collection Files](#export-and-import-collection-files)
- [Text Selection and Editing](#text-selection-and-editing)
- [Themes](#themes)

## Installation Options

Install a specific version or platform:

```bash
curl -sL https://raw.githubusercontent.com/crazy-vedic/Quark/master/install.sh | bash -s -- --version v1.0.0 --platform linux-amd64
```

Run without installing: `npx @quark-client/quark`.

A terminal with 256-color support is recommended.

Private repos: set `GITHUB_TOKEN` or `GITHUB_ACCESS_TOKEN`; the auth headers are forwarded automatically.

On native Windows, the Makefile requires a Unix-compatible shell. With the Go
toolchain installed, build directly from PowerShell instead:

```powershell
git clone https://github.com/crazy-vedic/Quark.git
cd Quark
go build -o quark.exe ./cmd/quark
```

Run `./quark.exe`, or move it to a directory on your `PATH`.

## Shell Completion

```bash
quark completion setup        # Install for the current shell (bash, zsh, fish, PowerShell)
quark completion uninstall    # Remove the script and the block setup added to your rc file
```

For zsh, setup only adds the completion directory to `fpath` in `~/.zshrc`;
it relies on your own `compinit` and does not run it.

## Updates

Quark checks for updates automatically and displays a notification in the TUI status bar when a new version is available.

```bash
quark version                 # Show current version
quark update --check          # Check for updates explicitly
```

Update installation depends on your installation method:
- **Homebrew:** `brew upgrade quark`
- **apt:** `sudo apt upgrade quark`
- **winget:** `winget upgrade Quark.Quark`
- **npm:** `npm install -g @quark-client/quark@latest`
- **Direct/Binary:** Re-run the install script or download from GitHub Releases

## Configuration

Edit `~/.quark/config.toml`:

```toml
[updates]
check = false                      # Disable update checks
check_interval = "24h"             # How often to check (default 12h)
retry_after_failure = "1h"         # Retry interval on failure (default 1h)

[format]
json_on_save = false               # Disable JSON auto-formatting (default: enabled)

[ui]
track_key_usage = false            # Do not count used shortcuts (default: enabled)

[http]
cookie_jar = true                  # Keep response cookies for the TUI session (default: false)
max_download = "1GB"               # Largest response body to accept (bytes or KB/MB/GB; 0 = no limit)
```

A response larger than `max_download` fails the request with an error and
nothing is kept on disk.

Quark rejects invalid values (for example a negative `http.timeout` or a zero `updates.check_interval`) and exits with an error that names the file. Unknown keys are ignored with a warning.

JSON formatting preserves the existing indent style (2-space, 4-space, tabs) and is applied when you save a request body that parses as valid JSON. Invalid JSON or non-JSON text is left unchanged.

When Quark itself saves `config.toml` (theme, pane sizes, keybindings, client certificates,
last opened request), it rewrites only the keys it changes; your comments,
blank lines and key order are kept.

## Feature Notes

- **Local SQLite** — `~/.quark/quark.db`, WAL mode, no network
- **Collections & requests** — Organise and sort; press `T` on a request to enable or disable it. A disabled request stays in its collection, shows dimmed as `(off)` in the sidebar, and is refused by `quark run` and scheduled runs. Press `c` on a request to duplicate it as "<name> copy" (then "<name> copy 2", ...), keeping its method, URL, headers, auth and body
- **Request auth** — Bearer, Basic, API key (header or query), and Digest (RFC 7616: MD5 and SHA-256, `qop=auth`; Quark answers the server's 401 challenge with one retry)
- **OAuth 2.0** — Client credentials, and authorization code with PKCE (browser sign-in on a loopback redirect). Access tokens are cached in memory and refreshed when a refresh token is available; they are not saved to disk
- **Scratch requests** — A request outside any collection. Select the Scratch section at the bottom of the sidebar (or run "New request outside any collection" from the command palette) and press `a` to add one. A scratch request sends with the Global environment only. Press `v` on a request to move it into a collection by name, or leave the name blank to take it out of one. `quark run` cannot address scratch requests, because they have no collection path
- **Import** — cURL, Postman Collection v2.1, OpenAPI 3.x and Swagger 2.0 from the CLI or TUI; Bruno and Insomnia from the CLI
- **WebSocket** — `ws://` and `wss://` requests open a session in the TUI: message log, send a text message, close. Headers and client certificates apply to the handshake
- **Response preview** — Syntax-highlighted JSON, streaming for large bodies and `text/event-stream` (Server-Sent Events) shown event by event; press `|` in the response viewer to filter a JSON body with a jq expression (e.g. `.items[].id`) and see the result as you type
- **Execution history** — Runs of saved requests are recorded; history stores the first 1 MiB of each response body and marks larger bodies as truncated. In the response pane, `m` marks two runs (A, then B) and `D` compares their status, headers and body
- **Timing breakdown** — The response status line shows DNS, connect, TLS, TTFB and download times when the pane is wide enough
- **Themes** — Terminal-aware dark and light palettes, local custom themes, live preview and reload
- **Fuzzy search** — `/` to search across everything
- **Jump mode** — `g` labels the panes, URL, body, response tabs and sidebar rows; type a label to focus it, `esc` cancels. The key is `jump_mode` in `[keybindings]`
- **Request tabs** — Keep several requests open and switch between them; see [Request Tabs](#request-tabs)
- **Pane sizes** — `<` / `>` change the focused pane's width and `-` / `+` its height; `=` restores the default sizes. You can also drag a border between two panes with the mouse. See [Resize panes](#resize-panes)
- **Auto-backup** — Last 10 backups in `~/.quark/backup/`
- **History limit** — Last 50 runs per request kept; tune with `[history] keep_last` in `config.toml` (`0` keeps all)
- **Signal-aware** — SIGINT cancels in-flight, restores terminal
- **Scheduling** — Persist due times with `quark schedule add` (list with `quark schedule list`, drop a pending run with `quark schedule cancel <run-id>`); Quark is **not** a background daemon. Runs fire when you invoke `quark schedule run-due` (cron/systemd/CI) or while the TUI is open (in-app timer). Runs that became due while Quark was closed are not sent silently: on startup the TUI lists them and asks whether to run them all, skip them (mark cancelled), or decide later (keep them pending without running them this session; this is preselected)

## Resize Panes

| Key | Action in `[keybindings]` | Effect on the focused pane |
| --- | --- | --- |
| `>` / `<` | `pane_wider` / `pane_narrower` | Width, 2 columns at a time |
| `+` / `-` | `pane_taller` / `pane_shorter` | Height, 1 row at a time |
| `=` | `pane_reset` | All panes back to the default sizes |

The command palette (`/`, then `>`) has the same actions. With the mouse, drag
the border between two panes; an open editor stays open. If a pane already uses
one of these keys in your config, your binding wins in that pane.

- Side by side (wide terminal): the sidebar's width and the request/response
  split can change. The sidebar is always full height.
- Stacked (narrow terminal): only heights can change.
- One pane at a time (tiny terminal): nothing can change.

Sizes are saved in `config.toml` under `[ui]` when a drag ends or shortly after
the last key press: `sidebar_width` in columns, `sidebar_share` (the sidebar's
part of the height when stacked) and `request_share` (the request pane's part of
the request and response height), both between 0 and 1. A terminal that is too
small shows smaller panes but keeps your sizes for when it grows again.

## Sending Requests From the CLI

`quark run <Collection/Request>` prints the response body after its status
summary. Valid JSON is pretty-printed and syntax-highlighted in a terminal.
Add `--verbose` to print request details and response headers to stderr; this
can include credentials from the saved request. Verbose output also prints a
`Phases:` line with the time spent in DNS lookup, TCP connect, TLS handshake,
time to first byte, and download. `quark run` and `quark schedule add` refuse a
disabled request (enable it in the TUI first).

Output and variable flags for `quark run`:

- `-o, --output <file>` writes the body to a file exactly as received; stdout stays empty
- `-i, --include` prints the status line and response headers on stdout before the body
- `--env <name>` uses the environment with that name for this run only, in each collection
  of the hierarchy that has one; the stored active environment is not changed
- `-v, --var key=value` overrides one variable for this run
- `--env-file <path>` and `--shell-env` read variables from outside Quark; see
  [Variables from .env files and the shell](#variables-from-env-files-and-the-shell)

The status summary always goes to stderr, so `quark run ... > out.json` captures
only the body.

`quark history <Collection/Request>` lists the runs kept for a request, newest
first. Pass an execution ID (or a unique prefix) to print one run's status,
headers and stored body.

A `text/event-stream` response is printed one event per line as it arrives,
and runs until the server closes the stream or you press Ctrl+C (the summary
still prints). In the TUI the events appear in the response pane as they
arrive, and Esc stops the stream. Other content types are handled as before.

## Variables from .env files and the shell

`quark run`, `quark test` and the TUI can use values that already live in a
`.env` file or in shell variables, without copying them into an environment:

```
quark run API/Login --env-file .env
quark test API --env-file .env --env-file .env.ci   # later files win
quark --env-file .env                               # the TUI, also: quark tui --env-file .env
TOKEN=abc quark run API/Me --shell-env
```

Shell variables are only used with `--shell-env`. When several sources define a
name, the first of these wins:

1. `--var` (`quark run`), and positional arguments for `{{1}}`, `{{2}}`, ...
2. `--env-file`, the last file first
3. The collection's environments: the active one, then `default`, then those of
   the parent collections
4. The Global environment
5. The shell, with `--shell-env`

The shell comes last on purpose: a shell variable such as `USER` never replaces a
value you stored. To force one, use `--var name="$NAME"`.

Quark does not write these values to its database. History, HAR exports and past
runs in the TUI show `{{NAME}}` instead, and sending a past run again fills in the
current value. Two things can still end up there: a response that contains the
value, and what your own scripts or extraction rules save. Values given with
`--var` are recorded as before.

The TUI reads the files again for each send, so an edit applies at once. Runs
that you schedule also need the value when they are sent: `quark schedule run-due`
does not read `.env` files.

A `.env` file has one `NAME=value` per line. `#` starts a comment, `export` before
the name is ignored, and values can be in single quotes (taken as written) or
double quotes (with `\n`, `\t`, `\"`, `\\` and `\$`), also over several lines.
`$NAME` inside a value is not expanded.

## Request history

In the response pane, press `j` for older runs and `k` for newer ones. The request pane
follows: it shows the method, URL, auth, headers and body that the selected run
sent, with variables already filled in. This view is read-only. Editing or
sending returns to your saved request; the retry key replays the selected run.
The newest run shows the saved request.

## Save a response body

Press `w` in the response pane or in the response viewer (double-click the body to
open the viewer) and enter a path. Relative paths start at the folder you started
Quark in, and `~/` is your home folder. The file gets the body exactly as received:
binary data and large streamed bodies included, without pretty-printing and without the
viewer's jq filter. (A compressed response is saved decompressed.)

- If the file exists, Quark asks first: press `w` again to overwrite it or `Esc` to
  change the path. The old file is replaced only when the new one is complete.
- New files are readable only by you. An overwritten file keeps its permissions.
- History keeps the first 1 MiB of a body. The latest run saves in full for as long as
  its response is loaded; for an older or reloaded run that was cut, the prompt says how
  much is missing before you save.
- Quitting while a file is being written needs a second `q`.

## Fold JSON in the response viewer

In the response viewer, pretty-printed JSON can be folded. A folded object or array
shows on one line as `"items": [ … 25 items ]`.

- `z` folds or unfolds the object or array at the marked line. On a line inside one, it
  folds the one around it. The first press picks the first nested object or array on screen.
- `Z` folds everything below the top level, or unfolds everything if something is folded.
- `j` / `k` move the marked line. With the mouse, click a line to mark it and click it
  again to fold it.
- Find (`f`) also searches folded text. It opens only the parts around the current match
  and folds them again when you go to the next one.
- Copy and save always use the whole body. Folds reset when the body changes, for example
  when you edit the jq filter.

From the response pane, `z` opens the viewer ready to fold and `Z` opens it folded. If
history cut the body of the latest run at 1 MiB, the viewer loads the full body from the
response that is still in memory.

## Open a response body in a pager

Press `o` in the response pane or in the response viewer to open the body in a pager such
as `less`. Quark uses `ui.pager` from `config.toml`, then `$PAGER`, and then `less` or
`more`. Commands with arguments work, e.g. `pager = "bat --paging=always"`. When the pager
exits, Quark continues where you left it.

- JSON is indented, up to 32 MiB; larger bodies are shown as received.
- Control characters are shown as symbols, so a response cannot control your terminal.
- Binary bodies are refused. Save them with `w` instead.
- With a jq filter in the viewer, the pager gets the filter result.
- For an older run whose body history cut at 1 MiB, the pager has only that part, and
  Quark says so when the pager exits.

## Edit a body in your own editor

While editing a request body (`b`), press `Ctrl+O` to open the body in your
external editor. Quark uses `ui.editor` from `config.toml`, falling back to
`$EDITOR` and then `vim`. Commands with arguments work, e.g.
`editor = "code --wait"`; quote paths that contain spaces. JSON bodies open as a
`.json` file so the editor highlights them. When the editor exits, the text is
loaded back into the body editor; press `Enter` to save it or `Esc` to discard
it. Rebind the key with `body_external_editor` under `[keybindings]`.

## Cookies

A request's cookies are its `Cookie` header, edited as name/value rows. Press `K` in the request pane to open the cookie editor: `a` adds a row, `e` edits it, `d` deletes it, `Enter` saves and `Esc` cancels. Saving replaces only the `Cookie` header, so other headers are unchanged. Cookies are saved with the request, so `quark run` sends them too.

Cookies that a response sets are listed above its raw headers in the Headers tab, with their domain, path, expiry and flags.

Set `cookie_jar = true` in the `[http]` table to keep cookies from responses and send them on later requests in the same TUI session. The jar lives only in memory: quitting Quark discards it, and nothing is written to disk. Press `X` in the request pane to clear it. The jar is off by default, so requests behave as before unless you enable it. `quark run` is a single process per invocation, so the jar only applies to the requests of one invocation.

## Headers

Press `h` in the request pane to edit the request's headers as name/value rows. Press `t` on a row to switch it off: it stays in the list, dimmed and marked `[ ]`, and is saved with the request, but it is not sent and is left out of Copy as curl. Each value of a repeated header has its own row, so one value can be switched off alone. Press `Enter` to save or `Esc` to discard the changes.

A switched-off header counts as not set. If the collection has a default for the same header, the default is sent; an inherited auth applies again when the request's own `Authorization` header is off.

Switched-off headers are kept when you duplicate a request, export it to files (`disabled_headers` in the request's YAML; older Quark versions refuse such a file) and export it to Postman. The key is the `param_toggle` keybinding, shared with the query parameter editor. The cookie editor (`K`) shows and changes only the `Cookie` header that is sent.

## Query parameters

Press `p` in the request pane (or pick "Edit query parameters" in the command palette) to edit the URL's query string as name/value rows. Adding, editing or deleting a row rewrites the URL bar at once, and the URL bar stays the source of truth for enabled params. Press `t` on a row to switch it off: it stays in the list and is saved with the request, but it is left out of the URL, so it is not sent. Press `Enter` to save or `Esc` to discard the changes.

## Path parameters

A URL path segment that starts with `:` and a name, such as `/users/:id`, is a path placeholder. Press `P` in the request pane (or pick "Edit path parameters" in the command palette) to set its value. The URL keeps the `:id` text; the value is filled in when the request is sent, and it is saved with the request. Values can use `{{variables}}`. A placeholder with no value is sent as written. Values are percent-encoded where needed, so a `/` in a value stays inside one segment.

## Request body types

Press `Y` in the request pane to cycle the body type: `none` (no body is sent), `raw` (sent as written), `json` (sent as written, with `Content-Type: application/json` unless the request sets one), `form-urlencoded`, `graphql` and `multipart`. In a form or multipart body, press `b` to edit the fields as name/value rows. A GraphQL body is edited as text in `b`: the query, then a line `# --- variables ---` and the variables as a JSON object. It is sent as `{"query": ..., "variables": {...}}` with `Content-Type: application/json`; variables that are not a JSON object are an error before the send. Names and values are encoded when saved, and `{{variables}}` in a value are escaped when the request is sent. Curl and Postman imports of urlencoded bodies set the form type.

For a `multipart` body, a row whose value starts with `@` is a file part: `@/path/to/file.pdf` sends that file's contents, read when the request is sent (a missing file is an error before anything is sent). Write `@@` to send a text value that starts with `@`. Relative paths start from the directory you run Quark in. Files are limited to 10 MiB. `curl -F` and Postman form-data imports produce these parts.

## Per-request Options

Each request can override the global HTTP settings for itself. Press `O` in the request pane to edit:

- **Timeout** — a duration such as `30s` or `1500ms`; empty uses `[http] timeout`
- **Follow redirects** — default, follow, or do not follow
- **Max redirects** — a whole number; empty uses `[http] max_redirects`
- **Proxy** — `http`, `https`, `socks5` or `socks5h` URL; empty uses the environment proxy settings
- **Skip TLS verify** — turns off certificate checks for this request only

The options are saved with the request and applied by both the TUI and `quark run`. Empty rows keep the defaults. `Enter` saves, and an invalid row keeps the editor open with the reason shown.

A cURL command imports `-k`/`--insecure`, `-L`/`--location`, `--max-redirs`, `-x`/`--proxy` and `-m`/`--max-time` into these options. "Copy as curl" writes them back out. Other requests are unaffected.

## HTTP Methods

In the request pane, `m` and `M` cycle through the common methods (`GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS`). Press `t` to type any other method, such as `PROPFIND`, `SEARCH` or `MKCOL`. The typed value is upper-cased and must be an HTTP token (letters, digits, and `!#$%&'*+-.^_`|~`); an empty or invalid value is refused and the field stays open. Enter saves the method to the request, and Esc restores the previous one. The keys are `edit_method`, `method_next` and `method_prev` in the `[keybindings]` table.

## File-backed request values

In the TUI Body or Headers editor, enter `@path/to/file` as the complete body
or header value. Quark reads the file when the request is sent, so the saved
request keeps the reference and picks up later file changes. Files are limited
to 10 MiB; missing or unreadable files fail before any network request is made.

A relative path is resolved from the directory you run Quark in, in the TUI,
`quark run` and `quark schedule run-due` alike. `~/` expands to your home
directory. Use an absolute or `~/` path for requests you send from different
directories or from cron. Copy as curl writes the same references with absolute
paths (`--data-binary @file`, `-F name=@file`, and `$(cat file)` for headers).

To send a value that starts with `@` as literal text, double the first `@`:
`@@channel deploy done` sends `@channel deploy done`, and `@@alice` sends
`@alice`.

`Host`, `Content-Length`, `Transfer-Encoding`, and `Connection` headers are
applied to their corresponding HTTP request fields. JSON content types
(`application/json` and `*+json`) are validated and formatted when saved or
sent. Other types, including form, text, multipart, and `Content-Encoding`,
remain byte-preserving declarations.

## Collections

Collections can set default auth and headers. Press `o` on a collection in the
sidebar to edit them. A request whose auth type is **Inherit** uses the auth of
the nearest collection above it that sets one; a collection set to **None**
stops the search with no auth. Default headers are merged from the root down,
a child replaces its parent's value for the same name, and a request's own
headers replace any name they set. Postman collection and folder auth
(bearer, basic and API key) are imported as these defaults.

Use `quark collection rename <collection> <new-name>`, `quark collection move
<collection> <new-parent|/>` and `quark collection delete <collection>` to manage
collections from scripts.
`quark request create|show|rename|delete <Collection/Request>` manage saved
requests the same way; `create` takes `--method` and `--url`, and `delete` needs
`--yes`.
`quark cert list`, `quark cert set <host> --file <path>`, and
`quark cert delete <host>` manage host-scoped TLS client certificates. For
PKCS#12 files, prefer `--password-env` to keep passwords out of shell history.

## Extract values from responses

Each request can carry extraction rules that copy a value from a successful
(2xx) response into the active environment, so a later request can use it.
Press `V` in the request pane (or open the command palette and choose "Edit
request extraction rules") to edit the rules. Each row is `variable = source`:

```
token = $.session.token      # JSONPath into the JSON body
request_id = header X-Req-Id # response header
```

The JSONPath subset supports names (`$.data.token`), quoted names
(`$['content-type']`), array indexes (`$.items[0].id`, negative indexes count
from the end) and nothing else: no wildcards, filters or recursive descent. A
value that is an object or array is stored as compact JSON; `null` is stored as
the text `null`.

Values are written to the request collection's active environment (its
`default` environment when none is active). Requests outside a collection write
to the global environment. The TUI status line and `quark run` report each
variable written, and `quark run` prints only the variable names, never the
values, because they are often credentials:

```
quark run "API/login"   # Extracted: token -> default
quark run "API/me"      # sends the stored token in Authorization
```

Non-2xx responses extract nothing. A rule that cannot be applied (missing path
or header, or a body that is not JSON) is reported and does not stop the request.

## Assertions

Each request can carry assertions that check the response. Press `A` in the
request pane (or choose "Edit request assertions" in the command palette) to
edit them, one per row, in this form:

```
status = 200
time < 500ms
$.data.id exists
$.data.name = "Ada"
header Content-Type contains json
header X-Env = prod
```

- `status = N` checks the status code.
- `time < D` checks the response time (a Go duration such as `500ms` or `2s`).
- `$.path exists` and `$.path = value` check a JSON body value. Quoted values
  are unquoted; numbers, booleans and `null` are compared as written.
- `header Name exists`, `header Name = value` and `header Name contains text`
  check a response header (names are case-insensitive).

The TUI status line reports how many assertions passed, with the first
failure. `quark run` prints `Assert PASS:` or `Assert FAIL:` for each one and
exits non-zero when any fails, so a saved request can gate a script or CI job.
Failure messages never print response values, because they are often
credentials.

## Run a collection as tests

`quark test <collection>` runs every request in a collection, in order: the
collection's own requests by sort order, then each child collection depth
first. Disabled requests are skipped. Extraction rules, assertions, scripts and
inherited collection auth and headers apply, so a login request can feed a token
to the requests after it. A request fails when an assertion or script check
fails or when it gets no response. The command exits non-zero if any request
fails.

```
quark test API                          # text report
quark test API --format junit > out.xml # JUnit XML for CI
quark test API --format tap             # TAP version 13
quark test API --bail                   # stop at the first failure
quark test API --env-file .env.ci       # variables from a file
```

## Scripts

Each request can have a pre-request script (runs before it is sent) and a
post-response script (runs after the response arrives). Press `J` in the request
pane to edit them. `Tab` switches between the two, `Ctrl+S` saves and `Esc`
discards. Scripts are JavaScript (ECMAScript) run by an embedded engine with no
file, network or module access. A script that runs longer than 5 seconds is
stopped.

Pre-request script:

- `req.method`, `req.url`, `req.body` (strings) and `req.headers` (an object of
  header name to value, names as stored) can be changed. Deleting a key removes
  the header. An exception aborts the request.
- `env.get(name)` returns a variable from the active environment, or `undefined`.
- `env.set(name, value)` writes a variable to the active environment.

Post-response script:

- `res.status` (number), `res.time` (milliseconds), `res.body` (string) and
  `res.json()` (the parsed body; throws when it is not JSON).
- `res.headers` is an object keyed by lower-case header name.
- `assert(condition, message)` records a pass or fail result. `quark run` prints
  `Script PASS/FAIL: assert: <message>` and exits non-zero on a failure.
- `env.get` and `env.set` as above.

`console.log(...)` output is printed as `Console:` lines by `quark run` and shown
in the TUI status line. Environment writes are saved only when the script finishes
without an exception. An exception fails the request (pre-request) or adds a
failed result (post-response). `quark run` exits non-zero on a failed result.

```js
// post-response script
assert(res.status === 201, "created");
env.set("orderId", String(res.json().id));
console.log("order", res.json().id);
```

## Import a cURL command in the TUI

Press `i` to open the multiline cURL importer. `Ctrl+V` reads the complete
clipboard, `Ctrl+S` parses it, and `Enter` confirms the preview. The importer
preserves repeated headers, request bodies, JSON, URL-encoded data, and
multipart text fields. `-u user:pass --digest` becomes Digest request auth.

In the request pane, press `x` to copy the selected request as a shell-quoted
cURL command. The command includes its method, headers, authorization, URL, and
body.

`--cert`/`--cert-type P12`, PEM `--cert` plus `--key`, and `--cacert` are saved
as host-scoped TLS configuration. File- or stdin-backed bodies, shell
expansions, redirections, and multiple URLs are rejected rather than executed.

Pasting a curl command into the URL field (`Ctrl+V`, or pressing `Enter` on a field that already holds one) opens the **Replace request with curl command** dialog instead of inserting the text. Multi-line curl commands pasted into the URL field open the same dialog. The dialog shows the pasted command; press `Ctrl+S` to parse it, review the preview, press `Enter` to replace the active request, or `Esc` to cancel.

## Import From Postman

From the TUI sidebar, press `I` to import a Postman Collection v2.1 JSON file
or bulk export directory; `i` opens the cURL importer. Existing collection names
are imported as numbered copies. The same import is available with
`quark import-postman <file-or-directory>`.

Quark can import both a single Postman Collection v2.1 JSON file and a full Postman bulk export directory.

### Export from Postman

You can migrate using either of these:

- **Single collection export**: export a collection as `Collection v2.1` JSON
- **Bulk export directory**: export your workspace/archive so you get a directory containing collection files and, if present, environment files

### Import into Quark

**Single collection JSON**
```bash
quark import-postman ./MyCollection.postman_collection.json
```

**Bulk export directory**
```bash
quark import-postman ./postman-export/
```

**Override the imported collection name**
```bash
quark import-postman ./MyCollection.postman_collection.json --collection-name "Payments API"
```

**Control duplicate handling**
```bash
quark import-postman ./postman-export/ --on-duplicate merge
```

**Headers switched off in Postman**

Headers that are disabled in Postman are imported switched off: they are saved with the request but not sent (see [Headers](#headers)). Add `--include-disabled` to import them as active headers instead; the import then warns for each one (header name only).
```bash
quark import-postman ./MyCollection.postman_collection.json --include-disabled
```

Supported duplicate actions:

- `duplicate` — keep both, with a new unique collection name
- `merge` — merge requests into the existing collection
- `replace` — replace the existing collection
- `skip` — leave the existing collection untouched

### What gets migrated

- Collections and requests
- HTTP method (any valid method, including `TRACE`, `PROPFIND` or custom verbs), URL, headers, and body
- Common auth styles that can be mapped into Quark requests
- Environment files found in a bulk export directory. Postman environments are
  preserved by name as selectable environments on each imported root collection;
  explicit Postman globals are merged into Quark's Global environment.

### Recommended migration flow

1. Export one Postman collection or a bulk export directory
2. Run `quark import-postman ...`
3. Open `quark` and inspect the imported collection in the TUI
4. Verify active environments and request auth on a few important requests
5. Run a smoke request with:

```bash
quark run "Collection Name/Request Name"
```

### Notes

- Quark is local-first: imported data is stored in `~/.quark/quark.db`
- If your Postman requests depend on `{{variables}}`, importing the bulk export directory is best because Quark can also import environment files from it
- Select the desired imported environment for the root collection with
  `quark env active <collection-id> <environment-name>` before running a request;
  descendants inherit that root selection and can also have their own active environment
- If a request needs cleanup after import, you can edit URL, body, headers, auth, extraction rules, and environments directly in the TUI

## Import From Bruno

`quark import-bruno <directory>` imports a Bruno collection: the directory that
holds `bruno.json`.

```bash
quark import-bruno ./shop-api
quark import-bruno ./shop-api --collection-name "Shop" --on-duplicate merge
```

Folders become sub-collections. The auth, headers and variables of the
collection and of its folders are kept, and so are environments, disabled query
parameters, path parameters, request bodies and redirect and timeout settings.
`--on-duplicate` works as for `import-postman`.

What Quark cannot map is printed as a warning that names the request. After the
import, look at these:

- **Secret variables** have no value in Bruno's files. They are imported empty,
  so fill them in the environment editor.
- **`{{process.env.NAME}}`** becomes `{{NAME}}`. Add `NAME` to an environment, or
  start Quark with `--env-file` or `--shell-env`.
- **Scripts, tests, assertions and post-response variables** are not imported.
  Rebuild what you need with Quark's assertions, extraction rules and hooks.
- **Disabled headers** of a request are imported switched off (see
  [Headers](#headers)). Those of the collection or a folder are left out.

Collections in Bruno's YAML format (with an `opencollection.yml`) are not
supported. Export one from Bruno as a Postman collection and use
`quark import-postman`.

## Import From Insomnia

Export a collection in Insomnia as version 5 (YAML) or version 4 (JSON or YAML),
then run:

```bash
quark import-insomnia ./insomnia.yaml
quark import-insomnia ./insomnia.yaml --collection-name "Shop" --on-duplicate merge
```

Each workspace becomes a collection. Folders keep their auth, headers and
variables. The base environment becomes the `default` environment, and sub
environments keep their names. `--on-duplicate` works as for `import-postman`.

Insomnia writes variables as `{{ _.name }}`; Quark gets `{{name}}`. A nested value
keeps its path, such as `{{api.key}}` or `{{hosts[0]}}`.

What Quark cannot map is printed as a warning that names the request. After the
import, look at these:

- **Vault variables** have no value in the file. They are imported empty, so fill
  them in the environment editor.
- **Template tags** such as `{% response ... %}` stay in the text. Replace them,
  for example with an extraction rule.
- **Files to upload** keep their path. If you got the export from someone else,
  check the listed paths before you send these requests.
- **Scripts, tests and cookies** are not imported.
- **Disabled headers** of a request are imported switched off (see
  [Headers](#headers)). Those of a workspace or folder are left out.

## Import an OpenAPI Document

`quark import-openapi <file>` turns an OpenAPI 3.x or Swagger 2.0 document (JSON or
YAML) into a collection. Tags become folders, the first server becomes `{{baseUrl}}` in the
default environment, and path parameters become `{{name}}` placeholders filled
with their example values. JSON request bodies are generated from examples or
schemas, and bearer, basic and API key security map to Quark auth.

```bash
quark import-openapi ./openapi.yaml
quark import-openapi ./openapi.json --collection-name "Shop API" --on-duplicate replace
```

OAuth2 and OpenID Connect security, cookie parameters, callbacks and non-JSON
request bodies are not mapped; each one is printed as a warning. For Swagger 2.0,
form parameters do become a form or multipart body. A file field has no file in
the document, so add it in the body editor.

In the TUI, press `O` in the sidebar, or run "Import OpenAPI document" from the
command palette, and enter the path of the JSON or YAML file. A leading `~` is
expanded to your home directory. Existing collection names are imported as
numbered copies ("Shop 1"), and the new collection appears in the sidebar. The
result lists every warning; scroll it with `j`/`k`, the arrow keys, `PgUp`/`PgDn`
and `Home`/`End`, and close it with `Enter` or `Esc`. The key is
`sidebar_import_openapi` in `[keybindings]`.

## Export a Collection

`quark export-postman <collection>` prints a collection as a Postman Collection
v2.1 JSON file, and `quark import-postman` reads it back. The default
environment's variables are exported as collection variables. Auth is written
as Postman auth blocks, and secrets are written as plain text, so review the
file before sharing it.

`quark export-har <Collection/Request>` prints the execution history of one
request as a HAR 1.2 document, which browsers and HTTP tools can open. Each
entry shows the request as it was sent, including the auth header, and the
response. The contents of `@file` references are not recorded, so the reference
itself is shown. Run the request first to have history to export.

```bash
quark export-postman "API" > api.postman_collection.json
quark export-har "API/Create item" > create-item.har
```

## Export and Import Collection Files

`quark export <collection> <dir>` writes a collection as YAML files that can be
reviewed and versioned in git: one file per request, a `collection.yaml` per
collection, and one file per environment. The output is deterministic, so
exporting unchanged data again produces identical files. Exporting again removes
only the files the previous export wrote that the collection no longer has, such
as renamed or deleted requests; files you add to the directory, such as a
`README.md`, notes or `.git`, are kept.
An export stops rather than overwrite a file it did not write, and import
ignores `.yaml` files that are not requests or environments.

```bash
quark export "API" ./collections           # writes ./collections/api/
quark import dir ./collections/api         # import one exported collection
quark import dir ./collections             # import every export in the directory
quark import dir ./collections --on-duplicate merge
```

`--on-duplicate` works as for `import-postman`: `replace`, `duplicate` (the
default), `merge` or `skip`. Auth secrets are written as plain text, so review
the exported directory before you commit it.

## Request Tabs

The TUI can keep several requests open. Each tab has its own unsaved edits,
response, history and scroll position. The tab bar takes the top row while more
than one tab is open.

| Action | Key | Mouse |
| --- | --- | --- |
| Open the selected sidebar request in a new tab | `Ctrl+T` | Middle click or Ctrl+click the request |
| Open the selected search result in a new tab | `Ctrl+T` | |
| Open an empty tab (anywhere else) | `Ctrl+T` | Click `+` |
| Previous / next tab | `[` / `]`, or `Ctrl+PgUp` / `Ctrl+PgDown` | Click the tab |
| Close the tab | `W` | Click `×`, or middle click the tab |

- Selecting a request in the sidebar or in search opens it in the current tab. A
  request that is already open is shown in its own tab, so it is never open twice.
- While you type in a field, `[`, `]` and `W` are text. `Ctrl+PgUp` and
  `Ctrl+PgDown` switch tabs there too, and the field stays open.
- The bar marks a tab with `●` for unsaved edits, `…` for a running request and
  `✓` for a response you have not seen. Sending in one tab and switching away is
  fine: the response goes to the tab that sent it.
- When the tabs do not fit, `‹` and `›` show how many are hidden on each side.
- Closing a tab with unsaved edits asks first. So does quitting while one of
  several tabs has unsaved edits; the question also names a response body that is
  still being saved. Closing a tab cancels its running request.
- Deleting a request closes its tab. The last tab always stays open.
- Open tabs are saved in `config.toml` and come back on the next start. Requests
  that no longer exist are skipped. Unsaved edits and responses are not saved.

The keys are `request_tab_open`, `request_tab_prev`, `request_tab_next` and
`request_tab_close` in `[keybindings]`. A key that you already use for something
else in a pane keeps that meaning there.

## Text Selection and Editing

Edit URLs, request headers, bodies, and auth fields with familiar keyboard shortcuts:

**Selection:**
- `Shift+Left/Right` — Select text character by character
- `Shift+Home/End` — Select from cursor to line start/end
- `Ctrl+A` — Select all text in the current field (URL, search, headers, body, auth, env, and viewer find fields; the prompt, schedule, Postman path, client-cert, and import-name inputs do not support selection yet)
- Double-click — Select word at cursor in the request URL field only

**Clipboard:**
- `Ctrl+C` — Copy selected text. With nothing selected it does not quit; the status bar shows "Press q to quit". Use `q` to quit the app.
- `Ctrl+X` — Cut selected text
- `Ctrl+V` — Paste (replaces selection if active)

**Navigation:**
- `Ctrl+Left/Right` — Jump to next/previous word
- Arrow keys — Clear selection and move cursor
- `Backspace/Delete` — Remove selected text or character

All keyboard shortcuts match the behavior of standard text editors (VS Code, Postman, browsers). Selection styling provides visual feedback with the theme's selection color.

**Terminal Compatibility:** Most modern terminals (macOS Terminal, iTerm2, GNOME Terminal, Windows Terminal) support these shortcuts. If a shortcut doesn't work, try the alternative or use mouse selection.

### Multi-line and word selection

- `Shift+Up/Down` — Extend the selection one line up or down in multi-line fields (bodies)
- `Ctrl+Shift+Left/Right` — Extend the selection word by word

### Text editing keys in config

Text-field keys can be remapped in the `[keybindings]` table of `~/.quark/config.toml`. Only values that differ from the defaults below take effect. Hints in panes and dialogs show the remapped key. Example:

```toml
[keybindings]
select_line_up = "shift+up"
```

| Config key | Default | Action |
| --- | --- | --- |
| `select_char_left` / `select_char_right` | `shift+left` / `shift+right` | Extend selection by character |
| `select_word_left` / `select_word_right` | `ctrl+shift+left` / `ctrl+shift+right` | Extend selection by word |
| `select_line_start` / `select_line_end` | `shift+home` / `shift+end` | Extend selection to line start/end |
| `select_line_up` / `select_line_down` | `shift+up` / `shift+down` | Extend selection by line |
| `select_all` | `ctrl+a` | Select all |
| `copy` / `cut` / `paste` | `ctrl+c` / `ctrl+x` / `ctrl+v` | Clipboard actions |
| `char_left` / `char_right` | `left` / `right` | Move cursor by character |
| `word_left` / `word_right` | `ctrl+left` / `ctrl+right` | Move cursor by word |
| `line_start` / `line_end` | `home` / `end` | Move to line start/end |
| `line_up` / `line_down` | `up` / `down` | Move cursor by line |
| `delete_word` | `ctrl+w` | Delete previous word |
| `find_open` | `ctrl+f` | Open find |
| `find_next` / `find_prev` | `enter` / `shift+enter` | Next/previous find match |
| `history_next` / `history_prev` | `shift+pgdown` / `shift+pgup` | Next/previous response history entry |
| `viewer_find` / `viewer_copy` / `viewer_filter` / `viewer_close` | `f` / `c` / `\|` / `esc` | Response viewer find, copy, jq filter, close |
| `response_save` | `w` | Save the response body to a file; in the response pane and the viewer |
| `response_pager` | `o` | Open the response body in a pager; in the response pane and the viewer |
| `response_fold` / `response_fold_all` | `z` / `Z` | Fold or unfold JSON at the marked line / everywhere in the response viewer |
| `response_down` / `response_up` | `j` / `k` | Older/newer run in the response pane; move the marked line in the viewer |

Key labels follow your platform. On macOS, hints show `⌘` and `⌥`, `find_open` also accepts `cmd+f`, and the send hint reads `⌘+Enter`. On Windows and Linux, hints show `Ctrl` and `Alt` only, and no `cmd` binding is active by default; the send alias is `Alt+Enter`.

### Key hints

The status bar, the panes and the dialogs show the keys that work right now.
They change with the focused pane, the open dialog and its state, and leave out
actions that would do nothing. Save and cancel come first in editors, then the
shortcuts you use most in that place, then a default order. When space is short,
the least useful hints are left out; `?` always opens the full list. The order
stays the same while a pane or dialog is open and is updated the next time you
enter it.

To know what you use most, Quark counts actions in `~/.quark/key-usage.json`.
The file stays on your computer and holds only action names and counts, never
what you type. Delete it to start over, or turn counting off with
`track_key_usage = false` under `[ui]`.

## Themes

Quark starts with `auto`, which chooses a dark or light palette from the terminal
background while preserving that background. `dark` and `light` paint their own
backgrounds. `transparent` also preserves the terminal background and follows
its contrast.

In the TUI, press `/`, then type the `>` character followed by `theme` to
switch request search into the command palette. Use Up/Down to preview a theme.
Press Enter to save it, or Esc to restore the previous theme. You can also use:

```bash
quark theme list
quark theme set light
quark theme validate
quark --theme dark tui          # one session only
```

For a custom theme, create `<config-dir>/themes/ocean.toml` (the default config
directory is `~/.quark`):

```toml
extends = "dark" # or "light"

[colors]
foreground = "#c0caf5"
background = "#1a1b26" # use "transparent" to inherit the terminal
muted = "#737aa2"
accent = "#7aa2f7"
info = "#7dcfff"
success = "#9ece6a"
warning = "#e0af68"
error = "#f7768e"
active_border = "#ffffff"
match = "#e0af68"
get = "#9ece6a"
post = "#7aa2f7"
put = "#e0af68"
delete = "#f7768e"
syntax = "monokai" # Chroma style for JSON
```

Every color is optional and inherits from `extends`. Colors use six-digit hex
values. The filename is the theme name: run `quark theme validate ocean`, then
select `ocean` in the TUI or use `quark theme set ocean`. Quark checks the active
custom theme file every two seconds and reloads valid edits. An invalid edit
leaves the last working palette in place and shows an error.

The TUI chooses a theme in this order: `--theme`, `QUARK_THEME`, `[ui].theme` in
`config.toml`, then `auto`. `--config` moves both `config.toml` and `themes/` to
the selected directory.
