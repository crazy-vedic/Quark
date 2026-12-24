package tui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"unicode"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
)

// responseBody is one response body as it was received, for saving it or
// opening it in a pager. A large body stays in its temp file and is streamed.
type responseBody struct {
	data        []byte // the body, unless path is set
	path        string // temp file holding the body
	stored      int64  // bytes available here
	full        int64  // bytes the server sent
	contentType string
}

// truncated reports that only a prefix of the received body is available.
func (b *responseBody) truncated() bool { return b.stored < b.full }

// open returns the stored bytes.
func (b *responseBody) open() (io.ReadCloser, error) {
	if b.path != "" {
		return os.Open(b.path)
	}
	return io.NopCloser(bytes.NewReader(b.data)), nil
}

// acquire keeps the body readable until release is called.
func (b *responseBody) acquire() (release func()) {
	if b == nil {
		return func() {}
	}
	return exec.HoldTempFile(b.path)
}

// storedRun returns the run the response pane shows if its body can only come
// from history, or nil when the live result is used.
func (m Model) storedRun() *domain.Execution {
	result, ex := m.response.result, m.selectedExecution()
	if ex != nil && result != nil && result.ExecutionID != "" && result.ExecutionID == ex.ID {
		return nil
	}
	return ex
}

// shownResponseBody returns the body of the run the response pane shows. The
// live result is preferred over the history entry of the same run, because
// history may store only a prefix.
func (m Model) shownResponseBody() (*responseBody, error) {
	if m.response.streaming {
		return nil, errors.New("the response is still streaming; wait for it to end")
	}
	result := m.response.result
	if ex := m.storedRun(); ex != nil {
		if ex.BodyOmitted {
			return nil, errors.New("the body is still loading; try again")
		}
		if ex.ResponseBody == "" {
			return nil, errNoResponseBody
		}
		body := &responseBody{
			data:        []byte(ex.ResponseBody),
			stored:      int64(len(ex.ResponseBody)),
			full:        int64(len(ex.ResponseBody)),
			contentType: m.executionHeaders(ex).Get(headerContentType),
		}
		if ex.ResponseBodyTruncated {
			body.full = max(ex.BodySize(), body.stored+1)
		}
		return body, nil
	}
	if result == nil {
		return nil, errNoResponseBody
	}
	body := &responseBody{
		data:        result.Body,
		path:        result.TempPath,
		contentType: http.Header(result.Headers).Get(headerContentType),
	}
	if body.path != "" {
		info, err := os.Stat(body.path)
		if err != nil {
			return nil, fmt.Errorf("the response file is gone: %w", err)
		}
		body.stored = info.Size()
	} else {
		body.stored = int64(len(body.data))
	}
	if body.stored == 0 {
		return nil, errNoResponseBody
	}
	body.full = body.stored
	return body, nil
}

var errNoResponseBody = errors.New("there is no response body")

// actionBody returns the body that the save and pager keys act on: the one the
// open viewer shows, or else the one in the response pane.
func (m Model) actionBody() (*responseBody, error) {
	if m.mode != viewerMode {
		return m.shownResponseBody()
	}
	switch {
	case m.viewer.body != nil:
		return m.viewer.body, nil
	case m.viewer.bodyErr != nil:
		return nil, m.viewer.bodyErr
	}
	return nil, errNotResponse
}

// notify shows the outcome of a viewer action in the status bar and, when the
// viewer is open, in its footer, which replaces the status bar.
func (m Model) notify(level, msg string) Model {
	m = m.status(level, msg)
	if m.mode == viewerMode {
		m.viewer.notice = msg
	}
	return m
}

// suggestedBodyFileName is a file name for the body: the request's name with
// an extension that matches the content type.
func (m Model) suggestedBodyFileName(b *responseBody) string {
	name := ""
	if m.activeRequest != nil {
		name = safeFileName(m.activeRequest.Name)
	}
	if name == "" {
		name = "response"
	}
	return name + responseFileExtension(b.contentType)
}

// safeFileName replaces the characters that are not safe in a file name.
func safeFileName(name string) string {
	safe := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, strings.TrimSpace(name))
	return strings.Trim(safe, "-.")
}

var responseExtensions = map[string]string{
	"text/csv":                 ".csv",
	"text/css":                 ".css",
	"text/javascript":          ".js",
	"application/javascript":   ".js",
	"application/pdf":          ".pdf",
	"application/zip":          ".zip",
	"application/gzip":         ".gz",
	"image/png":                ".png",
	"image/jpeg":               ".jpg",
	"image/gif":                ".gif",
	"image/webp":               ".webp",
	"image/svg+xml":            ".svg",
	"application/octet-stream": ".bin",
}

func responseFileExtension(contentType string) string {
	mediaType, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	mediaType = strings.TrimSpace(mediaType)
	if ext, ok := responseExtensions[mediaType]; ok {
		return ext
	}
	for _, family := range []string{"image/", "audio/", "video/", "font/"} {
		if strings.HasPrefix(mediaType, family) {
			return ".bin"
		}
	}
	return bodyFileExtension(contentType)
}

// --- Hints ---

// bodyPeekSize is how much of a body the hints look at.
const bodyPeekSize = 512

// peekBody returns the start of the body that the save, pager and fold keys
// act on. whole is false when only a prefix of the body, or a temp file, is
// available. ok is false when there is no body. The hints call it on every
// frame, so it neither copies the body nor touches the disk.
func (m Model) peekBody() (start []byte, whole, ok bool) {
	if m.mode == viewerMode {
		b := m.viewer.body
		if b == nil {
			return nil, false, false
		}
		return b.data[:min(len(b.data), bodyPeekSize)], b.path == "" && !b.truncated(), true
	}
	if m.response.streaming {
		return nil, false, false
	}
	if ex := m.storedRun(); ex != nil {
		text := ex.ResponseBody
		if ex.BodyOmitted || text == "" {
			return nil, false, false
		}
		return []byte(text[:min(len(text), bodyPeekSize)]), !ex.ResponseBodyTruncated, true
	}
	result := m.response.result
	if result == nil || (len(result.Body) == 0 && result.TempPath == "") {
		return nil, false, false
	}
	return result.Body[:min(len(result.Body), bodyPeekSize)], result.TempPath == "", true
}

func (m Model) canSaveBody() bool {
	_, _, ok := m.peekBody()
	return ok
}

// canPageBody hides the pager for a body that is clearly binary. The pager
// itself checks all of it.
func (m Model) canPageBody() bool {
	if m.mode == viewerMode && m.pagesViewerText() {
		return m.viewer.copyText != ""
	}
	start, _, ok := m.peekBody()
	return ok && bytes.IndexByte(start, 0) < 0
}

// canFoldBody reports whether the fold keys do anything, judging a body that
// is not in the viewer yet by its first characters.
func (m Model) canFoldBody() bool {
	if m.mode == viewerMode {
		return m.viewer.canFold()
	}
	start, whole, ok := m.peekBody()
	start = bytes.TrimLeft(start, " \t\r\n")
	if !ok || !whole || len(start) < 2 {
		return false
	}
	next := bytes.TrimLeft(start[1:], " \t\r\n")
	switch start[0] {
	case '{':
		return bytes.HasPrefix(next, []byte(`"`))
	case '[':
		return len(next) > 0 && strings.IndexByte("{[\"-0123456789tfn", next[0]) >= 0
	}
	return false
}
