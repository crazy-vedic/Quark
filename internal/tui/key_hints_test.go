package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

// hintModel is a model with one collection and one stored, sendable request,
// focused on the request pane.
func hintModel(width, height int) Model {
	cfg := config.Default("")
	req := &domain.Request{
		ID: "r1", Name: "Get", CollectionID: "c1", Method: "GET",
		URL: "https://example.test", Headers: `{"A":["1"],"B":["2"]}`,
	}
	m := New(Deps{Config: cfg, GOOS: "linux"})
	m.width, m.height = width, height
	m.sidebar.collections = []*domain.Collection{{ID: "c1", Name: "API"}}
	m.activeRequest = req
	m.editor.url.SetValue(req.URL)
	m.focus = requestPane
	return m
}

func labels(items []hintItem) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Label
	}
	return out
}

func TestRankHints_Order(t *testing.T) {
	items := []hintItem{
		{Label: "late", Actions: []string{"late"}, Rank: 1},
		{Label: "first", Actions: []string{"first"}},
		{Label: "second", Actions: []string{"second"}},
		{Label: "pair", Actions: []string{"up", "down"}},
		{Label: "save", Actions: []string{"save"}, Required: true},
		{Label: "cancel", Actions: []string{"cancel"}, Required: true},
	}
	assert.Equal(t,
		[]string{"save", "cancel", "first", "second", "pair", "late"},
		labels(rankHints(items, nil)),
		"without counts the listed order and Rank decide")
	assert.Equal(t,
		[]string{"save", "cancel", "pair", "late", "second", "first"},
		labels(rankHints(items, map[string]int{
			"cancel": 99, "up": 2, "down": 2, "late": 3, "second": 1,
		})),
		"use counts beat Rank, a hint adds up its actions, and required hints stay put")
	assert.Equal(t, "late", items[0].Label, "the input is not reordered")
}

func TestFitHints_DropsWholeHints(t *testing.T) {
	m := hintModel(120, 40)
	items := []hintItem{
		{Label: "help", Actions: []string{"help"}, Required: true},
		{Label: "very long label here", Actions: []string{"search"}},
		{Label: "quit", Actions: []string{"quit"}},
	}
	all := "[?] help  [/] very long label here  [q] quit"
	whole := map[string]bool{}
	for _, item := range items {
		whole[m.renderHint(item)] = true
	}
	for width := len(all) + 5; width >= len("[?] help"); width-- {
		got := m.fitHints(items, width, false)
		require.LessOrEqual(t, lipgloss.Width(got), width)
		for _, hint := range strings.Split(got, "  ") {
			require.True(t, whole[hint], "width %d cut a hint: %q", width, got)
		}
		require.True(t, strings.HasPrefix(got, "[?] help"), "width %d: %q", width, got)
	}
	assert.Equal(t, all, m.fitHints(items, len(all), false))
	assert.Equal(t, "[?] help  [q] quit", m.fitHints(items, 20, false),
		"a shorter hint fills the space the long one could not use")
}

func TestFitHints_ShortensRequiredHints(t *testing.T) {
	m := hintModel(120, 40)
	items := []hintItem{
		{
			Label:    "save",
			Keys:     []string{keybindings.KeyEnter},
			Actions:  []string{"save"},
			Required: true,
		},
		{Label: "cancel", Keys: []string{"esc"}, Actions: []string{"cancel"}, Required: true},
		{Label: "add", Keys: []string{"a"}, Actions: []string{"add"}},
	}
	for _, tt := range []struct {
		width int
		wrap  bool
		want  string
	}{
		{36, false, "[Enter] save  [Esc] cancel  [a] add"},
		{26, false, "[Enter] save  [Esc] cancel"},
		{25, false, "Enter save  Esc cancel"},
		{21, false, "Enter save Esc cancel"},
		{17, false, "↵ save Esc cancel"},
		{16, false, "↵ Esc"},
		{4, false, "↵"},
		{0, false, ""},
		{12, true, "↵ save\nEsc cancel"},
		{0, true, ""},
	} {
		assert.Equal(t, tt.want, m.fitHints(items, tt.width, tt.wrap), "width %d", tt.width)
	}
}

func TestFitHints_SkipsUnboundActions(t *testing.T) {
	m := hintModel(120, 40)
	m.cfg.Keybindings.Search = ""
	assert.Equal(t, "[q] quit", m.fitHints([]hintItem{
		{Label: "search", Actions: []string{"search"}},
		{Label: "quit", Actions: []string{"quit"}},
	}, 80, false))
}

func TestHintKeyLabels_FollowPlatform(t *testing.T) {
	send := hintItem{Label: "send", Actions: []string{"send_request"}, IncludeAliases: true}
	m := hintModel(120, 40)
	assert.Equal(t, "[s/Alt+Enter] send", m.renderHint(send))
	m.goos = "darwin"
	assert.Equal(t, "[s/⌘+Enter] send", m.renderHint(send))
}

func TestPaneHints_FollowFocus(t *testing.T) {
	m := hintModel(120, 40)
	assert.Contains(t, m.requestPaneHints(100), "[s/Alt+Enter] send")
	assert.Equal(t, "[3] focus", m.paneHints(responsePane, 100))

	m.focus = sidebarPane
	assert.Equal(t, "[2] focus", m.requestPaneHints(100),
		"request keys do nothing while the sidebar has focus")
	assert.Contains(t, m.statusHints(100), "[a] new req")

	m.focus = responsePane
	assert.NotContains(t, m.statusHints(100), "new req")
}

func TestHintContext_FollowsModalAndEditorState(t *testing.T) {
	m := hintModel(120, 40)
	assert.Equal(t, "request", m.hintContext())

	m = m.beginHeadersEdit()
	assert.Equal(t, "headers", m.hintContext())
	m, _ = m.beginHeaderPairEdit(m.pairs.items[0])
	assert.Equal(t, "headers.edit", m.hintContext())
	m = m.cancelActiveFieldEdit()
	assert.Equal(t, "cookies", m.beginCookiesEdit().hintContext())
	assert.Equal(t, "extract", m.beginExtractEdit().hintContext())
	assert.Equal(t, "extract.edit", m.beginExtractEdit().beginExtractRuleEdit(true).hintContext())
	assert.Equal(t, "assert.edit", m.beginAssertEdit().beginAssertRowEdit(true).hintContext())

	m = m.WithMode(helpMode)
	assert.Equal(t, "help", m.hintContext())
	m.help.edit = helpRecording
	assert.Equal(t, "help.record", m.hintContext())
	m.help.edit = helpConfirmResetAll
	assert.Equal(t, "help.confirm", m.hintContext())
	m.help.edit = helpError
	assert.Equal(t, "help.error", m.hintContext())
	m.help = helpState{searching: true}
	assert.Equal(t, "help.search", m.hintContext())

	m = m.WithMode(viewerMode)
	m.viewer.findOpen = true
	assert.Equal(t, "viewer.find", m.hintContext())
	m.viewer.filter.open = true
	assert.Equal(t, "viewer.filter", m.hintContext())

	m = m.WithMode(postmanImportMode)
	m.postman.busy = true
	assert.Empty(t, m.modalHints(80), "no key works while the import runs")

	assert.Empty(t, m.WithMode(jumpMode).hintContext())
	assert.Empty(t, m.WithMode(modeID(999)).hintContext(),
		"an unregistered modal must not count keys for the pane under it")
}

func TestRequestPane_KeepsSaveAndCancelAtEverySize(t *testing.T) {
	editors := map[string]func(Model) Model{
		"url":     func(m Model) Model { m, _ = m.beginURLEdit(); return m },
		"method":  func(m Model) Model { m, _ = m.beginMethodEdit(); return m },
		"body":    Model.beginBodyEdit,
		"headers": Model.beginHeadersEdit,
		"params":  Model.beginParamsEdit,
		"path":    Model.beginPathEdit,
		"auth":    Model.beginAuthEdit,
		"options": Model.beginOptionsEdit,
		"extract": Model.beginExtractEdit,
		"assert":  Model.beginAssertEdit,
		"script":  Model.beginScriptEdit,
	}
	sizes := [][2]int{{160, 50}, {100, 30}, {80, 20}, {60, 24}, {50, 15}, {40, 12}, {24, 8}}
	for name, open := range editors {
		for _, size := range sizes {
			m := open(hintModel(size[0], size[1]))
			require.NotEqual(t, noneField, m.editor.field, name)
			view := stripANSI(m.View())
			assert.Contains(t, view, "save", "%s at %v:\n%s", name, size, view)
			assert.Contains(t, view, "cancel", "%s at %v:\n%s", name, size, view)
			assert.LessOrEqual(t, lipgloss.Width(view), size[0], "%s at %v", name, size)
			assert.LessOrEqual(t, lipgloss.Height(view), size[1], "%s at %v", name, size)
		}
	}
}

func TestStatusBar_KeepsHelpAtEverySize(t *testing.T) {
	for _, pane := range []paneID{sidebarPane, requestPane, responsePane} {
		for width := MinTerminalWidth; width <= 160; width += 7 {
			m := hintModel(width, 30)
			m.focus = pane
			for _, msg := range []string{"", strings.Repeat("long message ", 20)} {
				m.statusErr = msg
				bar := stripANSI(m.viewStatusBar(""))
				assert.Contains(t, bar, "?", "pane %d width %d: %q", pane, width, bar)
				assert.LessOrEqual(t, lipgloss.Width(bar), width)
				if msg != "" {
					assert.Contains(t, bar, "✗ long")
				}
			}
		}
	}
}

func TestStatusBar_LoadingOffersCancel(t *testing.T) {
	m := hintModel(120, 40)
	m.focus = sidebarPane
	m.loading = true
	assert.Contains(t, m.statusHints(120), "[Esc] cancel")
	m.focus = requestPane
	assert.NotContains(t, m.requestPaneHints(100), "send", "a request is already running")
}

func TestViewerFooter_StaysOnOneRow(t *testing.T) {
	const height = 12
	for name, open := range map[string]func(*Model){
		"long filter": func(m *Model) {
			m.viewer.filter.open = true
			m.viewer.filter.input.SetValue(".items[] | select(.enabled == true) | .owner.address.city")
		},
		"short filter": func(m *Model) {
			m.viewer.filter.open = true
			m.viewer.filter.input.SetValue(".a")
		},
		"filter error": func(m *Model) {
			m.viewer.filter.open = true
			m.viewer.filter.input.SetValue(".a[")
			m.viewer.filter.err = "unexpected end of input in the expression"
		},
	} {
		for width := MinTerminalWidth; width <= 140; width++ {
			m := hintModel(width, height).WithMode(viewerMode)
			open(&m)
			lines := strings.Split(stripANSI(m.View()), "\n")
			require.Len(t, lines, height, "%s at width %d", name, width)
			footer := lines[height-1]
			require.LessOrEqual(t, lipgloss.Width(footer), width, "%s at width %d", name, width)
			require.Contains(t, footer, "jq: ", "%s at width %d", name, width)
			require.Regexp(t, `Enter|↵`, footer, "%s at width %d", name, width)
			require.Contains(t, footer, "Esc", "%s at width %d", name, width)
			require.NotContains(t, strings.Join(lines[:height-1], "\n"), "jq: ",
				"%s at width %d: the footer takes a body row", name, width)
		}
	}
}

// A notice leads the footer, cut to one row, and still leaves the close key.
func TestViewerFooter_ShowsNoticeOnOneRow(t *testing.T) {
	const height = 12
	for width := MinTerminalWidth; width <= 140; width++ {
		m := hintModel(width, height).openViewer("text", "text")
		m = m.notify("error", "Save failed: "+strings.Repeat("a long path/", 20)+"\nsecond line")
		lines := strings.Split(stripANSI(m.View()), "\n")
		require.Len(t, lines, height, "width %d", width)
		require.LessOrEqual(t, lipgloss.Width(lines[height-1]), width)
		require.Contains(t, lines[height-1], "Save fail", "width %d", width)
		require.Contains(t, lines[height-1], "Esc", "width %d", width)
	}
	m := hintModel(120, height).openViewer("text", "text")
	m.viewer.filter.open = true
	m = m.notify("success", "Saved 4 bytes to x")
	assert.Contains(t, m.View(), "Saved 4 bytes to x  jq: ")
	m, _ = sendKey(t, m, runeKey('.'))
	assert.NotContains(t, m.View(), "Saved 4 bytes", "the next key clears the notice")
}

// These views reserve one row for their hints, so long remapped keys must not
// make them taller.
func TestFixedHeightModals_KeepHintsOnOneRow(t *testing.T) {
	rows := func(m Model, key string) int {
		n := 0
		for _, line := range strings.Split(stripANSI(m.View()), "\n") {
			if strings.Contains(line, key) {
				n++
			}
		}
		return n
	}
	for name, open := range map[string]func(Model) Model{
		"search": func(m Model) Model {
			m = m.WithMode(searchMode)
			m.search.input.SetValue(">")
			m.search.commands = []commandPaletteItem{{Title: "x"}}
			return m
		},
		"env": func(m Model) Model {
			m = m.WithMode(envMode)
			m.envEditor.active, m.envEditor.editing = true, true
			return m
		},
		"import":              func(m Model) Model { return m.WithMode(importMode) },
		"collection settings": Model.openCollectionSettings,
		"help":                func(m Model) Model { return m.WithMode(helpMode) },
	} {
		for _, width := range []int{MinTerminalWidth, 30, 40, 60} {
			m := hintModel(width, 40)
			// Every confirming key is ctrl+k and every closing key is f12.
			kb := &m.cfg.Keybindings
			kb.SearchSelect, kb.EnvEditConfirm, kb.ImportParse = "ctrl+k", "ctrl+k", "ctrl+k"
			kb.SearchCancel, kb.EnvCancel, kb.ImportCancel, kb.HelpClose = "f12", "f12", "f12", "f12"
			m = open(m)
			hint := stripANSI(m.modalHintRow(width))
			require.NotContains(t, hint, "\n", name)
			last := "F12"
			if name == "collection settings" {
				last = "Esc"
			}
			require.Contains(t, hint, last, "%s at width %d", name, width)
			require.Equal(t, 1, rows(m, last), "%s at width %d:\n%s", name, width, m.View())
			if name != "help" && name != "collection settings" {
				for _, line := range strings.Split(stripANSI(m.View()), "\n") {
					if strings.Contains(line, last) {
						require.Regexp(t, `Ctrl\+K|\^K`, line, "%s at width %d", name, width)
					}
				}
			}
		}
	}
}
