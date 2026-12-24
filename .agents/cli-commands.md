# CLI Commands

All subcommands are registered in `cmd/quark/main.go` and implemented in `internal/cli/`. CLI handlers are thin — they parse args, call store/exec, and print output. No business logic beyond orchestration.

Persistent flags (all subcommands): `--debug`, `--config <dir>`.

## Command Tree

```
quark                          # Default: launch TUI
quark tui                      # Launch TUI explicitly
quark collection list
quark collection create <name>
quark collection move <collection> <new-parent|/>
quark request list [--collection <id>]
quark request export-curl <Collection/Request>
quark request create <Collection/Request> [--method <verb>] [--url <url>]
quark request show <Collection/Request>
quark request rename <Collection/Request> <new-name>
quark request delete <Collection/Request> --yes
quark run <Collection/Request> [-o <file>] [-i] [--env <name>] [--var key=value] [--env-file <path>] [--shell-env]
quark history <Collection/Request> [execution-id] [--limit <n>]
quark test <collection> [--format text|junit|tap] [--bail] [--env-file <path>] [--shell-env]
quark search <query>
quark schedule add <Collection/Request> --at <time>
quark schedule list
quark schedule cancel <run-id>
quark schedule run-due
quark import curl <curl-command> [--collection <id>] [--name <name>]
quark import-postman <file|dir> [--collection-name <name>] [--on-duplicate <action>] [--include-disabled]
quark import dir <dir> [--collection-name <name>] [--on-duplicate <action>]
quark export <collection> <dir>
quark export-postman <collection>
quark export-har <Collection/Request>
quark import-bruno <dir> [--collection-name <name>] [--on-duplicate <action>]
quark import-insomnia <file> [--collection-name <name>] [--on-duplicate <action>]
quark import-openapi <file> [--collection-name <name>] [--on-duplicate <action>]
quark env list [<collection-id>]
quark env create <collection-id> <name>
quark env set <collection-id> <env-name> <key> <value>
quark env set-global <key> <value>
quark env delete <collection-id> <env-name>
quark env active <collection-id> <env-name>
quark keybindings list
quark keybindings set <action> <key>
quark keybindings reset
quark warp-completion           # Warp terminal shell completion plugin
```

## collection

**Source:** `internal/cli/collection.go`

| Subcommand | Args | Description |
|---|---|---|
| `list` | — | List all collections (ID, name) |
| `create` | `<name>` | Create a new collection |

## request

**Source:** `internal/cli/request.go`

| Subcommand | Flags | Description |
|---|---|---|
| `list` | `--collection <id>` | List requests in a collection |

Shell completion available for `--collection` via `CompleteCollectionIDs`.

## run

**Source:** `internal/cli/run.go`

```
quark run <Collection/Request> [-o <file>] [-i] [--env <name>] [--var key=value] [--env-file <path>] [--shell-env]
```

Executes a saved request by path (collection name / request name). Uses `exec.Executor.ExecuteStream`. A `text/event-stream` response prints one `data` payload per line as events arrive (not with `-o` or `-i`); Ctrl+C ends the stream. Prints status (stderr), body (or temp file path for large bodies). `-o` writes the body to a file, `-i` prints status and headers on stdout before the body, `--env` picks an environment for one run without changing the active one (`resolveRunEnvironments` in `run.go`). `--env-file` (repeatable) and `--shell-env` add variables from outside the database, as they do for `quark test`, `quark tui` and bare `quark` (`external_vars.go`); see [http-execution.md](http-execution.md#external-variables-external_varsgo-dotenvgo).

### `quark history`

**Source:** `internal/cli/history.go`

```
quark history <Collection/Request> [execution-id] [--limit <n>]
```

Without an execution ID, lists the request's recorded runs newest first (ID, completed time, status, time, size, error); `--limit` defaults to 20, `0` lists all. With an execution ID, or a unique prefix of one, prints that run's status, headers and stored body. The path is resolved as `quark run` resolves it.

### `quark test`

**Source:** `internal/cli/test.go`, `internal/runner/`

```
quark test <collection> [--format text|junit|tap] [--bail]
```

Runs every enabled request of a collection in order (own requests by sort order, then child collections depth first) through `runner.Run`, so extraction, assertions, scripts and collection auth/header defaults apply; a failed assertion or script check fails the request. Environments are re-read for each request. `--format junit` writes JUnit XML with one testsuite per collection; `tap` writes TAP version 13. `--bail` stops after the first failure. The command exits non-zero when any request fails.

### `quark request export-curl`

**Source:** `internal/cli/request.go`

```
quark request export-curl <Collection/Request>
```

Prints the saved request as a single curl command (the same one the TUI copies with its export-curl key). `{{variables}}` are filled in from the collection's active environment and Global, as `quark run` does; a variable with no value is an error. Headers saved as arrays emit one `-H` per value. Fails with a clear message if the headers JSON is malformed or a value is not a string or string array.

Shell completion via `CompleteRequestPaths`.

### `quark request create | show | rename | delete`

**Source:** `internal/cli/request.go`

```
quark request create <Collection/Request> [--method <verb>] [--url <url>]
quark request show <Collection/Request>
quark request rename <Collection/Request> <new-name>
quark request delete <Collection/Request> --yes
```

`Collection/Request` splits at the last slash, so nested collections work (`API/Users/List users`). The collection part accepts an ID, a name or a nested path, as `--collection` does. `create` defaults to GET with an empty URL, enabled, and sets headers to `{}`; the method must be one of the schema's verbs. Headers, body and auth are set in the TUI. `show` prints the method, URL, enabled state, auth type, headers and body, never the auth config. `rename` and `create` reject names containing `/` and clashes with an existing name in the collection. `delete` refuses without `--yes`.

## search

**Source:** `internal/cli/search.go`

```
quark search <query>
```

Fuzzy search across all collections. Uses `internal/search.Searcher`.

## schedule

**Source:** `internal/cli/schedule.go`

| Subcommand | Args/Flags | Description |
|---|---|---|
| `add` | `<Collection/Request> --at <time>` | Schedule a future run (refused for a disabled request) |
| `list` | — | List scheduled runs |
| `run-due` | — | Execute all pending runs due now |

**`--at` formats** (parsed by `internal/schedule/parse.go`):

- Go duration: `30s`, `10m`, `1h`
- Relative: `in 10m`, `in 2h`
- RFC3339: `2026-07-03T15:00:00Z`
- Local datetime: `2026-07-03 15:00`

**Important:** Scheduling is **not a daemon**. `schedule add` only persists a row. Due runs execute when:

- `quark schedule run-due` is invoked (e.g. via cron), or
- The TUI's in-app timer fires

`quark schedule cancel <run-id>` marks a pending run `cancelled` so it never fires. It accepts the full ID or the 8+ character prefix that `schedule list` prints. Only pending runs can be cancelled.

## import

**Source:** `internal/cli/importcmd.go`

```
quark import curl <curl-command> [--collection <id>] [--name <name>]
```

Without `--collection` and `--name`, performs a **dry run** (prints parsed method/URL/warnings, does not save).

Flags:

| Flag | Required to save | Description |
|---|---|---|
| `--collection` | Yes | Target collection ID |
| `--name` | Yes | Request name |

## import-postman

**Source:** `internal/cli/import_postman.go` (command); import logic in `internal/postmanimport/`

```
quark import-postman <collection.json|directory>
```

Imports Postman Collection v2.1 JSON or a bulk export directory (collections + environment files).

| Flag | Default | Description |
|---|---|---|
| `--collection-name`, `-n` | (from file) | Override imported collection name |
| `--on-duplicate` | `duplicate` | Action when name exists: `replace`, `duplicate`, `merge`, `skip` |
| `--include-disabled` | off | Import headers switched off in Postman as active headers. Each one is listed as a warning (name only, never the value). By default they are imported switched off |

Interactive prompts may appear for duplicate handling when run in a TTY. Uses transactions for atomic imports.

See [imports.md](imports.md) for mapping limits.

### import dir

**Source:** `internal/cli/files.go`, `internal/fileformat/`

```
quark import dir <dir>
```

Imports a collection directory written by `quark export`, or every such directory directly inside `<dir>`. Requests, sub-collections and environments are read from YAML files. `--collection-name`/`-n` renames a single collection. `--on-duplicate` takes `replace`, `duplicate` (default), `merge` or `skip`, as for `import-postman`. In `merge`, existing environment variables keep their values and each conflict is printed as a warning.

## export

**Source:** `internal/cli/files.go`, `internal/fileformat/export.go`

```
quark export <collection> <dir>
```

Writes a collection, its nested collections and its environments under `<dir>/<collection-slug>/`: one YAML file per request, a `collection.yaml` per collection and one file per environment in `environments/`. Output is deterministic (no IDs or timestamps), so re-exporting unchanged data produces identical files. Re-exporting updates the previous export of that collection: files are replaced, and only the files that the previous export listed in its `collection.yaml` files (requests, sub-collections and environments) are removed when the collection no longer has them. Directories are removed only once empty. Anything else in the directory, such as `README.md`, notes or `.git`, is left alone. A directory that is not a Quark export is never overwritten. Auth secrets are written as plain text, so review the directory before committing it.

## export-postman

**Source:** `internal/cli/export_postman.go`, format in `internal/postman/export.go`

```
quark export-postman <collection>
```

Prints a collection, its folders and its requests as a Postman Collection v2.1 JSON document on stdout. The default environment's variables become collection variables. Bearer, basic and API key auth become Postman auth blocks. Folders without requests are omitted. Output is deterministic. Auth types other than none, bearer, basic and api_key are an error. Secrets are written as plain text.

## export-har

**Source:** `internal/cli/export_har.go`, format in `internal/har/har.go`

```
quark export-har <Collection/Request>
```

Prints the execution history of one saved request as a HAR 1.2 document on stdout, oldest entry first. Each entry shows the request as sent (including the auth header or API key query parameter) and the response. Failed sends carry the error in the entry `comment`. With no history, the document has no entries and a note is printed to stderr.

## import-openapi

**Source:** `internal/cli/import_openapi.go` (command); saving in `internal/openapiimport/`, which the TUI also uses; conversion in `internal/openapi/openapi.go`

```
quark import-openapi <file.json|file.yaml>
```

Imports an OpenAPI 3.x or Swagger 2.0 document (JSON or YAML). The root collection is named after `info.title`; each tag becomes a sub-collection (untagged operations stay at the root). The first server becomes `baseUrl` in the default environment, path parameters become `{{name}}` placeholders with their example values as defaults, and required query and header parameters are added with example values. JSON request bodies are generated from `example`, `examples` or the schema. Bearer, basic and API key security are mapped to Quark auth with `{{token}}`, `{{username}}`, `{{password}}` and `{{apiKey}}` placeholders; OAuth2 and OpenID Connect are not mapped, and each unmapped construct is printed as a warning. A Swagger 2.0 document is first rewritten to the OpenAPI 3 form (`internal/openapi/swagger.go`): `host`, `basePath` and `schemes` become the server (https is preferred), `body` parameters become the JSON body, and `formData` parameters become a form or multipart body.

| Flag | Default | Description |
|---|---|---|
| `--collection-name`, `-n` | `info.title` | Override the collection name |
| `--on-duplicate` | `duplicate` | Action when a root collection of that name exists: `duplicate` (saved as `Name 1`), `replace`, or `skip` |

## import-bruno

**Source:** `internal/cli/import_bruno.go` (command, with `import_tree.go`), format in `internal/bruno/`

```
quark import-bruno <directory>
```

Imports a Bruno collection, the directory that holds `bruno.json`. Folders become sub-collections and keep their auth, headers and variables; files in `environments/` become environments. Everything that cannot be mapped is printed to stderr as a warning that names the request. The import is saved in one transaction, and nothing outside the directory is read. See [imports.md](imports.md) for the mapping.

| Flag | Default | Description |
|---|---|---|
| `--collection-name`, `-n` | name in `bruno.json` | Override the collection name |
| `--on-duplicate` | `duplicate` | Action when a root collection of that name exists: `replace`, `duplicate`, `merge` or `skip`. Without the flag, a terminal is asked |

## import-insomnia

**Source:** `internal/cli/import_insomnia.go` (command, with `import_tree.go`), format in `internal/insomnia/`

```
quark import-insomnia <file>
```

Imports an Insomnia export: version 4 (JSON or YAML) or version 5 (YAML). Each workspace becomes a collection, the base environment becomes its `default` environment, and sub environments keep their names. Everything that cannot be mapped is printed to stderr as a warning that names the request. Each workspace is saved in its own transaction. See [imports.md](imports.md) for the mapping.

| Flag | Default | Description |
|---|---|---|
| `--collection-name`, `-n` | workspace name | Override the collection name. An error if the file holds several workspaces |
| `--on-duplicate` | `duplicate` | Action when a root collection of that name exists: `replace`, `duplicate`, `merge` or `skip`. Without the flag, a terminal is asked |

## env

**Source:** `internal/cli/env.go`

| Subcommand | Args | Description |
|---|---|---|
| `list` | `[<collection-id>]` | List environments (all or per collection) |
| `create` | `<collection-id> <name>` | Create environment for collection |
| `set` | `<collection-id> <env-name> <key> <value>` | Set key in collection environment |
| `set-global` | `<key> <value>` | Set key in global environment |
| `delete` | `<collection-id> <env-name>` | Delete environment |
| `active` | `<collection-id> <env-name>` | Set active environment (persists for TUI and `quark run`) |

**Note:** `env active` writes to `collection_active_env`. CLI `run` and the TUI both resolve variables via the active env → `default` → first env chain.

Every collection gets a `default` environment on store init. A `global` environment always exists.

## keybindings

**Source:** `internal/cli/keybindings.go`

Does **not** require store initialization — reads/writes `config.toml` directly.

| Subcommand | Args | Description |
|---|---|---|
| `list` | — | Show current keybindings grouped by category |
| `set` | `<action> <key>` | Set binding (validates action exists, checks conflicts) |
| `reset` | — | Reset all to defaults |

Persists via `config.SaveKeybindings` (preserves other config sections).

## theme

**Source:** `cmd/quark/theme.go`, `internal/theme/theme.go`

No store initialization is required. `list` shows built-in and local themes,
`set <name>` validates and saves `[ui].theme`, and `validate [name]` checks a
theme file or the current selection. For the TUI, theme precedence is
`--theme` > `QUARK_THEME` > `[ui].theme` > `auto`.

## warp-completion

**Source:** `internal/cli/warp_completion.go`

Generates Warp terminal shell completion plugin JSON. No store access.

## Shell Completion

**Source:** `internal/cli/completion_cmd.go`, `internal/cli/completion_install.go`

`quark completion setup [--shell X]` (or `completion <shell> --setup`) writes the
script and appends a block between `# >>> quark completion >>>` markers to the
rc/profile file (fish needs no rc block). The zsh block only prepends the
completion dir to `fpath` and, when `compdef` already exists, autoloads and
registers `_quark`; it never runs `compinit`. zsh setup deletes only this host's
dump (`.zcompdump`, `.zcompdump.zwc`, `.zcompdump-<short-host>-*`).
`quark completion uninstall [shell]` removes the marked block and the script.

Several commands register `ValidArgsFunction` for cobra completion:

- `CompleteCollectionIDs` — collection list
- `CompleteRequestPaths` — collection/request path
- `CompleteCollectionThenEnvironment` — collection then environment name

Used when `lazyCommand` (`cmd/quark/lazy.go`) mirrors the real commands.

## CLI vs TUI

| Feature | CLI | TUI |
|---|---|---|
| Run requests | `quark run` | Enter / shortcut |
| Manage collections | `collection` commands | Sidebar |
| Environments | `env` commands | Env mode (`e`) |
| Import cURL | `import curl` | Import modal |
| Import Postman | `import-postman` | `I` in the sidebar |
| Import Bruno | `import-bruno` | Not available in TUI |
| Import Insomnia | `import-insomnia` | Not available in TUI |
| Import OpenAPI | `import-openapi` | `O` in the sidebar |
| Search | `search` | Search mode (`s`) |
| Schedule | `schedule` commands | Schedule mode |
| Keybindings | `keybindings` commands | Not configurable in TUI (use CLI) |

See also: [entrypoints.md](entrypoints.md), [imports.md](imports.md), [config-and-data.md](config-and-data.md).
