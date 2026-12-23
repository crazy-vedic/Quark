//go:build e2e

package tui_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/tui"
)

const foldBodyE2E = `{"items":[{"name":"alpha","id":1},{"name":"beta","id":2}],"total":2}`

var ansiSGR = regexp.MustCompile("\x1b\\[[0-9;]*m")

func plainView(m tui.Model) string { return ansiSGR.ReplaceAllString(m.View(), "") }

func pressE2E(t *testing.T, m tui.Model, keys string) tui.Model {
	t.Helper()
	for _, r := range keys {
		m = callUpdate(t, m, tuitestKey(r))
	}
	return m
}

// From the response pane, z opens the body ready to fold. The fold key folds
// the node at the cursor, and find still reaches the hidden text.
func TestE2E_JSONFold_FoldFindAndUnfold(t *testing.T) {
	st := setupStore(t)
	m := resize(t, newE2EModel(t, st, &mockExecutor{}), viewerE2EWidth, viewerE2EHeight)
	m = callUpdate(t, m, tui.HttpResponseMsg(&exec.ExecuteResult{
		StatusCode: 200, Status: "200 OK", Body: []byte(foldBodyE2E),
	}))
	m = pressE2E(t, m, "z")
	require.Equal(t, tui.ViewerMode, m.Mode())
	assert.Contains(t, plainView(m), `"name": "beta"`, "opening does not fold")

	m = pressE2E(t, m, "z")
	assert.Contains(t, plainView(m), `"items": [ … 2 items ],`)
	assert.Contains(t, plainView(m), `"total": 2`)
	assert.NotContains(t, plainView(m), "beta")

	m = pressE2E(t, m, "f")
	m = callUpdate(t, m, tuitestRunes("beta"))
	assert.Contains(t, plainView(m), `"name": "beta"`)
	assert.Contains(t, plainView(m), "match 1/1")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Contains(t, plainView(m), `"name": "beta"`, "the match stays open")

	// Move from "beta" up to its object and fold only that one.
	m = pressE2E(t, m, "kkz")
	assert.Contains(t, plainView(m), "{ … 2 keys }")
	assert.Contains(t, plainView(m), `"name": "alpha"`)
	m = pressE2E(t, m, "Z")
	assert.Contains(t, plainView(m), `"name": "beta"`)
	assert.Contains(t, plainView(m), "Unfolded all")
}

// Fold all works on a jq result, whose folds do not carry over to the body.
func TestE2E_JSONFold_WithFilter(t *testing.T) {
	m := openJSONViewerE2E(t, foldBodyE2E)
	m = pressE2E(t, m, "Z")
	assert.Contains(t, plainView(m), `"items": [ … 2 items ],`)

	m = typeViewerFilter(t, m, ".items[]")
	assert.Contains(t, plainView(m), `"name": "alpha"`)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = pressE2E(t, m, "Z")
	assert.Equal(t, 2, strings.Count(plainView(m), "{ … 2 keys }"))
}

// A run over the history limit is stored cut, which is not valid JSON. The
// viewer loads the full body from the live response so that it can be folded.
func TestE2E_JSONFold_BodyOverHistoryLimit(t *testing.T) {
	items := make([]string, 60)
	for i := range items {
		items[i] = fmt.Sprintf(`{"id":%d}`, i)
	}
	body := `{"items":[` + strings.Join(items, ",") + `],"last":"end"}`
	require.Greater(t, len(body), 512)
	require.Less(t, len(body), 1024)
	m := sentBodyE2E(t, "application/json", []byte(body))
	assertViewContains(t, m, "stored truncated")

	m, cmd := callUpdateWithCmd(t, m, tuitestKey('Z'))
	require.NotNil(t, cmd)
	m = callUpdate(t, m, runCmd(t, cmd))
	assert.Contains(t, plainView(m), `"items": [ … 60 items ],`)
	assert.Contains(t, plainView(m), `"last": "end"`)
}

// Clicking selects a line and clicking it again folds it. No layout overflows;
// the harness checks every frame.
func TestE2E_JSONFold_MouseAndSmallLayouts(t *testing.T) {
	for _, size := range [][2]int{{120, 35}, {60, 20}, {30, 12}, {24, 8}} {
		m := openJSONViewerE2E(t, foldBodyE2E)
		m = resize(t, m, size[0], size[1])
		m = callUpdate(t, m, click(4, 1))
		assert.NotContains(t, plainView(m), "… 2 items")
		m = callUpdate(t, m, click(4, 1))
		assert.Contains(t, plainView(m), "… 2 items", "%v", size)
		m = pressE2E(t, m, "jjjkkZZ")
		m = callUpdate(t, m, wheelDown(1, 1))
		assert.Equal(t, tui.ViewerMode, m.Mode())
	}
}

func TestE2E_JSONFold_NothingToFold(t *testing.T) {
	m := pressE2E(t, newViewerE2EModel(t), "z")
	assert.Equal(t, tui.ViewerMode, m.Mode())
	assertViewContains(t, m, "Nothing to fold")

	empty := resize(t, newE2EModel(t, setupStore(t), &mockExecutor{}), 100, 30)
	empty = pressE2E(t, empty.WithFocus(tui.ResponsePane), "z")
	assert.Equal(t, tui.NormalMode, empty.Mode())
	assertViewContains(t, empty, "no response body")
}
