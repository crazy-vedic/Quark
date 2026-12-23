//go:build e2e

package tui_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/tui"
)

// sendSavedRequest loads req into a model backed by the real executor and the
// hooks the app installs, sends it with the send key and applies every message.
func sendSavedRequest(t *testing.T, req *domain.Request, handler http.HandlerFunc) tui.Model {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)

	col := &domain.Collection{ID: "col-checks", Name: "Checks"}
	st := setupStore(t, col)
	req.ID, req.CollectionID, req.Name = "req-checks", col.ID, "Check"
	req.Method, req.URL = http.MethodGet, srv.URL
	scripts := exec.NewScriptHook(st)
	m := newE2EModel(t, st, exec.New(transport,
		exec.WithPreRequestHooks([]exec.PreRequestHook{scripts}),
		exec.WithPostResponseHooks([]exec.PostResponseHook{exec.NewAssertionHook(), scripts}),
	))
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 160, Height: 40})
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if msg := runCmd(t, cmd); msg != nil {
		m = callUpdate(t, m, msg)
	}
	require.Equal(t, tui.RequestPane, m.Focus())

	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	return drainStream(t, m, cmd)
}

// The status line shows the last console.log line of a request's scripts. The
// real executor always streams, so this covers plain and event stream bodies.
func TestE2E_ScriptConsoleOutputShowsInStatus(t *testing.T) {
	for _, contentType := range []string{"text/plain", "text/event-stream"} {
		t.Run(contentType, func(t *testing.T) {
			m := sendSavedRequest(t, &domain.Request{
				PostScript: "console.log('status was ' + res.status);",
			}, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", contentType)
				fmt.Fprint(w, "data: hi\n\n")
			})
			assertViewContains(t, m, "200 OK")
			assertViewContains(t, m, "console: status was 200")
		})
	}
}

// Sending from the TUI runs the request's scripts and checks its assertions.
func TestE2E_SendingRunsScriptsAndAssertions(t *testing.T) {
	status := func(want string) string {
		return domain.EncodeAssertions([]domain.Assertion{
			{Kind: domain.AssertStatus, Op: "=", Value: want},
		})
	}
	tests := []struct {
		name string
		req  *domain.Request
		want string
	}{
		{"failed assertion", &domain.Request{Assertions: status("201")}, "status is 200"},
		{"passed script check", &domain.Request{
			PreScript:  "req.headers['X-Pre'] = 'ran';",
			PostScript: "assert(res.body === 'ran', 'pre-script ran');",
		}, "Script checks passed (1)"},
		{"failed script check", &domain.Request{
			PostScript: "assert(false, 'nope');",
		}, "Script check failed: assert: nope"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := sendSavedRequest(t, tc.req, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Pre") == "ran" {
					fmt.Fprint(w, "ran")
				}
			})
			assertViewContains(t, m, "200 OK")
			assertViewContains(t, m, tc.want)
		})
	}
}
