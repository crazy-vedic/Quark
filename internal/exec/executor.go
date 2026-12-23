package exec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/crazy-vedic/quark/internal/domain"
)

// VariableResolver resolves environment variables for a collection.
// Returns (collectionEnv, globalEnv) or a resolution error.
// The resolver is called synchronously during Execute, before building the HTTP request.
type VariableResolver func(collectionID string) (colEnv, globalEnv map[string]string, err error)

// Executor dispatches HTTP requests and returns structured results.
type Executor struct {
	client            *http.Client // constructed once in New(); transport is shared
	timeout           time.Duration
	maxResponseSize   int
	historyBodyLimit  int
	maxDownload       int64
	logger            *slog.Logger
	preRequestHooks   []PreRequestHook
	postResponseHooks []PostResponseHook
	variableResolver  VariableResolver
	executionWriter   ExecutionWriter
	// transport and the redirect defaults let requests with their own options
	// build a client that differs from the default one.
	transport       http.RoundTripper
	followRedirects bool
	maxRedirects    int
	cookieJar       http.CookieJar
	fileBaseDir     string
	tokens          *oauth2Cache
	openBrowser     func(target string) error
}

// New constructs an Executor with the given transport and options.
// Pass http.DefaultTransport in production; inject httptest transports in tests.
func New(transport http.RoundTripper, opts ...Option) *Executor {
	o := defaultOptions()
	for _, opt := range opts {
		opt.apply(&o)
	}
	client := &http.Client{
		Transport:     transport,
		Jar:           o.cookieJar,
		CheckRedirect: redirectPolicy(o.followRedirects, o.maxRedirects),
	}
	return &Executor{
		client:            client,
		timeout:           o.timeout,
		maxResponseSize:   o.maxResponseSize,
		historyBodyLimit:  o.historyBodyLimit,
		maxDownload:       o.maxDownload,
		logger:            o.logger,
		preRequestHooks:   o.preRequestHooks,
		postResponseHooks: o.postResponseHooks,
		variableResolver:  o.variableResolver,
		executionWriter:   o.executionWriter,
		transport:         transport,
		followRedirects:   o.followRedirects,
		maxRedirects:      o.maxRedirects,
		cookieJar:         o.cookieJar,
		fileBaseDir:       o.fileBaseDir,
		tokens:            newOAuth2Cache(),
		openBrowser:       o.openBrowser,
	}
}

// ClearSessionCookies empties the cookie jar when it is a *SessionJar. It
// reports false when no such jar is configured, so callers can tell the user
// that nothing was cleared.
func (e *Executor) ClearSessionCookies() bool {
	jar, ok := e.cookieJar.(*SessionJar)
	if !ok {
		return false
	}
	jar.Clear()
	return true
}

// Execute dispatches the request and returns a structured result.
// HTTP 4xx/5xx are not Go errors — they are valid responses. Check StatusCode.
// Returns nil, error only for network errors, timeouts, and context cancellation.
//
// Hook dispatch order:
//  1. Pre-request hooks fire in registration order. Any hook error aborts the request.
//  2. Variable substitution (if VariableResolver is configured).
//  3. HTTP dispatch.
//  4. Post-response hooks fire in registration order. Hook errors are logged via
//     slog.Warn; the next hook still fires regardless.
func (e *Executor) Execute(ctx context.Context, req *domain.Request) (*ExecuteResult, error) {
	return e.ExecuteStream(ctx, req, StreamHandler{})
}

// ExecuteStream is Execute with incremental reading of text/event-stream
// responses: h receives the response headers and then each event as it
// arrives. Once such a response has started, the per-request timeout no
// longer applies (the stream may stay open indefinitely); cancel ctx to stop
// it, which ends the stream normally and returns what was received. Other
// responses are read exactly as Execute reads them.
func (e *Executor) ExecuteStream(
	ctx context.Context,
	req *domain.Request,
	h StreamHandler,
) (*ExecuteResult, error) {
	startedAt := time.Now()
	record := func(snapshot *domain.Request, result *ExecuteResult, execErr error) {
		e.recordExecution(ctx, snapshot, result, execErr, startedAt, time.Now())
	}

	// 0. Fill path placeholders (such as :id) so hooks and the send see the real URL.
	withPath, err := ApplyPathParams(req)
	if err != nil {
		wrapped := fmt.Errorf("exec: %w", err)
		record(req, nil, wrapped)
		return nil, wrapped
	}
	req = withPath

	// 1-2. Pre-request hooks, then variable substitution.
	prepared, err := e.prepare(ctx, req)
	if err != nil {
		record(prepared, nil, err)
		return nil, err
	}
	req = prepared

	httpReq, err := buildHTTPRequest(ctx, req, e.fileBaseDir)
	if err != nil {
		// BUG-003: buildHTTPRequest already wraps ErrInvalidURL; don't double-wrap.
		// errors.Is(err, ErrInvalidURL) still works via chain.
		wrapped := fmt.Errorf("exec: build request: %w", err)
		record(req, nil, wrapped)
		return nil, wrapped
	}

	// The request's own options (timeout, redirects, proxy, TLS) override the
	// configured defaults for this request only.
	settings, err := e.effectiveSettings(req.Options)
	if err != nil {
		wrapped := fmt.Errorf("exec: request options: %w", err)
		record(req, nil, wrapped)
		return nil, wrapped
	}
	client, releaseTransport, err := e.clientFor(settings, req.Options.TimeoutMS > 0)
	if err != nil {
		wrapped := fmt.Errorf("exec: request options: %w", err)
		record(req, nil, wrapped)
		return nil, wrapped
	}
	defer releaseTransport()
	// OAuth 2.0 fetches or refreshes a token before the request timeout starts,
	// since a browser sign-in can outlast it.
	if err := e.applyOAuth2Auth(ctx, httpReq, req); err != nil {
		wrapped := fmt.Errorf("exec: %w", err)
		record(req, nil, wrapped)
		return nil, wrapped
	}

	// Apply per-request timeout on top of any deadline already in ctx.
	// A zero or negative timeout means "no timeout": WithTimeout(ctx, 0)
	// would be expired before the request is sent.
	timeoutCtx, cancel := ctx, context.CancelFunc(func() {})
	stopTimeout := func() {}
	if settings.timeout > 0 && h.enabled() {
		// A timer instead of a deadline, so it can be stopped once an
		// event stream starts. The cause tells a timeout from a cancel.
		causeCtx, cancelCause := context.WithCancelCause(ctx)
		timer := time.AfterFunc(settings.timeout, func() { cancelCause(context.DeadlineExceeded) })
		timeoutCtx = causeCtx
		cancel = func() {
			timer.Stop()
			cancelCause(context.Canceled)
		}
		stopTimeout = func() { timer.Stop() }
	} else if settings.timeout > 0 {
		timeoutCtx, cancel = context.WithTimeout(ctx, settings.timeout)
	}
	defer cancel()
	trace := &timingRecorder{}
	httpReq = httpReq.WithContext(trace.withTrace(timeoutCtx))

	// 3. HTTP dispatch.
	start := time.Now()
	// The cookie jar adds its cookies to httpReq while sending, so a Digest
	// retry starts from the headers as they were before the first send.
	header := httpReq.Header.Clone()
	resp, err := client.Do(httpReq)
	if err == nil && resp.StatusCode == http.StatusUnauthorized &&
		domain.NormalizeAuthType(req.AuthType) == domain.AuthTypeDigest {
		// applyRequestAuth already rejected an unparsable config.
		cfg, _ := domain.ParseAuthConfig(req.AuthConfig)
		httpReq.Header = header
		resp, err = e.retryWithDigest(client, httpReq, resp, cfg.Username, cfg.Password)
	}
	elapsed := time.Since(start)

	if err != nil {
		classified := e.classifyError(err)
		if timedOut(timeoutCtx, ctx) {
			classified = fmt.Errorf("exec: %w: %w", ErrTimeout, err)
		}
		record(req, nil, classified)
		return nil, classified
	}
	defer resp.Body.Close()

	var result *ExecuteResult
	if h.enabled() && IsEventStream(resp.Header.Get("Content-Type")) {
		stopTimeout()
		result, err = e.readEventStream(resp, elapsed, h, func() bool { return ctx.Err() != nil })
	} else {
		result, err = e.readResponse(resp, elapsed)
	}
	if err != nil {
		if h.enabled() && timedOut(timeoutCtx, ctx) {
			err = fmt.Errorf("exec: %w: %w", ErrTimeout, err)
		}
		record(req, nil, err)
		return nil, err
	}
	// client.Do returns when the headers arrive; the body is read above.
	// Report the whole exchange, not just the time to first byte.
	result.Duration = time.Since(start)
	result.Timing = trace.finish()

	// 4. Post-response hook chain. Errors are warnings — next hook still fires.
	for _, h := range e.postResponseHooks {
		if herr := h.AfterResponse(ctx, req, result); herr != nil {
			slog.Warn("exec: post-response hook error", "err", herr)
		}
	}

	record(req, result, nil)
	return result, nil
}

// prepare runs the pre-request hook chain and then variable substitution, the
// steps every dispatch shares. On error it returns the request as far as the
// chain got, so the caller can record it.
func (e *Executor) prepare(ctx context.Context, req *domain.Request) (*domain.Request, error) {
	for _, h := range e.preRequestHooks {
		next, err := h.BeforeRequest(ctx, req)
		if err != nil {
			return next, fmt.Errorf("exec: pre-request hook: %w", err)
		}
		req = next
	}
	if e.variableResolver == nil {
		return req, nil
	}
	colEnv, globalEnv, err := e.variableResolver(req.CollectionID)
	if err != nil {
		return req, fmt.Errorf("exec: resolve variables: %w", err)
	}
	interpolated, err := InterpolateRequest(req, colEnv, globalEnv)
	if err != nil {
		if errors.Is(err, ErrUnresolvedVariable) {
			return req, fmt.Errorf("exec: %w", err)
		}
		return req, fmt.Errorf("exec: variable substitution: %w", err)
	}
	return interpolated, nil
}

// buildHTTPRequest constructs a *http.Request from a domain.Request.
// Relative @file references are resolved against fileBaseDir.
func buildHTTPRequest(
	ctx context.Context,
	req *domain.Request,
	fileBaseDir string,
) (*http.Request, error) {
	// Validate scheme before handing to http.Client — reject file://, gopher://, etc.
	parsed, err := url.Parse(req.URL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		scheme := ""
		if parsed != nil {
			scheme = parsed.Scheme
		}
		return nil, fmt.Errorf(
			"%w: scheme %q is not allowed (must be http or https)",
			ErrInvalidURL,
			scheme,
		)
	}

	// Resolve header file references before preparing the body because
	// Content-Type controls body preparation.
	headers := make(http.Header)
	if req.Headers != "" && req.Headers != "{}" {
		parsedHeaders, err := parseHeaders(req.Headers)
		if err != nil {
			// Never send without the stored headers: that would silently
			// drop Authorization and change what the request means.
			return nil, fmt.Errorf("exec: request headers are not valid JSON: %w", err)
		}
		for key, values := range parsedHeaders {
			for _, value := range values {
				value, err := resolveHeaderFile(value, fileBaseDir)
				if err != nil {
					return nil, fmt.Errorf("exec: header %q: %w", key, err)
				}
				headers.Add(key, value)
			}
		}
	}

	var bodyReader io.Reader
	var multipartContentType string
	if bodyTypeOf(req) == domain.BodyTypeMultipart {
		payload, contentType, err := buildMultipartPayload(req.Body, fileBaseDir)
		if err != nil {
			return nil, err
		}
		if len(payload) > 0 {
			bodyReader = bytes.NewReader(payload)
			multipartContentType = contentType
		}
	} else {
		body, err := requestBodyForSend(req, fileBaseDir)
		if err != nil {
			return nil, err
		}
		if body != "" {
			bodyReader = newStringReader(body)
		}
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.Method, req.URL, bodyReader)
	if err != nil {
		return nil, err
	}
	for key, values := range headers {
		for _, value := range values {
			httpReq.Header.Add(key, value)
		}
	}

	if multipartContentType != "" {
		// The boundary is generated per send, so it always replaces any
		// Content-Type the request stored.
		httpReq.Header.Set("Content-Type", multipartContentType)
	} else if bodyReader != nil {
		if ct := domain.DefaultBodyContentType(bodyTypeOf(req)); ct != "" &&
			httpReq.Header.Get("Content-Type") == "" {
			httpReq.Header.Set("Content-Type", ct)
		}
	}

	if err := applySpecialRequestHeaders(httpReq); err != nil {
		return nil, err
	}

	if err := applyRequestAuth(httpReq, req); err != nil {
		return nil, err
	}

	return httpReq, nil
}

const maxRequestFileSize = 10 << 20

// bodyTypeOf returns the request's body type. A type that does not parse is
// reported by requestBodyForSend, so it is treated as raw here.
func bodyTypeOf(req *domain.Request) domain.BodyType {
	bodyType, err := domain.NormalizeBodyType(req.BodyType)
	if err != nil {
		return domain.BodyTypeRaw
	}
	return bodyType
}

// buildMultipartPayload encodes the stored parts as multipart/form-data and
// reads every file part now, so a missing or unreadable file fails before the
// request is sent. It returns the body and its Content-Type with a new boundary.
func buildMultipartPayload(stored, fileBaseDir string) ([]byte, string, error) {
	parts, err := domain.ParseMultipartParts(stored)
	if err != nil {
		return nil, "", fmt.Errorf("exec: %w", err)
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for _, part := range parts {
		if part.File == "" {
			if err := writer.WriteField(part.Name, part.Value); err != nil {
				return nil, "", fmt.Errorf("exec: multipart field %q: %w", part.Name, err)
			}
			continue
		}
		data, err := readRequestFile(domain.ResolveFileRefPath(fileBaseDir, part.File))
		if err != nil {
			return nil, "", fmt.Errorf("exec: multipart file %q: %w", part.File, err)
		}
		filename := part.Filename
		if filename == "" {
			filename = filepath.Base(part.File)
		}
		contentType := part.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(
			`form-data; name="%s"; filename="%s"`,
			escapeMultipartQuotes(part.Name),
			escapeMultipartQuotes(filename),
		))
		header.Set("Content-Type", contentType)
		partWriter, err := writer.CreatePart(header)
		if err != nil {
			return nil, "", fmt.Errorf("exec: multipart file %q: %w", part.File, err)
		}
		if _, err := partWriter.Write(data); err != nil {
			return nil, "", fmt.Errorf("exec: multipart file %q: %w", part.File, err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("exec: finish multipart body: %w", err)
	}
	if len(parts) == 0 {
		return nil, "", nil
	}
	return buf.Bytes(), writer.FormDataContentType(), nil
}

// escapeMultipartQuotes escapes a value for a quoted Content-Disposition parameter.
func escapeMultipartQuotes(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// requestBodyForSend returns the bytes to send for req's body type.
func requestBodyForSend(req *domain.Request, fileBaseDir string) (string, error) {
	bodyType, err := domain.NormalizeBodyType(req.BodyType)
	if err != nil {
		return "", fmt.Errorf("exec: %w", err)
	}
	switch bodyType {
	case domain.BodyTypeNone:
		return "", nil
	case domain.BodyTypeMultipart:
		return "", fmt.Errorf("exec: multipart bodies are built per send")
	case domain.BodyTypeFormURLEncoded:
		// Stored already encoded; variables were escaped on interpolation.
		return req.Body, nil
	case domain.BodyTypeGraphQL:
		return domain.GraphQLRequestPayload(req.Body)
	default:
		return requestBodyValue(req.Body, fileBaseDir)
	}
}

// requestBodyValue expands the exact @path form used by the Body editor and
// unescapes a literal "@@..." body (see domain.ParseFileRef). Keeping the
// reference in domain.Request means saved requests remain small and continue
// to follow changes to the referenced file.
func requestBodyValue(body, fileBaseDir string) (string, error) {
	path, isFile, literal := domain.ParseFileRef(body)
	if !isFile {
		// The body is sent exactly as stored. Re-formatting or validating it
		// here would change the bytes on the wire and block deliberately
		// malformed payloads. Pretty-printing is an editor concern (see the
		// TUI save path).
		return literal, nil
	}
	resolved := domain.ResolveFileRefPath(fileBaseDir, path)
	data, err := readRequestFile(resolved)
	if err != nil {
		return "", fmt.Errorf("exec: read body file %q: %w", resolved, err)
	}
	return string(data), nil
}

func resolveHeaderFile(value, fileBaseDir string) (string, error) {
	path, isFile, literal := domain.ParseFileRef(value)
	if !isFile {
		return literal, nil
	}
	resolved := domain.ResolveFileRefPath(fileBaseDir, path)
	data, err := readRequestFile(resolved)
	if err != nil {
		return "", fmt.Errorf("read file %q: %w", resolved, err)
	}
	return string(data), nil
}

func readRequestFile(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("file path is empty")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxRequestFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxRequestFileSize {
		return nil, fmt.Errorf("file exceeds %d MiB limit", maxRequestFileSize/(1<<20))
	}
	return data, nil
}

// applySpecialRequestHeaders maps headers that net/http treats as Request
// fields. Leaving them in Header alone makes them ineffective or produces a
// different wire request than the user entered.
func applySpecialRequestHeaders(req *http.Request) error {
	if host := req.Header.Get("Host"); host != "" {
		req.Host = host
		req.Header.Del("Host")
	}
	if rawLength := req.Header.Get("Content-Length"); rawLength != "" {
		length, err := strconv.ParseInt(strings.TrimSpace(rawLength), 10, 64)
		if err != nil || length < 0 {
			return fmt.Errorf("exec: invalid Content-Length %q", rawLength)
		}
		req.ContentLength = length
		req.Header.Del("Content-Length")
	}
	if transfer := req.Header.Get("Transfer-Encoding"); transfer != "" {
		var encodings []string
		for _, value := range strings.Split(transfer, ",") {
			value = strings.TrimSpace(strings.ToLower(value))
			if value == "" {
				continue
			}
			if value != "chunked" && value != "identity" {
				return fmt.Errorf("exec: unsupported Transfer-Encoding %q", value)
			}
			encodings = append(encodings, value)
		}
		req.TransferEncoding = encodings
		req.Header.Del("Transfer-Encoding")
	}
	if connection := req.Header.Get(
		"Connection",
	); strings.EqualFold(
		strings.TrimSpace(connection),
		"close",
	) {
		req.Close = true
		req.Header.Del("Connection")
	}
	return nil
}

// newScratchFile creates the temp file that holds a response body over the
// in-memory threshold. It is 0600 because bodies may contain sensitive data
// (tokens, PII), and the mode is restricted before any content is written.
func newScratchFile() (*os.File, error) {
	f, err := os.CreateTemp("", "quark-response-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("exec: create temp file: %w", err)
	}
	if err := os.Chmod(f.Name(), 0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return nil, fmt.Errorf("exec: chmod temp file: %w", err)
	}
	return f, nil
}

// readResponse reads the response body, streaming to /tmp if over threshold.
func (e *Executor) readResponse(
	resp *http.Response,
	elapsed time.Duration,
) (*ExecuteResult, error) {
	result := &ExecuteResult{
		StatusCode: resp.StatusCode,
		Status:     resp.Status,
		Headers:    map[string][]string(resp.Header),
		Duration:   elapsed,
	}

	lr := &io.LimitedReader{R: resp.Body, N: int64(e.maxResponseSize) + 1}
	body, err := io.ReadAll(lr)
	if err != nil {
		return nil, fmt.Errorf("exec: read body: %w", err)
	}

	result.Size = int64(len(body))
	if e.maxDownload > 0 && result.Size > e.maxDownload {
		return nil, e.downloadTooLarge()
	}

	if int(lr.N) == 0 {
		// Body exceeded threshold — write to temp file (lr.N == 0 because we
		// set it to maxResponseSize+1 and it was fully consumed).
		path, size, err := e.streamToTempFile(body, resp.Body)
		if err != nil {
			return nil, err
		}
		result.Size = size
		result.TempPath = path
		result.Body = nil
	} else {
		result.Body = body
	}

	return result, nil
}

// streamToTempFile writes head followed by the rest of rest into a new temp
// file and returns its path and total size. At most e.maxDownload bytes are
// accepted in total; on that or any other failure the partial file is
// removed so an oversized or broken download does not stay on disk.
func (e *Executor) streamToTempFile(
	head []byte,
	rest io.Reader,
) (path string, size int64, err error) {
	f, err := newScratchFile()
	if err != nil {
		return "", 0, err
	}
	name := f.Name()
	defer func() {
		closeErr := f.Close()
		if err == nil && closeErr != nil {
			err = fmt.Errorf("exec: close temp file: %w", closeErr)
		}
		if err != nil {
			_ = os.Remove(name)
			path, size = "", 0
		}
	}()
	// Write what we already read + remainder.
	n1, err := f.Write(head)
	if err != nil {
		return "", 0, fmt.Errorf("exec: write temp: %w", err)
	}
	src := rest
	if e.maxDownload > 0 {
		// Read one byte past the limit so an exact-size body is accepted
		// and a larger one is detected without reading it all.
		src = io.LimitReader(rest, e.maxDownload-int64(n1)+1)
	}
	n2, err := io.Copy(f, src)
	if err != nil {
		return "", 0, fmt.Errorf("exec: copy temp: %w", err)
	}
	size = int64(n1) + n2
	if e.maxDownload > 0 && size > e.maxDownload {
		return "", 0, e.downloadTooLarge()
	}
	return name, size, nil
}

func (e *Executor) downloadTooLarge() error {
	return fmt.Errorf("exec: %w (limit %d bytes); raise or disable it in config.toml",
		ErrDownloadTooLarge, e.maxDownload)
}

// timedOut reports whether timeoutCtx was ended by the stoppable stream
// timer rather than by the caller's parent context.
func timedOut(timeoutCtx, parent context.Context) bool {
	cause := context.Cause(timeoutCtx)
	return parent.Err() == nil && cause != nil &&
		errors.Is(cause, context.DeadlineExceeded) &&
		!errors.Is(timeoutCtx.Err(), context.DeadlineExceeded)
}

// classifyError maps network/context errors to Quark sentinel errors.
func (e *Executor) classifyError(err error) error {
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("exec: %w: %w", ErrRequestCancelled, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("exec: %w: %w", ErrTimeout, err)
	}
	return fmt.Errorf("exec: %w", err)
}
