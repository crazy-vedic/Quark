package tui

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/domain"
)

// A header switched off in the header editor cannot stay in Request.Headers,
// which is what gets sent. It is kept in Request.Params instead
// (RequestParams.DisabledHeaders) and shown in its sorted place among the
// headers that are sent.

// headerEditorPairs returns the rows of the header editor: the stored headers
// and the disabled ones, sorted by name.
func headerEditorPairs(headers string, disabled []domain.DisabledHeader) []headerPair {
	pairs := parseHeadersJSON(headers)
	for _, h := range disabled {
		pairs = append(pairs, headerPair{Key: h.Key, Value: h.Value, Disabled: true})
	}
	// Stable, so rows with the same name keep sent headers first.
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].Key < pairs[j].Key })
	return pairs
}

// splitHeaderPairs turns editor rows back into Request.Headers JSON and the
// disabled headers. Rows without a name are dropped. Both sides use canonical
// names, so a header keeps its name and place when it is switched on again.
func splitHeaderPairs(pairs []headerPair) (string, []domain.DisabledHeader, error) {
	enabled := make(http.Header, len(pairs))
	var disabled []domain.DisabledHeader
	for _, p := range pairs {
		switch {
		case p.Key == "":
		case p.Disabled:
			disabled = append(disabled, domain.DisabledHeader{
				Key: http.CanonicalHeaderKey(p.Key), Value: p.Value,
			})
		default:
			enabled.Add(p.Key, p.Value)
		}
	}
	encoded, err := json.Marshal(enabled)
	if err != nil {
		return "", nil, err
	}
	return string(encoded), disabled, nil
}

// headerToggleActive reports whether the pair editor is showing request
// headers. Cookies and form fields share its keys but have nowhere to keep a
// disabled row, so they cannot be toggled.
func (m Model) headerToggleActive() bool {
	return m.editor.field == headersField && !m.pairs.cookies
}

// toggleHeaderPair switches the selected header on or off.
func (m Model) toggleHeaderPair() Model {
	if m.headerToggleActive() {
		m.pairs = m.pairs.toggleSelected()
	}
	return m
}

// viewTogglePair renders one row of a list whose rows can be switched off.
func (m Model) viewTogglePair(p headerPair, selected bool, separator string, w int) string {
	cursor := "  "
	if selected {
		cursor = "▸ "
	}
	check := "[x] "
	if p.Disabled {
		check = "[ ] "
	}
	style := lipgloss.NewStyle()
	switch {
	case p.Disabled:
		style = m.styles.mutedStyle
	case !selected:
		style = style.Foreground(m.styles.info)
	}
	return style.Bold(selected).Render(truncate(cursor+check+p.Key+separator+p.Value, w-4))
}

// viewTogglePairHints renders the key hints below such a list.
func (m Model) viewTogglePairHints(w int) string {
	return m.styles.mutedStyle.Render(truncate(m.renderHints([]hintItem{
		{Label: "toggle", Actions: []string{"param_toggle"}},
		{Label: "add", Actions: []string{actionHeaderAdd}},
		{Label: "edit", Actions: []string{"header_edit"}},
		{Label: "delete", Actions: []string{"header_delete"}},
		{Label: "save", Actions: []string{"header_save"}},
	}), w-4))
}

// headerListActive reports whether the request pane shows the header list, as
// opposed to one header being edited or the "no headers" text.
func (m Model) headerListActive() bool {
	return m.headerToggleActive() && !m.pairs.editing && len(m.pairs.items) > 0
}

// headerListStart returns the first header shown when the list has rows lines,
// so that the selected header is always visible. Other pair lists start at 0.
func (m Model) headerListStart(rows int) int {
	if !m.headerListActive() {
		return 0
	}
	return max(0, m.pairs.cursor-max(1, rows)+1)
}

// viewHeaderList renders the request's headers in at most maxRows lines,
// disabled ones dimmed. The key hints are left out when there is no room.
func (m Model) viewHeaderList(maxRows, width int) string {
	if maxRows < 1 {
		return ""
	}
	start := m.headerListStart(maxRows)
	end := min(len(m.pairs.items), start+maxRows)
	lines := make([]string, 0, maxRows)
	for i := start; i < end; i++ {
		row := m.viewTogglePair(m.pairs.items[i], i == m.pairs.cursor, ": ", width+2)
		lines = append(lines, row)
	}
	if len(lines) < maxRows {
		lines = append(lines, m.viewTogglePairHints(width+2))
	}
	return strings.Join(lines, "\n")
}
