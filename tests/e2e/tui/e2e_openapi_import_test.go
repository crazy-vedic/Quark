//go:build e2e

package tui_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/openapiimport"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/tui"
)

const e2eShopSpec = `openapi: 3.0.3
info: {title: Shop}
servers:
  - url: https://shop.example.com
paths:
  /orders/{id}:
    get:
      tags: [orders]
      summary: Get order
      parameters:
        - {name: id, in: path, required: true, example: o-1}
        - {name: sid, in: cookie}
  /health:
    get: {summary: Health}
`

// openAPIModel wires the production import service to a real store.
func openAPIModel(t *testing.T, st *store.Store, binds keybindings.Keybindings) tui.Model {
	t.Helper()
	cfg := config.Default(t.TempDir())
	cfg.Keybindings = binds
	m := tui.New(tui.Deps{
		Lister:          st,
		Reader:          st,
		OpenAPIImporter: openapiimport.New(st),
		Config:          cfg,
		Resolver:        keybindings.NewResolver(cfg.Keybindings),
		Ctx:             context.Background(),
	}).WithFocus(tui.SidebarPane)
	return resize(t, m, 120, 40)
}

func writeOpenAPIFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// importOpenAPIPath types a path into the open dialog and runs the import and
// the sidebar reload that follows it.
func importOpenAPIPath(t *testing.T, m tui.Model, path string) tui.Model {
	t.Helper()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(path)})
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	assertViewContains(t, m, "Importing")
	m, reload := callUpdateWithCmd(t, m, runCmd(t, cmd))
	if reload != nil {
		m = executeCmdUpdate(t, m, reload)
	}
	return m
}

func TestE2E_OpenAPIImport_KeyImportsAndShowsCollectionInSidebar(t *testing.T) {
	st := setupStore(t)
	file := writeOpenAPIFile(t, "shop.yaml", e2eShopSpec)
	m := openAPIModel(t, st, keybindings.DefaultKeybindings())
	assertViewNotContains(t, m, "Shop")

	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'O'}})
	assertViewContains(t, m, "Import OpenAPI document")
	m = importOpenAPIPath(t, m, file)
	assertViewContains(t, m, `Imported 2 requests (1 folder) into "Shop"`)
	assertViewContains(t, m, "1 warning:")
	assertViewContains(t, m, "cookie parameters are not imported")

	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assertViewNotContains(t, m, "OpenAPI import result")
	assertViewContains(t, m, "Shop")

	// The same name again keeps the first collection and adds a numbered copy.
	original := rootCollections(t, st)
	require.Len(t, original, 1)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'O'}})
	m = importOpenAPIPath(t, m, file)
	assertViewContains(t, m, `into "Shop 1" (duplicated)`)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assertViewContains(t, m, "Shop 1")
	roots := rootCollections(t, st)
	require.Len(t, roots, 2)
	assert.Contains(t, []string{roots[0].ID, roots[1].ID}, original[0].ID)
}

func TestE2E_OpenAPIImport_PaletteImportsJSON(t *testing.T) {
	st := setupStore(t)
	file := writeOpenAPIFile(t, "ping.json", `{"openapi":"3.1.0","info":{"title":"Ping API"},
		"servers":[{"url":"https://ping.example.com"}],"paths":{"/ping":{"get":{}}}}`)
	m := openAPIModel(t, st, keybindings.DefaultKeybindings())

	m, _ = choosePaletteCommand(t, m, "import openapi")
	assertViewContains(t, m, "Import OpenAPI document")
	m = importOpenAPIPath(t, m, file)
	assertViewContains(t, m, `Imported 1 request (0 folders) into "Ping API"`)
	assertViewNotContains(t, m, "warning")
}

func TestE2E_OpenAPIImport_KeyIsConfigurable(t *testing.T) {
	binds := keybindings.DefaultKeybindings()
	require.NoError(t, keybindings.SetAction(&binds, "sidebar_import_openapi", "B"))
	m := openAPIModel(t, setupStore(t), binds)

	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'O'}})
	assertViewNotContains(t, m, "Import OpenAPI document")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	assertViewContains(t, m, "Import OpenAPI document")
}

func TestE2E_OpenAPIImport_FailureKeepsPathForCorrection(t *testing.T) {
	st := setupStore(t)
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("bad.yaml", []byte("- a list\n"), 0o600))
	m := openAPIModel(t, st, keybindings.DefaultKeybindings())
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'O'}})
	m = importOpenAPIPath(t, m, "bad.yaml")
	assertViewContains(t, m, "Import failed: bad.yaml: not an OpenAPI")
	assertViewContains(t, m, "> bad.yaml")
	assert.Empty(t, rootCollections(t, st))

	require.NoError(t, os.WriteFile("bad.yaml", []byte(e2eShopSpec), 0o600))
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = executeCmdUpdate(t, m, cmd)
	assertViewContains(t, m, `into "Shop"`)
}

// A document can produce more warnings than fit on the screen. All of them must
// be readable in every layout.
func TestE2E_OpenAPIImport_ManyWarningsScrollInEveryLayout(t *testing.T) {
	const count = 60
	var spec strings.Builder
	spec.WriteString("openapi: 3.0.3\ninfo: {title: Big}\npaths:\n")
	for i := range count {
		fmt.Fprintf(&spec, "  /form%02d:\n    post:\n      requestBody:\n        content:\n"+
			"          text/plain: {}\n", i)
	}
	file := writeOpenAPIFile(t, "big.yaml", spec.String())

	for _, size := range [][2]int{{120, 40}, {60, 30}, {30, 10}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := openAPIModel(t, setupStore(t), keybindings.DefaultKeybindings())
			m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'O'}})
			m = resize(t, m, size[0], size[1])
			m = importOpenAPIPath(t, m, file)

			seen := map[int]bool{}
			last := ""
			for view := ansi.Strip(m.View()); view != last; view = ansi.Strip(m.View()) {
				for i := range count {
					if strings.Contains(view, fmt.Sprintf("/form%02d", i)) {
						seen[i] = true
					}
				}
				last = view
				m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
			}
			assert.Len(t, seen, count)
			m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyHome})
			assertViewContains(t, m, "Lines 1-")
		})
	}
}
