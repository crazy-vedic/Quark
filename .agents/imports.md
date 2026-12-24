# Imports

Quark supports importing requests from cURL commands, Postman Collection v2.1 exports, Bruno collections, Insomnia exports and OpenAPI documents.

Saved requests can be exported as POSIX-shell-safe cURL commands with `curl.ExportRequest`.

## cURL Import (`internal/curl/`)

### CLI Usage

```
quark import curl <curl-command> [--collection <id>] [--name <name>]
```

Implemented in `internal/cli/importcmd.go`, parsing in `internal/curl/`.

### Flow

1. Join args into single curl command string
2. `curl.Importer.Parse(reader)` → `ImportResult`
3. Print method, URL, security level, warnings
4. If `--collection` and `--name` provided: save as `domain.Request`
5. Otherwise: dry run (print only)

### ImportResult (`curl/result.go`)

```go
type ImportResult struct {
    Method   string
    URL      string
    Headers  map[string]string
    Body     string
    Security SecurityLevel  // safe, caution, dangerous
    AuthType, AuthConfig string // set only for -u ... --digest (Digest request auth)
    Certificate *CertificateSpec
    Options  domain.RequestOptions  // from -k, -L, --max-redirs, -x, -m; unset keeps defaults
    Warnings []string       // sorted
}
```

`-k`/`--insecure`, `-L`/`--location`, `--max-redirs`, `-x`/`--proxy` and `-m`/`--max-time` map to `Options`, not warnings. `-m` takes decimal seconds. An unsupported proxy scheme or a non-numeric time is an import error, because dropping it would send the request differently. `--max-redirs -1` warns, since Quark has no unlimited mode. Without `-L`, curl's no-redirect default is not imported: the request keeps Quark's redirect policy, as before.

### Parser Limits (`curl/parser.go`)

Warnings generated for unsupported or risky patterns:

- Shell variable expansion (`$VAR`, `$(cmd)`)
- `@filename` body references (not read from disk)
- Unsupported curl flags (silently skipped or warned)

Does not execute shell — parses the command string literally.

### TUI Import

TUI import mode accepts pasted cURL via `CurlImporter.Parse` interface. Same parser as CLI.

## Postman Import (`internal/postman/`)

### CLI Usage

```
quark import-postman <collection.json|directory> \
  [--collection-name <name>] \
  [--on-duplicate replace|duplicate|merge|skip] \
  [--include-disabled]
```

Orchestration (duplicates, merge, folders, variables, environments) is in `internal/postmanimport/`, which returns a structured `Result`. The `import-postman` command (`internal/cli/import_postman.go`) and the TUI importer both call it. Parsing is in `internal/postman/`.

### Single File

Import one Postman Collection v2.1 JSON:

```bash
quark import-postman ./MyCollection.postman_collection.json
```

### Bulk Directory

Import a Postman bulk export directory containing:

- Collection JSON files (`*.postman_collection.json`)
- Environment files (`*.postman_environment.json`) if present

Best for migrating workspaces with `{{variables}}` — environments are imported alongside collections.

### Duplicate Handling

`--on-duplicate` flag (default: `duplicate`):

| Action | Behavior |
|---|---|
| `replace` | Replace existing collection contents |
| `duplicate` | Create new collection with suffixed name |
| `merge` | Merge requests into existing collection |
| `skip` | Skip if collection name exists |

Interactive TTY may prompt when flag not set and duplicate detected.

### Mapping (`postman/mapper.go`)

Maps Postman collection items to Quark requests:

- Methods, URLs, headers, bodies. A header disabled in Postman goes to `Params.disabled_headers`; `--include-disabled` makes it active, with a warning
- Auth types (with warnings for unsupported modes). Bearer, Basic and header API keys become headers; `digest` becomes request auth (`AuthType: digest`, username/password only — realm/nonce come from the server)
- Folder structure → flat request list with names

**Limitations** (warnings emitted):

- Unsupported Postman auth types (OAuth1, OAuth2, AWS SigV4, etc.)
- Non-raw body modes (formdata, urlencoded partially supported)
- Pre-request/test scripts (not executed — Quark has its own hook system)
- Postman variables in URLs preserved as `{{VAR}}` for Quark env interpolation

### Environment Import (`postman/environment.go`)

Bulk export directories may include Postman environment files. Named Postman
environments are copied to each imported root collection as selectable Quark
environments because a bulk export does not associate an environment with one
collection. Explicit Postman globals merge into Quark's canonical Global
environment. Disabled and invalid variables are skipped with redacted warnings.

### Transactions

Bulk and multi-file imports use `store.BeginTransaction` for atomicity — all-or-nothing per import batch.

### Security Classification

Postman importer assigns security levels (similar to cURL) based on URL scheme and auth presence. Displayed in import summary.

## Bruno Import (`internal/bruno/`)

```
quark import-bruno <directory> [--collection-name <name>] [--on-duplicate replace|duplicate|merge|skip]
```

`bruno.Read(dir)` parses the directory into a `fileformat.Collection` and a list of warnings; `internal/cli/import_tree.go` saves it with `fileformat.Apply` in one transaction, so a parse error leaves nothing behind. The duplicate actions are those of `import-postman`.

| Bruno | Quark |
|---|---|
| `bruno.json` `name` | Collection name |
| Folder, `folder.bru` `meta.name` | Sub-collection. A folder without `.bru` files is skipped |
| `meta.seq` | Order of requests; requests without one follow by name |
| `collection.bru` / `folder.bru` auth and headers | Auth and default headers of that collection |
| `vars:pre-request` of a collection or folder | Its `default` environment |
| `environments/*.bru` | Environments of the root collection, with `extends` resolved |
| `vars:secret` | A variable with an empty value, and a warning |
| `params:query` with `~` | Disabled query parameter |
| `params:path` | Path parameter values |
| JSON, text, XML, SPARQL, form, multipart, GraphQL and file bodies | The matching body type; text types also set `Content-Type` |
| Basic, bearer, digest, API key, OAuth 2.0 client credentials and authorization code | The same auth type. Others are not imported |
| `settings` | Redirect and timeout options |

**Untrusted input:** the directory is read through `os.Root`. Links and special files are skipped, and an upload that points outside the directory is dropped, each with a warning. A `.bru` file may hold 16 MiB, a collection 256 MiB in 50,000 files, and folders may nest 64 deep. Parse errors give the file and line, never the content.

**Disabled headers** of a request go to `Params.disabled_headers`, for both Bruno and Insomnia (`importkit.RequestHeaders`). Collections and folders cannot hold them, so those are left out with a warning (`importkit.FolderHeaders`).

## Insomnia Import (`internal/insomnia/`)

```
quark import-insomnia <file> [--collection-name <name>] [--on-duplicate replace|duplicate|merge|skip]
```

`insomnia.ReadFile(path)` detects the version, turns the flat resource list of version 4 into the nested form of version 5, and maps both with the same code. Saving is shared with the Bruno importer.

| Insomnia | Quark |
|---|---|
| Workspace | Root collection. A workspace with only global environments is skipped with a warning |
| Folder, with its `environment`, `headers` and `authentication` | Sub-collection with a `default` environment, default headers and auth |
| `sortKey` | Order of requests |
| Base environment, sub environments | `default` environment, named environments |
| Nested values | Flat names as templates write them: `api.key`, `hosts[0]` |
| Vault variables | `vault.<name>` with an empty value, and a warning |
| `{{ _.name }}`, `{{ _['x-y'] }}` | `{{name}}`, `{{x-y}}` |
| `{% uuid 'v4' %}`, `{% now 'iso-8601' %}`, `{% now 'unix' %}` | `{{$guid}}`, `{{$isoTimestamp}}`, `{{$timestamp}}` |
| Disabled query parameters, path parameters | The same |
| JSON, text, form, multipart, GraphQL and file bodies | The matching body type. With "render body" off, `{{` is escaped |
| Basic, digest, bearer, API key, OAuth 2.0 client credentials and authorization code | The same auth type. A bearer prefix other than `Bearer` becomes an `Authorization` API key header. Others are not imported |
| Follow redirects `on` / `off` | Redirect option |

**Files to upload** keep their path and are not read during the import. Each one is reported, because Quark reads it when the request is sent: check the paths in a file from someone else.

**Untrusted input:** a file may hold 64 MiB and expand to 5 million values, which stops YAML alias bombs. Folders may nest 64 deep. A missing parent, a repeated ID or a loop of folders is an error, and nothing is saved.

## OpenAPI and Swagger Import (`internal/openapi/`, `internal/openapiimport/`)

`openapi.Convert` turns a document into folders and requests and does no I/O.
`openapiimport.Service.Import` reads the file, resolves a name conflict
(`duplicate`, `replace` or `skip`) and writes everything in one transaction. The
`import-openapi` command and the TUI dialog (`internal/tui/openapi_import.go`)
both call it and format its `Result`. The TUI always uses `duplicate`. A file may hold 64 MiB; a pipe such as `<(curl ...)` works too. See
[cli-commands.md](cli-commands.md) for the mapping.

`openapi.Convert(data)` accepts OpenAPI 3.x and Swagger 2.0. `swagger.go` rewrites a Swagger 2.0 document in memory to the OpenAPI 3 form, and the same converter then builds the requests. `definitions` and `parameters` stay in place, so local `$ref`s resolve. A `collectionFormat` other than `csv` is reported, since the values are joined with commas.

## Shared Patterns

All importers:

- Return sorted `Warnings []string`
- Produce data compatible with `domain.Request` / `domain.Collection`
- Do not execute HTTP during import

## Post-Migration Workflow

After import:

1. Verify requests in TUI or `quark request list`
2. Set up environments: `quark env set` or TUI env mode
3. Test with `quark run "Collection/Request"`
4. Edit auth/headers/body in TUI as needed

See also: [cli-commands.md](cli-commands.md), [domain-and-store.md](domain-and-store.md), [http-execution.md](http-execution.md).
