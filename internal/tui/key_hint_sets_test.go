package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

// Every context must have hints, and every hint must name a real, bound action
// unless its keys are fixed. This catches a typo when a context is added.
func TestHintSets_AreComplete(t *testing.T) {
	known := map[string]bool{}
	for _, entry := range keybindings.ListEntries(keybindings.DefaultKeybindings()) {
		known[entry.Action] = entry.Key != ""
	}
	for name, items := range hintSets {
		assert.NotEmpty(t, items, name)
		for _, item := range items {
			require.NotEmpty(t, item.Actions, "%s: %q needs a name to count", name, item.Label)
			if item.Keys != nil || item.TextKeys != nil {
				continue
			}
			for _, action := range item.Actions {
				assert.True(t, known[action], "%s: %q is not a bound action", name, action)
			}
		}
	}
	for i, name := range enumNames(t, "modeID") {
		if mode := modeID(i); mode != normalMode && mode != jumpMode { // jump keys are on screen
			assert.Contains(t, hintSets, modeHintContexts[mode], "register %s", name)
		}
	}
	for i, name := range enumNames(t, "requestField") {
		if field := requestField(i); field != noneField {
			assert.Contains(t, hintSets, fieldHintContexts[field], "register %s", name)
		}
	}
	assert.Contains(t, hintSets, ctxCookies)
}

// enumNames reads the constants of an iota enum from model.go, indexed by
// value, so that a constant added later is checked without touching the test.
func enumNames(t *testing.T, typeName string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "model.go", nil, parser.SkipObjectResolution)
	require.NoError(t, err)
	for _, decl := range file.Decls {
		group, ok := decl.(*ast.GenDecl)
		if !ok || group.Tok != token.CONST {
			continue
		}
		first, ok := group.Specs[0].(*ast.ValueSpec)
		require.True(t, ok)
		if ident, ok := first.Type.(*ast.Ident); !ok || ident.Name != typeName {
			continue
		}
		var names []string
		for _, spec := range group.Specs {
			value, ok := spec.(*ast.ValueSpec)
			require.True(t, ok)
			names = append(names, value.Names[0].Name)
		}
		return names
	}
	require.Failf(t, "enum not found", "no const block of type %s in model.go", typeName)
	return nil
}

func TestHintSets_HideUnavailableActions(t *testing.T) {
	const wide = 1000

	empty := New(Deps{Config: config.Default(""), GOOS: "linux"})
	empty.focus = requestPane
	hints := empty.requestPaneHints(wide)
	assert.Contains(t, hints, "[u] url")
	for _, label := range []string{"send", "body", "headers", "cycle env", "delete", "schedule"} {
		assert.NotContains(t, hints, "] "+label, "nothing is selected")
	}
	empty.focus = sidebarPane
	hints = empty.statusHints(wide)
	assert.Contains(t, hints, "[A] new col")
	for _, label := range []string{"nav", "new req", "tree", "rename", "delete", "settings"} {
		assert.NotContains(t, hints, "] "+label, "there are no collections")
	}

	m := hintModel(120, 40)
	assert.NotContains(t, m.requestPaneHints(wide), "] path")
	m.editor.url.SetValue("https://example.test/users/:id")
	assert.Contains(t, m.requestPaneHints(wide), "[P] path")
	assert.Contains(t, m.requestPaneHints(wide), "[S] schedule")
	m.activeRequest.Disabled = true
	assert.NotContains(t, m.requestPaneHints(wide), "send")
	assert.NotContains(t, m.requestPaneHints(wide), "schedule")

	m.focus = responsePane
	assert.NotContains(t, m.paneHints(responsePane, wide), "history")
	m.response.executions = []*domain.Execution{{ID: "1"}, {ID: "2"}}
	hints = m.paneHints(responsePane, wide)
	assert.Contains(t, hints, "[k/j] history")
	assert.NotContains(t, hints, "compare")
	m.response.marks = []string{"1", "2"}
	assert.Equal(t, "[D] compare", m.paneHints(responsePane, 14),
		"two marked runs make comparing the next step")
}

func TestHintSets_EditorStates(t *testing.T) {
	const wide = 1000
	m := hintModel(120, 40)

	edit := m.beginHeadersEdit()
	assert.Equal(t,
		"[Enter] save  [Esc] cancel  [t] toggle  [a] add  [e] edit  [d] delete  [k/j] move",
		edit.requestPaneHints(wide))
	assert.Equal(t, 1, strings.Count(stripANSI(edit.View()), "] toggle"), "drawn once")
	cookies := m.beginCookiesEdit()
	cookies.pairs.items = []headerPair{{Key: "a"}}
	assert.Contains(t, cookies.requestPaneHints(wide), "[e] edit")
	assert.NotContains(t, cookies.requestPaneHints(wide), "toggle")
	form := m
	form.editor.field = bodyFormField
	form.pairs.items = cookies.pairs.items
	assert.Contains(t, form.requestPaneHints(wide), "[e] edit")
	assert.NotContains(t, form.requestPaneHints(wide), "toggle")
	edit.pairs.items = nil
	assert.Equal(t, "[Enter] save  [Esc] cancel  [a] add", edit.requestPaneHints(wide))
	assert.Equal(t, "Editing headers", edit.statusHints(wide),
		"typed keys must not be offered as global shortcuts")

	auth := m.beginAuthEdit()
	assert.Contains(t, auth.requestPaneHints(wide), "[←/→] change")

	options := m.beginOptionsEdit()
	assert.Contains(t, options.requestPaneHints(wide), "[e] edit")
	options.editor.options.cursor = 1 // redirects
	assert.Contains(t, options.requestPaneHints(wide), "[←/→] change")

	m.cfg.Keybindings.OptionsCancel = "x"
	assert.Contains(t, m.beginOptionsEdit().requestPaneHints(wide), "[x] cancel")
}

func TestHintSets_ModalStates(t *testing.T) {
	const wide = 1000
	m := hintModel(120, 40)

	certs := m.openClientCertModal()
	assert.Equal(t, "[Esc] close  [a] add", certs.modalHints(wide))
	certs.certs.items = []config.ClientCertificate{{Host: "a"}, {Host: "b"}}
	assert.Equal(t, "[Esc] close  [a] add  [e] edit  [d] delete  [k/j] move",
		certs.modalHints(wide))
	assert.Equal(t, "[Enter] save  [Esc] cancel  [Tab] next field  [Shift+Tab] previous field",
		certs.beginClientCertEdit(0).modalHints(wide))

	settings := m.openCollectionSettings()
	assert.Contains(t, settings.modalHints(wide), "[←/→] type")
	assert.NotContains(t, settings.modalHints(wide), "delete header")
	settings = settings.addCollectionSettingsHeader()
	assert.Equal(t, "[Enter] confirm  [Esc] cancel  [Tab] switch field", settings.modalHints(wide))
	settings.endCollectionHeaderEdit()
	assert.Contains(t, settings.modalHints(wide), "[d] delete header")

	search := m.WithMode(searchMode)
	assert.Equal(t, "[Esc] close", search.modalHints(wide))
	search.search.input.SetValue(">")
	search.search.commands = []commandPaletteItem{{Title: "x"}}
	assert.Contains(t, search.modalHints(wide), "[Enter] select")

	prompt := m.WithMode(collectionPromptMode)
	prompt.prompt.mode = promptDeleteTiny
	prompt.cfg.Keybindings.RequestDelete = "x"
	assert.Equal(t, "[x] continue  [Esc] cancel", prompt.modalHints(wide))
}

func TestHintSets_OpenAPIStates(t *testing.T) {
	const wide = 1000
	m := hintModel(120, 40)
	m.focus = sidebarPane
	assert.Contains(t, m.statusHints(wide), "[I] import Postman  [O] import OpenAPI")

	m = m.openOpenAPIImportModal()
	assert.Equal(t, "[Enter] import  [Esc] cancel", m.modalHints(wide))
	m.openAPI.busy = true
	assert.Empty(t, m.modalHints(wide), "no key works while the import runs")

	m.openAPI.busy, m.openAPI.done = false, true
	m.openAPI.result.SetContent("Imported 1 request")
	assert.Equal(t, "[Esc] close", m.modalHints(wide))
	m.openAPI.result.SetContent(strings.Repeat("- warning\n", 80))
	assert.Equal(t, "[Esc] close  [k/j] scroll", m.modalHints(wide))

	// Long remapped keys must not take a row from the text.
	m.cfg.Keybindings.ImportCancel = "ctrl+shift+pgdown"
	for width := MinTerminalWidth; width <= 120; width++ {
		for _, height := range []int{8, 12, 16, 30} {
			m.width, m.height = width, height
			view := stripANSI(m.View())
			require.LessOrEqual(t, lipgloss.Height(view), height, "%dx%d", width, height)
			require.LessOrEqual(t, lipgloss.Width(view), width, "%dx%d", width, height)
			layout := m.openAPIResultLayout()
			require.Equal(t, layout.rows, strings.Count(view, "- warning"), "%dx%d", width, height)
		}
	}
}

func TestHintSets_PaneSizesFollowLayoutAndFocus(t *testing.T) {
	const wide = 1000
	for name, tt := range map[string]struct {
		width, height int
		focus         paneID
		hasWidth      bool
		hasHeight     bool
	}{
		"wide sidebar":   {160, 40, sidebarPane, true, false},
		"wide request":   {160, 40, requestPane, true, true},
		"wide response":  {160, 40, responsePane, true, true},
		"stacked":        {60, 40, sidebarPane, false, true},
		"stacked main":   {60, 40, requestPane, false, true},
		"one pane shown": {30, 12, requestPane, false, false},
	} {
		m := hintModel(tt.width, tt.height)
		m.focus = tt.focus
		hints := m.statusHints(wide)
		assert.Equal(t, tt.hasWidth, strings.Contains(hints, "[</>] width"), "%s: %s", name, hints)
		assert.Equal(
			t,
			tt.hasHeight,
			strings.Contains(hints, "[-/+] height"),
			"%s: %s",
			name,
			hints,
		)
		assert.NotContains(t, hints, "reset sizes", name)

		m.panes.sizes.RequestShare = 0.5
		assert.Contains(t, m.statusHints(wide), "[=] reset sizes", name)
	}

	// Every offered size key must do something at every terminal size.
	for width := MinTerminalWidth; width <= 160; width += 4 {
		for height := 8; height <= 48; height += 4 {
			for _, pane := range []paneID{sidebarPane, requestPane, responsePane} {
				m := hintModel(width, height)
				m.focus = pane
				works := func(actions ...string) bool {
					for _, action := range actions {
						next, _, _ := m.handlePaneSizeAction(action)
						if next.currentLayout() != m.currentLayout() {
							return true
						}
					}
					return false
				}
				require.Equal(t,
					works(keybindings.ActionPaneWider, keybindings.ActionPaneNarrower),
					m.canResizeWidth(), "width at %dx%d pane %d", width, height, pane)
				require.Equal(t,
					works(keybindings.ActionPaneTaller, keybindings.ActionPaneShorter),
					m.canResizeHeight(), "height at %dx%d pane %d", width, height, pane)
			}
		}
	}
}

// The save, pager and fold keys of the response pane are offered only when
// they do something for the body shown.
func TestHintSets_ResponseBodyActions(t *testing.T) {
	const wide = 1000
	json := `{"a":[1]}`
	stored := func(ex domain.Execution) func(*Model) {
		ex.ID = "run"
		return func(m *Model) { m.response.executions = []*domain.Execution{&ex} }
	}
	live := func(r exec.ExecuteResult) func(*Model) {
		return func(m *Model) { m.response.result = &r }
	}
	for name, tt := range map[string]struct {
		set               func(*Model)
		save, pager, fold bool
	}{
		"no response":     {func(*Model) {}, false, false, false},
		"empty body":      {live(exec.ExecuteResult{Body: []byte{}}), false, false, false},
		"JSON":            {live(exec.ExecuteResult{Body: []byte(" " + json)}), true, true, true},
		"JSON array":      {live(exec.ExecuteResult{Body: []byte("[ -1 ]")}), true, true, true},
		"empty object":    {live(exec.ExecuteResult{Body: []byte("{ }")}), true, true, false},
		"text":            {live(exec.ExecuteResult{Body: []byte("[info] hello")}), true, true, false},
		"binary":          {live(exec.ExecuteResult{Body: []byte("\x89PNG\x00")}), true, false, false},
		"temp file":       {live(exec.ExecuteResult{TempPath: "/x"}), true, true, false},
		"history":         {stored(domain.Execution{ResponseBody: json}), true, true, true},
		"history empty":   {stored(domain.Execution{}), false, false, false},
		"history loading": {stored(domain.Execution{BodyOmitted: true}), false, false, false},
		"history cut":     {stored(domain.Execution{ResponseBody: json, ResponseBodyTruncated: true}), true, true, false},
		"cut but complete": {func(m *Model) {
			stored(domain.Execution{ResponseBody: json[:4], ResponseBodyTruncated: true})(m)
			live(exec.ExecuteResult{Body: []byte(json), ExecutionID: "run"})(m)
		}, true, true, true},
		"streaming": {func(m *Model) {
			live(exec.ExecuteResult{Body: []byte(json)})(m)
			m.response.streaming = true
		}, false, false, false},
	} {
		m := hintModel(120, 40)
		m.focus = responsePane
		tt.set(&m)
		hints := m.paneHints(responsePane, wide)
		assert.Equal(t, tt.save, strings.Contains(hints, "[w] save"), "%s: %s", name, hints)
		assert.Equal(t, tt.pager, strings.Contains(hints, "[o] pager"), "%s: %s", name, hints)
		assert.Equal(t, tt.fold, strings.Contains(hints, "[z] fold"), "%s: %s", name, hints)
	}
}

// bodyHintModel shows a response with body and has the default keys.
func bodyHintModel(body string) Model {
	m := hintModel(100, 30).WithResponse(&exec.ExecuteResult{Body: []byte(body)})
	m.focus = responsePane
	return m
}

func TestHintSets_ViewerBodyActions(t *testing.T) {
	const wide = 1000
	m := bodyHintModel(foldBody).openViewerForResponse()
	hints := m.modalHints(wide)
	for _, want := range []string{
		"[w] save", "[o] pager", "[z] fold  ", "[Z] fold all", "[k/j] fold line",
	} {
		assert.Contains(t, hints, want)
	}
	assert.False(t, m.viewer.foldsBuilt, "drawing hints must not build the fold state")

	m.cfg.Keybindings.ResponseSave = "ctrl+s"
	m.editKeys = nil // built from the config once, at startup
	assert.Contains(t, m.modalHints(wide), "[Ctrl+S] save", "remapped keys are shown")

	m.viewer.filter.active = true
	m.viewer.setBody("1\n2", "1\n2", 100)
	assert.NotContains(t, m.modalHints(wide), "fold")
	m.viewer.setBody("1\n{\n  \"a\": 1\n}", "", 100)
	assert.Contains(t, m.modalHints(wide), "[z] fold")

	other := hintModel(120, 40).openViewer("a request", "a request")
	hints = other.modalHints(wide)
	assert.NotContains(t, hints, "save")
	assert.NotContains(t, hints, "fold")
	assert.Contains(t, hints, "[o] pager")

	// The guess is corrected once the fold state is built.
	odd := hintModel(120, 40).openViewer("{\n  not json\n}", "")
	assert.Contains(t, odd.modalHints(wide), "[z] fold")
	odd = odd.toggleFold()
	assert.NotContains(t, odd.modalHints(wide), "[z] fold")
}

func TestHintSets_SaveBodyStates(t *testing.T) {
	const wide = 1000
	m, _ := bodyHintModel("x").openSaveBody()
	assert.Equal(t, "save_body", m.hintContext())
	assert.Equal(t, "[Enter] save  [Esc] cancel", m.modalHints(wide))
	m.saving.overwrite = "/x"
	assert.Equal(t, "save_body.overwrite", m.hintContext())
	assert.Equal(t, "[w] overwrite  [Esc] change path", m.modalHints(wide))
	assert.Contains(t, stripANSI(m.View()), "[w] overwrite  [Esc] change path")
}
