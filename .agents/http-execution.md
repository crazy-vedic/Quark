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
| `WithVariableResolver(fn)` | Env var lookup for `{{VAR}}` substitution |
| `WithExecutionWriter(w)` | Persist execution history |
| `WithPreRequestHooks(hooks)` | Pre-request chain |
| `WithPostResponseHooks(hooks)` | Post-response chain |
| `WithLogger(l)` | slog logger |

Production uses a custom `http.Transport` with `ResponseHeaderTimeout` matching config timeout. Tests inject `httptest` transports.

## Execute Pipeline

`Executor.Execute(ctx, req) (*ExecuteResult, error)` runs in order:

1. **Pre-request hooks** — registration order; any error aborts (recorded in history)
2. **Variable substitution** — if `VariableResolver` configured
3. **Build HTTP request** — validate URL scheme, apply headers + auth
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

For saved requests (`req.ID != ""`), history is written **synchronously inside `Execute()` before it returns** — including streamed large bodies (temp file is re-read into `response_body`). Mid-download crashes produce no history row. Unsaved TUI sends (`req.ID == ""`) skip history. Temp files are display offload only, not a crash-recovery journal.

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

## Variable Interpolation (`variables.go`)

Postman-style syntax:

| Pattern | Meaning |
|---|---|
| `{{VAR}}` | Named variable |
| `{{1}}` | Positional variable (1-indexed) |
| `{{1\|merchant_id}}` | Positional with named fallback |

Applied to URL, headers, and body.

### Resolution Precedence

1. Positional overrides (if any)
2. Named variables from positional map
3. Collection environment (active env vars)
4. Global environment vars

`ResolveEnvVars(ctx, st, collectionID)` walks root-to-child and implements the chain:

- Global environment
- For each collection in the hierarchy: its `default` environment
- For each collection in the hierarchy: its own active environment, if set

More-specific child values override parent values. Global values remain the
fallback for variables not defined by any collection layer.

Unresolved variables → `ErrUnresolvedVariable`.

## Authentication (`auth.go`)

Applied after variable interpolation, before dispatch:

| AuthType | Behavior |
|---|---|
| Bearer | `Authorization: Bearer <token>` |
| Basic | `Authorization: Basic <base64(user:pass)>` |
| APIKey | Header or query param per `AuthConfig.In` |

Auth config stored as JSON in `Request.AuthConfig`.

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
`main.go` does not register hooks today.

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
2. Call `executor.Execute(ctx, req)`
3. Print status, headers, body (or temp file notice); `--verbose` adds a
   `Phases:` line on stderr from `ExecuteResult.Timing`
4. Exit non-zero on execution error (not on 4xx/5xx)

## TUI Integration

TUI calls `RequestExecutor.Execute` via the narrow interface in `internal/tui/interfaces.go`. Results rendered in response pane with syntax highlighting for JSON.

See also: [domain-and-store.md](domain-and-store.md), [config-and-data.md](config-and-data.md), [caveats.md](caveats.md).
