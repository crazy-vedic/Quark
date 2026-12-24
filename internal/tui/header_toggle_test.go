package tui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/tui"
)

var enterKey = tea.KeyMsg{Type: tea.KeyEnter}

func disabledHeadersOf(t *testing.T, req *domain.Request) []domain.DisabledHeader {
	t.Helper()
	params, err := domain.ParseRequestParams(req.Params)
	require.NoError(t, err)
	return params.DisabledHeaders
}

func TestHeaderToggle_OneValueOfRepeatedHeader(t *testing.T) {
	m, st := paramsEditorModel(t, &domain.Request{
		URL:     "https://api.test/",
		Headers: `{"Accept":"*/*","X-Tag":["one","two"]}`,
		Params:  `{"disabled_query":[{"key":"q","value":"1"}],"path_values":{"id":"7"}}`,
	})
	m = callUpdate(t, m, runeKey('h'))
	m = callUpdate(t, m, runeKey('j'))
	m = callUpdate(t, m, runeKey('t'))
	view := m.View()
	assert.Contains(t, view, "[x] Accept: */*")
	assert.Contains(t, view, "[ ] X-Tag: one")
	assert.Contains(t, view, "[x] X-Tag: two")

	m, cmd := callUpdateWithCmd(t, m, enterKey)
	require.NotNil(t, cmd)
	cmd()
	saved, err := st.GetRequest(context.Background(), m.ActiveRequest().ID)
	require.NoError(t, err)
	assert.JSONEq(t, `{"Accept":["*/*"],"X-Tag":["two"]}`, saved.Headers)
	params, err := domain.ParseRequestParams(saved.Params)
	require.NoError(t, err)
	assert.Equal(t, []domain.DisabledHeader{{Key: "X-Tag", Value: "one"}}, params.DisabledHeaders)
	require.Len(t, params.DisabledQuery, 1, "disabled query params are kept")
	assert.Equal(t, map[string]string{"id": "7"}, params.PathValues)

	// Reopening shows it among its name's rows; toggling sends it again.
	m = callUpdate(t, m, runeKey('h'))
	pairs := m.HeaderPairs()
	require.Len(t, pairs, 3)
	assert.Equal(t, "one", pairs[2].Value)
	assert.True(t, pairs[2].Disabled)
	m = callUpdate(t, m, runeKey('j'))
	m = callUpdate(t, m, runeKey('j'))
	m = callUpdate(t, m, runeKey('t'))
	m = callUpdate(t, m, enterKey)
	assert.JSONEq(t, `{"Accept":["*/*"],"X-Tag":["two","one"]}`, m.ActiveRequest().Headers)
	assert.Empty(t, disabledHeadersOf(t, m.ActiveRequest()))
}

func TestHeaderToggle_EditKeepsRowDisabledAndEscDiscards(t *testing.T) {
	const params = `{"disabled_headers":[{"key":"x-debug","value":"1"}]}`
	m, _ := paramsEditorModel(t, &domain.Request{URL: "https://api.test/", Params: params})
	m = callUpdate(t, m, runeKey('h'))
	m = callUpdate(t, m, runeKey('t'))
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.JSONEq(t, params, m.ActiveRequest().Params, "Esc drops the toggle")

	m = callUpdate(t, m, runeKey('h'))
	m = callUpdate(t, m, runeKey('e'))
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m = typeParamField(t, m, "2")
	m = callUpdate(t, m, enterKey)
	m = callUpdate(t, m, enterKey)
	assert.Equal(t, []domain.DisabledHeader{{Key: "X-Debug", Value: "12"}},
		disabledHeadersOf(t, m.ActiveRequest()))
	assert.Equal(t, "{}", m.ActiveRequest().Headers)

	// Deleting the row removes it for good.
	m = callUpdate(t, m, runeKey('h'))
	m = callUpdate(t, m, runeKey('d'))
	m = callUpdate(t, m, runeKey('t')) // nothing selected: no-op
	m = callUpdate(t, m, enterKey)
	assert.Equal(t, "{}", m.ActiveRequest().Params)
}

func TestHeaderToggle_RefusesUnreadableParams(t *testing.T) {
	m, _ := paramsEditorModel(t, &domain.Request{URL: "https://api.test/"})
	m.ActiveRequest().Params = "not json"
	refused := callUpdate(t, m, runeKey('h'))
	assert.Equal(t, tui.NoneField, refused.ActiveField())
	assert.Contains(t, refused.StatusErr(), "refusing to edit")

	// Params that go bad while the editor is open are not overwritten either.
	m.ActiveRequest().Params = ""
	m = callUpdate(t, m, runeKey('h'))
	m.ActiveRequest().Params = "not json"
	m = callUpdate(t, m, enterKey)
	assert.Contains(t, m.StatusErr(), "not saving over them")
	assert.Equal(t, "not json", m.ActiveRequest().Params)
}

// The other editors rewrite Params or headers; none may drop disabled headers,
// and rows that cannot be disabled ignore the toggle key.
func TestHeaderToggle_OtherEditorsKeepDisabledHeaders(t *testing.T) {
	const params = `{"disabled_headers":[{"key":"Authorization","value":"Bearer old"},{"key":"Cookie","value":"sid=off"}],"path_values":{"id":"7"}}`
	want := []domain.DisabledHeader{
		{Key: "Authorization", Value: "Bearer old"}, {Key: "Cookie", Value: "sid=off"},
	}
	for name, open := range map[string]rune{
		"query params": 'p', "path params": 'P', "cookies": 'K', "form body": 'b',
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := paramsEditorModel(t, &domain.Request{
				URL: "https://api.test/:id?a=1", Headers: `{"Cookie":["sid=on"]}`,
				Body: "f=1", BodyType: domain.BodyTypeFormURLEncoded, Params: params,
			})
			m = callUpdate(t, m, runeKey(open))
			require.NotEqual(t, tui.NoneField, m.ActiveField())
			require.Len(t, m.HeaderPairs(), 1)
			m = callUpdate(t, m, runeKey('t'))
			assert.Equal(t, open == 'p', m.HeaderPairs()[0].Disabled)
			assert.NotContains(t, m.View(), "sid=off")
			m = callUpdate(t, m, enterKey)
			require.Equal(t, tui.NoneField, m.ActiveField())
			assert.Equal(t, want, disabledHeadersOf(t, m.ActiveRequest()))
			assert.JSONEq(t, `{"Cookie":["sid=on"]}`, m.ActiveRequest().Headers)
			assert.Equal(t, "f=1", m.ActiveRequest().Body)
		})
	}

	t.Run("auth", func(t *testing.T) {
		m, _ := paramsEditorModel(t, &domain.Request{URL: "https://api.test/", Params: params})
		m = m.WithAuthFieldEdit("bearer", 1, "new")
		m = callUpdate(t, m, enterKey)
		m = callUpdate(t, m, enterKey)
		require.Equal(t, tui.NoneField, m.ActiveField())
		assert.Equal(t, "bearer", m.ActiveRequest().AuthType)
		assert.Equal(t, want, disabledHeadersOf(t, m.ActiveRequest()))
	})
}

// With more headers than lines, the list follows the cursor, and a click
// opens the header it points at.
func TestHeaderToggle_ListScrollsInSmallPanes(t *testing.T) {
	headers := map[string]string{}
	for i := range 30 {
		headers[fmt.Sprintf("X-%02d", i)] = "v"
	}
	encoded, err := json.Marshal(headers)
	require.NoError(t, err)
	for name, size := range map[string]tea.WindowSizeMsg{
		"wide": {Width: 120, Height: 40}, "narrow": {Width: 60, Height: 30}, "tiny": {Width: 40, Height: 16},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := paramsEditorModel(t, &domain.Request{
				URL: "https://api.test/", Headers: string(encoded),
			})
			m = callUpdate(t, m, size)
			m = callUpdate(t, m, runeKey('h'))
			for range 29 {
				m = callUpdate(t, m, runeKey('j'))
			}
			assert.NotContains(t, m.View(), "X-00: v")
			m = callUpdate(t, m, runeKey('t'))
			require.Contains(t, m.View(), "▸ [ ] X-29: v")
			if name == "tiny" {
				return // the mouse is covered by the other layouts
			}
			for y, line := range strings.Split(m.View(), "\n") {
				if before, _, ok := strings.Cut(line, "X-29: v"); ok {
					x := lipgloss.Width(before)
					m = callUpdate(t, m, tea.MouseMsg{
						X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft,
					})
					break
				}
			}
			require.True(t, m.HeaderEditing())
			assert.Equal(t, "X-29", m.HeaderKeyValue())
		})
	}
}

func TestHeaderToggle_DisabledRowIsDimmed(t *testing.T) {
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })

	m, _ := paramsEditorModel(t, &domain.Request{
		URL: "https://api.test/", Headers: `{"A-First":"1","X-Same":"on"}`,
		Params: `{"disabled_headers":[{"key":"X-Same","value":"off"}]}`,
	})
	m = callUpdate(t, m, runeKey('h'))
	// styleOf returns the escape sequence that starts the row holding text.
	styleOf := func(text string) string {
		for _, line := range strings.Split(m.View(), "\n") {
			if before, _, ok := strings.Cut(line, text); ok {
				return before[strings.LastIndex(before, "\x1b["):]
			}
		}
		require.Fail(t, "row not shown", text)
		return ""
	}
	on, off := styleOf("[x] X-Same: on"), styleOf("[ ] X-Same: off")
	hint := styleOf("toggle")
	color := func(style string) string {
		_, c, _ := strings.Cut(style, "38;2;")
		c, _, _ = strings.Cut(c, "m")
		return strings.Join(strings.Split(c, ";")[:3], ";")
	}
	assert.NotEqual(t, color(on), color(off))
	assert.Equal(t, color(hint), color(off), "disabled rows use the muted color")
}
