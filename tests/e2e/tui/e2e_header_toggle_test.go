//go:build e2e

package tui_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/curl"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/tui"
)

// headerToggleRequest stores a request with a repeated header in col.
func headerToggleRequest(col *domain.Collection, url string) *domain.Request {
	return &domain.Request{
		ID: uuid.NewString(), CollectionID: col.ID, Name: "tagged", Method: http.MethodGet,
		URL: url, Headers: `{"X-Alone":["yes"],"X-Tag":["one","two"]}`,
	}
}

// Switching headers off, saving, sending, copying as curl, duplicating and
// switching them on again.
func TestE2E_HeaderToggle_SaveSendCopyDuplicate(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
	}))
	t.Cleanup(srv.Close)
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)

	col := &domain.Collection{ID: "toggle", Name: "Toggle"}
	st := setupStore(t, col)
	req := headerToggleRequest(col, srv.URL)
	require.NoError(t, st.SaveRequest(context.Background(), req))
	m := newE2EModel(t, st, exec.New(transport))
	m = resize(t, m, 130, 42)
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
	m = m.WithActiveRequest(req).WithFocus(tui.RequestPane)

	// Switch off X-Alone and the first X-Tag value.
	m = runePress(t, m, "htjt")
	assertViewContains(t, m, "[ ] X-Alone: yes")
	assertViewContains(t, m, "[ ] X-Tag: one")
	assertViewContains(t, m, "[x] X-Tag: two")
	assertViewContains(t, m, "toggle")
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	m = executeCmdUpdate(t, m, cmd)

	saved, err := st.GetRequest(context.Background(), req.ID)
	require.NoError(t, err)
	m = sendRequest(t, m, saved)
	require.NotNil(t, m.Response())
	assert.Equal(t, []string{"two"}, got.Values("X-Tag"))
	assert.Empty(t, got.Values("X-Alone"))

	command, err := curl.ExportRequest(saved)
	require.NoError(t, err)
	assert.Contains(t, command, "X-Tag: two")
	assert.NotContains(t, command, "X-Tag: one")
	assert.NotContains(t, command, "X-Alone")

	// The duplicate has its own disabled headers.
	m = m.WithFocus(tui.RequestPane)
	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	require.NotNil(t, cmd)
	m = executeCmdUpdate(t, m, cmd)
	require.Equal(t, "tagged copy", m.ActiveRequest().Name)
	m = runePress(t, m, "h")
	require.Len(t, m.HeaderPairs(), 3)
	assertViewContains(t, m, "[ ] X-Alone: yes")
	m = runePress(t, m, "t")
	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	m = executeCmdUpdate(t, m, cmd)
	assert.Equal(t, []string{"yes"}, storedHeaders(t, m.ActiveRequest().Headers)["X-Alone"])

	original, err := st.GetRequest(context.Background(), req.ID)
	require.NoError(t, err)
	assert.Equal(t, saved.Params, original.Params, "the original is unchanged")
}

func TestE2E_HeaderToggle_FitsEveryLayoutAndKeyIsRemappable(t *testing.T) {
	col := &domain.Collection{ID: "toggle-key", Name: "Toggle key"}
	st := setupStore(t, col)
	req := headerToggleRequest(col, "https://example.test/")
	require.NoError(t, st.SaveRequest(context.Background(), req))
	cfg := config.Default("")
	cfg.Keybindings.ParamToggle = "ctrl+t"

	for name, size := range map[string][2]int{
		"wide": {130, 42}, "narrow": {60, 30}, "tiny": {40, 16},
	} {
		t.Run(name, func(t *testing.T) {
			active := *req
			m := newE2EModelWithConfig(t, st, &mockExecutor{}, cfg)
			m = resize(t, m, size[0], size[1])
			m = m.WithActiveRequest(&active).WithFocus(tui.RequestPane)
			m = runePress(t, m, "ht")
			assertViewContains(t, m, "[x] X-Alone: yes")
			m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyCtrlT})
			assertViewContains(t, m, "[ ] X-Alone: yes")
		})
	}
}
