package tui

import (
	"context"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"

	"github.com/crazy-vedic/quark/internal/curl"
	"github.com/crazy-vedic/quark/internal/search"
	"github.com/crazy-vedic/quark/internal/theme"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

// This file holds the state of the modals that have no larger editor of their
// own. Model has one field for each.

// helpState is the help overlay, which lists the keybindings and rebinds them.
// Its filter text is typed into searchState.input.
type helpState struct {
	cursor    int
	scroll    int
	searching bool
	edit      helpEditState
	action    string // the action being rebound
	errMsg    string
}

// toTop moves the cursor to the first entry.
func (h helpState) toTop() helpState {
	h.cursor = 0
	h.scroll = 0
	return h
}

// fail shows why a rebind did not work.
func (h helpState) fail(errMsg string) helpState {
	h.edit = helpError
	h.errMsg = errMsg
	return h
}

// searchState is the request search modal, which is also the command palette.
type searchState struct {
	input       textinput.Model
	selection   textedit.Selection
	results     []*search.SearchHit
	commands    []commandPaletteItem
	cursor      int
	scroll      int
	cancel      context.CancelFunc // cancels the in-flight search
	done        bool               // true once the first searchResultsMsg arrives
	themeBefore *theme.Theme       // theme to restore when a preview is abandoned
}

func (s searchState) resetInput() searchState {
	s.input.Blur()
	s.input.SetValue("")
	s.selection.Collapse(0)
	s.input.Placeholder = searchPlaceholder
	return s
}

func (s searchState) clearResults() searchState {
	s.results = nil
	s.commands = nil
	s.cursor = 0
	s.scroll = 0
	s.done = false
	return s
}

// curlImportState is the curl import dialog: the pasted command, then a preview
// of the request it makes.
type curlImportState struct {
	input     textarea.Model
	selection textedit.Selection
	preview   *curl.ImportResult
	replace   bool // replace the active request instead of creating one
	errMsg    string
	id        string
	name      textinput.Model
	colID     string
}

// postmanState is the Postman import dialog.
type postmanState struct {
	path   textinput.Model
	busy   bool
	output string
}

// promptState is the one line prompt that names, moves or deletes a collection,
// request or environment.
type promptState struct {
	mode               promptType
	input              textinput.Model
	targetID           string // what the prompt acts on; empty when adding a collection
	targetCollectionID string // collection of the target, when the target is a request
}

func (p promptState) reset() promptState {
	p.mode = promptNone
	p.targetID = ""
	p.targetCollectionID = ""
	p.input.SetValue("")
	p.input.Blur()
	return p
}

// scheduleState is the schedule prompt, the timer for the next scheduled run, and
// the overdue runs prompt shown once at startup.
type scheduleState struct {
	input    textinput.Model
	timerSeq int

	overdue       []overdueRun
	overdueCursor int
	// deferred holds IDs of overdue runs the user chose to decide on later.
	// They stay pending in the store but never fire this session.
	deferred map[string]bool
}

func (s scheduleState) clearOverdue() scheduleState {
	s.overdue = nil
	s.overdueCursor = 0
	return s
}
