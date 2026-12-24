package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

// usageModel is hintModel with a config directory and a clock the test moves.
func usageModel(t *testing.T, dir string, now *time.Time) Model {
	t.Helper()
	m := hintModel(120, 40)
	m.now = func() time.Time { return *now }
	var err error
	m.hints, err = newHintTracker(dir, *now)
	require.NoError(t, err)
	m.hints.focus = m.focus
	return m
}

func pressHints(t *testing.T, m Model, keys ...string) (Model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, key := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
		switch key {
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case keybindings.KeyEnter:
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		}
		var next tea.Model
		next, cmd = m.Update(msg)
		var ok bool
		m, ok = next.(Model)
		require.True(t, ok)
	}
	return m, cmd
}

func TestTrackHints_CountsActionsPerContextAndNoText(t *testing.T) {
	now := time.Unix(1000, 0)
	m := usageModel(t, "", &now)

	m, _ = pressHints(
		t,
		m,
		"h",
		"a",
	) // open the header editor, add a row
	m, _ = pressHints(t, m, "s", "e", "c", keybindings.KeyEnter) // type into it, confirm
	m, _ = pressHints(t, m, "esc", "z")                          // cancel; z is not bound
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("h"), Paste: true})
	_, ok := next.(Model)
	require.True(t, ok)

	assert.Equal(t, keybindings.Usage{
		"request":      {"edit_headers": 1},
		"headers":      {"header_add": 1, "cancel": 1},
		"headers.edit": {"row_confirm": 1},
	}, m.hints.live, "typed letters, pasted text and unbound keys are not counted")
}

func TestTrackHints_UsesRemappedKeysAndAliases(t *testing.T) {
	now := time.Unix(1000, 0)
	m := usageModel(t, "", &now)
	m.cfg.Keybindings.EditURL = "U"
	assert.Equal(t, "edit_url", m.hintedAction("request", "U"))
	assert.Empty(t, m.hintedAction("request", "u"))
	assert.Equal(t, "send_request", m.hintedAction("request", "alt+enter"))
	assert.Equal(t, "help", m.hintedAction("request", "?"), "global keys count in the pane")
}

func TestHintOrder_IsFrozenUntilReopened(t *testing.T) {
	now := time.Unix(1000, 0)
	m := usageModel(t, "", &now)
	before := m.requestPaneHints(100)
	require.Contains(t, before, "[s/Alt+Enter] send  [u] url")

	// Use the headers editor many times without leaving the pane.
	for range 5 {
		m, _ = pressHints(t, m, "h", "esc")
		assert.Equal(t, before, m.requestPaneHints(100))
	}
	m, _ = pressHints(t, m, "?", "esc")
	assert.Equal(t, before, m.requestPaneHints(100), "closing a modal does not reopen the pane")

	m, _ = pressHints(t, m, "1", "2")
	assert.Contains(t, m.requestPaneHints(100), "[h] headers  ")
	assert.Less(t, strings.Index(m.requestPaneHints(100), "headers"),
		strings.Index(m.requestPaneHints(100), "send"), "returning to the pane ranks it again")
}

func TestHintOrder_ModalStaysFrozenThroughItsSubStates(t *testing.T) {
	now := time.Unix(1000, 0)
	m := usageModel(t, "", &now)
	m, _ = pressHints(t, m, "h")
	before := m.requestPaneHints(100)
	require.Contains(t, before, "[a] add  [e] edit")

	m, _ = pressHints(t, m, "e", keybindings.KeyEnter, "e", keybindings.KeyEnter)
	assert.Equal(t, before, m.requestPaneHints(100))

	m, _ = pressHints(t, m, "esc", "h")
	assert.Contains(
		t,
		m.requestPaneHints(100),
		"[Enter] save  [Esc] cancel  [e] edit  [t] toggle  [a] add",
	)
}

func TestKeyUsage_SavesAtMostOncePerInterval(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, keybindings.UsageFile)
	now := time.Unix(1000, 0)
	m := usageModel(t, dir, &now)

	m, cmd := pressHints(t, m, "2")
	assert.Nil(t, cmd)
	assert.NoFileExists(t, path, "not on every key")

	now = now.Add(keyUsageSaveInterval)
	m, cmd = pressHints(t, m, "z")
	require.NotNil(t, cmd)
	msg, ok := cmd().(keyUsageSavedMsg)
	require.True(t, ok)
	require.NoError(t, msg.err)
	next, cmd := m.Update(msg)
	assert.Nil(t, cmd)
	m, ok = next.(Model)
	require.True(t, ok)

	m, _ = pressHints(t, m, "2", "2")
	_ = m.View()
	got, err := keybindings.LoadUsage(dir)
	require.NoError(t, err)
	assert.Equal(t, 1, got["request"]["focus_request"])

	require.NoError(t, m.SaveKeyUsage())
	require.NoError(t, m.SaveKeyUsage(), "saving twice does not count twice")
	got, err = keybindings.LoadUsage(dir)
	require.NoError(t, err)
	assert.Equal(t, keybindings.Usage{"request": {"focus_request": 3}}, got)
}

func TestKeyUsage_FailedSaveKeepsCountsAndWarnsOnce(t *testing.T) {
	now := time.Unix(1000, 0)
	m := usageModel(t, t.TempDir(), &now)
	failed := keyUsageSavedMsg{
		delta: keybindings.Usage{"request": {"edit_url": 2}}, err: os.ErrPermission,
	}
	m = m.handleKeyUsageSaved(failed)
	assert.Contains(t, m.statusErr, "Key usage not saved")
	assert.Equal(t, 2, m.hints.pending["request"]["edit_url"])

	m = m.clearStatus().handleKeyUsageSaved(failed)
	assert.Empty(t, m.statusErr, "the second failure is quiet")
}

func TestKeyUsage_RanksFromStoredCounts(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, keybindings.AddUsage(dir, keybindings.Usage{
		"request": {"edit_scripts": 7},
	}))
	cfg := config.Default(dir)
	require.True(t, cfg.UI.TrackKeyUsage, "on by default")

	m := New(Deps{Config: cfg, ConfigDir: dir})
	assert.Equal(t, 7, m.hints.counts("request")["edit_scripts"])

	cfg.UI.TrackKeyUsage = false
	off := New(Deps{Config: cfg, ConfigDir: dir})
	assert.Empty(t, off.hints.counts("request"), "stored counts are ignored when off")
	off, _ = pressHints(t, off, "?", "esc")
	require.NoError(t, off.SaveKeyUsage())
	got, err := keybindings.LoadUsage(dir)
	require.NoError(t, err)
	assert.Equal(t, keybindings.Usage{"request": {"edit_scripts": 7}}, got, "and not changed")
}

func TestKeyUsage_UnreadableFileIsReported(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, keybindings.UsageFile), 0o700))
	m := New(Deps{Config: config.Default(dir), ConfigDir: dir})
	assert.Contains(t, m.statusErr, "read key usage")
	require.Error(t, m.withUsage("request", "edit_url").SaveKeyUsage())
}

func (m Model) withUsage(context, action string) Model {
	m.hints.record(context, action)
	return m
}

// Viewer keys are read from the text keymap and not the resolver, but count and
// rank like the others.
func TestTrackHints_CountsResponseToolKeys(t *testing.T) {
	m := bodyHintModel(foldBody).openViewerForResponse()
	m.hints, _ = newHintTracker("", time.Now())
	m = pressKeys(t, m, "zzjk")
	m, _ = sendKey(t, m, runeKey('w'))
	require.Equal(t, saveBodyMode, m.mode)
	m = pressKeys(t, m, "wzo") // typed text is not counted
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, map[string]int{
		keybindings.ActionResponseFold: 2, "viewer_fold_line": 2, keybindings.ActionResponseSave: 1,
	}, m.hints.live["viewer"])
	assert.Equal(t, map[string]int{keybindings.ActionImportCancel: 1}, m.hints.live["save_body"])

	m = m.closeViewer()
	m.focus = responsePane
	m, _ = sendKey(t, m, runeKey('w'))
	assert.Equal(t, 1, m.hints.live[ctxResponse][keybindings.ActionResponseSave])
}

func TestTrackHints_RequestTabs(t *testing.T) {
	now := time.Unix(1000, 0)
	m := usageModel(t, "", &now)
	assert.NotContains(t, m.statusHints(500), "close tab", "one tab: the key does nothing")
	assert.Contains(t, m.statusHints(500), "new tab")
	m, _ = m.openRequestTab(tabRequest("b"))
	assert.Contains(t, m.statusHints(500), "[W] close tab")
	before := m.statusHints(500)

	m, _ = pressHints(t, m, "]", "[", "]")
	assert.Equal(t, 1, m.hints.live["request"]["request_tab_prev"])
	assert.Equal(t, 2, m.hints.live["request"]["request_tab_next"])
	assert.Equal(t, before, m.statusHints(500), "switching tabs does not reorder the hints")

	// A "[" held back after mouse motion counts once, when it is handled.
	m, _ = updateModel(t, m, tea.MouseMsg{X: 5, Y: 5, Action: tea.MouseActionMotion})
	m, _ = pressHints(t, m, "[")
	assert.Equal(t, 1, m.hints.live["request"]["request_tab_prev"], "still held")
	m, _ = pressHints(t, m, "]")
	assert.Equal(t, 2, m.hints.live["request"]["request_tab_prev"])
	assert.Equal(t, 3, m.hints.live["request"]["request_tab_next"])

	// A message for a parked tab with an open editor does not re-rank.
	m, _ = pressHints(t, m, "h")
	parked := m.tabs.active
	m, _ = m.switchTab(1 - parked)
	m, _ = updateModel(t, m, tea.MouseMsg{})
	m.hints.live.Add("headers", "header_add", 9)
	m, _ = updateModel(t, m, httpErrMsg{
		tabTag: tabTag{tab: m.tabs.items[parked].id}, requestID: "r1", err: errors.New("refused"),
	})
	assert.Zero(t, m.hints.counts("headers")["header_add"])
	assert.Empty(t, m.hints.overlay)
}
