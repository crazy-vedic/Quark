package tui

import (
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"

	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

// requestEditor is the editing state of the request pane: which field is open,
// and the inputs of each field. Headers, params, path values and form bodies are
// edited in a pairEditor instead. Model holds one as m.editor.
type requestEditor struct {
	field requestField // the open field, or noneField

	url          textinput.Model
	urlSelection textedit.Selection
	urlBefore    string // URL when editing started, restored on cancel

	method          string
	methodInput     textinput.Model // typed method, shown in the badge slot while methodField is open
	methodSelection textedit.Selection

	body          textarea.Model
	bodySelection textedit.Selection
	bodyBefore    string         // body when editing started, restored on cancel
	bodyView      *bodyViewCache // last rendered body view; shared by Model copies
	preview       scrollableText // read-only body, shown while no field is open

	auth    authEditor
	options optionsEditor
	extract extractEditor
	assert  assertEditor
	scripts scriptEditor
}

func (e requestEditor) beginURL() requestEditor {
	e.urlBefore = e.url.Value()
	e.field = urlField
	e.url.Focus()
	return e
}

func (e requestEditor) cancelURL() requestEditor {
	e.field = noneField
	e.url.SetValue(e.urlBefore)
	e.url.Blur()
	e.urlSelection.Collapse(0)
	return e
}

func (e requestEditor) beginMethod() requestEditor {
	e.methodInput.SetValue(e.method)
	e.methodInput.CursorEnd()
	e.methodSelection.Collapse(0)
	e.url.Blur()
	e.methodInput.Focus()
	e.field = methodField
	return e
}

func (e requestEditor) beginBody(text string) requestEditor {
	e.bodyBefore = text
	e.body.SetValue(text)
	e.body.Focus()
	e.bodySelection.Collapse(0)
	e.field = bodyField
	return e
}

// cancel closes the open field and drops its changes. Fields edited in the
// pairEditor are not handled here.
func (e requestEditor) cancel() requestEditor {
	switch e.field {
	case urlField:
		return e.cancelURL()
	case methodField:
		e.methodInput.Blur()
		e.methodSelection.Collapse(0)
	case bodyField:
		e.body.Blur()
		e.body.SetValue(e.bodyBefore)
		e.bodySelection.Collapse(0)
	case authField:
		e.auth = authEditor{}
	case optionsField:
		e.options.endEdit()
		e.options = optionsEditor{}
	case extractField:
		e.extract = extractEditor{}
	case scriptField:
		e.scripts = scriptEditor{}
	case assertField:
		e.assert = assertEditor{}
	default:
		return e
	}
	e.field = noneField
	return e
}
