//go:build e2e

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installQuark copies the binary to dir, because the install channel depends on
// where quark is.
func installQuark(t *testing.T, dir string) string {
	t.Helper()
	source := binaryPath
	if override := os.Getenv("QUARK_BINARY"); override != "" {
		source = override
	}
	binary, err := os.ReadFile(source)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	target := filepath.Join(dir, filepath.Base(source))
	require.NoError(t, os.WriteFile(target, binary, 0o755))
	return target
}

// runInstalledQuark puts binDir first on PATH. A proxy that refuses connections
// keeps every request on this machine.
func runInstalledQuark(t *testing.T, quark, binDir string, args ...string) (string, int) {
	t.Helper()
	home := t.TempDir()
	cmd := exec.Command(quark, args...)
	cmd.Env = append(os.Environ(),
		"HOME="+home,
		"USERPROFILE="+home,
		"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"HTTPS_PROXY=http://127.0.0.1:1",
		"NO_PROXY=",
	)
	out, _ := cmd.CombinedOutput()
	require.NotNil(t, cmd.ProcessState, "quark did not start")
	return string(out), cmd.ProcessState.ExitCode()
}

// An npm install must be sent to npm by every command that gives update advice.
func TestCLI_UpdateAdviceForNpmInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake npm is a shell script")
	}
	binDir := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(binDir, "npm"), []byte("#!/bin/sh\necho '\"9.9.9\"'\n"), 0o755,
	))
	quark := installQuark(t,
		filepath.Join(t.TempDir(), "node_modules", "@quark-client", "quark", "bin"))
	const advice = "npm i -g @quark-client/quark@latest"

	out, code := runInstalledQuark(t, quark, binDir, "update")
	assert.Zero(t, code, out)
	assert.Contains(t, out, "To upgrade: "+advice)

	// A build without a release version cannot be compared with 9.9.9.
	out, code = runInstalledQuark(t, quark, binDir, "update", "--check")
	assert.Zero(t, code, out)
	assert.Regexp(t, "Command: "+advice+"|Could not check for updates: .*version", out)

	out, code = runInstalledQuark(t, quark, binDir, "version")
	assert.Zero(t, code, out)
	assert.NotContains(t, out, "  quark update\n")
}

func TestCLI_UpdateFailuresExitNonZero(t *testing.T) {
	quark := installQuark(t, t.TempDir())
	out, code := runInstalledQuark(t, quark, t.TempDir(), "update", "check", "--yes")
	assert.NotZero(t, code)
	assert.Contains(t, out, `invalid version "check"`)
	assert.Contains(t, out, "quark update --check")

	out, code = runInstalledQuark(t, quark, t.TempDir(), "update", "v9.9.9", "--yes")
	assert.NotZero(t, code, out)
}
