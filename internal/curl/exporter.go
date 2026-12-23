package curl

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/crazy-vedic/quark/internal/domain"
)

// ExportOption configures ExportRequest.
type ExportOption func(*exportOptions)

type exportOptions struct {
	fileBaseDir string
}

// WithFileBaseDir sets the directory relative @file references are resolved
// against, so the exported command names the same file Quark sends.
func WithFileBaseDir(dir string) ExportOption {
	return func(o *exportOptions) { o.fileBaseDir = dir }
}

// ExportRequest formats a saved request as a POSIX-shell-safe curl command.
// Body and header values follow Quark's send rules (domain.ParseFileRef): an
// @file body becomes --data-binary @file, an @file header value is read with
// $(cat file), and an escaped "@@..." value is exported as the literal text.
func ExportRequest(req *domain.Request, opts ...ExportOption) (string, error) {
	var o exportOptions
	for _, opt := range opts {
		opt(&o)
	}
	if req == nil {
		return "", fmt.Errorf("request is required")
	}
	if strings.TrimSpace(req.URL) == "" {
		return "", fmt.Errorf("request URL is required")
	}
	method := strings.TrimSpace(req.Method)
	if method == "" {
		method = "GET"
	}
	requestURL := req.URL
	bodyType, err := domain.NormalizeBodyType(req.BodyType)
	if err != nil {
		return "", fmt.Errorf("export request body: %w", err)
	}
	headers, err := domain.ParseHeaders(req.Headers)
	if err != nil {
		return "", fmt.Errorf("parse request headers: %w", err)
	}
	args := []string{"curl", "-X", shellQuote(method)}
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if bodyType == domain.BodyTypeMultipart && strings.EqualFold(key, "Content-Type") {
			// The send sets the Content-Type, with its boundary.
			continue
		}
		for _, value := range headers[key] {
			path, isFile, literal := domain.ParseFileRef(value)
			if isFile {
				resolved := domain.ResolveFileRefPath(o.fileBaseDir, path)
				args = append(args, "-H",
					shellQuote(key+": ")+`"$(cat `+shellQuote(resolved)+`)"`)
				continue
			}
			args = append(args, "-H", shellQuote(key+": "+literal))
		}
	}
	if strings.TrimSpace(req.AuthType) != "" {
		cfg, err := domain.ParseAuthConfig(req.AuthConfig)
		if err != nil {
			return "", fmt.Errorf("parse request authorization: %w", err)
		}
		switch domain.NormalizeAuthType(req.AuthType) {
		case domain.AuthTypeBearer:
			args = append(args, "-H", shellQuote("Authorization: Bearer "+cfg.Token))
		case domain.AuthTypeBasic:
			args = append(args, "-u", shellQuote(cfg.Username+":"+cfg.Password))
		case domain.AuthTypeDigest:
			args = append(args, "--digest", "-u", shellQuote(cfg.Username+":"+cfg.Password))
		case domain.AuthTypeAPIKey:
			if domain.NormalizeAPIKeyIn(cfg.In) == domain.AuthAPIKeyInQuery {
				parsed, err := url.Parse(requestURL)
				if err != nil {
					return "", fmt.Errorf("parse request URL: %w", err)
				}
				query := parsed.Query()
				query.Set(cfg.Name, cfg.Value)
				parsed.RawQuery = query.Encode()
				requestURL = parsed.String()
			} else {
				args = append(args, "-H", shellQuote(cfg.Name+": "+cfg.Value))
			}
		default:
			return "", fmt.Errorf("unsupported authorization type %q", req.AuthType)
		}
	}
	args = append(args, optionArgs(req.Options)...)
	// A body type of none sends no body, so none is exported. A graphql body
	// is exported as the payload that is sent. A multipart body is exported
	// as -F and --form-string arguments.
	body := req.Body
	switch bodyType {
	case domain.BodyTypeNone:
		body = ""
	case domain.BodyTypeMultipart:
		multipartArgs, err := multipartExportArgs(req.Body)
		if err != nil {
			return "", err
		}
		args = append(args, multipartArgs...)
		body = ""
	case domain.BodyTypeGraphQL:
		payload, err := domain.GraphQLRequestPayload(req.Body)
		if err != nil {
			return "", fmt.Errorf("export graphql body: %w", err)
		}
		body = payload
	}
	if body != "" {
		if ct := domain.DefaultBodyContentType(bodyType); ct != "" &&
			!hasHeader(headers, "Content-Type") {
			args = append(args, "-H", shellQuote("Content-Type: "+ct))
		}
		path, isFile, literal := domain.ParseFileRef(body)
		if isFile {
			resolved := domain.ResolveFileRefPath(o.fileBaseDir, path)
			args = append(args, "--data-binary", shellQuote("@"+resolved))
		} else {
			args = append(args, "--data-raw", shellQuote(literal))
		}
	}
	args = append(args, shellQuote(requestURL))
	return strings.Join(args, " "), nil
}

// optionArgs writes the request's per-request options as the curl flags the
// importer reads back (see parser.go), so a copied command keeps its settings.
// Options left unset are omitted and keep Quark's defaults.
func optionArgs(opts domain.RequestOptions) []string {
	var args []string
	if opts.FollowRedirects != nil {
		if *opts.FollowRedirects {
			args = append(args, "-L")
		} else {
			// Following nothing is the same as following with a zero limit, and
			// that form survives import, unlike a bare "no -L".
			args = append(args, "-L", "--max-redirs", "0")
		}
	}
	if opts.MaxRedirects != nil && (opts.FollowRedirects == nil || *opts.FollowRedirects) {
		args = append(args, "--max-redirs", strconv.Itoa(*opts.MaxRedirects))
	}
	if opts.SkipTLSVerify {
		args = append(args, "-k")
	}
	if opts.Proxy != "" {
		args = append(args, "-x", shellQuote(opts.Proxy))
	}
	if opts.TimeoutMS > 0 {
		seconds := strconv.FormatFloat(float64(opts.TimeoutMS)/1000, 'f', -1, 64)
		args = append(args, "--max-time", seconds)
	}
	return args
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// hasHeader reports whether headers has key, ignoring case.
func hasHeader(headers http.Header, key string) bool {
	for name := range headers {
		if strings.EqualFold(name, key) {
			return true
		}
	}
	return false
}

// multipartExportArgs returns the curl options for a multipart body. Text
// parts use --form-string so that a value starting with '@' or '<' is not read
// as a file; file parts use -F with their path.
func multipartExportArgs(stored string) ([]string, error) {
	parts, err := domain.ParseMultipartParts(stored)
	if err != nil {
		return nil, fmt.Errorf("export multipart body: %w", err)
	}
	var args []string
	for _, part := range parts {
		if part.File == "" {
			args = append(args, "--form-string", shellQuote(part.Name+"="+part.Value))
			continue
		}
		field := part.Name + "=@" + part.File
		if part.ContentType != "" {
			field += ";type=" + part.ContentType
		}
		if part.Filename != "" {
			field += ";filename=" + part.Filename
		}
		args = append(args, "-F", shellQuote(field))
	}
	return args, nil
}
