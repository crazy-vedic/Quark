package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/openapiimport"
)

type openAPIImporterStub struct {
	path   string
	opts   openapiimport.Options
	result openapiimport.Result
	err    error
}

func (s *openAPIImporterStub) Import(
	_ context.Context,
	path string,
	opts openapiimport.Options,
) (openapiimport.Result, error) {
	s.path, s.opts = path, opts
	return s.result, s.err
}

func manyWarnings(n int) []string {
	warnings := make([]string, n)
	for i := range warnings {
		warnings[i] = fmt.Sprintf("warning-%03d: this construct has no equivalent in Quark", i)
	}
	return warnings
}

func openAPIUpdate(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	updated, _ := m.Update(msg)
	m = requireModel(t, updated)
	view := m.View()
	require.LessOrEqual(t, lipgloss.Width(view), m.width)
	require.LessOrEqual(t, lipgloss.Height(view), m.height)
	return m
}

// importedOpenAPI returns a model that shows the result of a finished import.
func importedOpenAPI(t *testing.T, cfg config.Config, w, h int, r openapiimport.Result) Model {
	t.Helper()
	m := New(Deps{Config: cfg})
	m = openAPIUpdate(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	m = m.openOpenAPIImportModal()
	m.openAPI.busy = true
	return openAPIUpdate(t, m, openAPIImportResultMsg{result: r})
}

func TestOpenAPIImportKeyRunsImporterAndShowsResult(t *testing.T) {
	importer := &openAPIImporterStub{result: openapiimport.Result{
		Name: "Shop 1", Action: openapiimport.ActionDuplicate, Requests: 2, Folders: 1,
		Warnings: []string{"callbacks are not imported"},
	}}
	m := New(Deps{OpenAPIImporter: importer, Config: config.Default(t.TempDir())})
	m = openAPIUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'O'}})
	require.Equal(t, openAPIImportMode, m.mode)
	require.True(t, m.openAPI.path.Focused())
	assert.Contains(t, m.View(), "OpenAPI 3.x or Swagger 2.0 file (JSON or YAML):")
	assert.Contains(t, m.View(), "imported as a numbered copy")

	m.openAPI.path.SetValue("  shop.yaml  ")
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = requireModel(t, updated)
	require.NotNil(t, cmd)
	assert.Contains(t, m.View(), "Importing")
	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, openAPIImportMode, m.mode, "keys wait while the import runs")

	m = openAPIUpdate(t, m, cmd())
	assert.Equal(t, "shop.yaml", importer.path)
	assert.Equal(t, openapiimport.ActionDuplicate, importer.opts.OnDuplicate)
	view := ansi.Strip(m.View())
	assert.Contains(t, view, `Imported 2 requests (1 folder) into "Shop 1" (duplicated)`)
	assert.Contains(t, view, "1 warning:")
	assert.Contains(t, view, "- callbacks are not imported")
	assert.NotContains(t, view, "scroll", "a short result needs no scrolling")

	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, normalMode, m.mode)
	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'O'}})
	assert.NotContains(t, m.View(), "Shop 1", "a new import starts from an empty prompt")
}

func TestOpenAPIImportErrorsKeepThePrompt(t *testing.T) {
	m := New(Deps{})
	m = openAPIUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = m.openOpenAPIImportModal()
	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.Contains(t, m.View(), "Enter the path")

	m.openAPI.path.SetValue("bad.yaml")
	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.Contains(t, m.View(), "importer is unavailable")

	m.openAPIImporter = &openAPIImporterStub{err: errors.New("bad.yaml: \x1b[2Jnot an\tobject")}
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	m = openAPIUpdate(t, requireModel(t, updated), cmd())
	assert.Equal(t, "Import failed: bad.yaml: not an object", m.openAPI.errMsg)
	assert.Contains(t, m.View(), "Import failed: bad.yaml")
	assert.Equal(t, "bad.yaml", m.openAPI.path.Value(), "the path can be corrected")
	assert.True(t, m.openAPI.path.Focused())
}

func TestOpenAPIImportExpandsHomeDirectory(t *testing.T) {
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	importer := &openAPIImporterStub{}
	m := New(Deps{OpenAPIImporter: importer}).openOpenAPIImportModal()
	m.openAPI.path.SetValue("~/shop.yaml")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	cmd()
	assert.Equal(t, filepath.Join(home, "shop.yaml"), importer.path)
}

// Every warning must be reachable, whatever the terminal size.
func TestOpenAPIResultScrollsThroughAllWarnings(t *testing.T) {
	const count = 120
	result := openapiimport.Result{Name: "Shop", Requests: 1, Warnings: manyWarnings(count)}
	for _, size := range [][2]int{{120, 40}, {60, 30}, {40, 12}, {24, 8}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := importedOpenAPI(t, config.Default(t.TempDir()), size[0], size[1], result)
			seen := map[int]bool{}
			for range 2000 {
				view := ansi.Strip(m.View())
				for i := range count {
					if strings.Contains(view, fmt.Sprintf("warning-%03d", i)) {
						seen[i] = true
					}
				}
				before := m.openAPI.result.offset
				m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
				if m.openAPI.result.offset == before {
					break
				}
			}
			assert.Len(t, seen, count)

			end := m.openAPI.result.offset
			m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
			assert.Equal(t, end-1, m.openAPI.result.offset)
			m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyDown})
			assert.Equal(t, end, m.openAPI.result.offset)
			m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
			assert.Less(t, m.openAPI.result.offset, end)
			m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyHome})
			assert.Zero(t, m.openAPI.result.offset)
			m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnd})
			assert.Equal(t, end, m.openAPI.result.offset)
		})
	}
}

func TestOpenAPIImportResizeKeepsLayoutValid(t *testing.T) {
	result := openapiimport.Result{Name: "Shop", Requests: 1, Warnings: manyWarnings(40)}
	m := importedOpenAPI(t, config.Default(t.TempDir()), 30, 10, result)
	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	m = openAPIUpdate(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	assert.Contains(t, m.View(), "warning-039")
	layout := m.openAPIResultLayout()
	assert.Equal(t, layout.total-layout.rows, m.openAPI.result.offset, "no stale offset")

	// The prompt with a long path and a long error also fits every size.
	m = m.closeOpenAPIImportModal().openOpenAPIImportModal()
	m.openAPI.path.SetValue(strings.Repeat("/directory", 30) + "/end.yaml")
	m.openAPI.errMsg = strings.Repeat("a long error ", 40)
	for _, size := range [][2]int{{120, 40}, {80, 18}, {50, 16}, {24, 8}} {
		m = openAPIUpdate(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assert.Contains(t, ansi.Strip(m.View()), "end.yaml", "the end of the path stays visible")
		assert.Contains(t, ansi.Strip(m.View()), "a long error")
	}
}

func TestOpenAPIImportFollowsCustomBindings(t *testing.T) {
	cfg := config.Default(t.TempDir())
	cfg.Keybindings.ImportConfirm = "ctrl+g"
	cfg.Keybindings.ImportCancel = "ctrl+x"
	cfg.Keybindings.HelpDown = "n"
	result := openapiimport.Result{Name: "Shop", Warnings: manyWarnings(60)}
	m := importedOpenAPI(t, cfg, 100, 30, result)
	view := ansi.Strip(m.View())
	assert.Contains(t, view, "[k/n] scroll")
	assert.Contains(t, view, "[Ctrl+X] close")
	assert.Contains(t, view, "Lines 1-")

	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	assert.Equal(t, 1, m.openAPI.result.offset)
	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyCtrlX})
	assert.Equal(t, normalMode, m.mode)

	m = m.openOpenAPIImportModal()
	m = openAPIUpdate(t, m, tea.KeyMsg{Type: tea.KeyCtrlG})
	assert.Contains(t, m.openAPI.errMsg, "Enter the path")
}

func TestFormatOpenAPIImportResultCleansWarnings(t *testing.T) {
	got := formatOpenAPIImportResult(openapiimport.Result{
		Name: "A\x1b[31m", Requests: 1, Warnings: []string{"x\x1b[2J\ny\r", "z"},
	})
	assert.NotContains(t, got, "\x1b")
	assert.Contains(t, got, "Imported 1 request (0 folders)")
	assert.Contains(t, got, "2 warnings:\n- x y \n- z")
}
