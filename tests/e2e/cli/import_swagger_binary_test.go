//go:build e2e

package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 'import-openapi' accepts Swagger 2.0, and the requests can be sent.
func TestE2E_ImportSwagger2AndRun(t *testing.T) {
	type seen struct{ method, uri, body, contentType, trace string }
	got := make(chan seen, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- seen{r.Method, r.RequestURI, string(body), r.Header.Get("Content-Type"),
			r.Header.Get("X-Trace")}
	}))
	defer srv.Close()

	home := t.TempDir()
	spec := fixture(t, "openapi", "testdata", "swagger.json")
	out, errOut, code := runQuarkWithHome(t, home, "import-openapi", spec, "-n", "Depot")
	require.Zero(t, code, errOut)
	assert.Contains(t, out, `Imported 8 requests (1 folders) into "Depot"`)
	assert.Contains(t, errOut, `file field "image" has no file`)
	assert.Contains(t, errOut, `security scheme "oauth" (oauth2) is not supported`)

	send := func(request string) seen {
		_, errOut, code := runQuarkWithHome(t, home, "run", request, "--var", "baseUrl="+srv.URL,
			"--var", "username=ada", "--var", "password=pw")
		require.Zero(t, code, errOut)
		return <-got
	}
	crate := send("Depot/crates/Add crate")
	assert.JSONEq(t, `{"label":"Apples","weight":12.5,"lid":{"open":false}}`, crate.body)
	assert.Equal(t, "/sites/s-1/crates", crate.uri)
	assert.Equal(t, "t-1", crate.trace)
	assert.Equal(t, seen{"POST", "/labels", "text=Top+%26+bottom&copies=2",
		"application/x-www-form-urlencoded", ""}, send("Depot/Print label"))

	out, _, code = runQuarkWithHome(t, home, "import-openapi", spec, "-n", "Depot",
		"--on-duplicate", "skip")
	assert.Zero(t, code)
	assert.Contains(t, out, `Skipped "Depot"`)
}
