//go:build e2e

package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/store"
)

const disabledHeaderParams = `{"disabled_headers":[{"key":"X-Off","value":"hidden"},{"key":"X-Tag","value":"one"}]}`

// onlyRequest returns the single request stored under collection name.
func onlyRequest(t *testing.T, home, name string) *domain.Request {
	t.Helper()
	var req *domain.Request
	col := importedCollections(t, home)[name]
	require.NotNil(t, col, "collection %q", name)
	withHomeStore(t, home, func(st *store.Store) {
		reqs, err := st.ListRequests(context.Background(), col.ID)
		require.NoError(t, err)
		require.Len(t, reqs, 1)
		req = reqs[0]
	})
	return req
}

// A disabled header is not sent by run and not printed by export-curl.
func TestCLI_DisabledHeadersAreNotSent(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
	}))
	t.Cleanup(srv.Close)
	home, colID := setupHomeWithCollection(t)
	seedRequest(t, home, colID, &domain.Request{
		Name: "Tagged", Method: http.MethodGet, URL: srv.URL,
		Headers: `{"X-Tag":["two"]}`, Params: disabledHeaderParams,
	})

	_, errOut, code := runQuarkWithHome(t, home, "run", "API/Tagged")
	require.Equal(t, 0, code, errOut)
	assert.Equal(t, []string{"two"}, got.Values("X-Tag"))
	assert.Empty(t, got.Values("X-Off"))

	out, errOut, code := runQuarkWithHome(t, home, "request", "export-curl", "API/Tagged")
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "-H 'X-Tag: two'")
	assert.NotContains(t, out, "X-Tag: one")
	assert.NotContains(t, out, "X-Off")
}

// Disabled headers survive export and import as files and as Postman JSON.
func TestCLI_DisabledHeadersSurviveExportAndImport(t *testing.T) {
	src, colID := setupHomeWithCollection(t)
	seedRequest(t, src, colID, &domain.Request{
		Name: "Tagged", Method: http.MethodGet, URL: "https://api.example.test/",
		Headers: `{"X-Tag":["two"]}`, Params: disabledHeaderParams,
	})

	check := func(t *testing.T, home, name string) {
		t.Helper()
		req := onlyRequest(t, home, name)
		assert.JSONEq(t, `{"X-Tag":"two"}`, req.Headers)
		assert.JSONEq(t, disabledHeaderParams, req.Params)
	}

	t.Run("files", func(t *testing.T) {
		dir := t.TempDir()
		_, errOut, code := runQuarkWithHome(t, src, "export", "API", dir)
		require.Equal(t, 0, code, errOut)
		dst, _ := setupHomeWithCollection(t)
		_, errOut, code = runQuarkWithHome(t, dst, "import", "dir", dir, "-n", "Copy")
		require.Equal(t, 0, code, errOut)
		check(t, dst, "Copy")
	})

	t.Run("postman", func(t *testing.T) {
		out, errOut, code := runQuarkWithHome(t, src, "export-postman", "API")
		require.Equal(t, 0, code, errOut)
		assert.Contains(t, out, `"disabled": true`)
		file := filepath.Join(t.TempDir(), "api.postman_collection.json")
		require.NoError(t, os.WriteFile(file, []byte(out), 0o600))
		dst, _ := setupHomeWithCollection(t)
		_, errOut, code = runQuarkWithHome(t, dst, "import-postman", file, "-n", "Copy")
		require.Equal(t, 0, code, errOut)
		check(t, dst, "Copy")
	})
}
