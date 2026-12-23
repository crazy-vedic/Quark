package exec_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/exec"
)

func heldResult(t *testing.T) (*exec.ExecuteResult, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "body")
	require.NoError(t, os.WriteFile(path, []byte("body"), 0o600))
	return &exec.ExecuteResult{TempPath: path}, path
}

func TestHoldTempFile_DefersCleanupUntilLastRelease(t *testing.T) {
	result, path := heldResult(t)
	first := result.HoldTempFile()
	second := result.HoldTempFile()

	require.NoError(t, result.Cleanup())
	assert.Empty(t, result.TempPath, "the owner is done with the file")
	require.FileExists(t, path)

	first()
	first() // a repeated release must not count for the other reader
	require.FileExists(t, path)
	second()
	assert.NoFileExists(t, path)
}

func TestHoldTempFile_ReleaseBeforeCleanupKeepsFile(t *testing.T) {
	result, path := heldResult(t)
	result.HoldTempFile()()
	require.FileExists(t, path, "releasing a hold does not end the response")
	require.NoError(t, result.Cleanup())
	assert.NoFileExists(t, path)
}

func TestHoldTempFile_NoTempFile(t *testing.T) {
	result := &exec.ExecuteResult{Body: []byte("in memory")}
	release := result.HoldTempFile()
	release()
	assert.Equal(t, "in memory", string(result.Body))
}
