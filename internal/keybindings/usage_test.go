package keybindings

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAddUsage_AccumulatesAcrossWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config")

	got, err := LoadUsage(dir)
	require.NoError(t, err)
	assert.Empty(t, got, "a missing file is an empty usage")

	require.NoError(t, AddUsage(dir, Usage{"request": {"send_request": 2}}))
	require.NoError(t, AddUsage(dir, Usage{
		"request": {"send_request": 1, "edit_url": 4},
		"env":     {"env_add": 1},
	}))

	got, err = LoadUsage(dir)
	require.NoError(t, err)
	assert.Equal(t, Usage{
		"request": {"send_request": 3, "edit_url": 4},
		"env":     {"env_add": 1},
	}, got)

	info, err := os.Stat(filepath.Join(dir, UsageFile))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestAddUsage_ConcurrentWritersKeepEveryCount(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			assert.NoError(t, AddUsage(dir, Usage{"sidebar": {"sidebar_add": 1}}))
		})
	}
	wg.Wait()
	got, err := LoadUsage(dir)
	require.NoError(t, err)
	assert.Equal(t, 8, got["sidebar"]["sidebar_add"])
}

func TestAddUsage_EmptyDeltaWritesNothing(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, AddUsage(dir, Usage{}))
	assert.NoFileExists(t, filepath.Join(dir, UsageFile))
}

func TestLoadUsage_IgnoresDamagedContent(t *testing.T) {
	for name, content := range map[string]string{
		"empty":      "",
		"not json":   "{\"request\": {",
		"wrong type": `{"request": ["send_request"]}`,
		"null":       "null",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, UsageFile)
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

			got, err := LoadUsage(dir)
			require.NoError(t, err)
			assert.Empty(t, got)

			require.NoError(t, AddUsage(dir, Usage{"request": {"edit_url": 1}}))
			got, err = LoadUsage(dir)
			require.NoError(t, err)
			assert.Equal(t, Usage{"request": {"edit_url": 1}}, got, "counting starts again")
		})
	}
}

func TestLoadUsage_DropsNonPositiveCounts(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, UsageFile),
		[]byte(`{"request": {"edit_url": -5, "edit_body": 0, "edit_auth": 2}}`), 0o600))
	got, err := LoadUsage(dir)
	require.NoError(t, err)
	assert.Equal(t, Usage{"request": {"edit_auth": 2}}, got)
}

func TestUsage_ReadAndWriteFailuresAreReported(t *testing.T) {
	// The usage path is a directory, so it can be neither read nor replaced.
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, UsageFile, "x"), 0o700))
	_, err := LoadUsage(dir)
	require.ErrorContains(t, err, "read key usage")
	require.Error(t, AddUsage(dir, Usage{"request": {"edit_url": 1}}))

	// The config directory is a file.
	notDir := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(notDir, nil, 0o600))
	require.Error(t, AddUsage(notDir, Usage{"request": {"edit_url": 1}}))
}

func TestUsage_CloneIsIndependent(t *testing.T) {
	original := Usage{"request": {"edit_url": 1}}
	clone := original.Clone()
	clone.Add("request", "edit_url", 5)
	assert.Equal(t, 1, original["request"]["edit_url"])
}
