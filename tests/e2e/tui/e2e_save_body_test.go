//go:build e2e

package tui_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/tui"
)

// sentBodyE2E sends a saved request to a server that answers with body, through
// the real executor and store. Bodies over 1 KiB are streamed to a temp file and
// history keeps their first 512 bytes.
func sentBodyE2E(t *testing.T, contentType string, body []byte) tui.Model {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	st := setupStore(t, &domain.Collection{ID: "col", Name: "API"})
	req := &domain.Request{ID: "req", Name: "Big one", Method: "GET", URL: srv.URL}
	seedRequests(t, st, "col", req)
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	executor := exec.New(transport,
		exec.WithMaxResponseSize(1024), exec.WithHistoryBodyLimit(512), exec.WithExecutionWriter(st))
	m := resize(t, newE2EModel(t, st, executor), 120, 35).WithActiveRequest(req).WithURLValue(req.URL)
	return sendAndSettleE2E(t, m)
}

// sendAndSettleE2E sends the open request and delivers its result and history to the model.
func sendAndSettleE2E(t *testing.T, m tui.Model) tui.Model {
	t.Helper()
	m, cmd := callUpdateWithCmd(t, m.WithFocus(tui.RequestPane), tuitestKey('s'))
	for i := 0; cmd != nil && i < 10; i++ {
		msg := cmd()
		if msg == nil {
			break
		}
		m, cmd = callUpdateWithCmd(t, m, msg)
	}
	require.Contains(t, m.View(), "Run 1/", "history must be loaded")
	return m
}

// saveToE2E types path in the save prompt opened with w and presses Enter.
func saveToE2E(t *testing.T, m tui.Model, path string) (tui.Model, tea.Cmd) {
	t.Helper()
	m = callUpdate(t, m, tuitestKey('w'))
	require.Equal(t, tui.SaveBodyMode, m.Mode())
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyCtrlA})
	m = callUpdate(t, m, tuitestRunes(path))
	return callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
}

// A large binary response shows as truncated history, but the full body is
// still in its temp file and is what gets saved.
func TestE2E_SaveBody_LargeBinaryIsSavedWhole(t *testing.T) {
	body := bytes.Repeat([]byte{0, 0xff, 0x1b, '\r', '\n', 'x'}, 5000)
	m := sentBodyE2E(t, "image/png", body)
	assertViewContains(t, m, "stored truncated")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	m = callUpdate(t, m, tuitestKey('w'))
	assert.Equal(t, "Big-one.png", m.SaveBodyPath())
	assertViewContains(t, m, "30000 bytes, exactly as received")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, tui.NormalMode, m.Mode())

	m, cmd := saveToE2E(t, m, "~/image.png")
	require.NotNil(t, cmd)
	m = callUpdate(t, m, runCmd(t, cmd))
	got, err := os.ReadFile(filepath.Join(home, "image.png"))
	require.NoError(t, err)
	assert.True(t, bytes.Equal(body, got), "the file must hold the received bytes")
	assertViewContains(t, m, "Saved 30000 bytes")

	// Saving again asks first; Enter does not overwrite, a second w does.
	m, cmd = saveToE2E(t, m, "~/image.png")
	assert.Nil(t, cmd)
	assertViewContains(t, m, "File exists")
	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.Nil(t, cmd)
	m, cmd = callUpdateWithCmd(t, m, tuitestKey('w'))
	require.NotNil(t, cmd)
	m = callUpdate(t, m, runCmd(t, cmd))
	assertViewContains(t, m, "Saved 30000 bytes")
}

// An older truncated run has only its stored prefix. The prompt says so before
// saving and the result says so again.
func TestE2E_SaveBody_OlderTruncatedRunWarns(t *testing.T) {
	m := sentBodyE2E(t, "text/plain", bytes.Repeat([]byte("ab"), 1000))
	m = sendAndSettleE2E(t, m)
	m, cmd := callUpdateWithCmd(t, m, tuitestKey('j'))
	require.NotNil(t, cmd, "the older run's body is loaded on demand")
	m = callUpdate(t, m, tuitestKey('w'))
	assertViewContains(t, m, "still loading")
	m = callUpdate(t, m, runCmd(t, cmd))
	assertViewContains(t, m, "Run 2/2")

	path := filepath.Join(t.TempDir(), "old.txt")
	m = callUpdate(t, m, tuitestKey('w'))
	assertViewContains(t, m, "Incomplete: history stored the first 512 of 2000 bytes")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m, cmd = saveToE2E(t, m, path)
	require.NotNil(t, cmd)
	m = callUpdate(t, m, runCmd(t, cmd))
	assertViewContains(t, m, "Saved only the first 512 of 2000 bytes")
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, bytes.Repeat([]byte("ab"), 256), got)
}

// History entries keep binary bytes unchanged through SQLite.
func TestE2E_SaveBody_StoredBinaryRunIsExact(t *testing.T) {
	body := []byte("\x00\xff\xfe\x1b[2Jend\r\n")
	m := sentBodyE2E(t, "application/octet-stream", body)
	m = sendAndSettleE2E(t, m)
	m, cmd := callUpdateWithCmd(t, m, tuitestKey('j'))
	require.NotNil(t, cmd)
	m = callUpdate(t, m, runCmd(t, cmd))

	path := filepath.Join(t.TempDir(), "old.bin")
	_, cmd = saveToE2E(t, m, path)
	require.NotNil(t, cmd)
	callUpdate(t, m, runCmd(t, cmd))
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, body, got)
}

// From the viewer, the whole body is saved even while a jq filter is applied,
// and errors keep the prompt open.
func TestE2E_SaveBody_FromViewerIgnoresFilter(t *testing.T) {
	m := openJSONViewerE2E(t, viewerFilterBody)
	m = typeViewerFilter(t, m, ".items[0].id")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})

	m, cmd := saveToE2E(t, m, "no-such-folder/f.json")
	assert.Nil(t, cmd)
	// The message holds the full path, so where it wraps depends on the machine.
	unwrapped := strings.Join(strings.Fields(strings.ReplaceAll(m.View(), "│", " ")), " ")
	assert.Contains(t, unwrapped, "does not exist")
	assertViewContains(t, m, "jq filter is not applied")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, tui.ViewerMode, m.Mode())

	path := filepath.Join(t.TempDir(), "f.json")
	m, cmd = saveToE2E(t, m, path)
	require.NotNil(t, cmd)
	m = callUpdate(t, m, runCmd(t, cmd))
	assertViewContains(t, m, "Saved")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyDown})
	assertViewContains(t, m, "filter: .items[0].id")
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, viewerFilterBody, string(got))
}

// The command palette and a remapped key open the same prompt.
func TestE2E_SaveBody_PaletteAndRemappedKey(t *testing.T) {
	m := sentBodyE2E(t, "text/plain", []byte("hello"))
	m = callUpdate(t, m, tuitestKey('/'))
	m = callUpdate(t, m, tuitestRunes(">save response body"))
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.Equal(t, tui.SaveBodyMode, m.Mode())

	binds := keybindings.Keybindings{ResponseSave: "ctrl+y"}
	m = resize(t, newE2EModelWithBindings(t, binds), 100, 30)
	m = callUpdate(t, m, tui.HttpResponseMsg(&exec.ExecuteResult{
		StatusCode: 200, Status: "200 OK", Body: []byte("hello"),
	}))
	m = callUpdate(t, m, tuitestKey('w'))
	assert.Equal(t, tui.NormalMode, m.Mode())
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyCtrlY})
	assert.Equal(t, tui.SaveBodyMode, m.Mode())
}

// The prompt must not overflow in any layout tier; the harness checks frames.
func TestE2E_SaveBody_FitsNarrowAndTinyLayouts(t *testing.T) {
	m := sentBodyE2E(t, "text/plain", []byte("hello"))
	for _, size := range [][2]int{{120, 35}, {60, 20}, {30, 12}, {24, 8}} {
		m = resize(t, m, size[0], size[1])
		m = callUpdate(t, m, tuitestKey('w'))
		assertViewContains(t, m, "Save response")
		m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	}
}
