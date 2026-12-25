//go:build e2e

package tui_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/tui"
)

// pagerModelE2E shows a response with body in a model whose config names a
// pager script that copies what it is given to seen.
func pagerModelE2E(t *testing.T, body string, fromEnv bool) (m tui.Model, seen string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake pager is a shell script")
	}
	dir := t.TempDir()
	seen = filepath.Join(dir, "seen")
	script := filepath.Join(dir, "my pager.sh")
	require.NoError(t, os.WriteFile( //nolint:gosec // test script
		script, []byte("#!/bin/sh\ncat \"$1\" > '"+seen+"'\n"), 0o700,
	))
	if fromEnv {
		t.Setenv("PAGER", "'"+script+"'")
	} else {
		t.Setenv("PAGER", "false")
		require.NoError(t, os.WriteFile(
			filepath.Join(dir, "config.toml"), []byte("[ui]\npager = \"'"+script+"'\"\n"), 0o600,
		))
	}
	cfg, err := config.Load(dir)
	require.NoError(t, err)
	m = newE2EModelWithConfig(t, setupStore(t), &mockExecutor{}, cfg).WithSyncExecProcess()
	m = resize(t, m, viewerE2EWidth, viewerE2EHeight)
	m = callUpdate(t, m, tui.HttpResponseMsg(&exec.ExecuteResult{
		StatusCode: 200, Status: "200 OK", Body: []byte(body),
	}))
	return m, seen
}

// pagerE2E presses o and delivers each step's message until the pager is done.
func pagerE2E(t *testing.T, m tui.Model) tui.Model {
	t.Helper()
	m, prepare := callUpdateWithCmd(t, m, tuitestKey('o'))
	require.NotNil(t, prepare)
	m, run := callUpdateWithCmd(t, m, runCmd(t, prepare))
	if run == nil {
		return m
	}
	m, after := callUpdateWithCmd(t, m, runCmd(t, run))
	require.NotNil(t, after)
	assert.Equal(t, tea.EnableMouseCellMotion(), runCmd(t, after))
	return m
}

// ui.pager wins over $PAGER, and the TUI is as it was when the pager exits.
func TestE2E_Pager_ConfiguredPagerFromPane(t *testing.T) {
	m, seen := pagerModelE2E(t, `{"b":1,"a":"\u001b"}`, false)
	before := m.View()
	m = pagerE2E(t, m)
	assert.Equal(t, before, m.View())
	got, err := os.ReadFile(seen)
	require.NoError(t, err)
	assert.Equal(t, "{\n  \"b\": 1,\n  \"a\": \"\\u001b\"\n}\n", string(got))
}

func TestE2E_Pager_EnvPagerFromViewerAndPalette(t *testing.T) {
	m, seen := pagerModelE2E(t, "one\n\x1b]0;title\atwo", true)
	m = openViewerE2E(t, m)
	m = pagerE2E(t, m)
	assert.Equal(t, tui.ViewerMode, m.Mode())
	got, err := os.ReadFile(seen)
	require.NoError(t, err)
	assert.Equal(
		t,
		"one\n\u241b]0;title\u2407two",
		string(got),
		"escapes must not reach the terminal",
	)

	require.NoError(t, os.Remove(seen))
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m = callUpdate(t, m, tuitestKey('/'))
	m = callUpdate(t, m, tuitestRunes(">pager"))
	m, prepare := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, prepare)
	m, run := callUpdateWithCmd(t, m, runCmd(t, prepare))
	require.NotNil(t, run)
	callUpdate(t, m, runCmd(t, run))
	assert.FileExists(t, seen)
}

// BUG-002: a binary body never reaches the pager.
func TestE2E_Pager_RefusesBinary(t *testing.T) {
	m, seen := pagerModelE2E(t, strings.Repeat("x", 100)+"\x00\xff", true)
	m = pagerE2E(t, m)
	assertViewContains(t, m, "the body is binary; press w")
	assert.NoFileExists(t, seen)
}

func TestE2E_Pager_FailureIsReported(t *testing.T) {
	cfg := config.Default(t.TempDir())
	cfg.UI.Pager = "false"
	m := newE2EModelWithConfig(t, setupStore(t), &mockExecutor{}, cfg).WithSyncExecProcess()
	m = resize(t, m, viewerE2EWidth, viewerE2EHeight)
	m = callUpdate(t, m, tuitestKey('3'))
	m = callUpdate(t, m, tuitestKey('o'))
	assertViewContains(t, m, "no response body")
	m = callUpdate(t, m, tui.HttpResponseMsg(&exec.ExecuteResult{
		StatusCode: 200, Status: "200 OK", Body: []byte("text"),
	}))
	m = pagerE2E(t, m)
	assertViewContains(t, m, "Pager: exit status 1")
	assertViewContains(t, m, "text")
}

// Quitting while the pager is opening must not leave a copy of the body behind,
// whether or not the copy was written yet.
func TestE2E_Pager_QuitLeavesNoCopy(t *testing.T) {
	for name, writtenFirst := range map[string]bool{"written": true, "not written": false} {
		t.Run(name, func(t *testing.T) {
			m, _ := pagerModelE2E(t, "private text", false)
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			m, prepare := callUpdateWithCmd(t, m, tuitestKey('o'))
			require.NotNil(t, prepare)
			if writtenFirst {
				runCmd(t, prepare) // its message never arrives
				copies, err := os.ReadDir(dir)
				require.NoError(t, err)
				require.Len(t, copies, 1)
			}
			m.ReleaseResponses()
			if !writtenFirst {
				runCmd(t, prepare)
			}
			copies, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Empty(t, copies)
		})
	}
}
