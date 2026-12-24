//go:build e2e

package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
)

// pressKeys sends keys one at a time. Keys that arrive together are read as one
// piece of text.
func pressKeys(s *terminalSession, keys ...string) {
	s.t.Helper()
	for _, key := range keys {
		s.send(key)
		time.Sleep(200 * time.Millisecond)
	}
}

// Tabs opened in one session come back in the next one, in the same order, with
// the same one shown, and each sends its own request. Closing one ends that, and
// the rest of config.toml is left as the user wrote it.
func TestCLI_TUIRequestTabsAcrossRestartsOnTerminal(t *testing.T) {
	home, colID := setupHomeWithCollection(t)
	sent := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent <- r.URL.Path
		_, _ = w.Write([]byte("reply to " + r.URL.Path))
	}))
	t.Cleanup(srv.Close)
	first := &domain.Request{Name: "Alpha", Method: http.MethodGet, URL: srv.URL + "/alpha"}
	second := &domain.Request{Name: "Beta", Method: http.MethodGet, URL: srv.URL + "/beta"}
	seedRequest(t, home, colID, first)
	seedRequest(t, home, colID, second)
	paths := map[string]string{first.ID: "/alpha", second.ID: "/beta"}

	dir := filepath.Join(home, ".quark")
	configPath := filepath.Join(dir, "config.toml")
	const userConfig = "# my settings\n[ui]\npager = \"less -S\" # keep\n"
	require.NoError(t, os.WriteFile(configPath, []byte(userConfig), 0o600))
	waitForTabs := func(count int) config.UI {
		t.Helper()
		var ui config.UI
		require.Eventually(t, func() bool {
			cfg, err := config.Load(dir)
			ui = cfg.UI
			return err == nil && len(ui.OpenTabs) == count
		}, 15*time.Second, 20*time.Millisecond, "config.toml never listed %d tabs", count)
		return ui
	}
	waitForSend := func(want string) {
		t.Helper()
		select {
		case got := <-sent:
			assert.Equal(t, want, got)
		case <-time.After(15 * time.Second):
			require.FailNowf(t, "no request was sent", "want %s", want)
		}
	}

	s := startTerminalSession(t, home, "tui")
	s.waitFor("Beta")
	pressKeys(s, "\r", "1", "j", "\x14") // open one, then the next one with Ctrl+T
	ui := waitForTabs(2)
	assert.ElementsMatch(t, []string{first.ID, second.ID}, ui.OpenTabs)
	assert.Equal(t, ui.OpenTabs[1], ui.LastRequestID, "the new tab is the one shown")
	s.send("q")
	require.Equal(t, 0, s.exit(), "output: %s", s.out.String())

	s = startTerminalSession(t, home, "tui")
	s.waitFor("×")         // only the tab bar has it
	pressKeys(s, "2", "s") // the request pane sends
	waitForSend(paths[ui.OpenTabs[1]])
	s.waitFor("reply to " + paths[ui.OpenTabs[1]])
	pressKeys(s, "[", "2", "s") // the response had the focus
	waitForSend(paths[ui.OpenTabs[0]])
	s.waitFor("reply to " + paths[ui.OpenTabs[0]])
	assert.Equal(t, ui.OpenTabs, waitForTabs(2).OpenTabs)
	s.send("W")
	left := waitForTabs(0)
	assert.Equal(t, ui.OpenTabs[1], left.LastRequestID)
	s.send("q")
	require.Equal(t, 0, s.exit(), "output: %s", s.out.String())

	s = startTerminalSession(t, home, "tui")
	s.waitFor("Beta")
	pressKeys(s, "2", "s")
	waitForSend(paths[ui.OpenTabs[1]])
	s.send("q")
	require.Equal(t, 0, s.exit(), "output: %s", s.out.String())
	assert.NotContains(t, s.out.String(), "×", "a single tab has no tab bar")

	saved, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(saved), userConfig)
	assert.NotContains(t, string(saved), "open_tabs")
}
