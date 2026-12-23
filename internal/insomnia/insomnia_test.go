package insomnia

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/fileformat"
)

func readFixture(t *testing.T, name string) *Result {
	t.Helper()
	res, err := ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return res
}

func envVars(c *fileformat.Collection, name string) map[string]string {
	for _, env := range c.Environments {
		if env.Name == name {
			return env.Vars
		}
	}
	return nil
}

func TestReadVersion5KeepsFoldersOrderAndDefaults(t *testing.T) {
	res := readFixture(t, "v5.yaml")
	require.Len(t, res.Collections, 1)
	root := res.Collections[0]
	assert.Equal(t, "Garden", root.Name)
	assert.Equal(t, "Everything about plants", root.Description)
	assert.Equal(t, "bearer", root.AuthType)
	assert.JSONEq(t, `{"token":"{{apiToken}}"}`, root.AuthConfig)
	assert.JSONEq(t, `{"X-Client":"quark"}`, root.Headers)
	var names []string
	for _, req := range root.Requests {
		names = append(names, req.Name)
	}
	assert.Equal(t, []string{"Log in", "Upload photo", "Live"}, names, "requests follow sortKey")

	require.Len(t, root.Children, 1)
	beds := root.Children[0]
	assert.Equal(t, "Raised beds", beds.Description)
	assert.Equal(t, "api_key", beds.AuthType)
	assert.JSONEq(t, `{"in":"header","name":"X-Garden-Key","value":"{{keys.garden}}"}`,
		beds.AuthConfig)
	assert.JSONEq(t, `{"X-Zone":"{{zone}}"}`, beds.Headers)
	assert.Equal(t, map[string]string{"zone": "north", "keys.garden": "bed-key"},
		envVars(beds, "default"))
	require.Len(t, beds.Children, 1)
	assert.Equal(t, "Deep", beds.Children[0].Name)
	assert.Equal(t, "inherit", beds.Children[0].AuthType)
}

func TestReadVersion5Environments(t *testing.T) {
	root := readFixture(t, "v5.yaml").Collections[0]
	assert.Equal(t, map[string]string{
		"baseUrl": "http://garden.test", "bed-id": "b-1", "names[0]": "Herbs", "names[1]": "Roses",
		"planted": "2024-05-01", "ratio": "1.5", "active": "true", "vault.apiToken": "",
	}, envVars(root, "default"))
	assert.Equal(t, map[string]string{
		"baseUrl": "http://127.0.0.1:8080", "callback": "{{baseUrl}}/hook",
	}, envVars(root, "Local"))
}

func TestReadVersion4(t *testing.T) {
	res := readFixture(t, "v4.json")
	require.Len(t, res.Collections, 2)
	books, other := res.Collections[0], res.Collections[1]
	assert.Equal(t, "Books", books.Name)
	assert.Equal(t, "The library", books.Description)
	assert.Equal(t, map[string]string{"base_url": "http://books.test", "limit": "10"},
		envVars(books, "default"))
	assert.Equal(t, map[string]string{"base_url": "http://127.0.0.1:1"}, envVars(books, "dev"))
	assert.Equal(t, "Feed", books.Requests[0].Name)
	require.Len(t, books.Children, 1)
	require.Len(t, books.Children[0].Children, 1, "nested groups")
	inner := books.Children[0].Children[0]
	assert.Equal(t, map[string]string{"book.id": "7"}, envVars(inner, "default"))
	assert.Equal(t, "{{base_url}}/books/{{book.id}}?lang=en", inner.Requests[0].URL)
	assert.Equal(t, "Send file", other.Requests[0].Name)
}

func TestReadReportsEverythingItDrops(t *testing.T) {
	for file, want := range map[string][]string{
		"v5.yaml": {
			`base environment: secret variable "vault.apiToken" has no value`,
			`collection: client certificates were not imported`,
			`collection: header "X-Old" is disabled`,
			`collection: not imported: pre-request script`,
			`collection: not imported: saved cookies`,
			`collection: not imported: tests`,
			`environment "Local": the value of variable "callback" uses another variable`,
			`environment "Local": variable "unused" is disabled`,
			`request "Beds/Add bed": header "X-Trace" is disabled`,
			`request "Beds/Add bed": header "x-zone" is also set by a parent folder`,
			`request "Beds/Add bed": not imported: after-response script`,
			`request "Beds/Add bed": not imported: description`,
			`request "Beds/Deep/Count": Quark sends the OAuth 2.0 client credentials`,
			`request "Beds/Deep/Count": not imported: GraphQL operation name`,
			`request "Beds/Deep/Count": not imported: OAuth 2.0 audience or resource`,
			`request "Chat": Socket.IO requests are not supported`,
			`request "Live": not imported: saved WebSocket messages`,
			`request "Log in": body field "otp" is disabled`,
			`request "Log in": not imported: the ISO 8859-1 encoding`,
			`request "Upload photo": body field "draft" is disabled`,
			`request "Upload photo": file field "extra" has no file`,
			`request "Upload photo": sends the file "/srv/photos/rose.png"`,
			`request "Watch": gRPC requests are not supported`,
		},
		"v4.json": {
			`"Shared" holds only global environments`,
			`collection: "mock_server" resources were not imported`,
			`collection: not imported: API specification`,
			`collection: not imported: saved WebSocket messages`,
			`collection: not imported: saved cookies`,
			`collection: not imported: tests`,
			`request "Call": gRPC requests are not supported`,
			`request "Outer/Inner/Get book": not imported: pre-request script`,
			`request "Outer/Inner/Get book": not imported: the setting to send the URL unencoded`,
			`request "Send file": auth type "hawk" is not supported`,
			`request "Send file": sends the file "/srv/in.bin"`,
		},
	} {
		warnings := readFixture(t, file).Warnings
		all := strings.Join(warnings, "\n")
		for _, w := range want {
			assert.Contains(t, all, w)
		}
		assert.Len(t, warnings, len(want), file)
		assert.NotContains(t, all, "hidden-", "values may be secrets")
	}
}

func TestVersion4Structure(t *testing.T) {
	read := func(resources string) (*Result, error) {
		return Read(
			[]byte(`{"_type":"export","__export_format":4,"resources":[` + resources + `]}`),
		)
	}
	const request = `{"_id":"r","_type":"request","name":"R","url":"http://a.test","method":"GET"`

	res, err := read(request + `,"parentId":"__WORKSPACE_ID__"}`)
	require.NoError(t, err)
	assert.Equal(t, "Insomnia", res.Collections[0].Name, "a file may leave out the workspace")
	assert.Len(t, res.Collections[0].Requests, 1)

	_, err = read(request + `,"parentId":"gone"}`)
	require.ErrorContains(t, err, "parent that is not in the file")
	_, err = read(request + `},` + request + `}`)
	require.ErrorContains(t, err, "the same _id")
	_, err = read(`{"_id":"w","_type":"workspace"},` +
		`{"_id":"a","parentId":"b","_type":"request_group"},` +
		`{"_id":"b","parentId":"a","_type":"request_group"}`)
	require.ErrorContains(t, err, "form a loop")
	_, err = read(`{"_id":"w","_type":"workspace"},` +
		`{"_id":"e","parentId":"e","_type":"environment"}`)
	require.ErrorContains(t, err, "form a loop")

	res, err = read(`{"_id":"w","_type":"workspace","name":"W"},` +
		`{"_id":"e1","parentId":"w","_type":"environment","name":"One","data":{"a":1}},` +
		`{"_id":"e2","parentId":"w","_type":"environment","name":"Two","data":{"a":2}},` +
		`{"_id":"e3","parentId":"e2","_type":"environment","name":"Three","data":{"a":3}},` +
		`{"_id":"x","parentId":"w","_type":"mcp_request","name":"M"}`)
	require.NoError(t, err)
	var names []string
	for _, env := range res.Collections[0].Environments {
		names = append(names, env.Name+"="+env.Vars["a"])
	}
	assert.Equal(t, []string{"Three=3", "Two=2", "default=1"}, names)
	assert.Contains(t, res.Warnings[0], "MCP requests are not supported")
}

func TestReadFileErrors(t *testing.T) {
	_, err := ReadFile(filepath.Join(t.TempDir(), "missing.json"))
	require.ErrorIs(t, err, os.ErrNotExist)
}
