package domain

import (
	"errors"
	"fmt"
	"time"
)

// ErrInvalidMethod reports an HTTP method that is not a valid token.
var ErrInvalidMethod = errors.New("invalid HTTP method")

// Request is a child entity of Collection representing a single HTTP request.
type Request struct {
	ID           string
	CollectionID string
	Name         string
	Method       string // any HTTP token, e.g. GET, POST, TRACE, PROPFIND
	URL          string
	Headers      string // JSON object: {"Key": "Value"}
	AuthType     string
	AuthConfig   string         // JSON object keyed by auth type needs
	Options      RequestOptions // per-request timeout, redirects, proxy, TLS verification
	Body         string
	BodyType     string // one of the BodyType constants; "" means raw
	Extractions  string // JSON array of Extraction; "" or "[]" means none
	Params       string // JSON RequestParams: editor state the URL cannot hold
	Assertions   string // JSON array of Assertion; "" or "[]" means none
	PreScript    string // JavaScript run before the request is sent; "" means none
	PostScript   string // JavaScript run after the response; "" means none
	SortOrder    int
	// Disabled marks a request the user switched off. It stays in its
	// collection, but `quark run`, scheduled runs and the TUI refuse to send
	// it. The zero value is an enabled request.
	Disabled  bool
	CreatedAt time.Time
	UpdatedAt time.Time
	// External is set on a request that is ready to send and contains values
	// from outside the database. It is never stored.
	External *ExternalValues `json:"-" yaml:"-"`
}

// ExternalValues tells history how to record a request without the values that
// came from .env files or the shell.
type ExternalValues struct {
	Sent     *Request          // the request with the values
	Recorded *Request          // the same request with {{NAME}} in their place
	Values   map[string]string // the values by name
}

// ErrRequestDisabled is returned when a disabled request is run or scheduled.
var ErrRequestDisabled = errors.New("request is disabled")

// CheckEnabled returns an error wrapping ErrRequestDisabled when r is disabled.
func (r *Request) CheckEnabled() error {
	if r != nil && r.Disabled {
		return fmt.Errorf("%w: %q (enable it in the TUI first)", ErrRequestDisabled, r.Name)
	}
	return nil
}

// ValidMethod reports whether method is a non-empty HTTP token
// (RFC 9110 section 5.6.2), the only shape a request method may take.
func ValidMethod(method string) error {
	if method == "" {
		return fmt.Errorf("%w: method is empty", ErrInvalidMethod)
	}
	for i := 0; i < len(method); i++ {
		if !isTokenChar(method[i]) {
			return fmt.Errorf("%w: %q", ErrInvalidMethod, method)
		}
	}
	return nil
}

func isTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}
	return false
}

// CopyName returns the name for a duplicate of a request called name: the first
// of "<name> copy", "<name> copy 2", "<name> copy 3", ... that taken reports as
// free.
func CopyName(name string, taken func(string) bool) string {
	candidate := name + " copy"
	for n := 2; taken(candidate); n++ {
		candidate = fmt.Sprintf("%s copy %d", name, n)
	}
	return candidate
}
