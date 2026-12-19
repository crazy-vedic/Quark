package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
)

func TestParseRunOverrides(t *testing.T) {
	positionals, named, err := parseRunOverrides(
		[]string{"123", "abc"},
		[]string{"merchant_id=mid", "token=secret"},
	)
	require.NoError(t, err)
	assert.Equal(t, []string{"123", "abc"}, positionals)
	assert.Equal(t, map[string]string{
		"merchant_id": "mid",
		"token":       "secret",
	}, named)
}

func TestParseRunOverrides_RejectsInvalidAssignments(t *testing.T) {
	_, _, err := parseRunOverrides(nil, []string{"merchant_id"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expected key=value")

	_, _, err = parseRunOverrides(nil, []string{" =value"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "key cannot be empty")
}

type fakeRunStore struct {
	collections []*domain.Collection
	requests    map[string][]*domain.Request
	globalEnv   *domain.Environment
	envsByID    map[string]*domain.Environment
	envsByCol   map[string][]*domain.Environment
	activeEnvID map[string]string
}

func (s *fakeRunStore) ListCollections(context.Context) ([]*domain.Collection, error) {
	return s.collections, nil
}

func (s *fakeRunStore) GetCollection(_ context.Context, id string) (*domain.Collection, error) {
	for _, collection := range s.collections {
		if collection.ID == id {
			return collection, nil
		}
	}
	return nil, assert.AnError
}

func (s *fakeRunStore) GetRequest(_ context.Context, id string) (*domain.Request, error) {
	for _, reqs := range s.requests {
		for _, req := range reqs {
			if req.ID == id {
				return req, nil
			}
		}
	}
	return nil, nil
}

func (s *fakeRunStore) ListRequests(
	_ context.Context,
	collectionID string,
) ([]*domain.Request, error) {
	return s.requests[collectionID], nil
}

func (s *fakeRunStore) GetEnvironment(_ context.Context, id string) (*domain.Environment, error) {
	if env, ok := s.envsByID[id]; ok {
		return env, nil
	}
	return nil, nil
}

func (s *fakeRunStore) GetGlobalEnvironment(context.Context) (*domain.Environment, error) {
	return s.globalEnv, nil
}

func (s *fakeRunStore) ListEnvironments(
	_ context.Context,
	collectionID string,
) ([]*domain.Environment, error) {
	if collectionID == "" {
		if s.globalEnv == nil {
			return nil, nil
		}
		return []*domain.Environment{s.globalEnv}, nil
	}
	return s.envsByCol[collectionID], nil
}

func (s *fakeRunStore) ListCollectionEnvironments(
	_ context.Context,
	collectionID string,
) ([]*domain.Environment, error) {
	if environments := s.envsByCol[collectionID]; len(environments) > 0 {
		return environments, nil
	}
	return []*domain.Environment{{
		ID:           "default-" + collectionID,
		CollectionID: collectionID,
		Name:         "default",
		Data:         "{}",
	}}, nil
}

func (s *fakeRunStore) ListAllEnvironments(context.Context) ([]*domain.Environment, error) {
	var all []*domain.Environment
	for _, envs := range s.envsByCol {
		all = append(all, envs...)
	}
	return all, nil
}

func (s *fakeRunStore) GetActiveEnvironment(
	_ context.Context,
	collectionID string,
) (string, error) {
	return s.activeEnvID[collectionID], nil
}

func (s *fakeRunStore) SetActiveEnvironment(_ context.Context, collectionID, envID string) error {
	if s.activeEnvID == nil {
		s.activeEnvID = make(map[string]string)
	}
	s.activeEnvID[collectionID] = envID
	return nil
}

type recordingRoundTripper struct {
	lastMethod  string
	lastURL     string
	lastBody    string
	lastHeaders http.Header
	response    *http.Response
}

func (rt *recordingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	body := []byte(nil)
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
	}
	rt.lastMethod = req.Method
	rt.lastURL = req.URL.String()
	rt.lastBody = string(body)
	rt.lastHeaders = req.Header.Clone()
	return rt.response, nil
}

func TestNewRunCmd_ExecutesWithPositionalsNamedVarsAndEnvFallback(t *testing.T) {
	const collectionID = "col-1"

	colEnv := &domain.Environment{ID: "env-1", CollectionID: collectionID, Name: "default"}
	colEnv.SetVars(map[string]string{
		"merchant_id": "env-merchant",
		"token":       "env-token",
	})
	globalEnv := &domain.Environment{ID: "global", Name: "Global"}
	globalEnv.SetVars(map[string]string{
		"name": "global-name",
	})

	st := &fakeRunStore{
		collections: []*domain.Collection{{ID: collectionID, Name: "API"}},
		requests: map[string][]*domain.Request{
			collectionID: {{
				ID:           "req-1",
				CollectionID: collectionID,
				Name:         "create-item",
				Method:       "POST",
				URL:          "https://example.test/{{1|merchant_id}}",
				Body:         `{"merchant_id":"{{1|merchant_id}}","name":"{{name}}"}`,
				Headers:      `{"Authorization":"Bearer {{token}}"}`,
			}},
		},
		globalEnv: globalEnv,
		envsByID:  map[string]*domain.Environment{"env-1": colEnv},
		envsByCol: map[string][]*domain.Environment{collectionID: {colEnv}},
		activeEnvID: map[string]string{
			collectionID: "env-1",
		},
	}

	transport := &recordingRoundTripper{
		response: &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewBufferString(`{"ok":true}`)),
		},
	}
	executor := exec.New(transport)

	cmd := NewRunCmd(st, executor)
	var out bytes.Buffer
	var verboseOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&verboseOut)
	cmd.SetArgs([]string{
		"API/create-item",
		"pos-123",
		"--var", "name=cli-name",
		"--var", "token=cli-token",
		"--verbose",
	})
	cmd.SetContext(context.Background())

	err := cmd.Execute()
	require.NoError(t, err)
	assert.Equal(t, "POST", transport.lastMethod)
	assert.Equal(t, "https://example.test/pos-123", transport.lastURL)
	assert.Equal(t, `{"merchant_id":"pos-123","name":"cli-name"}`, transport.lastBody)
	assert.Equal(t, "Bearer cli-token", transport.lastHeaders.Get("Authorization"))
	assert.Contains(t, verboseOut.String(), "Status: 200 OK")
	assert.NotContains(t, out.String(), "Status:")
	assert.Contains(t, out.String(), `"ok": true`)
	assert.Contains(t, verboseOut.String(), "Request body (43 bytes)")
	assert.Contains(t, verboseOut.String(), "Request headers:")
	assert.Contains(t, verboseOut.String(), "< Content-Type: application/json")
}

func TestNewRunCmd_ResolvesFileBackedValuesAndFormatsJSON(t *testing.T) {
	collectionID := "col-1"
	tmp := t.TempDir()
	bodyPath := filepath.Join(tmp, "payload.json")
	headerPath := filepath.Join(tmp, "token.txt")
	require.NoError(t, os.WriteFile(bodyPath, []byte(`{"name":"quark"}`), 0o600))
	require.NoError(t, os.WriteFile(headerPath, []byte("file-token"), 0o600))

	st := &fakeRunStore{
		collections: []*domain.Collection{{ID: collectionID, Name: "API"}},
		globalEnv:   &domain.Environment{ID: "global", Name: "Global", Data: "{}"},
		requests: map[string][]*domain.Request{
			collectionID: {{
				ID:           "req-1",
				CollectionID: collectionID,
				Name:         "upload",
				Method:       "POST",
				URL:          "https://example.test/upload",
				Body:         "@" + bodyPath,
				Headers:      `{"Content-Type":"application/json","X-Token":"@` + headerPath + `"}`,
			}},
		},
	}
	transport := &recordingRoundTripper{response: &http.Response{
		StatusCode: 200,
		Status:     "200 OK",
		Header:     http.Header{},
		Body:       io.NopCloser(bytes.NewBufferString("ok")),
	}}

	cmd := NewRunCmd(st, exec.New(transport))
	cmd.SetArgs([]string{"API/upload"})
	cmd.SetContext(context.Background())
	require.NoError(t, cmd.Execute())
	require.Equal(t, `{"name":"quark"}`, transport.lastBody, "body is sent as stored")
	require.Equal(t, "file-token", transport.lastHeaders.Get("X-Token"))
}

func TestNewRunCmd_FallbackUsesEnvWhenPositionalMissing(t *testing.T) {
	const collectionID = "col-1"

	colEnv := &domain.Environment{ID: "env-1", CollectionID: collectionID, Name: "default"}
	colEnv.SetVars(map[string]string{"merchant_id": "env-merchant"})

	st := &fakeRunStore{
		collections: []*domain.Collection{{ID: collectionID, Name: "API"}},
		requests: map[string][]*domain.Request{
			collectionID: {{
				ID:           "req-1",
				CollectionID: collectionID,
				Name:         "create-item",
				Method:       "GET",
				URL:          "https://example.test/{{1|merchant_id}}",
			}},
		},
		globalEnv:   &domain.Environment{ID: "global", Name: "Global"},
		envsByID:    map[string]*domain.Environment{"env-1": colEnv},
		envsByCol:   map[string][]*domain.Environment{collectionID: {colEnv}},
		activeEnvID: map[string]string{},
	}
	st.globalEnv.SetVars(map[string]string{})

	transport := &recordingRoundTripper{
		response: &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{},
			Body:       io.NopCloser(bytes.NewBufferString("ok")),
		},
	}
	executor := exec.New(transport)

	cmd := NewRunCmd(st, executor)
	cmd.SetArgs([]string{"API/create-item"})
	cmd.SetContext(context.Background())

	err := cmd.Execute()
	require.NoError(t, err)
	assert.Equal(t, "https://example.test/env-merchant", transport.lastURL)
}

func TestNewRunCmd_ErrorsWhenFallbackCandidatesUnresolved(t *testing.T) {
	const collectionID = "col-1"

	st := &fakeRunStore{
		collections: []*domain.Collection{{ID: collectionID, Name: "API"}},
		requests: map[string][]*domain.Request{
			collectionID: {{
				ID:           "req-1",
				CollectionID: collectionID,
				Name:         "create-item",
				Method:       "GET",
				URL:          "https://example.test/{{1|merchant_id}}",
			}},
		},
		globalEnv:   &domain.Environment{ID: "global", Name: "Global"},
		envsByID:    map[string]*domain.Environment{},
		envsByCol:   map[string][]*domain.Environment{},
		activeEnvID: map[string]string{},
	}
	st.globalEnv.SetVars(map[string]string{})

	transport := &recordingRoundTripper{
		response: &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{},
			Body:       io.NopCloser(bytes.NewBufferString("ok")),
		},
	}
	executor := exec.New(transport)

	cmd := NewRunCmd(st, executor)
	cmd.SetArgs([]string{"API/create-item"})
	cmd.SetContext(context.Background())

	err := cmd.Execute()
	require.Error(t, err)
	assert.Contains(t, err.Error(), `1|merchant_id`)
}

func TestNewRunCmd_ExecutesStructuredAuth(t *testing.T) {
	const collectionID = "col-1"

	st := &fakeRunStore{
		collections: []*domain.Collection{{ID: collectionID, Name: "API"}},
		requests: map[string][]*domain.Request{
			collectionID: {{
				ID:           "req-1",
				CollectionID: collectionID,
				Name:         "create-item",
				Method:       "GET",
				URL:          "https://example.test/users",
				AuthType:     domain.AuthTypeAPIKey,
				AuthConfig:   `{"in":"header","name":"X-API-Key","value":"{{api_key}}"}`,
			}},
		},
		globalEnv: &domain.Environment{ID: "global", Name: "Global"},
	}
	st.globalEnv.SetVars(map[string]string{"api_key": "secret"})

	transport := &recordingRoundTripper{
		response: &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{},
			Body:       io.NopCloser(bytes.NewBufferString("ok")),
		},
	}
	executor := exec.New(transport)

	cmd := NewRunCmd(st, executor)
	cmd.SetArgs([]string{"API/create-item"})
	cmd.SetContext(context.Background())

	err := cmd.Execute()
	require.NoError(t, err)
	assert.Equal(t, "secret", transport.lastHeaders.Get("X-API-Key"))
}

// With --fail, an HTTP error status must make the command exit non-zero so
// scripts and CI can detect it. Without --fail the response is still a success.
func TestRunCommand_FailFlagExitsNonZeroOnHTTPError(t *testing.T) {
	newCmd := func(args ...string) (*cobra.Command, *bytes.Buffer) {
		st := &fakeRunStore{
			collections: []*domain.Collection{{ID: "col-1", Name: "API"}},
			requests: map[string][]*domain.Request{"col-1": {{
				ID: "req-1", CollectionID: "col-1", Name: "Item", Method: "GET",
				URL: "https://example.test/item",
			}}},
			globalEnv: &domain.Environment{ID: "global", Name: "Global", Data: "{}"},
		}
		transport := &recordingRoundTripper{response: &http.Response{
			StatusCode: 500, Status: "500 Internal Server Error", Header: http.Header{},
			Body: io.NopCloser(bytes.NewBufferString("boom")),
		}}
		cmd := NewRunCmd(st, exec.New(transport))
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(new(bytes.Buffer))
		cmd.SetArgs(append([]string{"API/Item"}, args...))
		cmd.SetContext(context.Background())
		return cmd, &out
	}

	cmd, _ := newCmd()
	require.NoError(t, cmd.Execute(), "without --fail an HTTP 500 is a successful run")

	cmd, _ = newCmd("--fail")
	err := cmd.Execute()
	require.Error(t, err, "--fail must return an error for HTTP 500")
	require.ErrorContains(
		t,
		err,
		"500",
		"the error must come from the HTTP status, not flag parsing",
	)
}

// A disabled request stays in its collection, but `quark run` must refuse it
// before any environment is resolved or any byte is sent.
func TestNewRunCmd_RefusesDisabledRequest(t *testing.T) {
	const collectionID = "col-1"
	st := &fakeRunStore{
		collections: []*domain.Collection{{ID: collectionID, Name: "API"}},
		requests: map[string][]*domain.Request{collectionID: {{
			ID:           "req-1",
			CollectionID: collectionID,
			Name:         "create-item",
			Method:       "GET",
			URL:          "https://example.test/items",
			Disabled:     true,
		}}},
		globalEnv: &domain.Environment{ID: "global", Name: "Global"},
	}
	transport := &recordingRoundTripper{
		response: &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{},
			Body:       io.NopCloser(bytes.NewBufferString("ok")),
		},
	}

	cmd := NewRunCmd(st, exec.New(transport))
	cmd.SetOut(new(bytes.Buffer))
	cmd.SetErr(new(bytes.Buffer))
	cmd.SetArgs([]string{"API/create-item"})
	cmd.SetContext(context.Background())

	err := cmd.Execute()
	require.ErrorIs(t, err, domain.ErrRequestDisabled)
	assert.Contains(t, err.Error(), "create-item")
	assert.Empty(t, transport.lastURL, "a disabled request must not be sent")
}

func TestNewRunCmd_EnvFlagUsesNamedEnvironmentForOneRun(t *testing.T) {
	const collectionID = "col-1"
	defaultEnv := &domain.Environment{
		ID: "env-default", CollectionID: collectionID, Name: "default",
	}
	defaultEnv.SetVars(map[string]string{"host": "default.example.test"})
	staging := &domain.Environment{ID: "env-staging", CollectionID: collectionID, Name: "staging"}
	staging.SetVars(map[string]string{"host": "staging.example.test"})
	prod := &domain.Environment{ID: "env-prod", CollectionID: collectionID, Name: "prod"}
	prod.SetVars(map[string]string{"host": "prod.example.test"})

	st := &fakeRunStore{
		collections: []*domain.Collection{{ID: collectionID, Name: "API"}},
		requests: map[string][]*domain.Request{
			collectionID: {{
				ID:           "req-1",
				CollectionID: collectionID,
				Name:         "ping",
				Method:       "GET",
				URL:          "https://{{host}}/ping",
			}},
		},
		globalEnv: &domain.Environment{ID: "global", Name: "Global", Data: "{}"},
		envsByID: map[string]*domain.Environment{
			"env-default": defaultEnv, "env-staging": staging, "env-prod": prod,
		},
		envsByCol: map[string][]*domain.Environment{
			collectionID: {defaultEnv, staging, prod},
		},
		activeEnvID: map[string]string{collectionID: "env-prod"},
	}
	transport := &recordingRoundTripper{
		response: &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{},
			Body:       io.NopCloser(bytes.NewBufferString("pong")),
		},
	}

	cmd := NewRunCmd(st, exec.New(transport))
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"API/ping", "--env", "staging"})
	cmd.SetContext(context.Background())
	require.NoError(t, cmd.Execute())
	assert.Equal(t, "https://staging.example.test/ping", transport.lastURL)
	assert.Equal(t, "env-prod", st.activeEnvID[collectionID],
		"--env must not change the stored active environment")

	cmd = NewRunCmd(st, exec.New(transport))
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"API/ping"})
	cmd.SetContext(context.Background())
	require.NoError(t, cmd.Execute())
	assert.Equal(t, "https://prod.example.test/ping", transport.lastURL,
		"without --env the active environment is used")
}

func TestNewRunCmd_EnvFlagRejectsUnknownName(t *testing.T) {
	const collectionID = "col-1"
	defaultEnv := &domain.Environment{
		ID: "env-default", CollectionID: collectionID, Name: "default", Data: "{}",
	}
	st := &fakeRunStore{
		collections: []*domain.Collection{{ID: collectionID, Name: "API"}},
		requests: map[string][]*domain.Request{
			collectionID: {{
				ID: "req-1", CollectionID: collectionID, Name: "ping", Method: "GET",
				URL: "https://example.test/ping",
			}},
		},
		globalEnv: &domain.Environment{ID: "global", Name: "Global", Data: "{}"},
		envsByID:  map[string]*domain.Environment{"env-default": defaultEnv},
		envsByCol: map[string][]*domain.Environment{collectionID: {defaultEnv}},
	}
	transport := &recordingRoundTripper{}

	cmd := NewRunCmd(st, exec.New(transport))
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"API/ping", "--env", "nope"})
	cmd.SetContext(context.Background())
	err := cmd.Execute()
	require.ErrorContains(t, err, `environment "nope" not found`)
	assert.Empty(t, transport.lastURL, "no request is sent when the environment is unknown")
}

func newStreamRunCmd(t *testing.T, status int, header http.Header, body string, args ...string) (
	*cobra.Command, *bytes.Buffer, *bytes.Buffer,
) {
	t.Helper()
	const collectionID = "col-1"
	st := &fakeRunStore{
		collections: []*domain.Collection{{ID: collectionID, Name: "API"}},
		requests: map[string][]*domain.Request{collectionID: {{
			ID: "req-1", CollectionID: collectionID, Name: "events",
			Method: "GET", URL: "https://example.test/events",
		}}},
		globalEnv: &domain.Environment{ID: "global", Name: "Global", Data: "{}"},
	}
	transport := &recordingRoundTripper{response: &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     header,
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}}
	cmd := NewRunCmd(st, exec.New(transport))
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"API/events"}, args...))
	cmd.SetContext(context.Background())
	return cmd, &out, &errOut
}

func TestNewRunCmd_StreamsEventStreamLineByLine(t *testing.T) {
	cmd, out, errOut := newStreamRunCmd(t, http.StatusOK,
		http.Header{"Content-Type": []string{"text/event-stream"}},
		"data: {\"n\":1}\n\nevent: tick\nid: 7\ndata: two\ndata: lines\n\n",
		"--verbose",
	)
	require.NoError(t, cmd.Execute())
	assert.Equal(t, "{\"n\":1}\ntwo\nlines\n", out.String())
	assert.Contains(t, errOut.String(), "Status: OK (streaming events")
	assert.Contains(t, errOut.String(), "event: tick id: 7")
	assert.Contains(t, errOut.String(), "< Content-Type: text/event-stream")
	assert.Contains(t, errOut.String(), "Size:")
}

func TestNewRunCmd_StreamFailFlag(t *testing.T) {
	cmd, out, _ := newStreamRunCmd(t, http.StatusServiceUnavailable,
		http.Header{"Content-Type": []string{"text/event-stream"}},
		"data: x\n\n",
		"--fail",
	)
	require.ErrorContains(t, cmd.Execute(), "Service Unavailable")
	assert.True(t, strings.HasPrefix(out.String(), "x\n"), out.String())
}

func TestNewRunCmd_NonStreamResponseUnchanged(t *testing.T) {
	cmd, out, errOut := newStreamRunCmd(t, http.StatusOK,
		http.Header{"Content-Type": []string{"text/plain"}},
		"data: x\n\n",
	)
	require.NoError(t, cmd.Execute())
	assert.Equal(t, "data: x\n\n", out.String())
	assert.NotContains(t, errOut.String(), "streaming")
}
