package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
)

func newPastRunModel(t *testing.T) Model {
	t.Helper()
	m := New(Deps{Config: config.Default(t.TempDir())})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	m, ok := updated.(Model)
	require.True(t, ok)
	req := &domain.Request{
		ID: "r", Name: "Create", Method: "PUT", URL: "https://saved.example", Body: "saved body",
	}
	m, _ = m.selectRequest(req)
	run := func(id, snapshot string) *domain.Execution {
		return &domain.Execution{
			ID: id, RequestID: "r", RequestSnapshot: snapshot, StatusCode: 200,
			StartedAt: time.Now(),
		}
	}
	m.response.executions = []*domain.Execution{
		run("new", `{"method":"PUT","url":"https://newest.example","headers":"{}","body":""}`),
		run("old", `{"method":"POST","url":"https://old.example",`+
			`"headers":"{\"X-Run\":\"first\"}","body":"old body"}`),
	}
	return m
}

func TestPastRun_RequestPaneShowsWhatWasSent(t *testing.T) {
	m := newPastRunModel(t)

	view := stripANSI(m.viewRequestPane(100, 30))
	assert.Contains(t, view, "https://saved.example")
	assert.Contains(t, view, "saved body")
	assert.NotContains(t, view, "read-only")

	m.response.execCursor = 1
	view = stripANSI(m.viewRequestPane(100, 30))
	for _, want := range []string{
		"POST", "https://old.example", "X-Run: first", "old body", "Run 2/2", "read-only",
	} {
		assert.Contains(t, view, want)
	}
	assert.NotContains(t, view, "saved body")
	assert.Contains(t, m.viewerRequestContent(), "old body")
	assert.Equal(t, "saved body", m.activeRequest.Body, "the saved request is untouched")

	m.response.execCursor = 0
	assert.Contains(t, stripANSI(m.viewRequestPane(100, 30)), "saved body")
}

func TestPastRun_EditingReturnsToTheSavedRequest(t *testing.T) {
	m := newPastRunModel(t)
	m.response.execCursor = 1

	m = m.beginBodyEdit()

	assert.Zero(t, m.response.execCursor)
	assert.Equal(t, "saved body", m.bodyTextarea.Value())
}

func TestPastRun_UnreadableSnapshotShowsTheSavedRequest(t *testing.T) {
	m := newPastRunModel(t)
	m.response.executions[1].RequestSnapshot = "not json"
	m.response.execCursor = 1

	view := stripANSI(m.viewRequestPane(100, 30))

	assert.Contains(t, view, "https://saved.example")
	assert.NotContains(t, view, "read-only")
}
