package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/har"
	"github.com/crazy-vedic/quark/internal/postman"
	"github.com/crazy-vedic/quark/internal/store"
)

func newExportTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.New(filepath.Join(t.TempDir(), "quark.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// seedExportCollection saves API with one request, a Users folder holding
// another, and a default environment with baseUrl.
func seedExportCollection(t *testing.T, st *store.Store) *domain.Collection {
	t.Helper()
	ctx := context.Background()
	api := &domain.Collection{Name: "API", Description: "Main API"}
	require.NoError(t, st.SaveCollection(ctx, api))
	users := &domain.Collection{Name: "Users", ParentID: api.ID}
	require.NoError(t, st.SaveCollection(ctx, users))
	require.NoError(t, st.SaveRequest(ctx, &domain.Request{
		CollectionID: api.ID, Name: "Create item", Method: "POST",
		URL:      "{{baseUrl}}/items",
		Headers:  `{"Content-Type":"application/json"}`,
		Body:     `{"name":"widget"}`,
		AuthType: domain.AuthTypeBearer,
		AuthConfig: domain.MustAuthConfigJSON(domain.AuthConfig{
			Token: "{{token}}",
		}),
		Enabled: true,
	}))
	require.NoError(t, st.SaveRequest(ctx, &domain.Request{
		CollectionID: users.ID, Name: "Get user", Method: "GET",
		URL: "{{baseUrl}}/users/1", Enabled: true,
	}))
	envs, err := st.ListCollectionEnvironments(ctx, api.ID)
	require.NoError(t, err)
	require.Len(t, envs, 1)
	envs[0].SetVars(map[string]string{"baseUrl": "https://api.example.com"})
	require.NoError(t, st.SaveEnvironment(ctx, envs[0]))
	return api
}

func TestExportPostmanReimportsWithImporter(t *testing.T) {
	st := newExportTestStore(t)
	seedExportCollection(t, st)

	cmd := NewExportPostmanCmd(st)
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"API"})
	cmd.SetContext(context.Background())
	require.NoError(t, cmd.Execute())
	assert.Empty(t, errOut.String())

	col, err := postman.Parse(bytes.NewReader(out.Bytes()))
	require.NoError(t, err)
	assert.Equal(t, "API", col.Info.Name)
	assert.Equal(t, "Main API", col.Info.Description)

	res := postman.ImportCollection(col)
	assert.Empty(t, res.Warnings)
	assert.Equal(t, map[string]string{"baseUrl": "https://api.example.com"},
		res.CollectionVariables)
	require.Len(t, res.Requests, 2)

	create := res.Requests[0]
	assert.Equal(t, "Create item", create.Name)
	assert.Equal(t, "POST", create.Method)
	assert.Equal(t, "{{baseUrl}}/items", create.URL)
	assert.Equal(t, `{"name":"widget"}`, create.Body)
	assert.JSONEq(t,
		`{"Content-Type":"application/json","Authorization":"Bearer {{token}}"}`,
		create.Headers)

	assert.Equal(t, "Get user", res.Requests[1].Name)
	require.Len(t, res.Groups, 2)
	assert.Equal(t, "Users", res.Groups[1].Path)
}

func TestExportPostmanIsDeterministic(t *testing.T) {
	st := newExportTestStore(t)
	seedExportCollection(t, st)
	run := func() []byte {
		cmd := NewExportPostmanCmd(st)
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs([]string{"API"})
		cmd.SetContext(context.Background())
		require.NoError(t, cmd.Execute())
		return out.Bytes()
	}
	first := run()
	assert.Equal(t, first, run())
}

func TestExportPostmanUnknownCollection(t *testing.T) {
	st := newExportTestStore(t)
	cmd := NewExportPostmanCmd(st)
	cmd.SetArgs([]string{"Missing"})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetContext(context.Background())
	err := cmd.Execute()
	require.ErrorContains(t, err, "export-postman:")
}

// runExportCmd runs a command with args and returns its stdout.
func runExportCmd(t *testing.T, cmd *cobra.Command, args ...string) []byte {
	t.Helper()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(args)
	cmd.SetContext(context.Background())
	require.NoError(t, cmd.Execute())
	return out.Bytes()
}

// Exports carry the text Quark sends, so a Postman round trip does not add an
// "@" each time, and @file references are called out.
func TestExports_FileRefsAndEscapes(t *testing.T) {
	escaped := &domain.Request{
		Name: "Literal", Method: "POST", URL: "https://example.test",
		Headers: `{"X-User":"@@alice"}`, Body: "@@channel hi",
	}
	file := &domain.Request{
		Name: "FromFile", Method: "POST", URL: "https://example.test", Body: "@payload.json",
	}
	root := &postman.ExportFolder{Name: "C", Requests: []*domain.Request{escaped, file}}

	data, err := postman.ExportCollection("C", "", root, nil)
	require.NoError(t, err)
	result, err := postman.NewImporter().Parse(bytes.NewReader(data))
	require.NoError(t, err)
	require.Len(t, result.Requests, 2)
	assert.Equal(t, "@@channel hi", result.Requests[0].Body)
	assert.Contains(t, result.Requests[0].Headers, `"@@alice"`)

	var warnings bytes.Buffer
	warnFileRefs(&warnings, root)
	assert.Contains(t, warnings.String(), `"FromFile"`)
	assert.NotContains(t, warnings.String(), `"Literal"`)

	log, err := har.FromExecutions([]*domain.Execution{
		{ID: "1", RequestSnapshot: `{"method":"POST","url":"https://example.test",` +
			`"headers":"{\"X-User\":\"@@alice\"}","body":"@@channel hi"}`},
		{ID: "2", RequestSnapshot: `{"method":"POST","url":"https://example.test",` +
			`"headers":"{}","body":"@payload.json"}`},
	}, "test")
	require.NoError(t, err)
	require.Len(t, log.Entries, 2)
	assert.Equal(t, "@channel hi", log.Entries[0].Request.PostData.Text)
	assert.Equal(t, "@alice", log.Entries[0].Request.Headers[0].Value)
	assert.Empty(t, log.Entries[0].Comment)
	assert.Equal(t, "@payload.json", log.Entries[1].Request.PostData.Text)
	assert.Contains(t, log.Entries[1].Comment, "file contents are not recorded")
}
