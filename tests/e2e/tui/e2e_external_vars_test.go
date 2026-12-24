//go:build e2e

package tui_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/tui"
)

func externalModelE2E(t *testing.T, st *store.Store, sources exec.ExternalSources) tui.Model {
	t.Helper()
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	cfg := config.Default("")
	return resize(t, tui.New(tui.Deps{
		Lister:          st,
		Reader:          st,
		Writer:          st,
		ColWriter:       st,
		ExecutionReader: st,
		EnvReader:       st,
		EnvWriter:       st,
		Executor:        exec.New(transport, exec.WithExecutionWriter(st)),
		External:        sources,
		Config:          cfg,
		Ctx:             context.Background(),
		Resolver:        keybindings.NewResolver(cfg.Keybindings),
	}), 120, 35)
}

// A run sent with a .env value is recorded and shown with the name. Retrying it
// sends the value again, or explains what is missing.
func TestE2E_ExternalVars_SendShowAndRetry(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Query().Get("key"))
		_, _ = w.Write([]byte("fine"))
	}))
	t.Cleanup(srv.Close)
	st := setupStore(t, &domain.Collection{ID: "col", Name: "API"})
	req := &domain.Request{
		ID: "req", Name: "Keyed", Method: "GET", URL: srv.URL + "/?key={{API_KEY}}",
	}
	seedRequests(t, st, "col", req)
	path := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(path, []byte("API_KEY=top-secret\n"), 0o600))

	m := externalModelE2E(t, st, exec.ExternalSources{Files: []string{path}}).
		WithActiveRequest(req).WithURLValue(req.URL)
	m = sendAndSettleE2E(t, m)
	require.Equal(t, []string{"top-secret"}, got)
	runs, err := st.ListExecutionsByRequest(context.Background(), "req", 0)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Contains(t, runs[0].RequestSnapshot, "{{API_KEY}}")
	assert.NotContains(t, runs[0].RequestSnapshot, "top-secret")

	retry := func(m tui.Model) tui.Model {
		m, cmd := callUpdateWithCmd(t, m.WithFocus(tui.ResponsePane), tuitestKey('R'))
		require.NotNil(t, cmd)
		return callUpdate(t, m, runCmd(t, cmd))
	}
	retry(m)
	assert.Equal(t, []string{"top-secret", "top-secret"}, got, "the retry has the value")

	require.NoError(t, os.WriteFile(path, []byte("OTHER=1\n"), 0o600))
	m = retry(m)
	assert.Len(t, got, 2, "nothing is sent without the value")
	assertViewContains(t, m, "API_KEY")
}

// The names in the file complete in the URL line.
func TestE2E_ExternalVars_CompleteInURL(t *testing.T) {
	st := setupStore(t, &domain.Collection{ID: "col", Name: "API"})
	req := &domain.Request{ID: "req", Name: "Keyed", Method: "GET", URL: "https://x.test/"}
	seedRequests(t, st, "col", req)
	path := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(path, []byte("API_KEY=top-secret\n"), 0o600))
	m := externalModelE2E(t, st, exec.ExternalSources{Files: []string{path}}).
		WithActiveRequest(req).WithURLValue(req.URL).WithFocus(tui.RequestPane)
	m = callUpdate(t, m, tuitestKey('u'))
	m = callUpdate(t, m, tuitestRunes("{{API"))
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyTab})
	assertViewContains(t, m, "{{API_KEY}}")
}
