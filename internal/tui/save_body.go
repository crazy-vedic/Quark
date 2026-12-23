package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/atomicfile"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

// saveBodyState is the prompt that saves a response body to a file, and the
// saves that are running.
type saveBodyState struct {
	input     textinput.Model
	selection textedit.Selection
	body      *responseBody
	release   func() // ends the hold on the body
	returnTo  modeID // mode to go back to
	overwrite string // path that exists and awaits confirmation, or ""
	errMsg    string

	running    int  // saves in progress
	quitWarned bool // quit was refused once because of a running save
}

// saveBodyDoneMsg reports a finished save.
type saveBodyDoneMsg struct {
	path string
	body *responseBody
	err  error
}

// errSaveTargetExists means a file appeared at the path after it was checked.
var errSaveTargetExists = errors.New("the file now exists and was not overwritten; save again")

func newSaveBodyInput() textinput.Model {
	input := textinput.New()
	input.Placeholder = "~/Downloads/response.json"
	input.CharLimit = 4096
	return input
}

// openSaveBody asks where to save the shown response body.
func (m Model) openSaveBody() (Model, tea.Cmd) {
	body, err := m.actionBody()
	if err != nil {
		return m.notify("error", "Save: "+err.Error()), nil
	}
	m.saving.body = body
	m.saving.release = body.acquire()
	m.saving.returnTo = m.mode
	m.saving.overwrite = ""
	m.saving.errMsg = ""
	m.saving.input.SetValue(m.suggestedBodyFileName(body))
	m.saving.input.CursorEnd()
	m.saving.selection = textedit.Selection{}
	m.newTextEditor().Sync(&m.saving.selection, textedit.Input(&m.saving.input))
	m.mode = saveBodyMode
	return m, m.saving.input.Focus()
}

// closeSaveBody goes back to where the prompt was opened. The hold on the body
// is left to the caller: a started save still needs it.
func (m Model) closeSaveBody() Model {
	m.mode = m.saving.returnTo
	m.saving.input.Blur()
	m.saving.body = nil
	m.saving.release = nil
	m.saving.overwrite = ""
	m.saving.errMsg = ""
	return m
}

func (m Model) handleSaveBodyKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	action, _ := m.resolver.Resolve(
		keybindings.ModeCollectionPrompt, keybindings.PaneSidebar, msg,
	)
	if m.saving.overwrite != "" {
		// Like deleting a request, overwriting takes a second press of the
		// same key, so that a repeated Enter cannot replace a file.
		switch {
		case m.textKeys().ViewerSave.Match(msg.String()):
			return m.startSaveBody(m.saving.overwrite, true)
		case action == keybindings.ActionCancel:
			m.saving.overwrite = ""
		}
		return m, nil
	}
	switch action {
	case keybindings.ActionCancel:
		m.saving.release()
		return m.closeSaveBody(), nil
	case keybindings.ActionConfirm:
		path, exists, err := checkSavePath(m.saving.input.Value())
		switch {
		case err != nil:
			m.saving.errMsg = err.Error()
			return m, nil
		case exists:
			m.saving.errMsg = ""
			m.saving.overwrite = path
			return m, nil
		}
		return m.startSaveBody(path, false)
	}

	ed := m.newTextEditor()
	b := textedit.Input(&m.saving.input)
	if cmd, handled := ed.HandleKey(&m.saving.selection, b, msg); handled {
		return m, cmd
	}
	if m.textKeys().Copy.Match(msg.String()) {
		return m.ctrlCNoSelection(), nil
	}
	m.saving.errMsg = ""
	var cmd tea.Cmd
	m.saving.input, cmd = m.saving.input.Update(msg)
	ed.Sync(&m.saving.selection, b)
	return m, cmd
}

// checkSavePath resolves the typed path and reports whether a file is already
// there. It fails when the path cannot be saved to.
func checkSavePath(typed string) (path string, exists bool, err error) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return "", false, errors.New("enter a file path")
	}
	path = domain.ResolveFileRefPath(typed)
	if last := typed[len(typed)-1]; last == '/' || last == filepath.Separator {
		return "", false, fmt.Errorf("%s is a folder; add a file name", path)
	}
	info, err := os.Stat(path)
	switch {
	case err == nil && info.IsDir():
		return "", false, fmt.Errorf("%s is a folder; add a file name", path)
	case err == nil && !info.Mode().IsRegular():
		return "", false, fmt.Errorf("%s is not a regular file", path)
	case err == nil:
		return path, true, nil
	case !errors.Is(err, os.ErrNotExist):
		return "", false, err
	}
	// A symlink whose target is missing would be replaced, so ask as well.
	if _, err := os.Lstat(path); err == nil {
		return path, true, nil
	}
	parent := filepath.Dir(path)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return "", false, fmt.Errorf("folder %s does not exist", parent)
	}
	return path, false, nil
}

// startSaveBody closes the prompt and writes the file in the background.
func (m Model) startSaveBody(path string, overwrite bool) (Model, tea.Cmd) {
	body, release := m.saving.body, m.saving.release
	m = m.closeSaveBody()
	m.saving.running++
	m.saving.quitWarned = false
	m = m.notify("success", "Saving to "+path+"…")
	return m, func() tea.Msg {
		defer release()
		err := writeResponseBody(path, body, overwrite)
		return saveBodyDoneMsg{path: path, body: body, err: err}
	}
}

// writeResponseBody copies body to path, which is replaced only once every
// byte is written. A new file is private, since a response can hold secrets; an
// overwritten one keeps its mode.
func writeResponseBody(path string, body *responseBody, overwrite bool) error {
	perm := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	return atomicfile.Write(path, perm, func(w io.Writer) error {
		src, err := body.open()
		if err != nil {
			return fmt.Errorf("read response body: %w", err)
		}
		defer src.Close()
		n, err := io.Copy(w, src)
		if err != nil {
			return err
		}
		if n != body.stored {
			return fmt.Errorf("read %d of %d bytes of the response body", n, body.stored)
		}
		if !overwrite {
			if _, err := os.Lstat(path); err == nil {
				return errSaveTargetExists
			}
		}
		return nil
	})
}

func (m Model) handleSaveBodyDone(msg saveBodyDoneMsg) Model {
	m.saving.running--
	if msg.err != nil {
		return m.notify("error", "Save failed: "+msg.err.Error())
	}
	if msg.body.truncated() {
		return m.notify("warn", fmt.Sprintf(
			"Saved only the first %d of %d bytes to %s", msg.body.stored, msg.body.full, msg.path,
		))
	}
	return m.notify("success", fmt.Sprintf("Saved %d bytes to %s", msg.body.stored, msg.path))
}

// quit ends the program. While a body is being saved the first request is
// refused, because quitting would drop the file.
func (m Model) quit() (Model, tea.Cmd) {
	if m.saving.running > 0 && !m.saving.quitWarned {
		m.saving.quitWarned = true
		return m.status("warn", "Still saving a response body; quit again to abandon it"), nil
	}
	return m, tea.Quit
}

func (m Model) viewSaveBodyModal() string {
	width := m.twoThirdsModalWidth()
	if m.width < 60 {
		width = m.modalMaxWidth()
	}
	inner := max(1, width-4)
	body := m.saving.body
	line := func(style lipgloss.Style, s string) string {
		return style.Render(softWrap(stripANSI(s), inner)) + "\n"
	}

	var sb strings.Builder
	sb.WriteString(m.styles.titleStyle.Render("Save response body") + "\n")
	if m.saving.overwrite != "" {
		sb.WriteString(line(m.styles.warnStyle, "File exists: "+m.saving.overwrite))
		sb.WriteString(line(m.styles.errorStyle, "Overwrite it?"))
	} else {
		input := m.saving.input
		input.Width = max(1, inner-lipgloss.Width(input.Prompt)-1)
		sb.WriteString(input.View() + "\n")
	}
	if m.saving.errMsg != "" {
		sb.WriteString(line(m.styles.errorStyle, "✗ "+m.saving.errMsg))
	}
	if body.truncated() {
		sb.WriteString(line(m.styles.warnStyle, fmt.Sprintf(
			"Incomplete: history stored the first %d of %d bytes. Send again to save it all.",
			body.stored, body.full,
		)))
	} else {
		note := fmt.Sprintf("%d bytes, exactly as received", body.stored)
		if m.saving.returnTo == viewerMode && m.viewer.filter.active {
			note += " (the jq filter is not applied)"
		}
		sb.WriteString(line(m.styles.mutedStyle, note))
	}
	if m.saving.overwrite != "" {
		key := keybindings.FormatKey(m.goos, m.textKeys().ViewerSave[0])
		sb.WriteString(line(m.styles.mutedStyle, "["+key+"] overwrite  "+m.renderHints([]hintItem{
			{Label: "change path", Actions: []string{keybindings.ActionImportCancel}},
		})))
	} else {
		sb.WriteString(line(m.styles.mutedStyle, m.renderHints([]hintItem{
			{Label: "save", Actions: []string{keybindings.ActionImportConfirm}},
			{Label: helpLabelCancel, Actions: []string{keybindings.ActionImportCancel}},
		})))
	}

	content := clipToRows(strings.TrimSuffix(sb.String(), "\n"), inner, max(1, m.height-2))
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.styles.accent).
		Padding(0, 1).
		Width(max(1, width-2)).
		Render(content)
	return clipToRows(
		lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box),
		m.width, m.height,
	)
}
