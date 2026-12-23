package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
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
	for mode := searchMode; mode <= collectionSettingsMode; mode++ {
		if mode == jumpMode {
			continue // its keys are the labels on screen
		}
		assert.Contains(t, hintSets, modeHintContexts[mode], "mode %d", mode)
	}
	for field := urlField; field <= optionsField; field++ {
		assert.Contains(t, hintSets, fieldHintContexts[field], "field %d", field)
	}
	assert.Contains(t, hintSets, ctxCookies)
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
		"[Enter] save  [Esc] cancel  [a] add  [e] edit  [d] delete  [k/j] move",
		edit.requestPaneHints(wide))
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
