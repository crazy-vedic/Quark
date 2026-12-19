package exec

import (
	"log/slog"
	"net/http"
	"time"
)

type options struct {
	timeout           time.Duration
	maxResponseSize   int
	historyBodyLimit  int
	maxDownload       int64
	logger            *slog.Logger
	preRequestHooks   []PreRequestHook
	postResponseHooks []PostResponseHook
	variableResolver  VariableResolver
	executionWriter   ExecutionWriter
	followRedirects   bool
	maxRedirects      int
	cookieJar         http.CookieJar
	fileBaseDir       string
	openBrowser       func(target string) error
}

func defaultOptions() options {
	return options{
		timeout:          30 * time.Second,
		maxResponseSize:  10 << 20, // 10 MiB
		maxDownload:      1 << 30,  // 1 GiB
		historyBodyLimit: DefaultHistoryBodyLimit,
		logger:           slog.Default(),
		followRedirects:  true,
		maxRedirects:     10,
		openBrowser:      openSystemBrowser,
	}
}

// Option configures an Executor. Use the With* functions in this package.
// This interface is sealed: only types in this package can implement it.
type Option interface{ apply(*options) }

type timeoutOption time.Duration

func (o timeoutOption) apply(opts *options) { opts.timeout = time.Duration(o) }

// WithTimeout sets the per-request timeout.
func WithTimeout(d time.Duration) timeoutOption { return timeoutOption(d) }

type redirectsOption struct {
	follow bool
	max    int
}

func (o redirectsOption) apply(opts *options) {
	opts.followRedirects = o.follow
	opts.maxRedirects = o.max
}

// WithRedirects configures whether HTTP redirects are followed and the maximum
// number of hops. A non-positive maximum prevents following any redirect.
func WithRedirects(follow bool, max int) redirectsOption {
	return redirectsOption{follow: follow, max: max}
}

type maxRespSizeOption int

func (o maxRespSizeOption) apply(opts *options) { opts.maxResponseSize = int(o) }

// WithMaxResponseSize sets the in-memory threshold (bytes). Responses larger
// than this are streamed to a temp file and ExecuteResult.TempPath is set.
func WithMaxResponseSize(n int) maxRespSizeOption { return maxRespSizeOption(n) }

// DefaultHistoryBodyLimit is the largest response body prefix, in bytes, that
// is stored in execution history. Larger bodies are cut and marked truncated.
const DefaultHistoryBodyLimit = 1 << 20 // 1 MiB

type historyBodyLimitOption int

func (o historyBodyLimitOption) apply(opts *options) { opts.historyBodyLimit = int(o) }

// WithHistoryBodyLimit sets how many bytes of each response body are stored in
// execution history. Zero or less stores whole bodies.
func WithHistoryBodyLimit(n int) historyBodyLimitOption { return historyBodyLimitOption(n) }

type maxDownloadOption int64

func (o maxDownloadOption) apply(opts *options) { opts.maxDownload = int64(o) }

// WithMaxDownload caps the total response body size in bytes, including
// bodies streamed to a temp file. A larger response fails with
// ErrDownloadTooLarge and its partial file is removed. Zero or a negative
// value means no limit.
func WithMaxDownload(n int64) maxDownloadOption { return maxDownloadOption(n) }

type loggerOption struct{ l *slog.Logger }

func (o loggerOption) apply(opts *options) { opts.logger = o.l }

// WithLogger sets a custom slog.Logger.
func WithLogger(l *slog.Logger) loggerOption { return loggerOption{l} }

type preHooksOption struct{ hooks []PreRequestHook }

func (o preHooksOption) apply(opts *options) { opts.preRequestHooks = o.hooks }

// WithPreRequestHooks registers hooks to run before each HTTP dispatch.
func WithPreRequestHooks(hooks []PreRequestHook) preHooksOption { return preHooksOption{hooks} }

type postHooksOption struct{ hooks []PostResponseHook }

func (o postHooksOption) apply(opts *options) { opts.postResponseHooks = o.hooks }

// WithPostResponseHooks registers hooks to run after each HTTP response is received.
func WithPostResponseHooks(
	hooks []PostResponseHook,
) postHooksOption {
	return postHooksOption{hooks}
}

type variableResolverOption struct{ r VariableResolver }

func (o variableResolverOption) apply(opts *options) { opts.variableResolver = o.r }

// WithVariableResolver sets a resolver that maps collection IDs to environment variables.
// The resolver is called during Execute to substitute {{VAR}} placeholders in
// URL, Body, and Headers before the HTTP request is built.
func WithVariableResolver(r VariableResolver) variableResolverOption {
	return variableResolverOption{r}
}

type executionWriterOption struct{ w ExecutionWriter }

func (o executionWriterOption) apply(opts *options) { opts.executionWriter = o.w }

// WithExecutionWriter enables persistence of immutable execution history.
func WithExecutionWriter(w ExecutionWriter) executionWriterOption {
	return executionWriterOption{w}
}

type cookieJarOption struct{ jar http.CookieJar }

func (o cookieJarOption) apply(opts *options) { opts.cookieJar = o.jar }

// WithCookieJar makes the executor store and send cookies through jar. A nil
// jar (the default) disables cookie handling; Set-Cookie headers are still
// returned in the result.
func WithCookieJar(jar http.CookieJar) cookieJarOption { return cookieJarOption{jar} }

type fileBaseDirOption string

func (o fileBaseDirOption) apply(opts *options) { opts.fileBaseDir = string(o) }

// WithFileBaseDir sets the directory that relative @file references in
// request bodies and header values are resolved against. Without it they
// resolve against the process working directory.
func WithFileBaseDir(dir string) fileBaseDirOption { return fileBaseDirOption(dir) }

type browserOpenerOption struct{ open func(target string) error }

func (o browserOpenerOption) apply(opts *options) { opts.openBrowser = o.open }

// WithBrowserOpener replaces how OAuth 2.0 sign-in opens the authorization URL.
// The default starts the system browser. Tests pass a fake browser.
func WithBrowserOpener(open func(target string) error) browserOpenerOption {
	return browserOpenerOption{open}
}
