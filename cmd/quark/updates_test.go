package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const runAsQuarkEnv = "QUARK_TEST_RUN_AS_QUARK"

// TestMain lets a copy of the test binary act as quark. The install channel is
// detected from the path of the running executable, so the update commands need
// a real process at the right path.
func TestMain(m *testing.M) {
	if os.Getenv(runAsQuarkEnv) == "1" {
		Version = "v1.0.0"
		main()
		return
	}
	os.Exit(m.Run())
}

// runInstalledQuark copies the test binary to dir and runs it as quark. binDir
// goes first on PATH. The proxy refuses connections, so nothing leaves the machine.
func runInstalledQuark(t *testing.T, dir, binDir string, args ...string) (string, int) {
	t.Helper()
	self, err := os.Executable()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	target := filepath.Join(dir, "quark")
	src, err := os.Open(self)
	require.NoError(t, err)
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY, 0o755)
	require.NoError(t, err)
	_, err = io.Copy(dst, src)
	require.NoError(t, err)
	require.NoError(t, dst.Close())

	cmd := exec.Command(target, append([]string{"--config", t.TempDir()}, args...)...)
	cmd.Env = append(os.Environ(),
		runAsQuarkEnv+"=1",
		"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"HTTPS_PROXY=http://127.0.0.1:1",
		"NO_PROXY=",
	)
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		require.NoError(t, err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

// npm installs must be told about npm, by every command that gives advice.
func TestUpdateCommands_NpmInstall(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("the fake npm is a shell script")
	}
	binDir := t.TempDir()
	npm := filepath.Join(binDir, "npm")
	//nolint:gosec // G306: the fake npm must be executable
	require.NoError(t, os.WriteFile(npm, []byte("#!/bin/sh\necho '\"9.9.9\"'\n"), 0o755))
	for name, args := range map[string][]string{
		"version":        {"version"},
		"update --check": {"update", "--check"},
		"update":         {"update"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "node_modules", "@quark-client", "quark", "bin")
			out, code := runInstalledQuark(t, dir, binDir, args...)
			assert.Zero(t, code)
			assert.Contains(t, out, "npm i -g @quark-client/quark@latest")
			assert.NotContains(t, out, "  quark update\n")
		})
	}
}

// Scripts rely on the exit code to see that an update did not happen.
func TestUpdateCommand_FailureExitsNonZero(t *testing.T) {
	for name, args := range map[string][]string{
		"download fails":     {"update", "v9.9.9", "--yes"},
		"latest check fails": {"update", "--yes"},
	} {
		t.Run(name, func(t *testing.T) {
			out, code := runInstalledQuark(t, t.TempDir(), t.TempDir(), args...)
			assert.NotZero(t, code, out)
		})
	}
}

// "check" is not a version. It must be refused before anything is downloaded.
func TestUpdateCommand_RejectsAnInvalidVersion(t *testing.T) {
	out, code := runInstalledQuark(t, t.TempDir(), t.TempDir(), "update", "check", "--yes")
	assert.NotZero(t, code)
	assert.Contains(t, out, `invalid version "check"`)
	assert.Contains(t, out, "--check")
	assert.NotContains(t, out, "Updating from")
}
