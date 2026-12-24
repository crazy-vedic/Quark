//go:build e2e

package tui_test

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/tui"
)

// The hints of the response pane and the viewer follow the body, and the keys
// used most in the viewer come first the next time it opens.
func TestE2E_ResponseTools_HintsFollowBodyAndUse(t *testing.T) {
	dir := t.TempDir()
	m := openHintsE2E(t, dir, config.Default(dir), 200, 40)
	m = pressAll(t, m, "3")
	assertViewNotContains(t, m, "[w] save")
	m = callUpdate(t, m, tui.HttpResponseMsg(&exec.ExecuteResult{
		StatusCode: 200, Status: "200 OK", Body: []byte("plain"),
	}))
	assertViewContains(t, m, "[w] save")
	assertViewNotContains(t, m, "[z] fold")
	m = callUpdate(t, m, tui.HttpResponseMsg(&exec.ExecuteResult{
		StatusCode: 200, Status: "200 OK", Body: []byte(foldBodyE2E),
	}))
	assertViewContains(t, m, "[z] fold")

	m = pressAll(t, m, "zzzZZ")
	assertBefore(t, lineWith(t, m, "[f] find"), "[f] find", "[Z] fold all")
	m = pressAll(t, m, "\x1bz")
	line := lineWith(t, m, "[f] find")
	assertBefore(t, line, "[z] fold", "[f] find")
	assertBefore(t, line, "[Z] fold all", "[f] find")

	m = pressAll(t, m, "w")
	assertViewContains(t, m, "[Enter] save  [Esc] cancel")
}

// The pane size keys and border dragging keep working while the response pane
// shows a body that takes the save, pager and fold keys.
func TestE2E_ResponseTools_LeavePaneSizingAlone(t *testing.T) {
	dir := t.TempDir()
	m := paneJourneyModel(t, dir, 120, 40)
	m = callUpdate(t, m, tui.HttpResponseMsg(&exec.ExecuteResult{
		StatusCode: 200, Status: "200 OK", Body: []byte(foldBodyE2E),
	}))
	m = pressAll(t, m, "3")
	start := drawnCorners(m)
	require.Len(t, start, 3)

	for _, step := range []struct {
		key  string
		x, y int
	}{{">", -2, 0}, {"<", 0, 0}, {"+", 0, -1}, {"-", 0, 0}, {">", -2, 0}, {"=", 0, 0}} {
		m = pressAll(t, m, step.key)
		require.Equal(t, tui.NormalMode, m.Mode(), step.key)
		got := drawnCorners(m)[2]
		assert.Equal(t, [2]int{start[2][0] + step.x, start[2][1] + step.y}, got, step.key)
	}
	m = dragPaneBorder(t, m, start[2][0]+20, start[2][1], 0, 6)
	assert.Equal(t, start[2][1]+6, drawnCorners(m)[2][1])
	m = dragPaneBorder(t, m, start[1][0], 5, 8, 0)
	assert.Equal(t, start[1][0]+8, drawnCorners(m)[1][0])

	// The same mouse press on the marked line of the viewer folds it.
	sizes := drawnCorners(m)
	m = pressAll(t, m, "z")
	m = callUpdate(t, m, mouseEvent(tea.MouseActionPress, start[1][0], 1))
	m = callUpdate(t, m, mouseEvent(tea.MouseActionRelease, start[1][0]+5, 1))
	assert.Contains(t, plainView(m), "… 2 items")
	m = pressAll(t, m, "\x1b")
	assert.Equal(t, sizes, drawnCorners(m))
}
