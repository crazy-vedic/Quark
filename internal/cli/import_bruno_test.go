package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/exec"
)

var brunoShop = filepath.Join("..", "bruno", "testdata", "shop")

func TestImportBrunoStoresAWorkingCollection(t *testing.T) {
	st := newOpenAPIStore(t)
	cmd := NewImportBrunoCmd(st, NewDebugLogger(nil))
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{brunoShop, "-n", "Mine"})
	require.NoError(t, cmd.Execute())
	assert.Equal(t, "Imported 6 requests and 4 environments into \"Mine\"\n", out.String())
	assert.Contains(t, errOut.String(), `Warning: request "Log in": header "X-Trace" is disabled`)

	// Folder auth, headers and variables reach the request that is sent.
	ctx := context.Background()
	cols, err := st.ListCollections(ctx)
	require.NoError(t, err)
	for _, col := range cols {
		if col.Name != "Order desk" {
			continue
		}
		reqs, err := st.ListRequests(ctx, col.ID)
		require.NoError(t, err)
		require.Equal(t, "Find order", reqs[0].Name)
		merged, err := exec.ApplyCollectionDefaults(ctx, st, reqs[0])
		require.NoError(t, err)
		vars, global, err := exec.ResolveEnvVars(ctx, st, col.ID)
		require.NoError(t, err)
		vars["orderId"] = "7"
		sent, err := exec.InterpolateRequest(merged, vars, global)
		require.NoError(t, err)
		assert.Equal(t, "http://shop.test/orders/7/lines?page=1&sort=asc", sent.URL)
		assert.JSONEq(t, `{"X-Client":["quark"],"X-Desk":["orders"]}`, sent.Headers)
		assert.JSONEq(t, `{"in":"header","name":"X-Shop-Key","value":"desk-key"}`, sent.AuthConfig)
		return
	}
	require.Fail(t, "folder not imported")
}

func TestImportBrunoErrorsAndCompletion(t *testing.T) {
	st := newOpenAPIStore(t)
	for _, args := range [][]string{{t.TempDir()}, {brunoShop, "--on-duplicate", "x"}, {}} {
		cmd := NewImportBrunoCmd(st, NewDebugLogger(nil))
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs(args)
		require.Error(t, cmd.Execute())
	}
	assert.Empty(t, rootNames(t, st))
	_, directive := NewImportBrunoCmd(st, nil).ValidArgsFunction(nil, nil, "")
	assert.Equal(t, cobra.ShellCompDirectiveFilterDirs, directive)
}
