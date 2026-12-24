package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/highlight"
)

const foldBody = `{"empty":{},"text":"looks open {","user":{"name":"ada","tags":["x","y"]},"zeta":[1]}`

// foldTestDoc pretty-prints and highlights body, as the viewer does.
func foldTestDoc(t *testing.T, body string) *jsonFolds {
	t.Helper()
	var v any
	require.NoError(t, json.Unmarshal([]byte(body), &v))
	pretty, err := json.MarshalIndent(v, "", "  ")
	require.NoError(t, err)
	return newJSONFolds(highlight.JSON(string(pretty), "dark"), false, lipgloss.NewStyle())
}

func foldRows(d *jsonFolds, width int) string {
	return stripANSI(strings.Join(d.rowsAt(width), "\n"))
}

func TestJSONFoldsFoldAndUnfold(t *testing.T) {
	d := foldTestDoc(t, foldBody)
	require.NotNil(t, d)
	full := foldRows(d, 80)
	user := d.lineAt(3, 80)
	require.Contains(t, d.plain[user], `"user": {`)

	d.setFolded(user, true)
	assert.Equal(t, `{
  "empty": {},
  "text": "looks open {",
  "user": { … 2 keys },
  "zeta": [
    1
  ]
}`, foldRows(d, 80))
	assert.Contains(t, strings.Join(d.rowsAt(80), "\n"), "\x1b[", "colors are kept")

	d.setFolded(user, false)
	assert.Equal(t, full, foldRows(d, 80))

	d.foldAll()
	assert.Contains(t, foldRows(d, 80), `"zeta": [ … 1 item ]`)
	assert.Contains(t, foldRows(d, 80), `"empty": {},`, "an empty object has nothing to fold")
	d.setFolded(user, false)
	assert.Contains(t, foldRows(d, 80), `"tags": [ … 2 items ]`, "inner nodes stay folded")
	d.unfoldAll()
	assert.Equal(t, full, foldRows(d, 80))
}

func TestJSONFoldsFoldAllOfFlatAndMultipleValues(t *testing.T) {
	flat := foldTestDoc(t, `{"a":1,"b":2}`)
	flat.foldAll()
	assert.Equal(t, "{ … 2 keys }", foldRows(flat, 80))

	many := newJSONFolds("{\n  \"a\": 1\n}\n[\n  1,\n  2\n]\n3", true, lipgloss.NewStyle())
	require.NotNil(t, many)
	many.foldAll()
	assert.Equal(t, "{ … 1 key }\n[ … 2 items ]\n3", foldRows(many, 80))
}

func TestJSONFoldsRejectOtherText(t *testing.T) {
	for _, text := range []string{
		"", "plain", `{"a":1}`, "3", "{}", "{\n  \"a\": 1", "{\n\t\"a\": 1\n}",
		"- {\n+ {\n  \"a\": 1\n  }", "{\n  \"a\": 1\n}\n{\n  \"a\": 1\n}",
	} {
		assert.Nil(t, newJSONFolds(text, false, lipgloss.NewStyle()), "%q", text)
	}
	assert.Nil(t, newJSONFolds("]", true, lipgloss.NewStyle()))
	assert.Nil(t, newJSONFolds("{\n1", true, lipgloss.NewStyle()))
}

func TestJSONFoldsWrapAtNarrowWidth(t *testing.T) {
	d := foldTestDoc(t, `{"a":{"k":"`+strings.Repeat("word ", 20)+`"},"b":"日本語日本語日本語"}`)
	for _, width := range []int{1, 7, 20, 80} {
		for _, folded := range []bool{false, true} {
			d.setFolded(1, folded)
			for _, row := range d.rowsAt(width) {
				if width > 1 { // a wide character cannot fit in one column
					assert.LessOrEqual(t, lipgloss.Width(row), width)
				}
			}
			for line := range d.lines {
				start, end := d.lineSpan(d.visibleLine(line), width)
				require.Less(t, start, end)
				assert.Equal(t, d.visibleLine(line), d.lineAt(start, width))
			}
		}
	}
}

func TestStripSGRMatchesStripANSI(t *testing.T) {
	for _, s := range []string{
		"", "plain", "\x1b[1mbold\x1b[0m x", "\x1b[38;5;1m日本\x1b[0m",
	} {
		assert.Equal(t, stripANSI(s), stripSGR(s))
	}
	assert.Equal(t, "cut", stripSGR("cut\x1b[38;5"))
}

func TestCountMatchesAgreesWithSlowPath(t *testing.T) {
	for _, tc := range [][2]string{
		{"aAaA", "aa"}, {"Straße STRASSE", "straße"}, {"none", "x"}, {"\u212a k K", "k"}, {"x", ""},
	} {
		assert.Equal(t, countFoldMatches(tc[0], tc[1]), countMatches(tc[0], tc[1]), "%q", tc)
	}
}

func viewerText(m Model) string { return stripANSI(m.viewViewer()) }

func pressKeys(t *testing.T, m Model, keys string) Model {
	t.Helper()
	for _, r := range keys {
		m, _ = sendKey(t, m, runeKey(r))
	}
	return m
}

func TestViewerFoldKeysAndCursor(t *testing.T) {
	m := jsonViewerTestModel(t, foldBody)
	plain := m.viewViewer()

	// The first press folds the first nested node, not the whole body.
	m = pressKeys(t, m, "z")
	assert.Contains(t, viewerText(m), `"user": { … 2 keys }`)
	assert.Contains(t, viewerText(m), `"zeta": [`)
	m = pressKeys(t, m, "z")
	assert.NotRegexp(t, `… \d`, viewerText(m))
	assert.NotEqual(t, plain, m.viewViewer(), "the cursor line is marked")

	// On a line inside a node, the key folds that node.
	m = pressKeys(t, m, "jjjz") // user, name, tags, "x"
	assert.Contains(t, viewerText(m), `"tags": [ … 2 items ]`)
	m = pressKeys(t, m, "kkkz") // tags, name, user, text -> the root
	assert.Contains(t, viewerText(m), "{ … 4 keys }")
	m = pressKeys(t, m, "Z")
	assert.NotRegexp(t, `… \d`, viewerText(m))
	assert.Contains(t, viewerText(m), "Unfolded all")
	m = pressKeys(t, m, "Z")
	assert.Contains(t, viewerText(m), `"zeta": [ … 1 item ]`)
	assert.Contains(t, m.viewer.copyText, `"ada"`, "copy still has the whole body")
}

func TestViewerFoldCursorStaysOnScreen(t *testing.T) {
	items := make([]string, 200)
	for i := range items {
		items[i] = fmt.Sprintf(`{"id":%d}`, i)
	}
	m := jsonViewerTestModel(t, `[`+strings.Join(items, ",")+`]`)
	width, height := m.viewerTextSize()
	onScreen := func() {
		t.Helper()
		start, end := m.viewer.folds.lineSpan(m.viewer.folds.cursor, width)
		assert.GreaterOrEqual(t, start, m.viewer.text.offset)
		assert.LessOrEqual(t, end, m.viewer.text.offset+height)
	}
	m = pressKeys(t, m, "j"+strings.Repeat("j", 50))
	require.Positive(t, m.viewer.text.offset)
	onScreen()
	for _, key := range []tea.KeyType{tea.KeyEnd, tea.KeyPgUp, tea.KeyHome, tea.KeyPgDown} {
		m, _ = sendKey(t, m, tea.KeyMsg{Type: key})
		onScreen()
	}
	// Folding everything near the end leaves fewer rows than the offset.
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	m = pressKeys(t, m, "Z")
	onScreen()
	m, _ = sendMsg(t, m, tea.WindowSizeMsg{Width: 30, Height: 8})
	width, height = m.viewerTextSize()
	onScreen()
	assert.Equal(t, 8, lipgloss.Height(m.View()))
	m = pressKeys(t, m, strings.Repeat("k", 300))
	onScreen()
	assert.Equal(t, 0, m.viewer.folds.cursor)
}

func TestViewerFindReachesFoldedText(t *testing.T) {
	m := jsonViewerTestModel(t, foldBody)
	m = pressKeys(t, m, "Z")
	require.NotContains(t, viewerText(m), "ada")

	m = pressKeys(t, m, "f")
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(`a`)})
	// "name", "ada" (twice), "tags" and "zeta"
	assert.Len(t, m.viewer.matches, 5)
	assert.Contains(t, viewerText(m), `"ada"`, "the match is unfolded")
	assert.Contains(t, viewerText(m), `"tags": [ … 2 items ]`, "nodes around it stay folded")

	// The last match is outside user, which folds again.
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	assert.NotContains(t, viewerText(m), `"ada"`)
	assert.Contains(t, viewerText(m), "match 5/5")
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.Contains(t, viewerText(m), `"ada"`)

	// Clearing the query puts the folds back.
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	assert.NotContains(t, viewerText(m), `"ada"`)
}

func TestViewerFoldStateResetsWithTheBody(t *testing.T) {
	m := jsonViewerTestModel(t, foldBody)
	m = pressKeys(t, m, "Z")
	// The identity filter prints the same text, which must still reset.
	m, cmd := typeViewerFilter(t, m, ".")
	m = deliverViewerFilterResults(t, m, cmd)
	assert.NotRegexp(t, `… \d`, viewerText(m))
	assert.False(t, m.viewer.foldCursor)

	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m, cmd = typeViewerFilter(t, m, ".user, .zeta")
	m = deliverViewerFilterResults(t, m, cmd)
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = pressKeys(t, m, "Z")
	assert.Contains(t, viewerText(m), "{ … 2 keys }")
	assert.Contains(t, viewerText(m), "[ … 1 item ]")
}

func TestViewerFoldOnPlainText(t *testing.T) {
	m := viewerTestModel(t)
	m = pressKeys(t, m, "z")
	assert.Contains(t, viewerText(m), "Nothing to fold")
	m = pressKeys(t, m, "Zjk")
	assert.Nil(t, m.viewer.folds)

	top := jsonViewerTestModel(t, foldBody)
	top, cmd := typeViewerFilter(t, top, ".user, 1")
	top = deliverViewerFilterResults(t, top, cmd)
	top, _ = sendKey(t, top, tea.KeyMsg{Type: tea.KeyEnter})
	top = pressKeys(t, top, "z"+strings.Repeat("j", 20)+"z")
	assert.Contains(t, viewerText(top), "Nothing to fold on this line")
}

func TestViewerClickFolds(t *testing.T) {
	m := jsonViewerTestModel(t, foldBody)
	click := func(y int) {
		m, _ = sendMsg(t, m, tea.MouseMsg{
			X: 3, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft,
		})
	}
	click(3)
	assert.NotRegexp(t, `… \d`, viewerText(m), "the first click selects the line")
	click(3)
	assert.Contains(t, viewerText(m), `"user": { … 2 keys }`)
	click(25) // below the text
	assert.Contains(t, viewerText(m), `"user": { … 2 keys }`)

	m = pressKeys(t, m, "f")
	click(3)
	assert.Contains(t, viewerText(m), `"user": { … 2 keys }`, "find keeps the mouse out")
}

// History stores only a prefix of a large body, which cannot be folded. The
// viewer swaps in the full body that the live response still holds.
func TestViewerLoadsFullBodyOfTruncatedRun(t *testing.T) {
	m := saveModel(t, &exec.ExecuteResult{Body: []byte(foldBody), ExecutionID: "run"})
	m.response.executions = []*domain.Execution{{
		ID: "run", ResponseBody: foldBody[:20], ResponseBodyTruncated: true,
		ResponseSize: int64(len(foldBody)),
	}}

	m, cmd := sendKey(t, m, runeKey('Z'))
	require.NotNil(t, cmd)
	assert.Contains(t, viewerText(m), "Loading the full body")
	closed := m.closeViewer()
	msg := cmd()
	m, _ = sendMsg(t, m, msg)
	assert.Contains(t, viewerText(m), `"user": { … 2 keys }`)
	assert.NotContains(t, viewerText(m), "history stored")
	assert.Equal(t, foldBody, m.viewer.copyText)

	closed, _ = sendMsg(t, closed, msg)
	assert.Equal(t, normalMode, closed.mode, "a late body must not reopen the viewer")

	// A filter typed before the body arrived runs again on the full body.
	m = m.closeViewer()
	m, cmd = sendKey(t, m, runeKey('z'))
	require.NotNil(t, cmd)
	m, _ = typeViewerFilter(t, m, ".zeta")
	m, rerun := sendMsg(t, m, cmd())
	require.NotNil(t, rerun)
	m, _ = sendMsg(t, m, rerun())
	assert.JSONEq(t, "[1]", m.viewer.copyText)
	assert.Empty(t, m.viewer.filter.err)
}

func TestFoldKeyWithoutResponse(t *testing.T) {
	m := saveModel(t, nil)
	m = pressKeys(t, m, "z")
	assert.Equal(t, normalMode, m.mode)
	assert.Contains(t, m.statusErr, "no response body")
}
