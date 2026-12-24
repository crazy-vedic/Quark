//go:build e2e

// Package cli provides CLI-level end-to-end tests for the quark binary.
// Run with: go test -tags e2e ./tests/e2e/cli/...
package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// binaryPath is the path to the quark binary.
var binaryPath = func() string {
	if p := os.Getenv("QUARK_BINARY"); p != "" {
		return p
	}
	// Compute absolute path from project root (assumes tests run from repo).
	wd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	// tests/e2e/cli/ -> project root
	root := filepath.Join(wd, "..", "..", "..")
	binaryName := "quark"
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	return filepath.Join(root, "bin", binaryName)
}()

func runQuark(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	dir := t.TempDir()
	return runQuarkWithHome(t, dir, args...)
}

func runQuarkWithHome(t *testing.T, home string, args ...string) (string, string, int) {
	return runQuarkWithHomeEnv(t, home, nil, args...)
}

func runQuarkWithHomeEnv(
	t *testing.T,
	home string,
	extraEnv []string,
	args ...string,
) (string, string, int) {
	t.Helper()
	cmd := exec.Command(binaryPath, args...)
	cmd.Dir = home
	// os.UserHomeDir uses USERPROFILE on Windows and HOME on Unix. Set both so
	// the canonical binary and the test harness resolve the same isolated home.
	env := append(os.Environ(), "HOME="+home, "USERPROFILE="+home)
	env = append(env, extraEnv...)
	cmd.Env = env
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("failed to run quark: %v", err)
		}
	}
	return stdoutBuf.String(), stderrBuf.String(), exitCode
}

// --- keybindings list ---

func TestCLI_Keybindings_List_Defaults(t *testing.T) {
	out, _, code := runQuark(t, "keybindings", "list")
	require.Equal(t, 0, code, "exit code must be 0")
	assert.Contains(t, out, "quit")
	assert.Contains(t, out, "q")
	assert.Contains(t, out, "help")
	assert.Contains(t, out, "search")
	assert.Contains(t, out, "send_request")
	assert.Contains(t, out, "sidebar_down")
	assert.Regexp(t, `request_tab_open\s.*ctrl\+t`, out)
	assert.Regexp(t, `request_tab_close\s.*W`, out)
}

// --- keybindings set + list roundtrip ---

func TestCLI_Keybindings_SetAndList(t *testing.T) {
	dir := t.TempDir()

	// Set a custom binding.
	out, _, code := runQuarkWithHome(t, dir, "keybindings", "set", "quit", "Q")
	require.Equal(t, 0, code, "set must succeed: %s", out)
	assert.Contains(t, out, "quit = Q", "output must show the new binding")

	// List must show the custom binding.
	out, _, code = runQuarkWithHome(t, dir, "keybindings", "list")
	require.Equal(t, 0, code)
	assert.Contains(t, out, "quit")
	assert.Contains(t, out, "Q")
	assert.NotContains(t, out, "quit.*q", "old binding should be replaced")
}

// --- keybindings reset ---

func TestCLI_Keybindings_Reset(t *testing.T) {
	dir := t.TempDir()

	// Set a custom binding.
	_, _, code := runQuarkWithHome(t, dir, "keybindings", "set", "quit", "Q")
	require.Equal(t, 0, code)

	// Reset.
	out, _, code := runQuarkWithHome(t, dir, "keybindings", "reset")
	require.Equal(t, 0, code, "reset must succeed: %s", out)
	assert.Contains(t, out, "reset", "output must confirm reset")

	// List must show defaults again.
	out, _, code = runQuarkWithHome(t, dir, "keybindings", "list")
	require.Equal(t, 0, code)
	assert.Contains(t, out, "quit")
	assert.Contains(t, out, "q")
}

// --- keybindings set conflict detection ---

func TestCLI_Keybindings_Set_Conflict(t *testing.T) {
	// Set sidebar_down to "q" which conflicts with quit.
	_, _, code := runQuark(t, "keybindings", "set", "sidebar_down", "q")
	assert.NotEqual(t, 0, code, "set with conflict must fail")
}

// --- keybindings set invalid action ---

func TestCLI_Keybindings_Set_InvalidAction(t *testing.T) {
	_, stderr, code := runQuark(t, "keybindings", "set", "not_an_action", "x")
	assert.NotEqual(t, 0, code, "set with invalid action must fail")
	assert.Contains(t, strings.ToLower(stderr), "unknown")
}

// --- keybindings set modifier key ---

func TestCLI_Keybindings_Set_ModifierKey(t *testing.T) {
	dir := t.TempDir()

	out, _, code := runQuarkWithHome(t, dir, "keybindings", "set", "send_request", "ctrl+s")
	require.Equal(t, 0, code, "set ctrl+s must succeed: %s", out)
	assert.Contains(t, out, "send_request = ctrl+s")

	out, _, code = runQuarkWithHome(t, dir, "keybindings", "list")
	require.Equal(t, 0, code)
	assert.Contains(t, out, "ctrl+s")
}

// --- config file roundtrip ---

func TestCLI_Keybindings_ConfigRoundtrip(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, ".quark", "config.toml")

	// Set multiple bindings.
	_, _, code := runQuarkWithHome(t, dir, "keybindings", "set", "quit", "Q")
	require.Equal(t, 0, code)
	_, _, code = runQuarkWithHome(t, dir, "keybindings", "set", "search", "!")
	require.Equal(t, 0, code)
	_, _, code = runQuarkWithHome(t, dir, "keybindings", "set", "send_request", "ctrl+s")
	require.Equal(t, 0, code)

	// Read config file directly.
	data, err := os.ReadFile(configPath)
	require.NoError(t, err)
	content := string(data)
	assert.Contains(t, content, "quit = \"Q\"")
	assert.Contains(t, content, "search = \"!\"")
	assert.Contains(t, content, "send_request = \"ctrl+s\"")

	// List via CLI must match.
	out, _, code := runQuarkWithHome(t, dir, "keybindings", "list")
	require.Equal(t, 0, code)
	assert.Contains(t, out, "quit")
	assert.Contains(t, out, "Q")
	assert.Contains(t, out, "search")
	assert.Contains(t, out, "!")
	assert.Contains(t, out, "send_request")
	assert.Contains(t, out, "ctrl+s")
}

// --- pane size keys ---

// "+" is also the separator in names such as ctrl+s, and "-" looks like a
// flag, so both must survive set, save and list.
func TestCLI_Keybindings_PaneSizeKeys(t *testing.T) {
	dir := t.TempDir()
	fields := func(out, action string) string {
		for _, line := range strings.Split(out, "\n") {
			if f := strings.Fields(line); len(f) == 2 && f[0] == action {
				return f[1]
			}
		}
		return ""
	}
	out, _, code := runQuarkWithHome(t, dir, "keybindings", "list")
	require.Equal(t, 0, code)
	for action, key := range map[string]string{
		"pane_wider": ">", "pane_narrower": "<", "pane_taller": "+",
		"pane_shorter": "-", "pane_reset": "=",
	} {
		assert.Equal(t, key, fields(out, action), action)
	}

	_, stderr, code := runQuarkWithHome(t, dir, "keybindings", "set", "pane_reset", "+")
	assert.NotEqual(t, 0, code, "+ is taken by pane_taller")
	assert.Contains(t, stderr, "+ is bound to pane_reset and pane_taller")

	for _, set := range [][2]string{
		{"pane_taller", "ctrl++"}, {"pane_shorter", "+"}, {"pane_reset", "-"},
	} {
		_, stderr, code = runQuarkWithHome(t, dir, "keybindings", "set", set[0], set[1])
		require.Equal(t, 0, code, stderr)
	}
	out, _, code = runQuarkWithHome(t, dir, "keybindings", "list")
	require.Equal(t, 0, code)
	assert.Equal(t, "ctrl++", fields(out, "pane_taller"))
	assert.Equal(t, "+", fields(out, "pane_shorter"))
	assert.Equal(t, "-", fields(out, "pane_reset"))
}

// The CLI must accept pane sizes the TUI saved, keep them when it rewrites
// config.toml, and name the setting when a value cannot work.
func TestCLI_ConfigPaneSizes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".quark", "config.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	sizes := "[ui]\nsidebar_width = 34\nsidebar_share = 0.4\nrequest_share = 0.625\n"
	require.NoError(t, os.WriteFile(path, []byte(sizes), 0o600))

	_, stderr, code := runQuarkWithHome(t, dir, "keybindings", "set", "quit", "Q")
	require.Equal(t, 0, code, stderr)
	assert.NotContains(t, stderr, "unknown setting")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(raw), sizes), string(raw))

	bad := "[ui]\nsidebar_width = -3\nrequest_share = 1.5\n"
	require.NoError(t, os.WriteFile(path, []byte(bad), 0o600))
	_, stderr, code = runQuarkWithHome(t, dir, "keybindings", "list")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "ui.sidebar_width")
	assert.Contains(t, stderr, "ui.request_share")
}
