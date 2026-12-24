//go:build e2e

package tui_test

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/tui"
	"github.com/crazy-vedic/quark/internal/tuitest"
)

// paneJourneyModel starts the TUI from the config.toml in dir, with one open
// request, as a new session would.
func paneJourneyModel(t *testing.T, dir string, w, h int) tui.Model {
	t.Helper()
	cfg, err := config.Load(dir)
	require.NoError(t, err)
	col := &domain.Collection{ID: "pane-col", Name: "Panes"}
	st := setupStore(t, col)
	req := &domain.Request{
		ID: "pane-req", CollectionID: col.ID, Name: "Ping", Method: "POST",
		URL: "https://pane.example/items", Body: `{"a":1}`,
	}
	seedRequests(t, st, col.ID, req)
	m := tuitest.NewModelWithConfigDir(t, st, &mockExecutor{}, cfg, dir)
	m = resize(t, m, w, h)
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
	return m.WithActiveRequest(req)
}

// drawnCorners returns the top-left corner cell of every pane in the frame, in
// reading order. Tests use it to find borders where the user sees them.
func drawnCorners(m tui.Model) [][2]int {
	var out [][2]int
	for y, line := range strings.Split(ansi.Strip(m.View()), "\n") {
		x := 0
		for _, r := range line {
			if r == '╭' {
				out = append(out, [2]int{x, y})
			}
			x += ansi.StringWidth(string(r))
		}
	}
	return out
}

func savedPaneSizes(t *testing.T, dir string) config.PaneSizes {
	t.Helper()
	cfg, err := config.Load(dir)
	require.NoError(t, err)
	return cfg.UI.PaneSizes()
}

func mouseEvent(action tea.MouseAction, x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: action, Button: tea.MouseButtonLeft}
}

// dragPaneBorder presses at x, y, moves by dx, dy and releases there. It runs
// the config write that ends the drag.
func dragPaneBorder(t *testing.T, m tui.Model, x, y, dx, dy int) tui.Model {
	t.Helper()
	m = callUpdate(t, m, mouseEvent(tea.MouseActionPress, x, y))
	m, cmd := callUpdateWithCmd(t, m, mouseEvent(tea.MouseActionMotion, x+dx/2, y+dy/2))
	require.Nil(t, cmd, "moving must not write config.toml")
	m, cmd = callUpdateWithCmd(t, m, mouseEvent(tea.MouseActionRelease, x+dx, y+dy))
	require.NotNil(t, cmd, "ending the drag must write config.toml")
	return callUpdate(t, m, cmd())
}

func TestE2E_PaneResize_DragIsRememberedInTheNextSession(t *testing.T) {
	dir := t.TempDir()
	m := paneJourneyModel(t, dir, 120, 40)
	corners := drawnCorners(m) // sidebar, request, response
	require.Len(t, corners, 3)
	request, response := corners[1], corners[2]
	focus := m.Focus()

	m = dragPaneBorder(t, m, request[0], 10, 14, 0)
	m = dragPaneBorder(t, m, response[0]+20, response[1], 0, 8)
	want := [][2]int{{0, 0}, {request[0] + 14, 0}, {request[0] + 14, response[1] + 8}}
	assert.Equal(t, want, drawnCorners(m), "the borders follow the pointer")
	assert.Equal(t, focus, m.Focus())
	assert.Equal(t, "pane-req", m.ActiveRequest().ID)

	next := paneJourneyModel(t, dir, 120, 40)
	assert.Equal(t, want, drawnCorners(next), "a new session starts with the saved sizes")

	// "=" resets, and leaving right away still saves that.
	next = pressRunes(t, next, "=")
	assert.Equal(t, corners, drawnCorners(next))
	require.NoError(t, next.FlushPaneSizes())
	assert.Equal(t, config.PaneSizes{}, savedPaneSizes(t, dir))
}

func TestE2E_PaneResize_KeysResizeFocusedPaneAndSaveOnceSettled(t *testing.T) {
	dir := t.TempDir()
	m := paneJourneyModel(t, dir, 120, 40)
	start := drawnCorners(m)

	m = pressRunes(t, m, ">")
	assert.Equal(t, start[1][0]+2, drawnCorners(m)[1][0], "the focused sidebar grows")
	m = pressRunes(t, m, "2")
	m, cmd := callUpdateWithCmd(t, m, tuitestKey('+'))
	assert.Equal(t, start[2][1]+1, drawnCorners(m)[2][1], "the focused request pane grows")
	m = pressRunes(t, m, "+")
	require.Equal(t, config.PaneSizes{}, savedPaneSizes(t, dir))

	// The first key's timer is out of date, so it must not write.
	m, stale := callUpdateWithCmd(t, m, cmd())
	require.Nil(t, stale)
	require.Equal(t, config.PaneSizes{}, savedPaneSizes(t, dir))

	m, cmd = callUpdateWithCmd(t, m, tuitestKey('-'))
	m, save := callUpdateWithCmd(t, m, cmd())
	require.NotNil(t, save)
	m = callUpdate(t, m, save())
	assert.Empty(t, m.StatusErr())
	assert.Equal(t, 28, savedPaneSizes(t, dir).SidebarWidth)
	assert.Equal(t, drawnCorners(m), drawnCorners(paneJourneyModel(t, dir, 120, 40)))
}

// Minimum sizes hold at every terminal size, and the wish comes back when the
// terminal grows. callUpdate fails on any overflowing frame.
func TestE2E_PaneResize_ShrinkAndGrowTerminal(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, config.SavePaneSizes(dir, config.PaneSizes{
		SidebarWidth: 90, SidebarShare: 0.6, RequestShare: 0.9,
	}))
	m := paneJourneyModel(t, dir, 160, 50)
	want := drawnCorners(m)
	assert.Equal(t, 92, want[1][0])

	for _, sz := range [][2]int{{100, 30}, {84, 20}, {70, 24}, {50, 14}, {40, 12}, {24, 8}, {60, 40}} {
		m = resize(t, m, sz[0], sz[1])
		for _, focus := range "123" {
			m = pressRunes(t, m, string(focus)+"+-<>")
		}
		m = resize(t, m, sz[0]+1, sz[1])
	}
	// Clamped sizes may have been changed by the keys above, so check the
	// preference alone in a fresh session.
	m = paneJourneyModel(t, dir, 160, 50)
	m = resize(t, m, 84, 20)
	assert.Less(t, drawnCorners(m)[1][0], 50)
	m = resize(t, m, 40, 12)
	m = resize(t, m, 160, 50)
	assert.Equal(t, want, drawnCorners(m))
}

func TestE2E_PaneResize_NarrowDragsHeightsAndTinyExplains(t *testing.T) {
	m := paneJourneyModel(t, t.TempDir(), 60, 40)
	before := drawnCorners(m)
	require.Len(t, before, 3)
	m = dragPaneBorder(t, m, 20, before[1][1], 0, 6)
	after := drawnCorners(m)
	assert.Equal(t, before[1][1]+6, after[1][1])
	m = dragPaneBorder(t, m, 20, after[2][1], 0, -3)
	assert.Equal(t, after[2][1]-3, drawnCorners(m)[2][1])
	m = pressRunes(t, m, ">")
	assertViewContains(t, m, "only their height can change")

	m = resize(t, m, 40, 11)
	m = pressRunes(t, m, "+")
	assertViewContains(t, m, "Only one pane is shown")
}

// Dragging a border over text being edited must not select it or close the
// editor.
func TestE2E_PaneResize_DragDoesNotSelectText(t *testing.T) {
	m := paneJourneyModel(t, t.TempDir(), 120, 40)
	m = pressRunes(t, m, "2b")
	require.Equal(t, tui.BodyField, m.ActiveField())
	selection := m.BodySelection()

	request := drawnCorners(m)[1]
	m = dragPaneBorder(t, m, request[0], 5, 16, 0)
	assert.Equal(t, request[0]+16, drawnCorners(m)[1][0])
	assert.Equal(t, tui.BodyField, m.ActiveField())
	assert.Equal(t, selection, m.BodySelection())
	assert.Equal(t, `{"a":1}`, m.BodyValue())
}

// A lost release (button let go outside the window) or a modal ends the drag.
func TestE2E_PaneResize_DragEndsWhenAModalOpensOrTheReleaseIsLost(t *testing.T) {
	m := paneJourneyModel(t, t.TempDir(), 120, 40)
	x := drawnCorners(m)[1][0]

	m = callUpdate(t, m, mouseEvent(tea.MouseActionPress, x, 5))
	m = callUpdate(t, m, mouseEvent(tea.MouseActionMotion, x+4, 5))
	m, cmd := callUpdateWithCmd(t, m, tea.MouseMsg{X: x + 30, Y: 5, Action: tea.MouseActionMotion})
	require.NotNil(t, cmd)
	m = callUpdate(t, m, cmd())
	m = callUpdate(t, m, mouseEvent(tea.MouseActionMotion, x+30, 5))
	require.Equal(t, x+4, drawnCorners(m)[1][0])

	m = callUpdate(t, m, mouseEvent(tea.MouseActionPress, x+4, 5))
	m = callUpdate(t, m, mouseEvent(tea.MouseActionMotion, x+8, 5))
	m, cmd = callUpdateWithCmd(t, m, tuitestKey('?'))
	require.Equal(t, tui.HelpMode, m.Mode())
	require.NotNil(t, cmd, "ending the drag saves")
	m = callUpdate(t, m, cmd())
	m = callUpdate(t, m, mouseEvent(tea.MouseActionMotion, x+30, 5))
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, x+8, drawnCorners(m)[1][0])
}

func TestE2E_PaneResize_CommandPaletteAndRebinding(t *testing.T) {
	dir := t.TempDir()
	m := paneJourneyModel(t, dir, 120, 40)
	x := drawnCorners(m)[1][0]
	m = pressRunes(t, m, "/> focused pane wider")
	assertViewContains(t, m, "Make focused pane wider")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Equal(t, tui.NormalMode, m.Mode())
	assert.Equal(t, x+2, drawnCorners(m)[1][0])

	// In help, record "+" for the action that "-" runs by default.
	bind := func(m tui.Model, action string, key rune) tui.Model {
		m = pressRunes(t, m, "?")
		entries := keybindings.ListEntries(keybindings.DefaultKeybindings())
		for entries[m.HelpCursor()].Action != action {
			before := m.HelpCursor()
			m = pressRunes(t, m, "j")
			require.Greater(t, m.HelpCursor(), before, "%s is not listed in help", action)
		}
		m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		m, cmd := callUpdateWithCmd(t, m, tuitestKey(key))
		require.NotNil(t, cmd, "saving %q for %s", key, action)
		m = callUpdate(t, m, cmd())
		return callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	}
	m = bind(m, "pane_taller", '~')
	m = bind(m, "pane_shorter", '+')
	m = pressRunes(t, m, "2")
	y := drawnCorners(m)[2][1]
	m = pressRunes(t, m, "+")
	assert.Equal(t, y-1, drawnCorners(m)[2][1])
	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "+", cfg.Keybindings.PaneShorter)
}
