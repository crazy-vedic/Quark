package tui

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/openapiimport"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

// openAPIState is the OpenAPI import dialog. It has two steps: the path
// prompt, and after a successful import the result with every warning.
type openAPIState struct {
	path      textinput.Model
	selection textedit.Selection
	busy      bool
	errMsg    string
	done      bool           // the result is shown instead of the prompt
	result    scrollableText // summary and warnings
}

type openAPIImportResultMsg struct {
	result openapiimport.Result
	err    error
}

func newOpenAPIState() openAPIState {
	path := textinput.New()
	path.Placeholder = "Path to openapi.yaml or openapi.json"
	path.CharLimit = 4096
	return openAPIState{path: path}
}

func (m Model) openOpenAPIImportModal() Model {
	m.mode = openAPIImportMode
	path := m.openAPI.path
	path.SetValue("")
	path.Focus()
	m.openAPI = openAPIState{path: path}
	return m.resizeOpenAPIImport()
}

func (m Model) closeOpenAPIImportModal() Model {
	m.mode = normalMode
	path := m.openAPI.path
	path.Blur()
	m.openAPI = openAPIState{path: path}
	return m
}

func (m Model) handleOpenAPIImportKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.openAPI.busy {
		return m, nil
	}
	if m.openAPI.done {
		return m.handleOpenAPIResultKey(msg)
	}
	action, _ := m.resolver.Resolve(keybindings.ModeCollectionPrompt, keybindings.PaneSidebar, msg)
	switch action {
	case keybindings.ActionCancel:
		return m.closeOpenAPIImportModal(), nil
	case keybindings.ActionConfirm:
		path := strings.TrimSpace(m.openAPI.path.Value())
		if path == "" {
			m.openAPI.errMsg = "Enter the path to an OpenAPI or Swagger document."
			return m, nil
		}
		if m.openAPIImporter == nil {
			m.openAPI.errMsg = "OpenAPI importer is unavailable."
			return m, nil
		}
		if strings.HasPrefix(path, "~") {
			// There is no shell here to expand the home directory.
			path = domain.ResolveFileRefPath(path)
		}
		m.openAPI.busy = true
		m.openAPI.errMsg = ""
		return m, openAPIImportCmd(m.ctx, m.openAPIImporter, path)
	}
	ed := m.newTextEditor()
	b := textedit.Input(&m.openAPI.path)
	if cmd, handled := ed.HandleKey(&m.openAPI.selection, b, msg); handled {
		return m, cmd
	}
	var cmd tea.Cmd
	m.openAPI.path, cmd = m.openAPI.path.Update(msg)
	ed.Sync(&m.openAPI.selection, b)
	return m, cmd
}

// handleOpenAPIResultKey scrolls or closes the import result. The scroll keys
// are those of the help screen, plus the paging keys of the response viewer.
func (m Model) handleOpenAPIResultKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	page := max(1, m.openAPIResultLayout().rows-1)
	switch msg.Type {
	case tea.KeyPgDown:
		return m.scrollOpenAPIResult(page), nil
	case tea.KeyPgUp:
		return m.scrollOpenAPIResult(-page), nil
	case tea.KeyHome:
		return m.scrollOpenAPIResult(-1 << 30), nil
	case tea.KeyEnd:
		return m.scrollOpenAPIResult(1 << 30), nil
	}
	prompt, _ := m.resolver.Resolve(keybindings.ModeCollectionPrompt, keybindings.PaneSidebar, msg)
	if prompt == keybindings.ActionConfirm || prompt == keybindings.ActionCancel {
		return m.closeOpenAPIImportModal(), nil
	}
	switch action, _ := m.resolver.Resolve(keybindings.ModeHelp, keybindings.PaneSidebar, msg); action {
	case keybindings.ActionNavigateDown:
		return m.scrollOpenAPIResult(1), nil
	case keybindings.ActionNavigateUp:
		return m.scrollOpenAPIResult(-1), nil
	}
	return m, nil
}

func (m Model) scrollOpenAPIResult(delta int) Model {
	layout := m.openAPIResultLayout()
	m.openAPI.result.Scroll(delta, layout.width, layout.rows)
	return m
}

func openAPIImportCmd(ctx context.Context, importer OpenAPIImporter, path string) tea.Cmd {
	return func() tea.Msg {
		// The TUI never prompts, so a taken name imports a numbered copy.
		result, err := importer.Import(ctx, path, openapiimport.Options{
			OnDuplicate: openapiimport.ActionDuplicate,
		})
		return openAPIImportResultMsg{result: result, err: err}
	}
}

func (m Model) handleOpenAPIImportResult(msg openAPIImportResultMsg) (tea.Model, tea.Cmd) {
	m.openAPI.busy = false
	if msg.err != nil {
		// Keep the prompt open so the path can be corrected.
		m.openAPI.errMsg = "Import failed: " + cleanLine(msg.err.Error())
		return m, nil
	}
	m.openAPI.done = true
	m.openAPI.path.Blur()
	m.openAPI.result = scrollableText{}
	m.openAPI.result.SetContent(formatOpenAPIImportResult(msg.result))
	if m.lister != nil {
		return m, loadCollectionsCmd(m.ctx, m.lister)
	}
	return m, nil
}

// formatOpenAPIImportResult renders the totals and then every warning.
func formatOpenAPIImportResult(result openapiimport.Result) string {
	summary := fmt.Sprintf("Imported %s (%s) into %q",
		countNoun(result.Requests, "request"), countNoun(result.Folders, "folder"), result.Name)
	if result.Action == openapiimport.ActionDuplicate {
		summary += " (duplicated)"
	}
	if len(result.Warnings) == 0 {
		return summary
	}
	lines := []string{summary, "", countNoun(len(result.Warnings), "warning") + ":"}
	for _, warning := range result.Warnings {
		lines = append(lines, "- "+cleanLine(warning))
	}
	return strings.Join(lines, "\n")
}

func countNoun(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// cleanLine makes text from an imported document safe to print on one line.
func cleanLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, stripANSI(s))
}

// resizeOpenAPIImport fits the path input and the scroll position to the
// terminal size.
func (m Model) resizeOpenAPIImport() Model {
	// The prompt "> " and the cursor take three columns.
	m.openAPI.path.Width = max(1, m.openAPIModalSize().width-3)
	if m.openAPI.done {
		m = m.scrollOpenAPIResult(0)
	}
	return m
}

// openAPIModalSize is the text area inside the dialog's border and padding.
type openAPIModalSize struct {
	width, rows int
	padX, padY  int
}

func (m Model) openAPIModalSize() openAPIModalSize {
	size := openAPIModalSize{padX: 1}
	if m.width >= 60 {
		size.padX = 2
	}
	if m.height >= 16 {
		size.padY = 1
	}
	outer := min(m.modalMaxWidth(), max(64, m.twoThirdsModalWidth()))
	size.width = max(1, outer-2*size.padX)
	size.rows = max(1, m.height-2-2*size.padY)
	return size
}

// openAPIResultLayout is the visible part of the result text.
type openAPIResultLayout struct {
	width, rows int
	total       int // rows of the whole text
	hints       string
}

func (m Model) openAPIResultLayout() openAPIResultLayout {
	size := m.openAPIModalSize()
	layout := openAPIResultLayout{
		width: size.width,
		total: len(m.openAPI.result.lines(size.width)),
		hints: m.renderHints([]hintItem{openAPICloseHint}),
	}
	gaps := 2 * size.padY // one blank row above and below the text
	fits := func(extra int) int {
		return max(1, size.rows-1-gaps-visualRows(layout.hints, size.width)-extra)
	}
	layout.rows = fits(0)
	if layout.total > layout.rows {
		layout.hints = m.renderHints([]hintItem{
			{Label: "scroll", Actions: []string{"help_up", "help_down"}},
			openAPICloseHint,
		})
		layout.rows = fits(1) // the position line
	}
	return layout
}

var openAPICloseHint = hintItem{
	Label: helpLabelClose, Actions: []string{keybindings.ActionImportCancel},
}

func (m Model) viewOpenAPIImportModal() string {
	if m.openAPI.done {
		return m.viewOpenAPIResult()
	}
	size := m.openAPIModalSize()
	hints := m.renderHints([]hintItem{
		{Label: "import", Actions: []string{keybindings.ActionImportConfirm}},
		{Label: helpLabelCancel, Actions: []string{keybindings.ActionImportCancel}},
	})
	message := m.openAPI.errMsg
	if m.openAPI.busy {
		hints, message = "", "Importing…"
	}

	rows := []string{
		m.styles.titleStyle.Render(truncate("Import OpenAPI document", size.width)),
	}
	gap := func() {
		if size.padY > 0 {
			rows = append(rows, "")
		}
	}
	gap()
	rows = append(rows,
		truncate("OpenAPI 3.x or Swagger 2.0 file (JSON or YAML):", size.width),
		textedit.RenderInput(&m.openAPI.path, m.openAPI.selection, m.styles.selectionStyle),
	)
	gap()
	free := size.rows - len(rows) - visualRows(hints, size.width) - size.padY
	if message != "" {
		text := clipToRows(message, size.width, free)
		rows = append(rows, text)
		free -= lipgloss.Height(text)
	}
	const note = "An existing name is imported as a numbered copy."
	if visualRows(note, size.width) <= free {
		rows = append(rows, m.styles.mutedStyle.Render(softWrap(note, size.width)))
	}
	if hints != "" {
		gap()
		rows = append(rows, m.styles.mutedStyle.Render(softWrap(hints, size.width)))
	}
	return m.renderOpenAPIModal(size, rows)
}

func (m Model) viewOpenAPIResult() string {
	size := m.openAPIModalSize()
	layout := m.openAPIResultLayout()
	rows := []string{
		m.styles.titleStyle.Render(truncate("OpenAPI import result", size.width)),
	}
	if size.padY > 0 {
		rows = append(rows, "")
	}
	rows = append(rows, m.openAPI.result.View(layout.width, layout.rows))
	if layout.total > layout.rows {
		first := m.openAPI.result.offset + 1
		position := fmt.Sprintf("Lines %d-%d of %d (PgUp/PgDn)",
			first, first+layout.rows-1, layout.total)
		rows = append(rows, m.styles.mutedStyle.Render(truncate(position, size.width)))
	}
	if size.padY > 0 {
		rows = append(rows, "")
	}
	rows = append(rows, m.styles.mutedStyle.Render(softWrap(layout.hints, size.width)))
	return m.renderOpenAPIModal(size, rows)
}

func (m Model) renderOpenAPIModal(size openAPIModalSize, rows []string) string {
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.styles.accent).
		Padding(size.padY, size.padX).
		Width(size.width + 2*size.padX).
		Render(strings.Join(rows, "\n"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}
