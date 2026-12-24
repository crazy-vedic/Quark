package exec

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
)

func writeEnvFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	return path
}

func TestExternalSources_Load(t *testing.T) {
	t.Setenv("QUARK_TEST_SHELL", "from=shell")
	first, second := writeEnvFile(t, "A=1\nB=1"), writeEnvFile(t, "B=2")

	var vars Variables
	require.NoError(t, ExternalSources{Files: []string{first, second}}.Load(&vars))
	assert.Equal(t, map[string]string{"A": "1", "B": "2"}, vars.Files, "a later file wins")
	assert.Nil(t, vars.Shell, "the shell is only read when asked")

	require.NoError(t, ExternalSources{Shell: true}.Load(&vars))
	assert.Empty(t, vars.Files)
	assert.Equal(t, "from=shell", vars.Shell["QUARK_TEST_SHELL"])

	missing := filepath.Join(t.TempDir(), "nope.env")
	err := ExternalSources{Files: []string{missing}}.Load(&vars)
	require.ErrorIs(t, err, os.ErrNotExist)
	broken := writeEnvFile(t, "oops")
	err = ExternalSources{Files: []string{broken}}.Load(&vars)
	require.EqualError(t, err, "env file "+broken+": line 1: expected NAME=value")
}

// Each source wins over all the ones after it.
func TestInterpolate_Precedence(t *testing.T) {
	source := func(name string) map[string]string { return map[string]string{"V": name} }
	vars := Variables{
		Named: source("named"), Files: source("file"), Collection: source("collection"),
		Global: source("global"), Shell: source("shell"),
	}
	value := func() string {
		out, err := Interpolate(&domain.Request{URL: "{{V}}"}, vars)
		require.NoError(t, err)
		return out.URL
	}
	assert.Equal(t, "named", value())
	vars.Named = nil
	assert.Equal(t, "file", value())
	vars.Files = nil
	assert.Equal(t, "collection", value())
	vars.Collection = nil
	assert.Equal(t, "global", value())
	vars.Global = nil
	assert.Equal(t, "shell", value())
	vars.Shell = nil
	_, err := Interpolate(&domain.Request{URL: "{{V}}"}, vars)
	require.ErrorIs(t, err, ErrUnresolvedVariable)
}

const hostileValue = "p\"w\\d &=%+ü\n{{A}}\t<x>"

// An external value is encoded for each field exactly as a stored one is.
func TestInterpolate_ExternalValueMatchesStoredValue(t *testing.T) {
	multipart, err := domain.MarshalMultipartParts([]domain.MultipartPart{
		{Name: "f", Value: "{{S}}"}, {Name: "g", File: "{{S}}"},
	})
	require.NoError(t, err)
	graphql, err := domain.MarshalGraphQLBody(
		domain.GraphQLBody{Query: "q({{S}})", Variables: `{"a":1}`},
	)
	require.NoError(t, err)
	for bodyType, body := range map[string]string{
		"":                            `raw {{S}} {{ S | S }} \{{S}}`,
		domain.BodyTypeJSON:           `{"a":"{{S}}"}`,
		domain.BodyTypeFormURLEncoded: "a={{S}}&b=1",
		domain.BodyTypeMultipart:      multipart,
		domain.BodyTypeGraphQL:        graphql,
	} {
		req := &domain.Request{
			URL: "https://x.test/{{S}}?k={{S}}", BodyType: bodyType, Body: body,
			Headers:    `{"X-One":"a {{S}} b","X-Many":["{{S}}","c"]}`,
			AuthType:   domain.AuthTypeBearer,
			AuthConfig: `{"token":"{{S}}"}`,
		}
		stored, err := Interpolate(req, Variables{Global: map[string]string{"S": hostileValue}})
		require.NoError(t, err, bodyType)
		assert.Nil(t, stored.External)
		external, err := Interpolate(req, Variables{Files: map[string]string{"S": hostileValue}})
		require.NoError(t, err, bodyType)
		require.NotNil(t, external.External)

		assert.Equal(t, stored.URL, external.URL, bodyType)
		assert.Equal(t, stored.Body, external.Body, bodyType)
		assert.JSONEq(t, stored.Headers, external.Headers, bodyType)
		assert.JSONEq(t, stored.AuthConfig, external.AuthConfig, bodyType)

		recorded, names := recordedRequest(external)
		assert.Equal(t, []string{"S"}, names)
		assert.Equal(t, req.URL, recorded.URL)
		assert.JSONEq(t, req.Headers, recorded.Headers)
		assert.JSONEq(t, req.AuthConfig, recorded.AuthConfig)
		for _, field := range []string{recorded.URL, recorded.Headers, recorded.AuthConfig, recorded.Body} {
			assert.NotContains(t, field, `w\\d`)
			assert.NotContains(t, field, `w\d`)
			assert.NotContains(t, field, "w%5Cd")
		}

		// A replay sends what the first run sent.
		replay, err := RestoreExternal(
			recorded,
			names,
			Variables{Files: map[string]string{"S": hostileValue}},
		)
		require.NoError(t, err)
		assert.Equal(t, external.URL, replay.URL, bodyType)
		assert.Equal(t, external.Headers, replay.Headers, bodyType)
		assert.Equal(t, external.AuthConfig, replay.AuthConfig, bodyType)
		if bodyType != "" { // a literal {{S}} next to a replaced one is filled in too
			assert.Equal(t, external.Body, replay.Body, bodyType)
		}
		again, _ := recordedRequest(replay)
		assert.Equal(t, recorded.Body, again.Body, "a replay is recorded without the value too")
	}
}

// Only what came from outside is masked: the same text elsewhere stays.
func TestRecordedRequest_KeepsEqualText(t *testing.T) {
	req := &domain.Request{URL: "http://127.0.0.1:80/v1?limit={{LIMIT}}", Body: "1"}
	out, err := Interpolate(req, Variables{Files: map[string]string{"LIMIT": "1"}})
	require.NoError(t, err)
	assert.Equal(t, "http://127.0.0.1:80/v1?limit=1", out.URL)
	recorded, _ := recordedRequest(out)
	assert.Equal(t, req.URL, recorded.URL)
	assert.Equal(t, "1", recorded.Body)
}

func TestRestoreExternal_MissingValue(t *testing.T) {
	_, err := RestoreExternal(&domain.Request{URL: "{{T}}"}, []string{"T"}, Variables{})
	require.ErrorIs(t, err, ErrUnresolvedVariable)
	assert.ErrorContains(t, err, "--env-file")
}

type executionRecorder struct{ saved []*domain.Execution }

func (r *executionRecorder) SaveExecution(_ context.Context, ex *domain.Execution) error {
	r.saved = append(r.saved, ex)
	return nil
}

// History keeps the name of an external variable, also when a pre-request
// script moved the value to another place and when the error shows the URL.
func TestExecute_HistoryHasNoExternalValues(t *testing.T) {
	const secret = "s3cret/ü value"
	var gotAuth, gotCopy, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotAuth, gotCopy = r.Header.Get("Authorization"), r.Header.Get("X-Copy")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
	}))
	t.Cleanup(srv.Close)
	recorder := &executionRecorder{}
	executor := New(srv.Client().Transport, WithExecutionWriter(recorder),
		WithPreRequestHooks([]PreRequestHook{NewScriptHook(nil)}))
	vars := Variables{
		Files: map[string]string{"TOKEN": secret}, Shell: map[string]string{"UNUSED": "OK"},
	}

	prepared, err := Interpolate(&domain.Request{
		ID: "r", Method: http.MethodPost, URL: srv.URL + "/ok", Body: "b={{TOKEN}}",
		AuthType: domain.AuthTypeBearer, AuthConfig: `{"token":"{{TOKEN}}"}`,
		PreScript: `req.headers["X-Copy"] = encodeURIComponent(req.body.slice(2))`,
	}, vars)
	require.NoError(t, err)
	_, err = executor.Execute(context.Background(), prepared)
	require.NoError(t, err)
	assert.Equal(t, "Bearer "+secret, gotAuth)
	assert.Equal(t, "s3cret%2F%C3%BC%20value", gotCopy)
	assert.Equal(t, "b="+secret, gotBody)

	failing, err := Interpolate(&domain.Request{
		ID: "r", Method: http.MethodGet, URL: "http://127.0.0.1:1/{{TOKEN}}?q={{TOKEN}}",
	}, vars)
	require.NoError(t, err)
	_, err = executor.Execute(context.Background(), failing)
	require.Error(t, err)

	require.Len(t, recorder.saved, 2)
	for _, ex := range recorder.saved {
		all, err := json.Marshal(ex)
		require.NoError(t, err)
		assert.NotContains(t, string(all), "s3cret")
		assert.Contains(t, ex.RequestSnapshot, `"external_vars":["TOKEN"]`)
		assert.Contains(t, ex.RequestSnapshot, "{{TOKEN}}")
	}
	assert.Contains(t, recorder.saved[1].Error, "{{TOKEN}}")
	assert.True(
		t,
		strings.Contains(recorder.saved[1].Error, "127.0.0.1:1"),
		"the rest of the error stays",
	)
}
