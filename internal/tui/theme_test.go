package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/exec"
)

func selectThemeCommand(t *testing.T, m Model, name string) Model {
	t.Helper()
	m.mode = searchMode
	m.search.input.SetValue("> theme")
	m.search.commands = m.filterCommandPalette("theme")
	for i, item := range m.search.commands {
		if item.ThemeName == name {
			m.search.cursor = i
			return m.previewCommandTheme()
		}
	}
	t.Fatalf("theme %q missing from command palette", name)
	return m
}

func TestThemePreviewCancelAndSave(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default(dir)
	cfg.UI.Theme = "dark"
	m := New(Deps{Config: cfg, ConfigDir: dir})
	original := m.theme.Foreground
	m = selectThemeCommand(t, m, "light")
	if m.theme.Name != "light" || m.theme.Foreground == original {
		t.Fatalf("preview did not change theme: %#v", m.theme)
	}
	m = m.closeSearch()
	if m.theme.Name != "dark" || m.theme.Foreground != original {
		t.Fatalf("cancel did not restore theme: %#v", m.theme)
	}
	m = selectThemeCommand(t, m, "light")
	updated, cmd := m.executeSelectedCommand()
	var ok bool
	m, ok = updated.(Model)
	if !ok {
		t.Fatalf("theme command returned %T, want Model", updated)
	}
	m, _ = finishConfigSave(t, m, cmd)
	if m.theme.Name != "light" || m.mode != normalMode {
		t.Fatalf("selection not applied: %#v", m.theme)
	}
	saved, err := config.Load(dir)
	if err != nil || saved.UI.Theme != "light" {
		t.Fatalf("theme not persisted: %#v %v", saved.UI, err)
	}
}

func TestCustomThemeReloadKeepsLastGoodPalette(t *testing.T) {
	dir := t.TempDir()
	themesDir := filepath.Join(dir, "themes")
	if err := os.MkdirAll(themesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(themesDir, "local.toml")
	if err := os.WriteFile(
		path,
		[]byte("extends = \"dark\"\n[colors]\naccent = \"#123456\"\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default(dir)
	cfg.UI.Theme = "local"
	m := New(Deps{Config: cfg, ConfigDir: dir})
	if m.theme.Accent != "#123456" {
		t.Fatalf("initial custom theme: %#v", m.theme)
	}
	if err := os.WriteFile(
		path,
		[]byte("extends = \"dark\"\n[colors]\naccent = \"#abcdef\"\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	updated, _ := m.Update(themeWatchTickMsg{})
	var ok bool
	m, ok = updated.(Model)
	if !ok {
		t.Fatalf("theme watch returned %T, want Model", updated)
	}
	if m.theme.Accent != "#abcdef" {
		t.Fatalf("theme did not reload: %#v", m.theme)
	}
	if err := os.WriteFile(
		path,
		[]byte("extends = \"dark\"\n[colors]\naccent = \"invalid\"\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	updated, _ = m.Update(themeWatchTickMsg{})
	m, ok = updated.(Model)
	if !ok {
		t.Fatalf("theme watch returned %T, want Model", updated)
	}
	if m.theme.Accent != "#abcdef" || m.statusErr == "" {
		t.Fatalf("invalid reload discarded last good palette: %#v, %q", m.theme, m.statusErr)
	}
}

func TestThemePreviewRestoresCustomSnapshot(t *testing.T) {
	dir := t.TempDir()
	themesDir := filepath.Join(dir, "themes")
	if err := os.MkdirAll(themesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(themesDir, "local.toml")
	if err := os.WriteFile(
		path,
		[]byte("extends = \"dark\"\n[colors]\naccent = \"#123456\"\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default(dir)
	cfg.UI.Theme = "local"
	m := New(Deps{Config: cfg, ConfigDir: dir})
	m = selectThemeCommand(t, m, "light")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m = m.closeSearch()
	if m.theme.Name != "local" || m.theme.Accent != "#123456" {
		t.Fatalf("cancel did not restore the preview snapshot: %#v", m.theme)
	}
}

func TestForcedLightThemePaintsReadableBackground(t *testing.T) {
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })

	cfg := config.Default(t.TempDir())
	cfg.UI.Theme = "light"
	m := New(Deps{Config: cfg})
	m.width, m.height = 80, 24
	view := m.View()
	if !strings.Contains(view, ";48;2;246;248;250m") {
		t.Fatal("forced light theme did not paint its background")
	}
	if lipgloss.Width(view) > m.width || lipgloss.Height(view) > m.height {
		t.Fatalf(
			"themed frame overflowed terminal: %dx%d",
			lipgloss.Width(view),
			lipgloss.Height(view),
		)
	}
}

// Large integers, such as 64-bit IDs, must come out of a filter unchanged.
func TestViewerFilter_KeepsLargeNumbers(t *testing.T) {
	source := &viewerFilterSource{
		raw: `{"id":1850000000000000123,"big":123456789012345678901,"n":[1,2.5]}`,
	}

	out, err := evalViewerFilter(context.Background(), source, "[.id, .big, .n[0] + .n[1]]")

	require.NoError(t, err)
	assert.JSONEq(t, `[1850000000000000123,123456789012345678901,3.5]`, out)
	assert.Contains(t, out, "1850000000000000123")
	assert.Contains(t, out, "123456789012345678901")
}

// The viewer has nothing to rebuild its text from, so a reload must keep it.
func TestCustomThemeReloadKeepsOpenViewer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "themes", "local.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	write := func(accent string) {
		t.Helper()
		require.NoError(t, os.WriteFile(
			path, []byte("extends = \"dark\"\n[colors]\naccent = \""+accent+"\"\n"), 0o600,
		))
	}
	for name, folded := range map[string]bool{"plain": false, "folded": true} {
		t.Run(name, func(t *testing.T) {
			write("#123456")
			cfg := config.Default(dir)
			cfg.UI.Theme = "local"
			m, _ := sendMsg(t, New(Deps{Config: cfg, ConfigDir: dir}),
				tea.WindowSizeMsg{Width: 100, Height: 8})
			body := `{"list":[1,2,3,4,5,6,7,8,9],"object":{"key":"value"}}`
			m = m.WithResponse(&exec.ExecuteResult{Body: []byte(body)}).openViewerForResponse()
			if folded {
				m = m.toggleFoldAll()
			} else {
				m.scrollViewer(tea.KeyMsg{Type: tea.KeyPgDown})
				require.Positive(t, m.viewer.text.offset)
			}
			offset := m.viewer.text.offset
			before := stripANSI(m.viewer.text.View(100, 7))
			require.NotEmpty(t, strings.TrimSpace(before))

			write("#abcdef")
			m, _ = sendMsg(t, m, themeWatchTickMsg{})
			require.Equal(t, "#abcdef", m.theme.Accent)
			assert.Equal(t, before, stripANSI(m.viewer.text.View(100, 7)))
			assert.Equal(t, offset, m.viewer.text.offset)
		})
	}
}
