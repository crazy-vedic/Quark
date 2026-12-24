# Config & Data

## Config Directory

Controlled by `--config` flag (default: `~/.quark`).

Use `--config` to override the config/data directory location. See [caveats.md](caveats.md).

Created with mode `0700` (owner-only) because it holds credentials.

### Contents

```
<config-dir>/
├── config.toml       # Optional user configuration
├── themes/           # Optional custom theme TOML files
├── key-usage.json    # How often each TUI action was used (orders the key hints)
├── quark.db          # SQLite database (WAL mode)
└── backup/           # Auto-backup copies of quark.db
    └── quark.db.YYYY-MM-DD-NNN
```

Debug keystroke logs go to `/tmp/quark_debug_logs/` (not under the config dir). See below.

## config.toml (`internal/config/config.go`)

Optional. All fields have defaults via `config.Default(configDir)`.

Loaded with merge semantics: only explicitly-set TOML fields override defaults (avoids bool zero-value clobbering for `FollowRedirects`, `AutoBackup`).

`config.LoadWithWarnings` returns a warning for each unrecognised key (typos, removed settings); those keys are ignored. The CLI prints warnings to stderr and the TUI shows them in the status bar at startup. `config.Validate` rejects values that cannot work and makes `Load` fail, naming the file: `ui.default_method` must be an HTTP method token, `ui.sidebar_width` must not be negative, `ui.sidebar_share` and `ui.request_share` must be at least 0 and below 1, `http.timeout` and `http.max_redirects` must not be negative (`timeout = "0s"` means no timeout), `backup.keep_last` must not be negative, and `updates.check_interval`, `updates.retry_after_failure` and `updates.timeout` must be positive.

### Sections

#### `[ui]`

| Field | Default | Values |
|---|---|---|
| `theme` | `auto` | Built-in (`auto`, `dark`, `light`, `transparent`) or a name from `themes/<name>.toml` |
| `default_method` | `GET` | HTTP method for new requests |
| `track_key_usage` | `true` | Count the shortcuts used in the TUI in `key-usage.json`, so key hints show the most used ones first. Action names and counts only; a missing or damaged file starts from zero |
| `editor` | `$EDITOR` or `vim` | External editor for body editing (`Ctrl+O` in the body editor); may include arguments, e.g. `code --wait` |
| `last_request_id` | unset | Request shown on the next start. Written by the TUI |
| `open_tabs` | unset | IDs of the saved requests open in TUI tabs, in tab order. Written by the TUI, and absent with fewer than two |
| `pager` | `$PAGER`, else `less` or `more` | Pager for the response body (`response_pager`, default `o`); may include arguments, e.g. `less -S` |
| `sidebar_width` | `0` | Sidebar columns in the wide layout. `0` = default. Written by the TUI, like the two below |
| `sidebar_share` | `0` | Sidebar's share of the height in the narrow layout, `0` (default size) to below `1` |
| `request_share` | `0` | Request pane's share of the request + response height, `0` (default split) to below `1` |

#### `[http]`

| Field | Default | Description |
|---|---|---|
| `timeout` | `30s` | Request timeout (Go duration syntax) |
| `follow_redirects` | `true` | Follow HTTP redirects |
| `max_redirects` | `10` | Max redirect hops |
| `max_download` | `"1GB"` | Max response body size; bytes or `KB`/`MB`/`GB` (1024 multiples, `config.ByteSize`). `0` = unlimited |
| `cookie_jar` | `false` | Keep response cookies in memory for the TUI session and send them on later requests. Never written to disk |

#### `[backup]`

| Field | Default | Description |
|---|---|---|
| `auto_backup` | `true` | Backup DB before writes |
| `keep_last` | `10` | Retained backup count |

#### `[history]`

| Field | Default | Description |
|---|---|---|
| `keep_last` | `50` | Executions kept per request. Older runs of the same request are deleted after each run. `0` keeps every run |

#### `[keybindings]`

User keybinding overrides. Managed via `quark keybindings set/reset`. Saved by `config.SaveKeybindings` which preserves other config sections.

All savers (`SaveTheme`, `SavePaneSizes`, `SaveKeybindings`, `SaveClientCertificates`, `SaveLastRequestID`, `SaveOpenTabs`) go through `updateConfig`, which edits the file text line by line (`tomledit.go`) so comments, blank lines and key order survive. The edited text is decoded and compared with the expected document; if it differs (an unusual layout such as a table built from dotted keys), the whole document is re-encoded instead. Writes are atomic and `0600` via `atomicfile.Write`.

### Config API

```go
config.Load(configDir) (Config, error)       // missing file → defaults, not error
config.Default(configDir) Config
config.SaveKeybindings(configDir, binds) error
config.SaveTheme(configDir, name) error
cfg.Timeout() time.Duration
cfg.BackupDir(dataDir) string                // → dataDir/backup
```

Load failure (unreadable file) logs `slog.Warn` and falls back to defaults in `main.go`.

In the TUI, config.toml writes (theme, pane sizes, keybindings, client certificates) run in a `tea.Cmd` and report back with `configSavedMsg`. Set `m.configSaving` while one is pending. Other config writes are refused until it finishes. The `saveMu` lock in `config` serializes the read-modify-write cycles.

## Environment Variables

| Variable | Used by | Purpose |
|---|---|---|
| `$EDITOR` | `config.Default` | External editor fallback |
| `$PAGER` | `config.Default` | Response pager fallback |
| `$QUARK_THEME` | `cmd/quark/main.go` | TUI theme override; below `--theme`, above config.toml |
| `$GITHUB_TOKEN` | `install.sh` | Private repo download auth |
| `$GITHUB_ACCESS_TOKEN` | `install.sh` | Alternative to GITHUB_TOKEN |

HTTP env vars for requests come from Quark's environment system (SQLite), not OS env, unless `--shell-env` or `--env-file` is given. Those values are never written to the database.

Custom theme files live in `<config-dir>/themes/`, declare `extends = "dark"` or
`"light"`, and optionally override semantic colors under `[colors]`. The
active custom file is checked every two seconds while the TUI is running;
invalid edits keep the last good palette. See [user-guide.md](user-guide.md#themes)
for the complete format.

## Debug Logging

`--debug` flag enables keystroke and diagnostic logging:

- **Path:** `/tmp/quark_debug_logs/debug.log` (matches `--debug` help text)
- Archives previous log as `debug_<epoch>.log` in the same directory

Debug logging is best-effort — failures silently disable logging.

## Security Model

### Credential Storage

Bearer tokens, Basic auth passwords, API keys, and OAuth 2.0 client secrets are stored **plaintext** in SQLite (OAuth 2.0 access and refresh tokens are not stored; they live in memory for the process):

- `requests.auth_config` JSON column
- Request headers may contain Authorization values
- Backups are full DB copies including credentials

Protection relies on:

- Config dir `0700`
- Backup files `0600`
- Response temp files in `/tmp` chmod `0600`

There is no encryption at rest.

### URL Scheme Restriction

Only `http://` and `https://` URLs are allowed for execution. Prevents SSRF-style attacks via `file://`, etc. WebSocket sessions accept only `ws://` and `wss://`, which map to the same HTTP handshake target (`http`/`https`) and nothing else.

### Single DB Connection

`SetMaxOpenConns(1)` serializes DB access within one process. `PRAGMA busy_timeout = 5000` waits up to 5s on lock contention. Multiple concurrent `quark` processes on the same DB file can still contend (WAL + busy_timeout mitigate but don't eliminate conflicts).

## Data Lifecycle

| Event | Effect |
|---|---|
| First run | Creates config dir, DB, migrations, global + default envs |
| Request run | Optional backup, execution history recorded, runs beyond `[history] keep_last` pruned |
| Request delete | Execution history retained (no FK) |
| Collection delete | Cascades to requests, environments, scheduled runs |
| Config change | Only changed keys rewritten, atomically; comments and other sections preserved |

See also: [entrypoints.md](entrypoints.md), [domain-and-store.md](domain-and-store.md), [caveats.md](caveats.md).
