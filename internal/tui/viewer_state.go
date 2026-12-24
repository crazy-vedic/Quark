package tui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"

	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

// viewerState is the full screen viewer: the text it shows, the find bar and the
// jq filter. Model holds one as m.viewer.
type viewerState struct {
	text     scrollableText
	content  string // text on screen, before find highlighting
	copyText string // what the copy key copies
	notice   string // result of the last action, shown in the footer

	// body is the response body on screen, held so that a new response does
	// not delete it. bodyErr says why there is none.
	body        *responseBody
	bodyErr     error
	releaseBody func()

	find          textinput.Model
	findSelection textedit.Selection
	findOpen      bool
	match         int   // index into matches, or -1 for none
	matches       []int // row of each find match; with folds, its line in the body
	matchRows     []int // with folds, the row of each match within its line

	// folds is the JSON fold state, built when first needed (foldsBuilt).
	// foldCursor shows the line that the fold key acts on.
	folds      *jsonFolds
	foldsBuilt bool
	mayFold    bool // a cheap guess for the hints, until foldsBuilt
	foldCursor bool
	// afterLoad runs once the full body has replaced a truncated one.
	afterLoad func(Model) Model

	filter          viewerFilterState
	filterSelection textedit.Selection
}

// open shows new content from the top, with find and filter cleared.
func (v viewerState) open(content, copyText string) viewerState {
	v.content = content
	v.copyText = copyText
	v.dropFolds()
	v.text = scrollableText{cache: &scrollableTextCache{}}
	v.text.SetContent(content)
	v.mayFold = looksFoldable(content, false)
	// A filter left from an earlier viewer would otherwise run on that body.
	v.resetFilter()
	v.notice = ""
	v.afterLoad = nil
	return v.showBody(nil, errNotResponse).resetFind()
}

// errNotResponse is the reason a viewer of something else has no body.
var errNotResponse = errors.New("this is not a response body")

// showBody sets the response body the viewer shows, holding it until the next
// call.
func (v viewerState) showBody(body *responseBody, err error) viewerState {
	if v.releaseBody != nil {
		v.releaseBody()
	}
	v.body, v.bodyErr = body, err
	v.releaseBody = body.acquire()
	return v
}

// resetFind closes the find bar and clears its query and matches.
func (v viewerState) resetFind() viewerState {
	v.findOpen = false
	v.find.SetValue("")
	v.find.Blur()
	v.match = -1
	v.matches = nil
	if v.folds != nil {
		v.folds.endReveal()
	}
	return v
}

// findFirstMatch finds the query in the content wrapped at width, and scrolls to
// the first match.
func (v *viewerState) findFirstMatch(width int) {
	query := strings.ToLower(strings.TrimSpace(v.find.Value()))
	v.match = -1
	v.matches = nil
	if v.folds != nil {
		v.folds.endReveal()
	} else {
		v.text.SetContent(v.content)
	}
	if query == "" || v.text.cache == nil {
		return
	}
	width = max(1, width)
	if v.folds != nil {
		v.matches, v.matchRows = v.folds.matches(query, width)
	} else {
		for i, line := range v.text.lines(width) {
			for range countMatches(stripANSI(line), query) {
				v.matches = append(v.matches, i)
			}
		}
	}
	if len(v.matches) > 0 {
		v.match = 0
		v.showMatch(width)
	}
}

// showMatch scrolls to the current match, unfolding the JSON that hides it.
func (v *viewerState) showMatch(width int) {
	line := v.matches[v.match]
	if v.folds == nil {
		v.text.offset = line
		return
	}
	v.folds.reveal(line)
	v.folds.cursor = line
	start, _ := v.folds.lineSpan(line, width)
	v.text.offset = start + v.matchRows[v.match]
}

// moveMatch scrolls to the next (1) or previous (-1) match, wrapping around.
func (v *viewerState) moveMatch(direction, width int) {
	if len(v.matches) == 0 {
		return
	}
	v.match = (v.match + direction) % len(v.matches)
	if v.match < 0 {
		v.match += len(v.matches)
	}
	v.showMatch(max(1, width))
}

func (v viewerState) matchStatus() string {
	if strings.TrimSpace(v.find.Value()) == "" {
		return ""
	}
	if len(v.matches) == 0 {
		return "  match 0/0"
	}
	return fmt.Sprintf("  match %d/%d", v.match+1, len(v.matches))
}

// setBody swaps the viewer text and re-runs any open find query.
func (v *viewerState) setBody(content, copyText string, width int) {
	v.setFoldableBody(content, copyText, nil, width)
}

// setFoldableBody is setBody with fold state that is already built, or nil to
// build it when needed.
func (v *viewerState) setFoldableBody(content, copyText string, folds *jsonFolds, width int) {
	v.content = content
	v.copyText = copyText
	v.dropFolds()
	if folds != nil {
		v.folds, v.foldsBuilt = folds, true
		v.useFolds()
	} else {
		v.text.SetContent(content)
		v.mayFold = looksFoldable(content, v.filter.active)
	}
	v.text.offset = 0
	if strings.TrimSpace(v.find.Value()) != "" {
		v.findFirstMatch(width)
	} else {
		v.match = -1
		v.matches = nil
	}
}

// resetFilter clears filter state when the viewer opens or closes.
func (v *viewerState) resetFilter() {
	if v.filter.cancel != nil {
		v.filter.cancel()
	}
	input := v.filter.input
	input.SetValue("")
	input.Blur()
	v.filter = viewerFilterState{
		input:       input,
		seq:         v.filter.seq + 1,
		source:      &viewerFilterSource{raw: v.copyText},
		baseContent: v.content,
		baseCopy:    v.copyText,
	}
	v.filterSelection = textedit.Selection{}
}

// clearFilter drops the filter and restores the unfiltered body.
func (v *viewerState) clearFilter(width int) {
	if v.filter.cancel != nil {
		v.filter.cancel()
		v.filter.cancel = nil
	}
	v.filter.seq++
	v.filter.open = false
	v.filter.active = false
	v.filter.pending = false
	v.filter.err = ""
	v.filter.input.SetValue("")
	v.filter.input.Blur()
	v.filterSelection = textedit.Selection{}
	v.setBody(v.filter.baseContent, v.filter.baseCopy, width)
}

// filterStatus is the footer text describing the filter.
func (v viewerState) filterStatus() string {
	switch {
	case v.filter.err != "":
		return "  error: " + firstLine(v.filter.err)
	case v.filter.pending:
		return "  filtering..."
	case v.filter.active && !v.filter.open:
		return "  filter: " + strings.TrimSpace(v.filter.input.Value())
	}
	return ""
}
