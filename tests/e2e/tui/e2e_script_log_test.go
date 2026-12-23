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

// The status line shows the last console.log line of a request's scripts. The
// real executor always streams, so this covers plain and event stream bodies.
func TestE2E_ScriptConsoleOutputShowsInStatus(t *testing.T) {
	for _, contentType := range []string{"text/plain", "text/event-stream"} {
		t.Run(contentType, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", contentType)
				fmt.Fprint(w, "data: hi\n\n")
			}))
			t.Cleanup(srv.Close)
			transport := &http.Transport{}
			t.Cleanup(transport.CloseIdleConnections)

			col := &domain.Collection{ID: "col-log", Name: "Logs"}
			st := setupStore(t, col)
			req := &domain.Request{
				ID: "req-log", CollectionID: col.ID, Name: "Log", Method: "GET", URL: srv.URL,
				PreScript:  "console.log('before');",
				PostScript: "console.log('status was ' + res.status);",
			}
			hook := exec.NewScriptHook(st)
			m := newE2EModel(t, st, exec.New(transport,
				exec.WithPreRequestHooks([]exec.PreRequestHook{hook}),
				exec.WithPostResponseHooks([]exec.PostResponseHook{hook}),
			))
			m = callUpdate(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
			m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
			m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
			m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			if msg := runCmd(t, cmd); msg != nil {
				m = callUpdate(t, m, msg)
			}
			require.Equal(t, tui.RequestPane, m.Focus())

			m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
			m = drainStream(t, m, cmd)
			assertViewContains(t, m, "200 OK")
			assertViewContains(t, m, "console: status was 200")
		})
	}
}
