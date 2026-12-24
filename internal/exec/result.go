// Package exec implements HTTP request execution for Quark.
// Accept http.RoundTripper (not *http.Client) so tests can inject a transport.
package exec

import (
	"errors"
	"time"
)

// Sentinel errors — use errors.Is to classify at the call site.
var (
	ErrTimeout          = errors.New("request timed out")
	ErrRequestCancelled = errors.New("request cancelled")
	ErrInvalidURL       = errors.New("invalid URL")
	ErrDownloadTooLarge = errors.New("response body exceeds http.max_download")
)

// ExecuteResult holds the outcome of a single HTTP dispatch.
// error is always its own return value — never part of this struct.
//
// Lifecycle: if TempPath is non-empty, the caller owns the temp file.
// Call Cleanup() when finished rendering the response to remove it.
type ExecuteResult struct {
	StatusCode int
	Status     string // e.g. "200 OK"
	// Headers is in canonical MIME title-case (http.CanonicalHeaderKey).
	// Use http.Header(r.Headers).Get("content-type") for case-insensitive access.
	// Do not use direct map key lookup.
	Headers  map[string][]string
	Body     []byte // nil if body was streamed to TempPath
	TempPath string // non-empty if body > streaming threshold; call Cleanup() when done
	Duration time.Duration
	Size     int64
	// Extracted holds one outcome per extraction rule, filled by
	// ExtractionHook. Empty when the request has no rules.
	Extracted []ExtractionOutcome
	// Timing breaks Duration into DNS, connect, TLS, TTFB and download
	// phases. Zero when the transport fires no httptrace hooks.
	Timing Timing
	// Assertions holds one result per assertion, filled by AssertionHook.
	// Empty when the request has no assertions.
	Assertions []AssertionResult
	// ScriptChecks holds the results of post-response script assertions and
	// script errors, filled by ScriptHook. Empty when there is no such script.
	ScriptChecks []ScriptCheck
	// ExecutionID is the history entry this response was saved as, or "" when
	// it was not saved. The entry may store only a prefix of the body.
	ExecutionID string
}

// Cleanup removes the temp file if the response was streamed to disk. While
// HoldTempFile holds are open, the file is removed when the last one ends.
// Safe to call even when TempPath is empty. Callers must call this when
// they are finished reading the response.
func (r *ExecuteResult) Cleanup() error {
	if r.TempPath == "" {
		return nil
	}
	if err := removeTempFile(r.TempPath); err != nil {
		return err
	}
	r.TempPath = ""
	return nil
}
