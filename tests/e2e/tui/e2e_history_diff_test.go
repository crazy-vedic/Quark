//go:build e2e

package tui_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/tui"
)

// historyDiffModel sends one request three times, so the response pane has
// three history entries whose status, headers and body all differ.
func historyDiffModel(t *testing.T) (tui.Model, *store.Store) {
	t.Helper()
	cfg, err := config.Load(t.TempDir())
	require.NoError(t, err)
	st, err := store.New(filepath.Join(t.TempDir(), "diff.db"), store.WithCacheSize(100))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	var attempt atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := attempt.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Attempt", fmt.Sprint(n))
		w.WriteHeader(200 + int(n))
		fmt.Fprintf(w, `{"attempt":%d}`, n)
	}))
	t.Cleanup(srv.Close)

	col := &domain.Collection{ID: uuid.NewString(), Name: "Diff"}
	require.NoError(t, st.SaveCollection(context.Background(), col))
	req := &domain.Request{
		ID: uuid.NewString(), CollectionID: col.ID, Name: "Poll",
		Method: "GET", URL: srv.URL + "/poll",
	}
	seedRequests(t, st, col.ID, req)

	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	executor := exec.New(transport, exec.WithExecutionWriter(st))

	m := newE2EModelWithConfig(t, st, executor, cfg)
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 140, Height: 40})
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
	m = pressRune(t, m, '2')
	for range 3 {
		var cmd tea.Cmd
		m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
		m, cmd = callUpdateWithCmd(t, m, runCmd(t, cmd))
		m = callUpdate(t, m, runCmd(t, cmd))
		m = pressRune(t, m, '2')
	}
	require.Len(t, m.Executions(), 3)
	return pressRune(t, m, '3'), st
}

func pressRune(t *testing.T, m tui.Model, r rune) tui.Model {
	t.Helper()
	return callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
}

// browse presses a history key and delivers the body it loads.
func browse(t *testing.T, m tui.Model, r rune) tui.Model {
	t.Helper()
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	if cmd != nil {
		m = callUpdate(t, m, runCmd(t, cmd))
	}
	return m
}

func TestE2E_HistoryDiff_MarkTwoRunsAndCompare(t *testing.T) {
	m, _ := historyDiffModel(t)
	newest, middle, oldest := m.Executions()[0].ID, m.Executions()[1].ID, m.Executions()[2].ID

	m = pressRune(t, m, 'D')
	assertViewContains(t, m, "Mark two history entries")

	m = pressRune(t, m, 'm')
	require.Equal(t, []string{newest}, m.HistoryMarks())
	assertViewContains(t, m, "Marked history entry as A")
	// The popup stays visible on the newest entry while a mark exists.
	_, _, visible := m.ResponseHistoryRowClickPos(0)
	assert.True(t, visible)

	m = pressRune(t, m, 'm')
	assert.Empty(t, m.HistoryMarks(), "marking again unmarks")
	assertViewContains(t, m, "Unmarked history entry")

	m = pressRune(t, m, 'm')
	m = browse(t, m, 'j')
	m = pressRune(t, m, 'm')
	require.Equal(t, []string{newest, middle}, m.HistoryMarks())
	assertViewContains(t, m, "press D to compare")

	m = browse(t, m, 'j')
	m = pressRune(t, m, 'm')
	require.Equal(t, []string{newest, middle}, m.HistoryMarks(), "no third mark: %s", oldest)
	assertViewContains(t, m, "unmark one first")

	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	m = callUpdate(t, m, runCmd(t, cmd))
	for _, want := range []string{
		"Compare history entries", "- 203", "+ 202", "- X-Attempt: 3", "+ X-Attempt: 2",
		`-   "attempt": 3`, `+   "attempt": 2`,
	} {
		assert.Contains(t, m.ViewerContent(), want)
	}
	assertViewContains(t, m, "Compare history entries")

	// The jq filter works on the comparison, not on an earlier response body.
	m = pressRune(t, m, '|')
	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'.'}})
	require.NotNil(t, cmd)
	assert.True(t, strings.HasPrefix(m.ViewerContent(), "Compare history entries"))
}

func TestE2E_HistoryDiff_ReportsAFailedLoad(t *testing.T) {
	m, st := historyDiffModel(t)
	m = pressRune(t, m, 'm')
	m = browse(t, m, 'j')
	m = pressRune(t, m, 'm')
	require.NoError(t, st.Close())

	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	m = callUpdate(t, m, runCmd(t, cmd))

	assert.Empty(t, m.ViewerContent())
	assertViewContains(t, m, "load execution body")
}
