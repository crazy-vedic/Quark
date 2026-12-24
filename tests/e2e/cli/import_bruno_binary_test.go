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

	"github.com/crazy-vedic/quark/internal/store"
)

// fixture returns the absolute path of a fixture of an internal package; the
// binary runs in another working directory.
func fixture(t *testing.T, elem ...string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join(append([]string{"..", "..", "..", "internal"}, elem...)...))
	require.NoError(t, err)
	return path
}

// importedRootNames lists the root collections of home.
func importedRootNames(t *testing.T, home string) []string {
	t.Helper()
	st, err := store.New(filepath.Join(home, ".quark", "quark.db"), store.WithCacheSize(100))
	require.NoError(t, err)
	defer st.Close()
	all, err := st.ListCollections(context.Background())
	require.NoError(t, err)
	var names []string
	for _, c := range all {
		if c.ParentID == "" {
			names = append(names, c.Name)
		}
	}
	return names
}

// Import a Bruno collection with the binary, then send one of its requests:
// what arrives must be what Bruno would have sent.
func TestE2E_ImportBrunoAndRun(t *testing.T) {
	type seen struct{ method, uri, key, client, desk string }
	got := make(chan seen, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got <- seen{r.Method, r.RequestURI, r.Header.Get("X-Shop-Key"),
			r.Header.Get("X-Client"), r.Header.Get("X-Desk")}
	}))
	defer srv.Close()

	home := t.TempDir()
	out, errOut, code := runQuarkWithHome(t, home, "import-bruno", fixture(t, "bruno", "testdata", "shop"))
	require.Zero(t, code, errOut)
	assert.Contains(t, out, `Imported 6 requests and 4 environments into "Shop API"`)
	for _, want := range []string{
		`collection: header "X-Debug" is disabled and was not imported`,
		`request "Orders/Stream": grpc requests are not supported; skipped`,
		`environment "Local": secret variable "apiToken" has no value`,
		`request "Orders/Upload": the file it sends is outside the collection directory`,
	} {
		assert.Contains(t, errOut, want)
	}
	assert.NotContains(t, errOut, "secret-trace-value")
	assert.NotContains(t, errOut, "pw-digest")

	assert.NotContains(t, errOut, "X-Trace", "a disabled request header is kept, not dropped")
	assert.JSONEq(t, `{"disabled_headers":[{"key":"X-Trace","value":"secret-trace-value"}]}`,
		importedRequests(t, home, "Shop API")["Log in"].Params)

	_, errOut, code = runQuarkWithHome(t, home, "run", "Shop API/Order desk/Find order",
		"--var", "baseUrl="+srv.URL, "--var", "orderId=o-1")
	require.Zero(t, code, errOut)
	assert.Equal(t, seen{"GET", "/orders/o-1/lines?page=1&sort=asc", "desk-key", "quark", "orders"},
		<-got)
}

func TestE2E_ImportBrunoDuplicateActions(t *testing.T) {
	home := t.TempDir()
	shop := fixture(t, "bruno", "testdata", "shop")
	for _, step := range []struct {
		args  []string
		out   string
		roots []string
	}{
		{nil, `into "Shop API"`, []string{"Shop API"}},
		{[]string{"--on-duplicate", "skip"}, `Skipped "Shop API" (6 requests)`, []string{"Shop API"}},
		{[]string{"--on-duplicate", "merge"}, `(merged), 6 already present`, []string{"Shop API"}},
		{[]string{"--on-duplicate", "replace"}, `(replaced)`, []string{"Shop API"}},
		{nil, `into "Shop API 1" (duplicated)`, []string{"Shop API", "Shop API 1"}},
	} {
		out, errOut, code := runQuarkWithHome(t, home,
			append([]string{"import-bruno", shop}, step.args...)...)
		require.Zero(t, code, errOut)
		assert.Contains(t, out, step.out)
		assert.Equal(t, step.roots, importedRootNames(t, home))
	}
	_, errOut, code := runQuarkWithHome(t, home, "import-bruno", shop, "--on-duplicate", "x")
	assert.NotZero(t, code)
	assert.Contains(t, errOut, "must be replace, duplicate, merge, or skip")
}

func TestE2E_ImportBrunoRejectsBadInputWithoutSaving(t *testing.T) {
	home := t.TempDir()
	dir := t.TempDir()
	write := func(name, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	_, errOut, code := runQuarkWithHome(t, home, "import-bruno", dir)
	assert.NotZero(t, code)
	assert.Contains(t, errOut, "bruno.json was not found")

	write("bruno.json", `{"name":"Broken","type":"collection"}`)
	write("a.bru", "get {\n  url: http://a.test\n}\n")
	write("b.bru", "get {\n  url: http://b.test\n")
	_, errOut, code = runQuarkWithHome(t, home, "import-bruno", dir)
	assert.NotZero(t, code)
	assert.Contains(t, errOut, "b.bru: line")
	assert.Empty(t, importedRootNames(t, home), "a bad file must not leave half a collection")

	write("opencollection.yml", "opencollection: 1.0.0\n")
	_, errOut, code = runQuarkWithHome(t, home, "import-bruno", dir)
	assert.NotZero(t, code)
	assert.Contains(t, errOut, "export it as a Postman collection")
}
