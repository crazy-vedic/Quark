# HTTP Execution

The execution engine lives in `internal/exec/`. It dispatches HTTP requests, handles variable interpolation, applies auth, optional pre/post hooks, streams large responses, and records execution history.

## Executor

```go
type Executor struct {
    client            *http.Client
    timeout           time.Duration
    maxResponseSize   int
    preRequestHooks   []PreRequestHook
    postResponseHooks []PostResponseHook
    variableResolver  VariableResolver
    executionWriter   ExecutionWriter
}
```

Constructed via `exec.New(transport, opts...)`:

| Option | Purpose |
|---|---|
| `WithTimeout(d)` | Per-request context timeout (default from config: 30s) |
| `WithMaxResponseSize(n)` | Threshold for streaming to temp file |
| `WithMaxDownload(n)` | Hard cap on total body size (default 1 GiB, `<= 0` = unlimited); wired from `http.max_download` |
| `WithVariableResolver(fn)` | Env var lookup for `{{VAR}}` substitution |
| `WithExecutionWriter(w)` | Persist execution history |
| `WithHistoryBodyLimit(n)` | Bytes of each body stored in history (default 1 MiB) |
| `WithPreRequestHooks(hooks)` | Pre-request chain |
| `WithPostResponseHooks(hooks)` | Post-response chain |

Production uses a custom `http.Transport` with `ResponseHeaderTimeout` matching config timeout. Tests inject `httptest` transports.

## Execute Pipeline

`Executor.Execute(ctx, req) (*ExecuteResult, error)` runs in order:

0. **Path params** — `:name` URL segments filled from `Params.path_values` (`exec.ApplyPathParams`); stored params that do not parse abort the send
1. **Pre-request hooks** — registration order; any error aborts (recorded in history)
2. **Variable substitution** — if `VariableResolver` configured
3. **Build HTTP request** — validate URL scheme, apply headers + auth; the body is sent per its body type (`none` sends nothing; `json`, `form-urlencoded` and `graphql` set their Content-Type when the request has none; `multipart` parts are read from their files and the Content-Type with a fresh boundary always replaces a stored one; `graphql` sends `{"query", "variables"}` built from the stored body, and non-object variables are refused)
4. **HTTP dispatch** — `client.Do` with per-request `context.WithTimeout`
5. **Read response** — in-memory or stream to temp file if over size text/plain threshold
6. **Post-response hooks** — errors logged via `slog.Warn`, chain continues
7. **Record execution** — best-effort history write

### Error Semantics

**HTTP 4xx/5xx are NOT Go errors.** They are valid responses — check `ExecuteResult.StatusCode`.

Errors returned only for:

- Network failures
- Timeouts (`exec.ErrTimeout`)
- Context cancellation (`exec.ErrRequestCancelled`)
- Invalid URL (`exec.ErrInvalidURL`)
- Unmatched variable (`exec.ErrUnresolvedVariable`)
- Pre-request hook failures

`classifyError` maps `context.Canceled` / `DeadlineExceeded` to sentinels.

### Execution History

`recordExecution` uses `context.WithoutCancel(ctx)` so history is written even when the request context is cancelled. Stores full request snapshot + response metadata.

For saved requests (`req.ID != ""`), history is written **synchronously inside `Execute()` before it returns** — including streamed large bodies (the temp file is re-read into `response_body`, up to the limit below).

History stores at most `DefaultHistoryBodyLimit` (1 MiB) of each body; `WithHistoryBodyLimit(n)` changes it (`n <= 0` stores whole bodies). A longer body is cut at a UTF-8 boundary, `response_body_truncated` is set, and `response_size` keeps the full size. Mid-download crashes produce no history row. Unsaved TUI sends (`req.ID == ""`) skip history. Temp files are display offload only, not a crash-recovery journal.

## URL Validation

`buildHTTPRequest` rejects non-HTTP schemes. `OpenWebSocket` (`internal/exec/websocket.go`) accepts only `ws`/`wss` and hands the handshake to `buildHTTPRequest` as `http`/`https`:

```go
// Only http and https allowed — rejects file://, gopher://, etc.
```

Malformed headers JSON → warn and send without custom headers (degraded, not fatal).

## Response Handling

Small bodies: read into memory in `ExecuteResult.Body`.

Large bodies (over `maxResponseSize`):

- Streamed to temp file in `/tmp` (chmod `0600`)
- `ExecuteResult.TempPath` set
- Full body still persisted to SQLite via `executionBody()` before `Execute` returns
- Caller **must** call `ExecuteResult.Cleanup()` to remove temp file
- TUI cleans up old temp files on new response (BUG-007); orphans after crashes are harmless

## WebSocket Sessions (`websocket.go`)

`OpenWebSocket(ctx, req)` performs the handshake for a `ws://` or `wss://` request using `github.com/coder/websocket`, through the executor's transport. Stored headers, auth and client certificates apply to the handshake exactly as they do for HTTP. The request must have no body.

- `WSSession.Receive()` returns one data message (`WSMessage`: `Binary`, `Data`, `At`). After the connection closes it returns an error wrapping `ErrWebSocketClosed`; a peer close frame adds its code and reason.
- `WSSession.SendText(ctx, text)` writes one text message. `Close(code, reason)` sends a close frame and releases the connection. It can wait for the peer's reply, so call it off the UI goroutine.
- The handshake is bounded by the executor timeout. The session then lives until `Close`, or until `ctx` is cancelled.
- The handshake is recorded in execution history for saved requests (status 101). Messages are not recorded.
- Incoming messages are capped at 16 MiB; a larger frame closes the connection.
Bodies larger than `maxDownload` (any path, in-memory or streamed) fail with
`ErrDownloadTooLarge`; the copy reads at most `maxDownload+1` bytes and the
partial temp file is removed. Any temp-file write/copy error also removes it.

## Variable Interpolation (`variables.go`)

Postman-style syntax:

| Pattern | Meaning |
|---|---|
| `{{VAR}}` | Named variable |
| `{{1}}` | Positional variable (1-indexed) |
| `{{1\|merchant_id}}` | Positional with named fallback |
| `{{$guid}}`, `{{$randomUUID}}` | Random UUID v4, new on each use |
| `{{$timestamp}}` | Current Unix time in seconds |
| `{{$isoTimestamp}}` | Current UTC time, ISO 8601 with milliseconds |
| `{{$randomInt}}` | Random integer from 0 to 1000 |
| `\{{` | Escape: sends a literal `{{` (so `\{{x}}` sends `{{x}}`) |

Applied to URL, headers, body, and auth config. `$` variables are built in and
resolve even with no environment active. A backslash directly before `{{` is
the escape, so `C:\{{dir}}` sends `C:{{dir}}`. Only `\{{` is special.

### Resolution Precedence

`exec.Variables` lists the sources in this order; `Interpolate` uses it.

1. Positional overrides (if any)
2. Named variables (`--var`)
3. `.env` files (`--env-file`, later files win)
4. Collection environment (active env vars)
5. Global environment vars
6. Shell variables (`--shell-env`, off by default)

`ResolveEnvVars(ctx, st, collectionID)` walks root-to-child and implements the chain:

- Global environment
- For each collection in the hierarchy: its `default` environment
- For each collection in the hierarchy: its own active environment, if set

More-specific child values override parent values. Global values remain the
fallback for variables not defined by any collection layer.

Unresolved variables → `ErrUnresolvedVariable`.

### External Variables (`external_vars.go`, `dotenv.go`)

Values from `.env` files and the shell must never be stored. `Interpolate` puts a
unique token in place of each one and fills the tokens in twice: with the values
for the request to send, and with `{{NAME}}` for the request to record
(`domain.Request.External`). `recordedRequest` builds the history snapshot from
that. In fields that a pre-request script changed, and in error texts, it looks
for the values themselves. The snapshot lists the names in `external_vars`, and
the TUI retry fills them in again with `RestoreExternal`.

A new caller that sends requests should build `exec.Variables` and call
`Interpolate`, not merge the values into the environment maps: merged values
would be recorded.

## Authentication (`auth.go`)

Applied after variable interpolation, before dispatch:

| AuthType | Behavior |
|---|---|
| Bearer | `Authorization: Bearer <token>` |
| Basic | `Authorization: Basic <base64(user:pass)>` |
| APIKey | Header or query param per `AuthConfig.In` |
| Digest | First send has no credentials. On a 401 with `WWW-Authenticate: Digest`, one retry carries the computed `Authorization` (RFC 7616; MD5, SHA-256 and their `-sess` forms; `qop=auth` or none; `userhash`). SHA-256 is preferred when several challenges are offered. A 401 without a usable challenge (e.g. `qop=auth-int` only) is returned as the response. See `digest.go`. |
| OAuth2 client credentials | Token from `TokenURL` (`grant_type=client_credentials`), cached in memory until it nears expiry; `Authorization: <token_type> <access_token>`. Runs in `applyOAuth2Auth` after the request is built and before the timeout starts |
| OAuth2 authorization code | Browser sign-in with PKCE (S256) and a loopback redirect on `127.0.0.1` (`state` checked). Token exchanged at `TokenURL`; expired tokens are refreshed with the refresh token, else sign-in runs again. Tokens are memory-only (`oauth2.go`) |
| Inherit | Replaced before sending by `exec.ApplyCollectionDefaults`, which runs before interpolation at every call site (TUI send, scheduled runs, CLI `run`, `request export-curl`, `schedule`). It takes the nearest collection auth (empty or inherit defers to the parent; none stops). An explicit `Authorization` request header wins over inherited auth. Sending an unreplaced Inherit is an error |

Auth config stored as JSON in `Request.AuthConfig`.

## Cookies (`cookies.go`)

- A request's cookies are its stored `Cookie` header (no schema column). The TUI cookie editor (`edit_cookies`, default `K`) reads and rewrites only that header, so cookies persist with the saved request and `quark run` sends them.
- `WithCookieJar(jar)` sets `http.Client.Jar`. `main.go` passes a `*SessionJar` only when `[http] cookie_jar = true`. The jar is in memory, never persisted, and is shared by every request of the process.
- `Executor.ClearSessionCookies()` empties a `*SessionJar` and returns false when no jar is configured. Bound to `clear_cookies` (default `X`).
- `ResponseCookies(headers)` parses `Set-Cookie` for display (TUI response Headers tab).

## Per-request Options (`request_settings.go`)

`Request.Options` (see [domain-and-store.md](domain-and-store.md)) overrides the executor's defaults for one request: timeout, follow redirects, max redirects, proxy, and skip TLS verification.

- `effectiveSettings(opts)` merges the options over the defaults.
- Requests whose redirect settings match the defaults share `e.client` and its pool. Others get a new `http.Client` with the same `Jar`, and a transport when a proxy, TLS or timeout override is set.
- Transport: `transport.Manager` implements the unexported `variantTransport` interface (`Variant(proxy, skipTLSVerify, headerTimeout)`). It keeps each host's client certificate and caches one pool per host and setting combination, dropped on `Reload`. Any other `*http.Transport` is cloned per request and its idle connections are closed afterwards. Any other RoundTripper returns `ErrUnsupportedOption` for proxy, TLS or timeout overrides, before anything is sent.
- `exec.ErrUnsupportedOption` and `domain.ErrInvalidRequestOptions` are the sentinel errors. An invalid proxy is refused before sending.
- The history snapshot records `options` only when they are set. Variable substitution (`copyRequest`) copies them, so they apply to every real send.

Set in the TUI with the options editor (`O` in the request pane). From `quark import curl`, the curl flags `-k`/`--insecure`, `-L`/`--location`, `--max-redirs`, `-x`/`--proxy` and `-m`/`--max-time` set them. `curl -k` and `-x` raise the import's security level to Review.

## Exec Hooks (`hooks.go`)

```go
type PreRequestHook interface {
    BeforeRequest(ctx context.Context, req *domain.Request) (*domain.Request, error)
}
type PostResponseHook interface {
    AfterResponse(ctx context.Context, req *domain.Request, result *ExecuteResult) error
}
```

Optional extension point via `WithPreRequestHooks` / `WithPostResponseHooks`. Production
`main.go` registers `NewExtractionHook` (`extract.go`) as the post-response hook. It fills
`ExecuteResult.Extracted`, which `quark run` prints and the TUI summarizes in the status line.
JSONPath evaluation lives in `internal/jsonpath` (a documented subset, no filters or wildcards).

## ExecuteResult (`result.go`)

Key fields:

```go
type ExecuteResult struct {
    StatusCode      int
    Headers         http.Header
    Body            []byte
    TempPath        string  // non-empty if body streamed to file
    ResponseTime    time.Duration
    ContentType     string
    Timing          Timing // DNS, Connect, TLS, TTFB, Download, Reused
}
```

`Timing` (`timing.go`) is recorded with `net/http/httptrace` for every
dispatch. It describes the final hop when redirects are followed (the
recorder resets on each `GetConn`). TTFB is measured from the request being
written to the first response byte; Download from the first byte to the end
of the body read. Phases that did not happen (reused connection, plain http,
IP literal) stay zero, and `Compact()` omits them. Transports that fire no
trace hooks (test round-trippers) leave `Timing` zero. This is network
timing; `internal/timing` is unrelated UI instrumentation.

Methods: `Cleanup()` removes temp file if set.

## Event Streams (`sse.go`)

`ExecuteStream(ctx, req, StreamHandler{OnOpen, OnEvent})` reads a
`text/event-stream` response incrementally: `OnOpen` gets the status and headers,
then `OnEvent` gets each `SSEEvent` (Type, ID, Data, Retry) as soon as its blank
line arrives. Other content types are read exactly as `Execute` reads them and
never reach the handler. `Execute` is `ExecuteStream` with an empty handler.

- The per-request timeout does not apply once an event stream has started; the
  stream runs until the server closes it or `ctx` is cancelled. A cancelled
  stream ends normally and returns what was received. Timeouts before the
  headers arrive still fail with `ErrTimeout`.
- The raw bytes are kept as the result body (spilled to a 0600 temp file past
  `maxResponseSize`), so history stores the stream in wire form.

## Sentinel Errors

```go
exec.ErrTimeout
exec.ErrRequestCancelled
exec.ErrInvalidURL
exec.ErrUnresolvedVariable
```

Always use `errors.Is` for checks.

## CLI Integration

`quark run` (`internal/cli/run.go`):

1. Resolve collection/request by path
2. Call `executor.ExecuteStream(ctx, req, handler)`; event streams print as they arrive (not with `-o`/`-i`)
3. Print status, headers, body (or temp file notice); `--verbose` adds a
   `Phases:` line on stderr from `ExecuteResult.Timing`
4. Exit non-zero on execution error (not on 4xx/5xx)

## TUI Integration

TUI calls `RequestExecutor.Execute` via the narrow interface in `internal/tui/interfaces.go`. Results rendered in response pane with syntax highlighting for JSON. When the executor also implements `StreamingRequestExecutor` (`internal/tui/sse_stream.go`), an event stream is shown event by event; stream items from a replaced request are dropped, and Esc cancels the stream.

See also: [domain-and-store.md](domain-and-store.md), [config-and-data.md](config-and-data.md), [caveats.md](caveats.md).
