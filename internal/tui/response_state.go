package tui

import (
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
)

// responseState is what the response pane shows for the active request: the live
// result, or a saved run from its history, and the open tab. Model holds one as
// m.response.
type responseState struct {
	result *exec.ExecuteResult
	tab    responseTabID
	text   scrollableText

	executions []*domain.Execution // saved runs, latest first
	execCursor int
	marks      []string // execution IDs marked for comparison, in mark order

	// streamSeq numbers dispatches so stream items from a replaced request
	// are dropped. streaming is set while a text/event-stream response is
	// being shown event by event; streamBody holds the events so far.
	streamSeq    int
	streaming    bool
	streamEvents int
	streamBody   []byte
}

func (t responseTabID) next() responseTabID {
	if t == rawTab {
		return bodyTab
	}
	return t + 1
}

func (t responseTabID) prev() responseTabID {
	if t == bodyTab {
		return rawTab
	}
	return t - 1
}

// releaseResult deletes the temp file of the current result, if it has one.
func (r responseState) releaseResult() {
	if r.result != nil {
		_ = r.result.Cleanup()
	}
}

// setResult replaces the live result and shows its body.
func (r responseState) setResult(result *exec.ExecuteResult) responseState {
	r.releaseResult()
	r.result = result
	r.tab = bodyTab
	return r
}

// clear drops the live result and the history, for when the active request
// changes. The open tab is kept.
func (r responseState) clear() responseState {
	r.releaseResult()
	r.result = nil
	r.executions = nil
	r.execCursor = 0
	r.marks = nil
	return r
}

// setExecutions replaces the history and selects the latest run.
func (r responseState) setExecutions(executions []*domain.Execution) responseState {
	r.executions = executions
	r.execCursor = 0
	r.marks = pruneHistoryMarks(r.marks, executions)
	return r
}

// replaceExecution swaps in a history entry whose body has been loaded.
func (r responseState) replaceExecution(execution *domain.Execution) {
	for i, ex := range r.executions {
		if ex.ID == execution.ID {
			r.executions[i] = execution
			return
		}
	}
}

func (r responseState) selectedExecution() *domain.Execution {
	// A live event stream is shown in place of the saved history.
	if r.streaming {
		return nil
	}
	if r.execCursor < 0 || r.execCursor >= len(r.executions) {
		return nil
	}
	return r.executions[r.execCursor]
}

// viewingHistory reports whether an older run than the latest is selected.
func (r responseState) viewingHistory() bool {
	return len(r.executions) > 1 && r.execCursor > 0
}

// historyPopupVisible reports whether the history popup is shown. It shows while
// browsing older entries, and while any entry is marked so the marks stay visible
// even on the latest entry.
func (r responseState) historyPopupVisible() bool {
	return r.viewingHistory() || (len(r.executions) > 1 && len(r.marks) > 0)
}

// markLetter returns "A" or "B" for a marked entry, or "" otherwise.
func (r responseState) markLetter(id string) string {
	for i, marked := range r.marks {
		if marked == id {
			return string(rune('A' + i))
		}
	}
	return ""
}

// pruneHistoryMarks keeps only the marks whose entries are still listed.
func pruneHistoryMarks(marks []string, executions []*domain.Execution) []string {
	var kept []string
	for _, id := range marks {
		for _, ex := range executions {
			if ex.ID == id {
				kept = append(kept, id)
				break
			}
		}
	}
	return kept
}

// historyWindow returns the indices of the history entries to list when
// maxVisible fit, and whether older or newer ones are hidden. The latest entry is
// always listed first; the rest scroll with the cursor.
func (r responseState) historyWindow(maxVisible int) ([]int, bool, bool) {
	if maxVisible <= 0 || len(r.executions) == 0 {
		return nil, false, false
	}
	if len(r.executions) <= maxVisible {
		indices := make([]int, len(r.executions))
		for i := range r.executions {
			indices[i] = i
		}
		return indices, false, false
	}

	indices := []int{0}
	window := maxVisible - 1
	if window <= 0 {
		return indices, false, len(r.executions) > 1
	}

	start := r.execCursor - (window - 1)
	if start < 1 {
		start = 1
	}
	end := start + window
	if end > len(r.executions) {
		end = len(r.executions)
		start = max(1, end-window)
	}
	for i := start; i < end; i++ {
		indices = append(indices, i)
	}
	return indices, start > 1, end < len(r.executions)
}

// beginStream shows a response whose events are still arriving.
func (r responseState) beginStream(opened *exec.ExecuteResult) responseState {
	r = r.setResult(opened)
	r.streaming = true
	r.streamEvents = 0
	r.streamBody = nil
	return r
}

// appendStreamEvent adds one event to the live body. A new result value is
// stored each time so the response pane notices the change.
func (r responseState) appendStreamEvent(ev exec.SSEEvent) responseState {
	r.streamEvents++
	r.streamBody = append(r.streamBody, formatSSEEvent(ev)...)
	next := *r.result
	next.Body = r.streamBody
	next.Size = int64(len(r.streamBody))
	r.result = &next
	// Keep the reader's scroll position while events arrive.
	r.text.preserveOffsetOnReformat = true
	return r
}

func (r responseState) endStream() responseState {
	r.streaming = false
	r.streamBody = nil
	r.text.preserveOffsetOnReformat = false
	return r
}
