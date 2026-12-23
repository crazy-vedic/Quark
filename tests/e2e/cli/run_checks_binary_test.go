//go:build e2e

package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/store"
)

// quark test fails a request whose post-response script has a failed check.
func TestCLI_TestFailsWhenScriptCheckFails(t *testing.T) {
	home, colID := setupHomeWithCollection(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	seedRequest(t, home, colID, &domain.Request{
		Name: "good", Method: "GET", URL: srv.URL, SortOrder: 1,
		PostScript: "assert(res.status === 200, 'is ok');",
	})
	seedRequest(t, home, colID, &domain.Request{
		Name: "bad", Method: "GET", URL: srv.URL, SortOrder: 2,
		PostScript: "assert(res.status === 201, 'is created');",
	})
	seedRequest(t, home, colID, &domain.Request{
		Name: "throws", Method: "GET", URL: srv.URL, SortOrder: 3,
		PostScript: "throw new Error('kaput');",
	})

	out, errOut, code := runQuarkWithHome(t, home, "test", "API", "--format", "tap")
	assert.NotEqual(t, 0, code, "a failed script check must fail the run")
	assert.Contains(t, errOut, "2 of 3 requests failed")
	assert.Contains(t, out, "\nok 1 - API/good\n")
	assert.Contains(t, out, "\nnot ok 2 - API/bad\n")
	assert.Contains(t, out, "assert: is created: condition was false")
	assert.Contains(t, out, "\nnot ok 3 - API/throws\n")
	assert.Contains(t, out, "kaput")
}

// quark test sends the auth and headers a request inherits from its collection
// and parent collections, with variables filled in, as quark run does.
func TestCLI_TestAppliesCollectionAuthAndHeaders(t *testing.T) {
	home, colID := setupHomeWithCollection(t)
	var mu sync.Mutex
	got := map[string]http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got[r.URL.Path] = r.Header.Clone()
	}))
	t.Cleanup(srv.Close)

	childID := seedCollection(t, home, "Users", colID, "")
	withStore(t, home, func(st *store.Store) {
		ctx := context.Background()
		col, err := st.ResolveCollectionPath(ctx, "API")
		require.NoError(t, err)
		col.AuthType = domain.AuthTypeBearer
		col.AuthConfig = `{"token":"team-token"}`
		col.Headers = `{"X-Team":"core"}`
		require.NoError(t, st.SaveCollection(ctx, col))
	})
	seedRequest(t, home, colID, &domain.Request{
		Name: "root", Method: "GET", URL: srv.URL + "/root", AuthType: domain.AuthTypeInherit,
	})
	seedRequest(t, home, childID, &domain.Request{
		Name: "nested", Method: "GET", URL: srv.URL + "/nested", AuthType: domain.AuthTypeInherit,
	})

	out, errOut, code := runQuarkWithHome(t, home, "test", "API")
	assert.Equal(t, 0, code, "stdout: %s\nstderr: %s", out, errOut)
	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{"/root", "/nested"} {
		assert.Equal(t, "Bearer team-token", got[path].Get("Authorization"), path)
		assert.Equal(t, "core", got[path].Get("X-Team"), path)
	}
}

// A streamed response is judged like any other: quark run reports extractions,
// assertions, script checks and console output, and a failed check fails it.
func TestCLI_RunStreamReportsChecksAndLogs(t *testing.T) {
	status := func(want string) string {
		return domain.EncodeAssertions([]domain.Assertion{
			{Kind: domain.AssertStatus, Op: "=", Value: want},
		})
	}
	tests := []struct {
		name       string
		assertions string
		script     string
		wantFail   bool
		want       []string
	}{
		{
			name: "passing", assertions: status("200"),
			script: "console.log('saw ' + res.status); assert(res.body.includes('tick'), 'has tick');",
			want:   []string{"Console: saw 200", "Assert PASS: status = 200", "Script PASS: assert: has tick"},
		},
		{
			name: "failed-assertion", assertions: status("201"), wantFail: true,
			want: []string{"Assert FAIL: status = 201", "1 of 1 assertions failed"},
		},
		{
			name: "failed-script", script: "assert(false, 'nope');", wantFail: true,
			want: []string{"Script FAIL: assert: nope", "1 of 1 script checks failed"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			home, colID := setupHomeWithCollection(t)
			srv := newEventStreamServer(t, http.StatusOK, func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, "data: tick\n\n")
			})
			seedRequest(t, home, colID, &domain.Request{
				Name: tc.name, Method: "GET", URL: srv.URL,
				Assertions: tc.assertions, PostScript: tc.script,
				Extractions: domain.EncodeExtractions([]domain.Extraction{
					{Variable: "kind", Source: domain.ExtractFromHeader, Path: "Content-Type"},
				}),
			})

			out, errOut, code := runQuarkWithHome(t, home, "run", "API/"+tc.name)
			assert.Equal(t, tc.wantFail, code != 0, "exit code %d", code)
			assert.Equal(t, "tick\n", out, "stdout carries only the events")
			assert.Contains(t, errOut, "Extracted: kind")
			for _, want := range tc.want {
				assert.Contains(t, errOut, want)
			}
		})
	}
}
