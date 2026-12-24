//go:build e2e

package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Import a version 5 export with the binary, then send two of its requests.
func TestE2E_ImportInsomniaAndRun(t *testing.T) {
	type seen struct{ method, uri, body, key, client, zone string }
	got := make(chan seen, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- seen{r.Method, r.RequestURI, string(body), r.Header.Get("X-Garden-Key"),
			r.Header.Get("X-Client"), r.Header.Get("X-Zone")}
	}))
	defer srv.Close()

	home := t.TempDir()
	out, errOut, code := runQuarkWithHome(t, home, "import-insomnia",
		fixture(t, "insomnia", "testdata", "v5.yaml"))
	require.Zero(t, code, errOut)
	assert.Contains(t, out, `Imported 6 requests and 3 environments into "Garden"`)
	for _, want := range []string{
		`request "Watch": gRPC requests are not supported; skipped`,
		`collection: header "X-Old" is disabled and was not imported`,
		`base environment: secret variable "vault.apiToken" has no value in the file`,
	} {
		assert.Contains(t, errOut, want)
	}
	assert.NotContains(t, errOut, "hidden-")
	assert.JSONEq(t, `{"disabled_headers":[{"key":"X-Trace","value":"hidden-trace-value"}]}`,
		importedRequests(t, home, "Garden")["Add bed"].Params)

	_, errOut, code = runQuarkWithHome(t, home, "run", "Garden/Beds/List plants",
		"--var", "baseUrl="+srv.URL)
	require.Zero(t, code, errOut)
	assert.Equal(t, seen{"GET", "/beds/b-1/plants?page=1&q=red%20%26%20green", "",
		"bed-key", "quark", "north"}, <-got)

	_, errOut, code = runQuarkWithHome(t, home, "run", "Garden/Log in", "--var", "baseUrl="+srv.URL)
	require.Zero(t, code, errOut)
	assert.Equal(t, seen{"POST", "/login", "user=ada+%26+co", "", "quark", ""}, <-got)
}

func TestE2E_ImportInsomniaVersion4AndDuplicates(t *testing.T) {
	home := t.TempDir()
	file := fixture(t, "insomnia", "testdata", "v4.json")
	for _, step := range []struct {
		args  []string
		out   string
		roots []string
	}{
		{nil, `Imported 3 requests and 3 environments into "Books"`, []string{"Books", "Other"}},
		{[]string{"--on-duplicate", "skip"}, `Skipped "Books"`, []string{"Books", "Other"}},
		{[]string{"--on-duplicate", "merge"}, `into "Other" (merged)`, []string{"Books", "Other"}},
		{[]string{"--on-duplicate", "replace"}, `into "Books" (replaced)`, []string{"Books", "Other"}},
		{nil, `into "Books 1" (duplicated)`, []string{"Books", "Books 1", "Other", "Other 1"}},
	} {
		out, errOut, code := runQuarkWithHome(t, home,
			append([]string{"import-insomnia", file}, step.args...)...)
		require.Zero(t, code, errOut)
		assert.Contains(t, out, step.out)
		assert.Equal(t, step.roots, importedRootNames(t, home))
	}
}

func TestE2E_ImportInsomniaRejectsBadInputWithoutSaving(t *testing.T) {
	home := t.TempDir()
	for content, want := range map[string]string{
		"name: x\n":                             "not an Insomnia export file",
		`{"__export_format": 4, "resources": [`: "not valid",
		"type: environment.insomnia.rest/5.0\n": "only a global environment",
		"type: collection.insomnia.rest/5.0\nname: Half\ncollection:\n" +
			"  - {name: ok, url: http://a.test, method: GET}\n" +
			"  - {name: bad, url: http://a.test, method: 'NOT VALID'}\n": `request "bad"`,
	} {
		file := filepath.Join(t.TempDir(), "in.yaml")
		require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
		_, errOut, code := runQuarkWithHome(t, home, "import-insomnia", file)
		assert.NotZero(t, code)
		assert.Contains(t, errOut, want)
	}
	assert.Empty(t, importedRootNames(t, home))
}
