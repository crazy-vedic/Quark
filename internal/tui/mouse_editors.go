package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

const (
	textareaPromptGutter = 2 // default thick-border prompt + space
	textareaLineNumberW  = 4 // line number column when ShowLineNumbers is true
	// bodyTextareaGutter is the columns the body textarea draws before its text.
	bodyTextareaGutter = textareaPromptGutter + textareaLineNumberW
	// importTextareaGutter is the columns the import textarea draws before its
	// text. It is built with the same textarea defaults as the body, so the
	// gutter matches (checked in tests).
	importTextareaGutter = textareaPromptGutter + textareaLineNumberW
)

type requestPaneLineLayout struct {
	contentTop      int
	contentBottom   int
	urlLineY        int
	urlTextLeft     int
	editorContentY  int
	editorContentH  int
	headerKeyInputY int
	headerValInputY int
}

func (m Model) requestPaneLineLayout(layout normalLayout) requestPaneLineLayout {
	content := layout.requestContentRect()
	topLines := 1 // title
	topLines++    // method + URL
	if m.activeRequest != nil {
		topLines++ // auth summary
	}
	topLines++ // blank separator line

	if m.activeValidationErr() != "" {
		topLines++
	}
	if m.loading {
		topLines++
	}

	chrome := m.requestPaneChromeRects(layout)
	ll := requestPaneLineLayout{
		contentTop:     content.top,
		contentBottom:  content.bottom - 2, // separator + hints
		urlLineY:       chrome.urlLine.top,
		urlTextLeft:    chrome.urlLine.left,
		editorContentY: content.top + topLines,
		editorContentH: max(1, content.bottom-2-(content.top+topLines)),
	}

	if m.pairEditorActive() && m.pairs.editing {
		ll.headerKeyInputY = ll.editorContentY + 1
		ll.headerValInputY = ll.editorContentY + 4
	}

	return ll
}

func (m Model) bodyTextareaTextLeft(layout normalLayout) int {
	content := layout.requestContentRect()
	return content.left + textareaPromptGutter + textareaLineNumberW
}

func (m Model) urlCursorPosFromClick(relX int, layout normalLayout) int {
	value := m.editor.url.Value()
	if m.editor.field == urlField {
		return displayColumnToByteOffset(value, relX)
	}

	urlAvail := layout.mainW - 2 - m.methodBadgeWidth(m.editor.method) - 4
	if urlAvail < 10 {
		urlAvail = 10
	}
	displayed := truncate(value, urlAvail)
	pos := displayColumnToByteOffset(displayed, relX)
	return min(pos, len(value))
}

// bodyViewCache holds the body textarea's last rendered view. Rendering the
// whole body is the expensive part of mapping a click to a text offset, and a
// drag sends many clicks against an unchanged body, so the handler reuses the
// frame Bubble Tea just drew. The pointer is shared by every copy of the Model.
type bodyViewCache struct {
	text string
	view string
}

func (c *bodyViewCache) store(text, view string) {
	if c != nil {
		c.text, c.view = text, view
	}
}

// lookup returns the cached view while it still matches the textarea's text,
// and renders afresh otherwise (for example before the first frame is drawn).
func (c *bodyViewCache) lookup(ta *textarea.Model, text string) string {
	if c != nil && c.view != "" && c.text == text {
		return c.view
	}
	return ta.View()
}

// clickSelect applies a click to sel. A shift+click on an input that is already
// being edited extends from the existing anchor, or from oldPos when nothing is
// selected; any other click collapses the selection onto newPos.
func clickSelect(sel *textedit.Selection, extend bool, oldPos, newPos int) {
	if !extend {
		sel.Collapse(newPos)
		return
	}
	anchor := oldPos
	if sel.Active() {
		anchor = sel.Anchor
	}
	sel.SelectRange(anchor, newPos)
}

func (m Model) handleURLLineClick(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	m.focus = requestPane
	layout := m.currentLayout()
	chrome := m.requestPaneChromeRects(layout)

	relX := msg.X - chrome.urlLine.left
	if relX < 0 {
		relX = 0
	}

	var cmd tea.Cmd
	// Shift+click keeps the anchor and moves only the cursor end.
	extend := msg.Shift && m.editor.field == urlField
	oldPos := m.editor.url.Position()
	if m.editor.field != urlField {
		m, cmd = m.beginURLEdit()
	} else {
		m.editor.url.Focus()
	}

	cursorPos := m.urlCursorPosFromClick(relX, layout)
	m.editor.url.SetCursor(cursorPos)
	if extend {
		clickSelect(&m.editor.urlSelection, true, oldPos, cursorPos)
		return m, textinput.Blink
	}
	m.editor.urlSelection.Collapse(cursorPos)

	// Double-click selects word at cursor
	if m.isDoubleTextClick(msg, "request-url") {
		runes := stringToRunes(m.editor.url.Value())
		start, end := wordBoundsAt(runes, cursorPos)
		m.editor.urlSelection.SelectRange(start, end)
		m.editor.url.SetCursor(end)
	}

	if cmd == nil {
		cmd = textinput.Blink
	}
	return m, cmd
}

// handleHeaderListClick handles clicks on the header pair list (before editing
// begins). Clicking a row selects it and opens it for inline editing, mirroring
// the keyboard select-then-edit flow.
func (m Model) handleHeaderListClick(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if len(m.pairs.items) == 0 {
		return m, nil
	}

	layout := m.currentLayout()
	ll := m.requestPaneLineLayout(layout)

	idx := msg.Y - ll.editorContentY
	rows := ll.contentBottom + 1 - ll.editorContentY // contentBottom is the last row
	if idx < 0 || idx >= rows {
		return m, nil
	}
	idx += m.headerListStart(rows)
	if idx >= len(m.pairs.items) {
		return m, nil
	}

	m.pairs.cursor = idx
	return m.beginHeaderPairEdit(m.pairs.items[idx])
}

func (m Model) handleHeaderEditClick(msg tea.MouseMsg) (Model, tea.Cmd) {
	if !m.pairs.editing {
		return m, nil
	}

	layout := m.currentLayout()
	ll := m.requestPaneLineLayout(layout)
	content := layout.requestContentRect()

	switch msg.Y {
	case ll.headerKeyInputY:
		if m.editor.field == pathField {
			// Path placeholder names are fixed.
			return m, nil
		}
		relX := msg.X - content.left
		if relX < 0 {
			relX = 0
		}
		extend := msg.Shift && m.pairs.key.Focused()
		oldPos := m.pairs.key.Position()
		m.pairs.key.Focus()
		m.pairs.value.Blur()
		m.pairs.key.SetCursor(displayColumnToByteOffset(m.pairs.key.Value(), relX))
		clickSelect(&m.pairs.keySelection, extend, oldPos, m.pairs.key.Position())
		return m, textinput.Blink
	case ll.headerValInputY:
		relX := msg.X - content.left
		if relX < 0 {
			relX = 0
		}
		extend := msg.Shift && m.pairs.value.Focused()
		oldPos := m.pairs.value.Position()
		m.pairs.value.Focus()
		m.pairs.key.Blur()
		m.pairs.value.SetCursor(displayColumnToByteOffset(m.pairs.value.Value(), relX))
		clickSelect(&m.pairs.valueSelection, extend, oldPos, m.pairs.value.Position())
		return m, textinput.Blink
	default:
		return m, nil
	}
}

func (m Model) handleAuthEditClick(msg tea.MouseMsg) (Model, tea.Cmd) {
	layout := m.currentLayout()
	ll := m.requestPaneLineLayout(layout)
	content := layout.requestContentRect()

	// Auth editor: title, hint, blank, then one row per auth field.
	rowStartY := ll.editorContentY + 3
	rows := m.editor.auth.rows()

	for idx, row := range rows {
		y := rowStartY + idx
		if msg.Y != y {
			continue
		}

		sameRow := m.editor.auth.editing && m.editor.auth.cursor == idx
		m.editor.auth.cursor = idx
		if !authRowEditable(row) {
			return m, nil
		}

		textLeft := authRowTextLeft(content.left, row)
		relX := msg.X - textLeft
		if relX < 0 {
			relX = 0
		}

		m.editor.auth.beginEdit()
		in := m.editor.auth.inputForRow(row)
		oldPos := in.Position()
		in.SetCursor(displayColumnToByteOffset(in.Value(), relX))
		if sel, _ := m.editor.auth.activeInput(row); sel != nil {
			clickSelect(sel, msg.Shift && sameRow, oldPos, in.Position())
		}
		m.editor.auth.assignInput(row, in)
		return m, textinput.Blink
	}

	return m, nil
}

func authRowEditable(row authRowID) bool {
	switch row {
	case authRowToken, authRowUsername, authRowPassword, authRowAPIKeyName, authRowAPIKeyValue,
		authRowAuthURL, authRowTokenURL, authRowClientID, authRowClientSecret, authRowScope:
		return true
	default:
		return false
	}
}

func authRowTextLeft(contentLeft int, row authRowID) int {
	label := "▸ " + authRowLabel(row) + ": "
	return contentLeft + lipgloss.Width(label)
}

func (e *authEditor) inputForRow(row authRowID) textinput.Model {
	switch row {
	case authRowToken:
		return e.tokenInput
	case authRowUsername:
		return e.usernameInput
	case authRowPassword:
		return e.passwordInput
	case authRowAPIKeyName:
		return e.apiKeyNameInput
	case authRowAPIKeyValue:
		return e.apiKeyValueInput
	case authRowAuthURL:
		return e.authURLInput
	case authRowTokenURL:
		return e.tokenURLInput
	case authRowClientID:
		return e.clientIDInput
	case authRowClientSecret:
		return e.clientSecretInput
	case authRowScope:
		return e.scopeInput
	default:
		return textinput.New()
	}
}

func (e *authEditor) assignInput(row authRowID, in textinput.Model) {
	switch row {
	case authRowToken:
		e.tokenInput = in
	case authRowUsername:
		e.usernameInput = in
	case authRowPassword:
		e.passwordInput = in
	case authRowAPIKeyName:
		e.apiKeyNameInput = in
	case authRowAPIKeyValue:
		e.apiKeyValueInput = in
	case authRowAuthURL:
		e.authURLInput = in
	case authRowTokenURL:
		e.tokenURLInput = in
	case authRowClientID:
		e.clientIDInput = in
	case authRowClientSecret:
		e.clientSecretInput = in
	case authRowScope:
		e.scopeInput = in
	}
}

func (m Model) handleBodyTextareaClick(msg tea.MouseMsg) Model {
	layout := m.currentLayout()
	ll := m.requestPaneLineLayout(layout)

	relY := msg.Y - ll.editorContentY
	relX := msg.X - m.bodyTextareaTextLeft(layout)
	if relY < 0 || relY >= m.editor.body.Height() || relX < 0 {
		return m
	}

	backend := textedit.Area(&m.editor.body)
	// Value() rebuilds the whole body, so read it once and share it.
	text := m.editor.body.Value()
	cursor := -1
	curPos := func() int {
		if cursor < 0 {
			cursor = backend.Cursor()
		}
		return cursor
	}
	anchor := m.editor.bodySelection.Anchor
	if !m.editor.bodySelection.Active() {
		anchor = curPos()
	}
	// Map the click through the visible window so scrolling and wrapped rows
	// are handled; fall back to the unscrolled mapping if the window is unknown.
	view := m.editor.bodyView.lookup(&m.editor.body, text)
	pos, ok := textedit.AreaOffsetAt(
		view, &m.editor.body, text, curPos(), bodyTextareaGutter, relY, relX,
	)
	switch {
	case ok:
		backend.SetCursor(pos)
		cursor = pos
	case m.positionBodyCursorAtDisplayLine(relY, relX):
		cursor = backend.Cursor()
	default:
		return m
	}
	if msg.Shift {
		m.editor.bodySelection.SelectRange(anchor, cursor)
		return m
	}
	m.newTextEditor().Sync(&m.editor.bodySelection, backend)
	return m
}

func (m *Model) positionBodyCursorAtDisplayLine(displayLine, relX int) bool {
	ta := &m.editor.body
	width := ta.Width()
	if width <= 0 {
		return false
	}

	lines := strings.Split(ta.Value(), "\n")
	displayIdx := 0
	for logLine, lineText := range lines {
		wrapped := wrapRunes([]rune(lineText), width)
		if len(wrapped) > 1 {
			// Fail closed for wrapped lines — placement would be ambiguous.
			return false
		}
		if displayIdx == displayLine {
			runes := []rune(lineText)
			col := displayColumnToRuneOffset(runes, relX)
			m.navigateBodyToLogicalLine(logLine)
			ta.SetCursor(col)
			return true
		}
		displayIdx++
	}
	return false
}

func (m *Model) navigateBodyToLogicalLine(target int) {
	ta := &m.editor.body
	for guard := 0; guard < 4096; guard++ {
		cur := ta.Line()
		if cur == target {
			ta.SetCursor(0)
			return
		}
		if cur < target {
			ta.CursorEnd()
			if ta.Line() >= target {
				break
			}
			ta.CursorDown()
			continue
		}
		ta.CursorStart()
		if ta.Line() > 0 {
			ta.CursorUp()
		}
	}
}
