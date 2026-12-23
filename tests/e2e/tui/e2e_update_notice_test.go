//go:build e2e

package tui_test

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/tui"
	"github.com/crazy-vedic/quark/internal/updates"
)

// The newer version found by an earlier check stays on screen after a restart,
// until quark is updated. No network check is due here.
func TestE2E_UpdateNotice_SurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	state := updates.ReleaseState{}.WithSuccessfulCheck("v1.1.0", time.Hour)
	require.NoError(t, updates.SaveReleaseState(dir, state))

	start := func(version string) tui.Model {
		cfg := config.Default(dir)
		cfg.Updates.Check = true
		m := tui.New(tui.Deps{Config: cfg, ConfigDir: dir, Version: version})
		m = resize(t, m, 120, 40)
		msg := runCmd(t, m.Init())
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, cmd := range batch {
				m = callUpdate(t, m, runCmd(t, cmd))
			}
			return m
		}
		return callUpdate(t, m, msg)
	}

	assertViewContains(t, start("v1.0.0"), "v1.1.0")
	assertViewNotContains(t, start("v1.1.0"), "v1.1.0")
}
