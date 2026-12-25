//go:build e2e

package tui_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/tui"
	"github.com/crazy-vedic/quark/internal/tuitest"
)

// Editing a custom theme's file while a response is open in the viewer must not
// blank the viewer.
func TestE2E_Viewer_CustomThemeReloadKeepsText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "themes", "local.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	theme := func(accent string) []byte {
		return []byte("extends = \"dark\"\n[colors]\naccent = \"" + accent + "\"\n")
	}
	require.NoError(t, os.WriteFile(path, theme("#123456"), 0o600))
	cfg := config.Default(dir)
	cfg.UI.Theme = "local"
	m := tuitest.NewModelWithConfigDir(t, setupStore(t), &mockExecutor{}, cfg, dir)
	m = resize(t, m, viewerE2EWidth, viewerE2EHeight)
	m = callUpdate(t, m, tui.HttpResponseMsg(&exec.ExecuteResult{
		StatusCode: 200, Status: "200 OK", Body: []byte("still here"),
	}))
	m = openViewerE2E(t, m)
	assertViewContains(t, m, "still here")

	require.NoError(t, os.WriteFile(path, theme("#abcdef"), 0o600))
	m = callUpdate(t, m, tui.ThemeWatchTickMsg())
	assert.Contains(t, m.StatusSuccess(), "Theme reloaded")
	assertViewContains(t, m, "still here")
}
