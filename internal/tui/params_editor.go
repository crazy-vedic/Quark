package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

// The query param editor reuses the header pair editor state (headerPairs,
// headerCursor, headerEditing and the key/value inputs). The URL stays the
// source of truth for enabled params: every change to the rows is written
// back to the URL field at once, and the editor is rebuilt from the URL each
// time it opens. Disabled params cannot live in the URL, so they are kept in
// Request.Params.

// actionHeaderAdd is the resolver action that adds a row in the pair editors.
const actionHeaderAdd = "header_add"

// pairEditorActive reports whether the pair editor (headers, query params,
// path params or form body fields) owns the request pane.
func (m Model) pairEditorActive() bool {
	return m.editor.field == headersField || m.editor.field == paramsField ||
		m.editor.field == pathField || m.editor.field == bodyFormField
}

func (m Model) beginParamsEdit() Model {
	if m.activeRequest == nil {
		return m.status("error", "Select a request first")
	}
	stored, err := domain.ParseRequestParams(m.activeRequest.Params)
	if err != nil {
		return m.status(
			"error",
			"This request's stored query params are not valid JSON; refusing to edit and overwrite them",
		)
	}
	m.editor.urlBefore = m.editor.url.Value()
	var pairs []headerPair
	for _, p := range domain.ParseURLQuery(m.editor.url.Value()) {
		pairs = append(pairs, headerPair{Key: p.Key, Value: p.Value, raw: p.Raw})
	}
	for _, p := range stored.DisabledQuery {
		pairs = append(pairs, headerPair{Key: p.Key, Value: p.Value, Disabled: true})
	}
	m.pairs = m.pairs.load(pairs)
	m.editor.field = paramsField
	return m.clearStatus()
}

func queryParamsFromPairs(pairs []headerPair) []domain.QueryParam {
	params := make([]domain.QueryParam, 0, len(pairs))
	for _, p := range pairs {
		params = append(params, domain.QueryParam{
			Key: p.Key, Value: p.Value, Disabled: p.Disabled, Raw: p.raw,
		})
	}
	return params
}

// syncParamsURL rewrites the URL field's query from the enabled rows so the
// URL bar always matches the editor.
func (m Model) syncParamsURL() Model {
	m.editor.url.SetValue(
		domain.SetURLQuery(m.editor.url.Value(), queryParamsFromPairs(m.pairs.items)),
	)
	return m
}

func (m Model) handleParamsFieldKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if !m.pairs.editing {
		if action, ok := m.resolver.Resolve(5, 0, msg); ok {
			switch action {
			case "save":
				return m.saveParams()
			case keybindings.ActionTogglePair:
				if m.pairs.cursor < len(m.pairs.items) {
					m.pairs.items[m.pairs.cursor].Disabled = !m.pairs.items[m.pairs.cursor].Disabled
				}
				return m.syncParamsURL(), nil
			case "delete_pair":
				next, cmd := m.handleHeadersFieldKey(msg)
				if model, ok := next.(Model); ok {
					return model.syncParamsURL(), cmd
				}
				return next, cmd
			}
		}
	}
	// Navigation, add and edit behave exactly as in the header editor;
	// finishHeaderPairEdit syncs the URL when a row edit is confirmed.
	return m.handleHeadersFieldKey(msg)
}

func (m Model) saveParams() (Model, tea.Cmd) {
	if m.activeRequest == nil {
		return m, nil
	}
	// Parsed successfully in beginParamsEdit; keep any other stored fields.
	stored, _ := domain.ParseRequestParams(m.activeRequest.Params)
	stored.DisabledQuery = nil
	for _, p := range m.pairs.items {
		if p.Disabled && (p.Key != "" || p.Value != "") {
			stored.DisabledQuery = append(
				stored.DisabledQuery,
				domain.QueryParam{Key: p.Key, Value: p.Value},
			)
		}
	}
	m = m.syncParamsURL()
	m.activeRequest.URL = strings.TrimSpace(m.editor.url.Value())
	m.activeRequest.Params = stored.String()
	m.pairs.items = nil
	m.editor.field = noneField
	m = m.status("success", "Query params updated")
	return m, saveRequestCmd(m.ctx, m.writer, m.reader, m.activeRequest)
}

// viewParamsPreview renders the query param list, or the row being edited.
func (m Model) viewParamsPreview(w int) string {
	if m.pairs.editing {
		return m.viewHeadersPreview(w)
	}
	var preview strings.Builder
	if len(m.pairs.items) == 0 {
		preview.WriteString(m.styles.mutedStyle.Render(
			"  No query params. Press " + m.renderHintKeys(
				[]string{actionHeaderAdd},
				false,
			) + " to add.\n",
		))
		return preview.String()
	}
	for i, p := range m.pairs.items {
		cursor := "  "
		if i == m.pairs.cursor {
			cursor = "▸ "
		}
		check := "[x] "
		if p.Disabled {
			check = "[ ] "
		}
		plain := truncate(cursor+check+p.Key+"="+p.Value, w-4)
		var line string
		switch {
		case i == m.pairs.cursor:
			line = lipgloss.NewStyle().Bold(true).Render(plain)
		case p.Disabled:
			line = m.styles.mutedStyle.Render(plain)
		default:
			line = lipgloss.NewStyle().Foreground(m.styles.info).Render(plain)
		}
		preview.WriteString(line)
		preview.WriteString("\n")
	}
	preview.WriteString(m.styles.mutedStyle.Render(truncate(m.renderHints([]hintItem{
		{Label: "toggle", Actions: []string{"param_toggle"}},
		{Label: "add", Actions: []string{actionHeaderAdd}},
		{Label: "edit", Actions: []string{"header_edit"}},
		{Label: "delete", Actions: []string{"header_delete"}},
		{Label: "save", Actions: []string{"header_save"}},
	}), w-4)))
	preview.WriteString("\n")
	return preview.String()
}
