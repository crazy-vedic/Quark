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
	first := exec.HoldTempFile(result.TempPath)
	second := exec.HoldTempFile(result.TempPath)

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
	exec.HoldTempFile(result.TempPath)()
	require.FileExists(t, path, "releasing a hold does not end the response")
	require.NoError(t, result.Cleanup())
	assert.NoFileExists(t, path)
}

func TestHoldTempFile_NoTempFile(t *testing.T) {
	result := &exec.ExecuteResult{Body: []byte("in memory")}
	release := exec.HoldTempFile(result.TempPath)
	release()
	assert.Equal(t, "in memory", string(result.Body))
}

// A hold taken after Cleanup counts while an earlier hold keeps the file.
func TestHoldTempFile_OnExpiredFileThatIsStillHeld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body")
	require.NoError(t, os.WriteFile(path, []byte("body"), 0o600))
	result := &exec.ExecuteResult{TempPath: path}
	first := exec.HoldTempFile(path)
	require.NoError(t, result.Cleanup())
	second := exec.HoldTempFile(path)
	first()
	assert.FileExists(t, path)
	second()
	assert.NoFileExists(t, path)
}
