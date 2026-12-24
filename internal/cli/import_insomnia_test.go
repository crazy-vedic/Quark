package cli

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImportInsomnia(t *testing.T) {
	st := newOpenAPIStore(t)
	run := func(args ...string) (string, string, error) {
		cmd := NewImportInsomniaCmd(st, NewDebugLogger(nil))
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), errOut.String(), err
	}
	v4 := filepath.Join("..", "insomnia", "testdata", "v4.json")
	_, _, err := run(v4, "-n", "One name")
	require.ErrorContains(t, err, "the file holds 2")
	_, _, err = run(v4, "--on-duplicate", "x")
	require.ErrorContains(t, err, "invalid --on-duplicate")
	_, _, err = run(filepath.Join(t.TempDir(), "missing.json"))
	require.Error(t, err)
	assert.Empty(t, rootNames(t, st))

	out, errOut, err := run(v4)
	require.NoError(t, err)
	assert.Contains(t, out, `into "Books"`)
	assert.Contains(t, out, `Imported 1 requests and 0 environments into "Other"`)
	assert.Contains(t, errOut, `Warning: request "Send file": auth type "hawk" is not supported`)

	out, _, err = run(filepath.Join("..", "insomnia", "testdata", "v5.yaml"), "-n", "Plot")
	require.NoError(t, err)
	assert.Equal(t, "Imported 6 requests and 3 environments into \"Plot\"\n", out)

	exts, directive := NewImportInsomniaCmd(st, nil).ValidArgsFunction(nil, nil, "")
	assert.Equal(t, cobra.ShellCompDirectiveFilterFileExt, directive)
	assert.Contains(t, exts, "yaml")
}
