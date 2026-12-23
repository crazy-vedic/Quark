package updates_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/updates"
)

// mockSource is a test implementation of the Source interface.
type mockSource struct {
	latestVersion string
	latestErr     error
	upgradeCmd    string
	downgradeMsg  string
}

func (m *mockSource) LatestVersion(ctx context.Context) (string, error) {
	return m.latestVersion, m.latestErr
}

func (m *mockSource) IsUpdateAvailable(ctx context.Context, current string) (bool, string, error) {
	if m.latestErr != nil {
		return false, "", m.latestErr
	}
	cmp, err := updates.CompareVersions(current, m.latestVersion)
	if err != nil {
		return false, "", err
	}
	return cmp < 0, m.latestVersion, nil
}

func (m *mockSource) UpgradeCommand() string {
	return m.upgradeCmd
}

func (m *mockSource) DowngradeWarning(current, target string) string {
	return m.downgradeMsg
}

func TestVersionCheckResult_StatusMessage_Error(t *testing.T) {
	result := &updates.VersionCheckResult{
		Error: errors.New("network timeout"),
	}

	msg := result.StatusMessage()
	assert.Equal(t, "update check failed: network timeout", msg)
}

func TestVersionCheckResult_StatusMessage_UpToDate(t *testing.T) {
	result := &updates.VersionCheckResult{
		Channel:         updates.ChannelBrew,
		UpdateAvailable: false,
	}

	msg := result.StatusMessage()
	assert.Equal(t, "up to date (via brew)", msg)
}

func TestVersionCheckResult_StatusMessage_UpdateAvailableWithSelfUpdate(t *testing.T) {
	result := &updates.VersionCheckResult{
		Channel:         updates.ChannelBinary,
		Latest:          "2.0.0",
		UpdateAvailable: true,
		CanSelfUpdate:   true,
	}

	msg := result.StatusMessage()
	assert.Equal(t, "update available: 2.0.0 (run: quark update)", msg)
}

func TestVersionCheckResult_StatusMessage_UpdateAvailableRequiresCommand(t *testing.T) {
	result := &updates.VersionCheckResult{
		Channel:         updates.ChannelBrew,
		Latest:          "2.0.0",
		UpdateAvailable: true,
		CanSelfUpdate:   false,
		UpgradeCommand:  "brew upgrade quark",
	}

	msg := result.StatusMessage()
	assert.Equal(t, "update available: 2.0.0 (run: brew upgrade quark)", msg)
}

func TestVersionCheckResult_StatusBarText_NoUpdate(t *testing.T) {
	result := &updates.VersionCheckResult{
		UpdateAvailable: false,
	}

	text := result.StatusBarText()
	assert.Equal(t, "", text)
}

func TestVersionCheckResult_StatusBarText_UpdateWithSelfUpdate(t *testing.T) {
	result := &updates.VersionCheckResult{
		Latest:          "1.5.0",
		UpdateAvailable: true,
		CanSelfUpdate:   true,
	}

	text := result.StatusBarText()
	assert.Equal(t, "↑ 1.5.0 · quark update", text)
}

func TestVersionCheckResult_StatusBarText_UpdateWithCommand(t *testing.T) {
	result := &updates.VersionCheckResult{
		Latest:          "1.5.0",
		UpdateAvailable: true,
		CanSelfUpdate:   false,
		UpgradeCommand:  "brew upgrade quark",
	}

	text := result.StatusBarText()
	assert.Equal(t, "↑ 1.5.0 · brew upgrade quark", text)
}

func TestMockSource_LatestVersion(t *testing.T) {
	source := &mockSource{latestVersion: "2.0.0"}

	ver, err := source.LatestVersion(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "2.0.0", ver)
}

func TestMockSource_LatestVersion_Error(t *testing.T) {
	testErr := errors.New("network error")
	source := &mockSource{latestErr: testErr}

	_, err := source.LatestVersion(context.Background())
	assert.Equal(t, testErr, err)
}

func TestMockSource_IsUpdateAvailable(t *testing.T) {
	tests := []struct {
		name    string
		current string
		latest  string
		want    bool
	}{
		{name: "update available", current: "1.0.0", latest: "2.0.0", want: true},
		{name: "already latest", current: "2.0.0", latest: "2.0.0", want: false},
		{name: "newer installed", current: "3.0.0", latest: "2.0.0", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := &mockSource{latestVersion: tt.latest}
			available, latest, err := source.IsUpdateAvailable(context.Background(), tt.current)

			require.NoError(t, err)
			assert.Equal(t, tt.want, available)
			assert.Equal(t, tt.latest, latest)
		})
	}
}

func TestMockSource_IsUpdateAvailable_Error(t *testing.T) {
	testErr := errors.New("check failed")
	source := &mockSource{latestErr: testErr}

	_, _, err := source.IsUpdateAvailable(context.Background(), "1.0.0")
	assert.Equal(t, testErr, err)
}

func TestMockSource_UpgradeCommand(t *testing.T) {
	source := &mockSource{upgradeCmd: "apt upgrade quark"}

	cmd := source.UpgradeCommand()
	assert.Equal(t, "apt upgrade quark", cmd)
}

func TestMockSource_DowngradeWarning(t *testing.T) {
	source := &mockSource{downgradeMsg: "warning: downgrading"}

	msg := source.DowngradeWarning("2.0.0", "1.0.0")
	assert.Equal(t, "warning: downgrading", msg)
}

func TestVersionCheckResult_Timing(t *testing.T) {
	now := time.Now()
	result := &updates.VersionCheckResult{
		CheckedAt: now,
	}

	assert.WithinDuration(t, now, result.CheckedAt, time.Second)
}

// fakeCommand puts an executable called name first on PATH. It prints output,
// exits with exitCode, and records its arguments, one per line, in the
// returned file.
func fakeCommand(t *testing.T, name, output string, exitCode string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell script as the fake command")
	}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	outFile := filepath.Join(dir, "output")
	require.NoError(t, os.WriteFile(outFile, []byte(output), 0o600))
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > '" + argsFile + "'\n" +
		"cat '" + outFile + "'\n" +
		"exit " + exitCode + "\n"
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755)) //nolint:gosec // fake executable
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

type packageManager struct {
	command string
	source  updates.Source
	args    string
	// output is what the real tool prints when version 1.2.3 is the latest.
	output string
}

func packageManagers() map[string]packageManager {
	return map[string]packageManager{
		"apt": {
			command: "apt-cache",
			source:  updates.NewAptSource("quark"),
			args:    "policy\nquark\n",
			output: "quark:\n  Installed: 1.0.0\n  Candidate: 1.2.3\n  Version table:\n" +
				"     1.2.3 500\n        500 https://example.test/apt stable/main amd64 Packages\n" +
				" *** 1.0.0 100\n        100 /var/lib/dpkg/status\n",
		},
		"brew": {
			command: "brew",
			source:  updates.NewBrewSource("crazy-vedic/quark", "quark"),
			args:    "info\n--json=v2\ncrazy-vedic/quark/quark\n",
			output:  `{"formulae":[{"name":"quark","versions":{"stable":"1.2.3"}}],"casks":[]}`,
		},
		"npm": {
			command: "npm",
			source:  updates.NewNpmSource("@quark-client/quark"),
			args:    "view\n@quark-client/quark\nversion\n--json\n",
			output:  "\"1.2.3\"\n",
		},
		"winget": {
			command: "winget",
			source:  updates.NewWingetSource("Quark.Quark"),
			args:    "show\n--id\nQuark.Quark\n--exact\n--source\nwinget\n",
			output: "Found Quark [Quark.Quark]\r\nVersion: 1.2.3\r\nPublisher: Quark\r\n" +
				"Installer:\r\n  Installer Type: portable (zip)\r\n",
		},
	}
}

func TestPackageManagerSources_LatestVersion(t *testing.T) {
	for name, pm := range packageManagers() {
		t.Run(name, func(t *testing.T) {
			argsFile := fakeCommand(t, pm.command, pm.output, "0")

			got, err := pm.source.LatestVersion(context.Background())
			require.NoError(t, err)
			assert.Equal(t, "v1.2.3", got)

			args, err := os.ReadFile(argsFile)
			require.NoError(t, err)
			assert.Equal(t, pm.args, string(args))
		})
	}
}

func TestPackageManagerSources_IsUpdateAvailable(t *testing.T) {
	for name, pm := range packageManagers() {
		t.Run(name, func(t *testing.T) {
			fakeCommand(t, pm.command, pm.output, "0")

			for current, want := range map[string]bool{
				"v1.0.0": true,
				"v1.2.3": false,
				"v2.0.0": false,
			} {
				available, latest, err := pm.source.IsUpdateAvailable(context.Background(), current)
				require.NoError(t, err, current)
				assert.Equal(t, want, available, current)
				assert.Equal(t, "v1.2.3", latest, current)
			}

			_, _, err := pm.source.IsUpdateAvailable(context.Background(), "not-a-version")
			require.Error(t, err)
		})
	}
}

func TestPackageManagerSources_CommandFails(t *testing.T) {
	for name, pm := range packageManagers() {
		t.Run(name, func(t *testing.T) {
			// Valid output with a failing exit status must not be trusted.
			fakeCommand(t, pm.command, pm.output, "1")

			_, err := pm.source.LatestVersion(context.Background())
			require.Error(t, err)
			available, _, err := pm.source.IsUpdateAvailable(context.Background(), "v1.0.0")
			require.Error(t, err)
			assert.False(t, available)
		})
	}
}

func TestPackageManagerSources_CommandMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for name, pm := range packageManagers() {
		t.Run(name, func(t *testing.T) {
			_, err := pm.source.LatestVersion(context.Background())
			require.Error(t, err)
		})
	}
}

func TestPackageManagerSources_UnusableOutput(t *testing.T) {
	tests := []struct {
		name, manager, output, wantErr string
	}{
		{"apt has no candidate", "apt", "quark:\n  Candidate: (none)\n", "not in apt lists"},
		{"apt knows no package", "apt", "", "could not parse"},
		{"brew prints invalid JSON", "brew", "Error", "failed to parse"},
		{"brew finds no formula", "brew", `{"formulae":[]}`, "formula not found"},
		{
			"brew has no stable version",
			"brew",
			`{"formulae":[{"versions":{}}]}`,
			"no stable version",
		},
		{"npm prints nothing", "npm", "\n", "empty version"},
		{"npm prints an empty string", "npm", "\"\"\n", "empty version"},
		{"winget has no version", "winget", "No package found\n", "could not parse version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pm := packageManagers()[tt.manager]
			fakeCommand(t, pm.command, tt.output, "0")

			_, err := pm.source.LatestVersion(context.Background())
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}
