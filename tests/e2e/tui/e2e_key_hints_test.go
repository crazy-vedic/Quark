//go:build e2e

package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/tui"
	"github.com/crazy-vedic/quark/internal/tuitest"
)

// openHintsE2E starts the TUI on dir with one selected request.
func openHintsE2E(t *testing.T, dir string, cfg config.Config, width, height int) tui.Model {
	t.Helper()
	col := &domain.Collection{ID: "hint-col", Name: "API"}
	req := &domain.Request{
		ID: "hint-req", Name: "Get widgets", CollectionID: col.ID, Method: "GET",
		URL: "https://example.test/widgets", Headers: `{"Accept":["*/*"]}`,
	}
	st := setupStore(t, col)
	seedRequests(t, st, col.ID, req)
	m := tuitest.NewModelWithConfigDir(t, st, &mockExecutor{}, cfg, dir)
	m = resize(t, m, width, height)
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	return callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
}

func pressAll(t *testing.T, m tui.Model, keys string) tui.Model {
	t.Helper()
	for _, r := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		if r == '\x1b' {
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		}
		m = callUpdate(t, m, msg)
	}
	return m
}

// lineWith returns the screen row that contains want.
func lineWith(t *testing.T, m tui.Model, want string) string {
	t.Helper()
	for _, line := range strings.Split(m.View(), "\n") {
		if strings.Contains(line, want) {
			return line
		}
	}
	require.Failf(t, "missing hint", "no row contains %q in:\n%s", want, m.View())
	return ""
}

func assertBefore(t *testing.T, line, first, second string) {
	t.Helper()
	i, j := strings.Index(line, first), strings.Index(line, second)
	require.GreaterOrEqual(t, i, 0, "%q missing in %q", first, line)
	require.GreaterOrEqual(t, j, 0, "%q missing in %q", second, line)
	assert.Less(t, i, j, "%q must come before %q in %q", first, second, line)
}

func TestE2E_KeyHints_FollowPaneAndState(t *testing.T) {
	m := openHintsE2E(t, "", config.Default(""), 140, 40)

	assertViewContains(t, m, "[a] new req") // the sidebar has focus
	assertViewNotContains(t, m, "] headers")

	m = pressAll(t, m, "2")
	assertViewNotContains(t, m, "[a] new req")
	assertViewContains(t, m, "[h] headers")

	m = pressAll(t, m, "h")
	assertViewContains(t, m, "[Enter] save  [Esc] cancel")
	assertViewContains(t, m, "[d] delete")
	assertViewNotContains(t, m, "] quit") // q would be typed or ignored here

	m = pressAll(t, m, "e")
	assertViewContains(t, m, "[Enter] confirm  [Esc] cancel")
	assertViewNotContains(t, m, "[d] delete")

	m = pressAll(t, m, "\x1b")
	assertViewContains(t, m, "[?] help")
}

func TestE2E_KeyHints_KeepTheImportantKeysInEveryLayout(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {80, 20}, {60, 24}, {50, 15}, {40, 12}, {24, 8}} {
		m := openHintsE2E(t, "", config.Default(""), size[0], size[1])
		for _, pane := range "123" {
			m = pressAll(t, m, string(pane))
			assertViewContains(t, m, "[?] help")
		}
		m = pressAll(t, m, "2h")
		assertViewContains(t, m, "save")
		assertViewContains(t, m, "cancel")
	}
}

func TestE2E_KeyHints_LearnFromUseAcrossSessions(t *testing.T) {
	dir := t.TempDir()
	usagePath := filepath.Join(dir, keybindings.UsageFile)

	m := openHintsE2E(t, dir, config.Default(dir), 120, 40)
	m = pressAll(t, m, "2")
	before := lineWith(t, m, "] send")
	assertBefore(t, before, "] send", "] params")
	m = pressAll(t, m, "p\x1bp\x1bp\x1b")
	assert.Equal(t, before, lineWith(t, m, "] send"), "hints must not move while the pane is open")
	// Text typed into a field must never reach the file.
	m = pressAll(t, m, "usecret-token\x1b")
	assert.NoFileExists(t, usagePath, "keys are not written one by one")
	require.NoError(t, m.SaveKeyUsage())

	stored, err := os.ReadFile(usagePath)
	require.NoError(t, err)
	assert.NotContains(t, string(stored), "secret")
	usage, err := keybindings.LoadUsage(dir)
	require.NoError(t, err)
	assert.Equal(t, 3, usage["request"]["edit_params"])

	m = openHintsE2E(t, dir, config.Default(dir), 120, 40)
	m = pressAll(t, m, "2")
	assertBefore(t, lineWith(t, m, "] send"), "] params", "] send")

	off := config.Default(dir)
	off.UI.TrackKeyUsage = false
	m = openHintsE2E(t, dir, off, 120, 40)
	m = pressAll(t, m, "2")
	assertBefore(t, lineWith(t, m, "] send"), "] send", "] params")
	m = pressAll(t, m, "p\x1b")
	require.NoError(t, m.SaveKeyUsage())
	after, err := os.ReadFile(usagePath)
	require.NoError(t, err)
	assert.Equal(t, string(stored), string(after), "nothing is counted when tracking is off")
}

func TestE2E_KeyHints_ModalsShowOnlyUsableKeys(t *testing.T) {
	m := openHintsE2E(t, "", config.Default(""), 140, 40)

	certs := pressAll(t, m, "C")
	assertViewContains(t, certs, "[Esc] close  [a] add")
	assertViewNotContains(t, certs, "] delete")

	settings := pressAll(t, m, "o")
	assertViewContains(t, settings, "[s] save  [Esc] cancel")
	assertViewContains(t, settings, "[←/→] type")

	help := pressAll(t, m, "?")
	assertViewContains(t, help, "[Esc] close")
	help = pressAll(t, help, "/")
	assertViewContains(t, help, "[↑/↓] navigate")
	assertViewNotContains(t, help, "[r] reset one") // r is typed into the filter

	postman := pressAll(t, m, "I")
	assertViewContains(t, postman, "[Enter] import  [Esc] cancel")
	prompt := pressAll(t, m, "A")
	assertViewContains(t, prompt, "[Enter] confirm  [Esc] cancel")
	curl := pressAll(t, m, "i")
	assertViewContains(t, curl, "[Ctrl+S] parse  [Esc] cancel")
}

func TestE2E_KeyHints_ResizeToggleAndOpenAPI(t *testing.T) {
	m := openHintsE2E(t, "", config.Default(""), 200, 40)
	assertViewContains(t, m, "[</>] width")
	assertViewNotContains(t, m, "] height") // the sidebar has full height here
	m = pressAll(t, m, "2")
	assertViewContains(t, m, "[-/+] height")
	assertViewNotContains(t, m, "] reset sizes")
	m = pressAll(t, m, "+")
	assertViewContains(t, m, "[=] reset sizes")

	headers := pressAll(t, m, "h")
	assertViewContains(t, headers, "[t] toggle")
	assert.Equal(t, 1, strings.Count(headers.View(), "] save"), "the hints are drawn once")
	assertViewContains(t, pressAll(t, headers, "t"), "[ ] Accept")

	openapi := pressAll(t, m, "1O")
	assertViewContains(t, openapi, "[Enter] import  [Esc] cancel")
}
