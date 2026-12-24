package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

// Contextual key hints. A hint context names what has the keyboard: a pane, an
// open modal or an open field editor, plus an optional sub-state after a dot
// ("env" lists variables, "env.edit" edits one). hintSets in
// key_hint_sets.go lists the hints of each context.
//
// The hints of a context are ranked: Required ones first (save, cancel), then
// by how often the user ran them there, then by Rank and listed order. As many
// whole hints as fit are shown.

// hintItem is one key hint.
type hintItem struct {
	Label          string
	Actions        []string // keybinding actions; the first is the name counted for Keys and TextKeys
	IncludeAliases bool
	// Keys are fixed keys, for actions that cannot be rebound.
	Keys []string
	// TextKeys reads the keys from the text-editing keymap, for its actions.
	TextKeys func(textedit.Keymap) textedit.Binding
	// Required hints come first and are kept when space is short.
	Required bool
	// Rank moves a hint behind those with a lower Rank and the same use count.
	Rank int
	// When reports whether the action can be used now. Nil means always.
	When func(Model) bool
}

// hintContext returns the context that receives the next key, or "" when it
// has no hints.
func (m Model) hintContext() string {
	base := m.hintOverlay()
	if base == "" {
		if m.mode == normalMode && m.editor.field == noneField {
			return paneHintContexts[m.focus]
		}
		return "" // a modal or editor that is not registered
	}
	if state := m.hintSubState(); state != "" {
		return base + "." + state
	}
	return base
}

// hintOverlay returns the context of the open modal or field editor without
// its sub-state, or "" when a pane has the keyboard.
func (m Model) hintOverlay() string {
	if m.mode != normalMode {
		return modeHintContexts[m.mode]
	}
	if m.editor.field == headersField && m.pairs.cookies {
		return ctxCookies
	}
	return fieldHintContexts[m.editor.field]
}

// hintSubState names the state of the open modal or editor that changes which
// keys it takes, or "".
func (m Model) hintSubState() string {
	const edit = "edit"
	editing := false
	switch m.mode {
	case helpMode:
		switch {
		case m.help.searching:
			return hintSearch
		case m.help.edit == helpRecording:
			return "record"
		case m.help.edit == helpConfirmResetAll:
			return "confirm"
		case m.help.edit == helpError:
			return "error"
		}
	case viewerMode:
		switch {
		case m.viewer.filter.open:
			return "filter"
		case m.viewer.findOpen:
			return "find"
		}
	case saveBodyMode:
		if m.saving.overwrite != "" {
			return "overwrite"
		}
	case importMode:
		if m.curlImport.preview != nil {
			return "preview"
		}
	case postmanImportMode:
		if m.postman.busy {
			return "busy"
		}
	case openAPIImportMode:
		switch {
		case m.openAPI.busy:
			return "busy"
		case m.openAPI.done:
			return "result"
		}
	case collectionPromptMode:
		if m.prompt.mode == promptDeleteTiny {
			return deleteToken
		}
	case envMode:
		editing = m.envEditor.editing
	case clientCertMode:
		editing = m.certs.editing
	case collectionSettingsMode:
		editing = m.collSettings.editing
	case normalMode:
		switch m.editor.field {
		case headersField, paramsField, pathField, bodyFormField:
			editing = m.pairs.editing
		case authField:
			editing = m.editor.auth.editing
		case optionsField:
			editing = m.editor.options.editing
		case extractField:
			editing = m.editor.extract.editing
		case assertField:
			editing = m.editor.assert.editing
		}
	}
	if editing {
		return edit
	}
	return ""
}

// hintCandidates returns the hints of a context that can be used now, in
// listed order. In a pane the global keys work too and win over pane keys.
func (m Model) hintCandidates(context string) []hintItem {
	var items []hintItem
	if slices.Contains(paneHintContexts[:], context) {
		items = m.availableHints(ctxGlobal)
	}
	return append(items, m.availableHints(context)...)
}

func (m Model) availableHints(set string) []hintItem {
	var items []hintItem
	for _, item := range hintSets[set] {
		if item.When == nil || item.When(m) {
			items = append(items, item)
		}
	}
	return items
}

// rankHints orders items: required, most used, lower Rank, listed order.
func rankHints(items []hintItem, counts map[string]int) []hintItem {
	uses := func(item hintItem) int {
		n := 0
		for _, action := range item.Actions {
			n += counts[action]
		}
		return n
	}
	ranked := slices.Clone(items)
	slices.SortStableFunc(ranked, func(a, b hintItem) int {
		switch {
		case a.Required && b.Required:
			return 0 // keep the listed order, so save stays before cancel
		case a.Required:
			return -1
		case b.Required:
			return 1
		}
		if d := uses(b) - uses(a); d != 0 {
			return d
		}
		return a.Rank - b.Rank
	})
	return ranked
}

// unboundedHintWidth is used before the terminal size is known.
const unboundedHintWidth = 1 << 16

// minHintWidth is less than any hint takes, so fitting stops below it.
const minHintWidth = 5

// fitHints renders ranked items in at most width columns. An optional hint
// that does not fit is left out whole. When even the required ones are too
// wide they lose their brackets, then use short key names, then lose their
// alternative keys, then go on separate lines (if wrap is set) or lose their labels.
func (m Model) fitHints(ranked []hintItem, width int, wrap bool) string {
	if width <= 0 {
		return ""
	}
	n := 0
	for n < len(ranked) && ranked[n].Required {
		n++
	}
	required, optional := ranked[:n], ranked[n:]

	line := m.renderHints(required)
	if lipgloss.Width(line) > width {
		return m.fitRequiredHints(required, width, wrap)
	}
	for _, item := range optional {
		gap := ""
		if line != "" {
			gap = "  "
		}
		room := width - lipgloss.Width(line) - len(gap)
		if room < minHintWidth {
			break
		}
		if hint := m.renderHint(item); hint != "" && lipgloss.Width(hint) <= room {
			line += gap + hint
		}
	}
	return line
}

func (m Model) fitRequiredHints(items []hintItem, width int, wrap bool) string {
	var bare, first, keys []string // first and keys leave out alternative keys
	for _, item := range items {
		if labels := m.hintKeyLabels(item); len(labels) > 0 {
			bare = append(bare, strings.Join(labels, "/")+" "+item.Label)
			first = append(first, labels[0]+" "+item.Label)
			keys = append(keys, labels[0])
		}
	}
	shorten := strings.NewReplacer("Enter", "↵", "Ctrl+", "^").Replace
	candidates := []string{
		strings.Join(bare, "  "),
		strings.Join(bare, " "),
		shorten(strings.Join(bare, " ")),
		shorten(strings.Join(first, " ")),
	}
	if !wrap {
		candidates = append(candidates, shorten(strings.Join(keys, " ")))
	}
	for _, line := range candidates {
		if lipgloss.Width(line) <= width {
			return line
		}
	}
	if !wrap {
		for n := len(keys) - 1; n > 0; n-- {
			if line := shorten(strings.Join(keys[:n], " ")); lipgloss.Width(line) <= width {
				return line
			}
		}
		return ""
	}
	for i := range bare {
		bare[i] = truncate(shorten(first[i]), width)
	}
	return strings.Join(bare, "\n")
}

// hintItemKeys returns the unformatted keys of a hint.
func (m Model) hintItemKeys(item hintItem) []string {
	switch {
	case item.TextKeys != nil:
		return item.TextKeys(m.textKeys())
	case item.Keys != nil:
		return item.Keys
	}
	var keys []string
	for _, action := range item.Actions {
		aliases := item.IncludeAliases && len(item.Actions) == 1
		keys = append(keys, keybindings.HintKeys(m.cfg.Keybindings, action, aliases)...)
	}
	return keys
}

// hintKeyLabels returns the keys of a hint as shown on this platform.
func (m Model) hintKeyLabels(item hintItem) []string {
	keys := m.hintItemKeys(item)
	labels := make([]string, 0, len(keys))
	for _, key := range keys {
		labels = append(labels, keybindings.FormatKey(m.goos, key))
	}
	return dedupeHintKeys(labels)
}

// modalHints renders the hints of the open modal. width is the space inside
// its border and padding. In a narrow modal, required hints may take one line
// each, so a view with a fixed height uses modalHintRow.
func (m Model) modalHints(width int) string {
	return m.styles.mutedStyle.Render(m.overlayHints(width, true))
}

// modalHintRow is modalHints for a view that budgets exactly one row for its
// hints. When space is short it drops labels instead of adding lines.
func (m Model) modalHintRow(width int) string {
	return m.styles.mutedStyle.Render(m.overlayHints(width, false))
}

func (m Model) overlayHints(width int, wrap bool) string {
	context := m.hintContext()
	return m.fitHints(rankHints(m.hintCandidates(context), m.hints.counts(context)), width, wrap)
}

// paneHints renders the hint line of a pane. A pane without the keyboard only
// shows how to focus it, because its own keys do nothing yet.
func (m Model) paneHints(pane paneID, width int) string {
	if m.focus != pane {
		return m.fitHints([]hintItem{{
			Label: "focus", Actions: []string{paneFocusActions[pane]},
		}}, width, false)
	}
	context := paneHintContexts[pane]
	return m.fitHints(rankHints(m.availableHints(context), m.hints.counts(context)), width, false)
}

// requestPaneHints is the hint line of the request pane: the keys of the open
// field editor, or else those of the pane.
func (m Model) requestPaneHints(width int) string {
	if m.mode == normalMode && m.editor.field != noneField {
		return m.overlayHints(width, false)
	}
	return m.paneHints(requestPane, width)
}

// requestHintMinRows is the smallest inner height at which the request pane
// keeps a row for its hints. Below it the title and URL, or the open field
// editor, need the rows.
func (m Model) requestHintMinRows() int {
	if m.editor.field != noneField {
		return 7
	}
	return 5
}

// editorHintsInStatus reports whether the status bar shows the keys of the
// open field editor.
func (m Model) editorHintsInStatus() bool {
	return m.mode == normalMode && m.editor.field != noneField &&
		m.currentLayout().requestH < m.requestHintMinRows()
}

// statusHintReserve is the width a status message leaves for hints: enough for
// the help key, or for save and cancel.
func (m Model) statusHintReserve() int {
	if m.editorHintsInStatus() {
		return lipgloss.Width("Enter save Esc cancel")
	}
	return 1
}

// statusHints renders the left part of the status bar: the global keys, and
// the sidebar's keys while it has focus, since it has no hint line of its own.
// The global keys do not work while a field is edited, so it names the editor
// instead, or shows the editor's keys when the request pane has no room.
func (m Model) statusHints(width int) string {
	if overlay := m.hintOverlay(); m.mode == normalMode && overlay != "" {
		if m.editorHintsInStatus() {
			return m.overlayHints(width, false)
		}
		return truncate("Editing "+overlay, width)
	}
	context := paneHintContexts[m.focus]
	items := m.availableHints(ctxGlobal)
	if m.focus == sidebarPane {
		items = append(items, m.availableHints(context)...)
	}
	return m.fitHints(rankHints(items, m.hints.counts(context)), width, false)
}
