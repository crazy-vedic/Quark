package tui

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	osexec "os/exec"
	"strings"
	"sync"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/crazy-vedic/quark/internal/keybindings"
)

// The pager gets a private copy of the body with control characters made
// visible, never the received bytes, so a hostile body cannot drive the
// terminal through pagers that pass escapes on (less -R, cat).

// pagerFormatLimit is the largest JSON body that is indented for the pager.
// Larger ones are streamed as received, to bound memory use.
const pagerFormatLimit = 32 << 20

var errBinaryBody = errors.New("the body is binary")

// pagerCopy is the temporary file that the pager opens. Model copies share it,
// so that quitting deletes the file also while it is written.
type pagerCopy struct {
	mu     sync.Mutex
	file   *os.File // nil when there is no copy
	closed bool     // Quark is quitting
}

func (c *pagerCopy) create(ext string) (*os.File, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("quark is quitting")
	}
	f, err := os.CreateTemp("", "quark-pager-*"+ext) // mode 0600
	if err != nil {
		return nil, err
	}
	c.file = f
	return f, nil
}

// remove deletes the copy, if there is one.
func (c *pagerCopy) remove() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.file == nil {
		return
	}
	// Windows cannot delete an open file. Closing also stops a running write.
	_ = c.file.Close()
	_ = os.Remove(c.file.Name())
	c.file = nil
}

// close deletes the copy and refuses new ones.
func (c *pagerCopy) close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.remove()
}

// pagerReadyMsg reports that the copy for the pager is written.
type pagerReadyMsg struct {
	args []string
	path string
	note string // shown when the pager exits
	err  error
}

// pagerDoneMsg reports that the pager exited.
type pagerDoneMsg struct {
	note string
	err  error
}

// pagerCommand returns the pager program and its arguments: ui.pager, which
// defaults to $PAGER, or else the first common pager that is installed.
func (m Model) pagerCommand() ([]string, error) {
	if command := strings.TrimSpace(m.cfg.UI.Pager); command != "" {
		args, err := splitEditorCommand(m.goos, command)
		if err != nil || args[0] == "" {
			return nil, fmt.Errorf("invalid pager command %q: check ui.pager and $PAGER", command)
		}
		return args, nil
	}
	for _, name := range []string{"less", "more"} {
		if _, err := osexec.LookPath(name); err == nil {
			return []string{name}, nil
		}
	}
	return nil, errors.New("no pager found: set ui.pager or $PAGER")
}

// pagerBody returns what to open in the pager: the response body, or the text
// on screen when the viewer shows a jq result or something else.
func (m Model) pagerBody() (*responseBody, error) {
	if m.mode == viewerMode && m.pagesViewerText() {
		text := m.viewer.copyText
		if text == "" {
			return nil, errors.New("there is no text to show")
		}
		size := int64(len(text))
		return &responseBody{data: []byte(text), stored: size, full: size}, nil
	}
	return m.actionBody()
}

// pagesViewerText reports whether the pager gets the text in the viewer instead
// of a response body.
func (m Model) pagesViewerText() bool {
	return m.viewer.filter.active || errors.Is(m.viewer.bodyErr, errNotResponse)
}

// openPager copies the shown body for the pager in the background and then
// hands the terminal to it.
func (m Model) openPager() (Model, tea.Cmd) {
	if m.pagerBusy {
		return m.notify("warn", "The pager is already opening"), nil
	}
	args, err := m.pagerCommand()
	if err != nil {
		return m.notify("error", "Pager: "+err.Error()), nil
	}
	body, err := m.pagerBody()
	if err != nil {
		return m.notify("error", "Pager: "+err.Error()), nil
	}
	note := ""
	if body.truncated() {
		note = fmt.Sprintf(
			"The pager had only the first %d of %d bytes that history stored",
			body.stored, body.full,
		)
	}
	m.pagerBusy = true
	release := body.acquire()
	file := m.pagerCopy
	return m, func() tea.Msg {
		defer release()
		path, err := file.write(body)
		return pagerReadyMsg{args: args, path: path, note: note, err: err}
	}
}

// runPager starts the pager on the copy.
func (m Model) runPager(msg pagerReadyMsg) (Model, tea.Cmd) {
	if errors.Is(msg.err, errBinaryBody) {
		m.pagerBusy = false
		return m.notify("error", "Pager: the body is binary; press "+
			m.keyLabelOr(keybindings.ActionResponseSave, "save")+" to save it instead"), nil
	}
	if msg.err != nil {
		m.pagerBusy = false
		return m.notify("error", "Pager: "+msg.err.Error()), nil
	}
	// The pager is the user's own configured command.
	cmd := osexec.Command( //nolint:gosec // user-configured pager
		msg.args[0], append(msg.args[1:], msg.path)...,
	)
	run := m.execProcess
	if run == nil {
		run = tea.ExecProcess
	}
	return m, run(cmd, func(err error) tea.Msg {
		return pagerDoneMsg{note: msg.note, err: err}
	})
}

// handlePagerDone removes the copy. Bubble Tea turns mouse reporting off for a
// child process and does not turn it on again, so that is done here.
func (m Model) handlePagerDone(msg pagerDoneMsg) (Model, tea.Cmd) {
	m.pagerBusy = false
	m.pagerCopy.remove()
	switch {
	case msg.err != nil:
		m = m.notify("error", "Pager: "+msg.err.Error())
	case msg.note != "":
		m = m.notify("warn", msg.note)
	}
	return m, tea.EnableMouseCellMotion
}

// write writes the copy of body that the pager opens and returns its path. JSON
// is indented when it is small enough.
func (c *pagerCopy) write(body *responseBody) (path string, err error) {
	src, err := body.open()
	if err != nil {
		return "", fmt.Errorf("read response body: %w", err)
	}
	defer src.Close()
	var text io.Reader = src
	ext := ".txt"
	if body.stored <= pagerFormatLimit {
		data, err := io.ReadAll(src)
		if err != nil {
			return "", fmt.Errorf("read response body: %w", err)
		}
		text = bytes.NewReader(data)
		var pretty bytes.Buffer
		if start := bytes.TrimSpace(data); len(start) > 0 && (start[0] == '{' || start[0] == '[') &&
			json.Indent(&pretty, start, "", "  ") == nil {
			pretty.WriteByte('\n')
			text, ext = &pretty, ".json"
		}
	}

	f, err := c.create(ext)
	if err != nil {
		return "", err
	}
	w := bufio.NewWriter(f)
	err = copyPrintable(w, text)
	if err == nil {
		err = w.Flush()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		c.remove()
		return "", err
	}
	return f.Name(), nil
}

// copyPrintable copies text with its control characters replaced by visible
// symbols. It fails with errBinaryBody for the bodies that the response pane
// treats as binary (BUG-002): those with NUL bytes or invalid UTF-8.
func copyPrintable(w *bufio.Writer, r io.Reader) error {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		// Copy a run of plain ASCII at once; it is nearly all of most bodies.
		if _, err := br.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		chunk, _ := br.Peek(br.Buffered())
		n := 0
		for n < len(chunk) && (chunk[n] >= ' ' && chunk[n] < 0x7f ||
			chunk[n] == '\n' || chunk[n] == '\t') {
			n++
		}
		if n > 0 {
			if _, err := w.Write(chunk[:n]); err != nil {
				return err
			}
			_, _ = br.Discard(n)
			continue
		}

		c, size, err := br.ReadRune()
		if err != nil {
			return err
		}
		if c == 0 || (c == utf8.RuneError && size == 1) {
			return errBinaryBody
		}
		if c == '\r' {
			if next, err := br.Peek(1); err == nil && next[0] == '\n' {
				continue
			}
		}
		if _, err := w.WriteRune(visibleRune(c)); err != nil {
			return err
		}
	}
}

// visibleRune maps a control character to a symbol for it.
func visibleRune(c rune) rune {
	switch {
	case c < ' ':
		return '\u2400' + c
	case c == 0x7f:
		return '\u2421'
	case c > 0x7f && c <= 0x9f:
		return utf8.RuneError
	}
	return c
}
