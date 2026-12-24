package tui

import (
	"github.com/charmbracelet/bubbles/textinput"

	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

// headerPair is a single key-value entry in the pair editor, which edits
// both headers and query params.
type headerPair struct {
	Key   string
	Value string
	// Disabled is used by the header and query param editors: a disabled pair
	// stays in the list but is not sent. raw is a query param's encoded segment
	// from the URL (see domain.QueryParam.Raw).
	Disabled bool
	raw      string
}

// pairEditor is the key/value list editor behind headers, cookies, query params,
// path values and form bodies. Collection settings borrow its two inputs. Model
// holds one as m.pairs.
type pairEditor struct {
	items   []headerPair
	cursor  int
	editing bool // the pair under the cursor is open in the inputs
	cookies bool // the rows are the Cookie header's cookies

	key, value                   textinput.Model
	keySelection, valueSelection textedit.Selection
}

// load shows a new list with the cursor on its first pair.
func (e pairEditor) load(items []headerPair) pairEditor {
	e.items = items
	e.cursor = 0
	e.editing = false
	return e
}

// selected returns the pair under the cursor. ok is false for an empty list.
func (e pairEditor) selected() (pair headerPair, ok bool) {
	if e.cursor >= len(e.items) {
		return headerPair{}, false
	}
	return e.items[e.cursor], true
}

func (e pairEditor) cursorDown() pairEditor {
	if e.cursor < len(e.items)-1 {
		e.cursor++
	}
	return e
}

func (e pairEditor) cursorUp() pairEditor {
	if e.cursor > 0 {
		e.cursor--
	}
	return e
}

// deleteSelected removes the pair under the cursor and keeps the cursor on the
// list.
func (e pairEditor) deleteSelected() pairEditor {
	if e.cursor >= len(e.items) {
		return e
	}
	e.items = append(e.items[:e.cursor], e.items[e.cursor+1:]...)
	if e.cursor >= len(e.items) && e.cursor > 0 {
		e.cursor--
	}
	return e
}

// toggleSelected switches the pair under the cursor on or off.
func (e pairEditor) toggleSelected() pairEditor {
	if e.cursor < len(e.items) {
		e.items[e.cursor].Disabled = !e.items[e.cursor].Disabled
	}
	return e
}

// beginEdit opens pair in the inputs, with the key focused.
func (e pairEditor) beginEdit(pair headerPair) pairEditor {
	e.editing = true
	e.key.SetValue(pair.Key)
	e.value.SetValue(pair.Value)
	e.key.Focus()
	e.value.Blur()
	return e
}

func (e pairEditor) endEdit() pairEditor {
	e.editing = false
	e.key.Blur()
	e.value.Blur()
	return e
}

// switchInput moves the focus between the key and the value.
func (e *pairEditor) switchInput() {
	if e.key.Focused() {
		e.key.Blur()
		e.value.Focus()
	} else {
		e.value.Blur()
		e.key.Focus()
	}
}
