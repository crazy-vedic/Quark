package tui

import (
	"context"
	"errors"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/postman"
	"github.com/crazy-vedic/quark/internal/postmanimport"
)

type postmanImporterStub struct {
	path   string
	result postmanimport.Result
	err    error
}

func (s *postmanImporterStub) ImportPostman(
	_ context.Context,
	path string,
) (postmanimport.Result, error) {
	s.path = path
	return s.result, s.err
}

func TestFormatPostmanImportResult(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		got := formatPostmanImportResult(postmanimport.Result{}, errors.New("bad dir"))
		require.Equal(t, "Import failed: bad dir", got)
	})
	t.Run("nothing", func(t *testing.T) {
		require.Equal(
			t,
			"Nothing was imported.",
			formatPostmanImportResult(postmanimport.Result{}, nil),
		)
	})
	t.Run("bulk summary and outcomes", func(t *testing.T) {
		result := postmanimport.Result{
			Bulk: true,
			Collections: []postmanimport.CollectionResult{
				{Name: "API", Outcome: postmanimport.OutcomeDuplicated, Imported: 2, Total: 2,
					Warnings: []string{"w"}, Security: postman.Dangerous},
				{Name: "Old", Outcome: postmanimport.OutcomeSkipped, Total: 4},
				{FilePath: "/exports/broken.json", Err: errors.New("parse: bad")},
			},
			Environments: postmanimport.EnvironmentResult{
				Imported: 1,
				Errors:   []string{"env.json: bad"},
			},
		}
		got := formatPostmanImportResult(result, nil)
		require.Contains(t, got, "2 requests imported across 3 collections · 1 warnings · 2 errors")
		require.Contains(
			t,
			got,
			`Imported 2/2 requests into "API" (duplicated) · 1 warnings · may contain credentials`,
		)
		require.Contains(t, got, `Skipped "Old" (4 requests)`)
		require.Contains(t, got, "Failed broken.json: parse: bad")
		require.Contains(t, got, "Environments: 1 imported, 1 errors")
		require.Contains(t, got, "env.json: bad")
	})
	t.Run("single file with merge", func(t *testing.T) {
		result := postmanimport.Result{Collections: []postmanimport.CollectionResult{
			{Name: "API", Outcome: postmanimport.OutcomeMerged, Imported: 1, Total: 3},
		}}
		require.Equal(
			t,
			`Imported 1/3 requests into "API" (merged)`,
			formatPostmanImportResult(result, nil),
		)
	})
}

func TestPostmanSidebarKeyOpensImportModalAndRunsImporter(t *testing.T) {
	importer := &postmanImporterStub{
		result: postmanimport.Result{Collections: []postmanimport.CollectionResult{
			{Name: "Example", Outcome: postmanimport.OutcomeCreated, Imported: 2, Total: 2},
		}},
	}
	m := New(Deps{PostmanImporter: importer})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = requireImportModel(t, updated)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'I'}})
	m = requireImportModel(t, updated)
	require.Equal(t, postmanImportMode, m.mode)
	require.True(t, m.postman.path.Focused())
	require.Contains(t, m.View(), "Import Postman collection")

	m.postman.path.SetValue("  collection.json  ")
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = requireImportModel(t, updated)
	require.True(t, m.postman.busy)
	require.NotNil(t, cmd)

	updated, _ = m.Update(cmd())
	m = requireImportModel(t, updated)
	require.Equal(t, "collection.json", importer.path)
	require.False(t, m.postman.busy)
	require.Contains(t, m.postman.output, `Imported 2/2 requests into "Example"`)
	require.Contains(t, m.View(), "Imported 2/2 requests")
}

func TestPostmanImportModalHandlesEmptyUnavailableFailureBusyAndCancel(t *testing.T) {
	m := New(Deps{}).openPostmanImportModal()
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = requireImportModel(t, updated)
	require.Nil(t, cmd)
	require.Contains(t, m.postman.output, "Enter the path")

	m.postman.path.SetValue("collection.json")
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = requireImportModel(t, updated)
	require.Nil(t, cmd)
	require.Contains(t, m.postman.output, "unavailable")

	importer := &postmanImporterStub{err: errors.New("invalid collection")}
	m.postmanImporter = importer
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = requireImportModel(t, updated)
	require.True(t, m.postman.busy)
	require.NotNil(t, cmd)
	updated, ignored := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = requireImportModel(t, updated)
	require.Nil(t, ignored)
	require.True(t, m.postman.busy)

	updated, _ = m.Update(cmd())
	m = requireImportModel(t, updated)
	require.False(t, m.postman.busy)
	require.Equal(t, "Import failed: invalid collection", m.postman.output)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = requireImportModel(t, updated)
	require.Equal(t, normalMode, m.mode)
	require.False(t, m.postman.path.Focused())
}

func TestPostmanKeyIsScopedToSidebarPane(t *testing.T) {
	m := New(Deps{}).WithFocus(requestPane)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'I'}})
	m = requireImportModel(t, updated)
	require.Equal(t, normalMode, m.mode)
}

func TestPostmanImportFollowsCustomBindings(t *testing.T) {
	cfg := config.Default(t.TempDir())
	cfg.Keybindings.ImportConfirm = "ctrl+g"
	cfg.Keybindings.ImportCancel = "ctrl+x"
	m := New(Deps{Config: cfg}).openPostmanImportModal()
	m.width, m.height = 120, 40

	view := ansi.Strip(m.viewPostmanImportModal())
	assert.Contains(t, view, "import")
	assert.NotContains(t, view, "[Enter]")
	assert.NotContains(t, view, "[Esc]")

	updated, _ := m.handlePostmanImportKey(tea.KeyMsg{Type: tea.KeyCtrlG})
	assert.Contains(t, requireModel(t, updated).postman.output, "Enter the path")

	updated, _ = m.handlePostmanImportKey(tea.KeyMsg{Type: tea.KeyCtrlX})
	assert.Equal(t, normalMode, requireModel(t, updated).mode)
}
