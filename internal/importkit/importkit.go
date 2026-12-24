// Package importkit holds what the importers of other API clients share:
// collecting warnings, bounded file reads, and the mapping of headers, query
// parameters, bodies and auth to the way Quark stores them.
//
// Imported files are untrusted. Warnings name the request and the feature,
// and never include values, because a value may be a secret.
package importkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/crazy-vedic/quark/internal/domain"
)

const (
	// MaxFileSize is the largest single file an importer reads.
	MaxFileSize = 64 << 20
	// MaxDepth is the deepest folder nesting an importer accepts.
	MaxDepth = 64

	contentTypeHeader = "Content-Type"
)

// ErrFileTooLarge is returned for an input file above MaxFileSize.
var ErrFileTooLarge = errors.New("file is too large to import")

// ReadFile reads the regular file at path, up to MaxFileSize.
func ReadFile(path string) ([]byte, error) {
	// Check before opening: opening a named pipe would block.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path) //nolint:gosec // The user chose the file to import.
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ReadLimited(f, MaxFileSize)
}

// ReadLimited reads r and fails when it holds more than limit bytes.
func ReadLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w (limit %d MiB)", ErrFileTooLarge, limit>>20)
	}
	return data, nil
}

// Warnings collects distinct messages.
type Warnings struct {
	seen map[string]bool
}

// Addf records a message once.
func (w *Warnings) Addf(format string, args ...any) {
	if w.seen == nil {
		w.seen = map[string]bool{}
	}
	w.seen[Printable(fmt.Sprintf(format, args...))] = true
}

// Printable replaces control characters, so that a name from an imported file
// cannot send escape sequences to the terminal.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return unicode.ReplacementChar
		}
		return r
	}, s)
}

// List returns the messages in sorted order.
func (w *Warnings) List() []string {
	out := make([]string, 0, len(w.seen))
	for msg := range w.seen {
		out = append(out, msg)
	}
	sort.Strings(out)
	return out
}

// Field is one name/value row of a source file: a header, a query parameter
// or a form field.
type Field struct {
	Name     string
	Value    string
	Disabled bool
}

// RequestHeaders encodes the enabled rows for Request.Headers and returns the
// others for RequestParams.DisabledHeaders. A repeated name keeps every value.
func RequestHeaders(rows []Field) (string, []domain.DisabledHeader) {
	var disabled []domain.DisabledHeader
	for _, row := range rows {
		if row.Disabled && strings.TrimSpace(row.Name) != "" {
			disabled = append(disabled, domain.DisabledHeader{
				Key: row.Name, Value: domain.EscapeFileRef(row.Value),
			})
		}
	}
	return encodeHeaders(rows), disabled
}

// FolderHeaders encodes the enabled rows for Collection.Headers. A collection
// has no place for the others, so they are reported.
func FolderHeaders(w *Warnings, owner string, rows []Field) string {
	for _, row := range rows {
		if row.Disabled && strings.TrimSpace(row.Name) != "" {
			w.Addf("%s: header %q is disabled and was not imported", owner, row.Name)
		}
	}
	return encodeHeaders(rows)
}

func encodeHeaders(rows []Field) string {
	values := map[string][]string{}
	names := map[string]string{} // canonical form to the first spelling
	for _, row := range rows {
		if row.Disabled || strings.TrimSpace(row.Name) == "" {
			continue
		}
		key := http.CanonicalHeaderKey(row.Name)
		if _, ok := names[key]; !ok {
			names[key] = row.Name
		}
		// A stored "@..." value would be read as a file on send.
		values[names[key]] = append(values[names[key]], domain.EscapeFileRef(row.Value))
	}
	if len(values) == 0 {
		return "{}"
	}
	out := make(map[string]any, len(values))
	for name, list := range values {
		if len(list) == 1 {
			out[name] = list[0]
		} else {
			out[name] = list
		}
	}
	data, _ := json.Marshal(out) // strings always encode
	return string(data)
}

// HasHeader reports whether an enabled row is called name, in any case.
func HasHeader(rows []Field, name string) bool {
	for _, row := range rows {
		if !row.Disabled && strings.EqualFold(row.Name, name) {
			return true
		}
	}
	return false
}

// WithContentType adds a Content-Type row unless rows already have one or
// value is empty.
func WithContentType(rows []Field, value string) []Field {
	if value == "" || HasHeader(rows, contentTypeHeader) {
		return rows
	}
	return append(rows, Field{Name: contentTypeHeader, Value: value})
}

// ReplaceContentType drops every enabled Content-Type row and adds one with
// value.
func ReplaceContentType(rows []Field, value string) []Field {
	out := make([]Field, 0, len(rows)+1)
	for _, row := range rows {
		if row.Disabled || !strings.EqualFold(row.Name, contentTypeHeader) {
			out = append(out, row)
		}
	}
	return append(out, Field{Name: contentTypeHeader, Value: value})
}

// NormalizeURL adds the http scheme to a URL without one, as Bruno and
// Insomnia do when they send it. A URL that starts with a variable is kept.
func NormalizeURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || strings.HasPrefix(rawURL, "{{") {
		return rawURL
	}
	head, _, _ := strings.Cut(rawURL, "?")
	if strings.Contains(head, "://") {
		return rawURL
	}
	return "http://" + rawURL
}

// AddQuery appends enabled params to the query of rawURL and returns the
// disabled ones, which are stored next to the URL.
func AddQuery(rawURL string, rows []Field) (string, []domain.QueryParam) {
	params := domain.ParseURLQuery(rawURL)
	var disabled []domain.QueryParam
	added := false
	for _, row := range rows {
		if row.Name == "" && row.Value == "" {
			continue
		}
		p := domain.QueryParam{Key: row.Name, Value: row.Value}
		if row.Disabled {
			p.Disabled = true
			disabled = append(disabled, p)
			continue
		}
		added = true
		params = append(params, p)
	}
	if !added {
		return rawURL, disabled
	}
	return domain.SetURLQuery(rawURL, params), disabled
}

// PathValues returns the values of rawURL's :name placeholders. Rows whose
// name is not a placeholder of the URL are reported.
func PathValues(w *Warnings, owner, rawURL string, rows []Field) map[string]string {
	known := map[string]bool{}
	for _, name := range domain.PathPlaceholders(rawURL) {
		known[name] = true
	}
	values := map[string]string{}
	for _, row := range rows {
		switch {
		case row.Name == "":
		case !known[row.Name]:
			w.Addf("%s: path parameter %q is not a whole \":name\" segment of the URL "+
				"and was not imported", owner, row.Name)
		case row.Value != "":
			values[row.Name] = row.Value
		}
	}
	if len(values) == 0 {
		return nil
	}
	return values
}

// FormBody encodes enabled rows as a form-urlencoded body and reports the
// disabled ones.
func FormBody(w *Warnings, owner string, rows []Field) string {
	fields := make([]domain.FormField, 0, len(rows))
	for _, row := range rows {
		if row.Disabled {
			DisabledField(w, owner, row.Name)
			continue
		}
		fields = append(fields, domain.FormField{Key: row.Name, Value: row.Value})
	}
	return domain.EncodeFormBody(fields)
}

// DisabledField reports a form or multipart field that is switched off.
func DisabledField(w *Warnings, owner, name string) {
	w.Addf("%s: body field %q is disabled and was not imported", owner, name)
}

// Auth is a mapped auth type and its encoded config.
type Auth struct {
	Type   string
	Config string
}

// NoAuth sends no auth and stops inheritance.
var NoAuth = Auth{Type: "none"}

// InheritAuth defers to the parent folder.
var InheritAuth = Auth{Type: domain.AuthTypeInherit}

// AuthSource holds the auth fields that Quark can store, as read from a
// source file.
type AuthSource struct {
	Type string // one of the domain.AuthType constants
	domain.AuthConfig
}

// MapAuth validates src and returns the auth to store. Auth that Quark would
// refuse to send, such as a bearer token that is empty, is reported and
// replaced by no auth.
func MapAuth(w *Warnings, owner string, src AuthSource) Auth {
	missing := ""
	switch src.Type {
	case domain.AuthTypeBearer:
		if src.Token == "" {
			missing = "token"
		}
	case domain.AuthTypeBasic, domain.AuthTypeDigest:
		if src.Username == "" && src.Password == "" {
			missing = "username or password"
		}
	case domain.AuthTypeAPIKey:
		switch {
		case src.Name == "":
			missing = "key name"
		case src.Value == "":
			missing = "value"
		}
	}
	if missing != "" {
		w.Addf("%s: %s auth has no %s; auth not set", owner, src.Type, missing)
		return NoAuth
	}
	return Auth{Type: src.Type, Config: domain.MustAuthConfigJSON(src.AuthConfig)}
}

// UnsupportedAuth reports an auth type Quark does not have.
func UnsupportedAuth(w *Warnings, owner, authType string) Auth {
	w.Addf("%s: auth type %q is not supported; auth not set", owner, authType)
	return NoAuth
}

// quarkDynamic lists the $ variables that Quark resolves itself. It must
// match dynamicVariables in internal/exec.
var quarkDynamic = map[string]bool{
	"$guid": true, "$randomUUID": true, "$timestamp": true,
	"$isoTimestamp": true, "$randomInt": true,
}

// IsDynamic reports whether Quark resolves {{name}} without an environment.
func IsDynamic(name string) bool { return quarkDynamic[name] }

// CheckVariable reports a variable name that {{name}} cannot refer to in
// Quark: '|' separates fallbacks and a number is a positional argument.
func CheckVariable(w *Warnings, owner, name string) {
	_, err := strconv.Atoi(name)
	if err == nil || name == "" || strings.ContainsAny(name, "|{}") {
		w.Addf("%s: variable name %q cannot be used in Quark; rename it", owner, name)
	}
}

var placeholder = regexp.MustCompile(`\{\{[^{}]+\}\}`)

// HasPlaceholder reports whether s contains a {{variable}}.
func HasPlaceholder(s string) bool { return placeholder.MatchString(s) }
