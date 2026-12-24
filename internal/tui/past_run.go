package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/crazy-vedic/quark/internal/domain"
)

// While a past run is selected in the response history, the request pane shows
// the request that run sent, read from its stored snapshot. The saved request
// is not changed: editing or sending returns to it first (leavePastRun).

// snapshotRequest rebuilds the request recorded with an execution. It also
// returns the names of the external variables that were left in it.
func snapshotRequest(ex *domain.Execution) (*domain.Request, []string, error) {
	var snapshot executionRequestSnapshot
	if err := json.Unmarshal([]byte(ex.RequestSnapshot), &snapshot); err != nil {
		return nil, nil, fmt.Errorf("invalid execution snapshot: %w", err)
	}
	if snapshot.Method == "" {
		snapshot.Method = "GET"
	}
	req := &domain.Request{
		ID:         ex.RequestID,
		Method:     snapshot.Method,
		URL:        snapshot.URL,
		Headers:    snapshot.Headers,
		AuthType:   snapshot.AuthType,
		AuthConfig: snapshot.AuthConfig,
		Body:       snapshot.Body,
		BodyType:   snapshot.BodyType,
	}
	if snapshot.Options != nil {
		req.Options = *snapshot.Options
	}
	return req, snapshot.ExternalVars, nil
}

// pastRunRequest returns the request of the selected past run, when the
// request pane should show it. ok is false while the saved request is shown:
// on the newest run, or while a field is being edited.
func (m Model) pastRunRequest() (req *domain.Request, ok bool) {
	if m.activeRequest == nil || m.editor.field != noneField || !m.response.viewingHistory() {
		return nil, false
	}
	ex := m.selectedExecution()
	if ex == nil || ex.RequestID != m.activeRequest.ID {
		return nil, false
	}
	req, _, err := snapshotRequest(ex)
	if err != nil {
		return nil, false
	}
	return req, true
}

// shownRequest is the request the request pane displays.
func (m Model) shownRequest() *domain.Request {
	if past, ok := m.pastRunRequest(); ok {
		return past
	}
	return m.activeRequest
}

// pastRunLabel names the selected past run, numbered as in the history list.
func (m Model) pastRunLabel() string {
	return fmt.Sprintf("Run %d/%d, sent %s · read-only",
		m.response.execCursor+1, len(m.response.executions),
		m.selectedExecution().StartedAt.Local().Format("2006-01-02 15:04:05"))
}

// leavePastRun selects the newest run, so that the request pane shows the
// saved request an action is about to use or change.
func (m Model) leavePastRun() Model {
	m.response.execCursor = 0
	return m
}

// fullRequestPreview lists a past run's headers followed by its body.
func fullRequestPreview(req *domain.Request) string {
	var lines []string
	for _, pair := range parseHeadersJSON(req.Headers) {
		lines = append(lines, "  "+pair.Key+": "+pair.Value)
	}
	if req.Body != "" {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		for _, line := range strings.Split(req.Body, "\n") {
			lines = append(lines, "  "+line)
		}
	}
	return strings.Join(lines, "\n")
}
