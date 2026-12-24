package openapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
)

func convertSwaggerFixture(t *testing.T) *Result {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "swagger.json"))
	require.NoError(t, err)
	return convert(t, string(data))
}

func TestConvertSwaggerParametersAndServer(t *testing.T) {
	res := convertSwaggerFixture(t)
	root := res.Collection
	assert.Equal(t, "Depot \U0001F4E6", root.Name)
	assert.Equal(t, "Old but alive", root.Description)
	assert.Equal(t, "https://depot.test/v1", root.Vars["baseUrl"], "https is preferred")
	assert.Equal(t, "s-1", root.Vars["site"], "a referenced parameter keeps its default")

	list := findRequest(t, findFolder(t, root, "crates"), "List crates")
	assert.Equal(t, "GET", list.Method)
	assert.Equal(t, "{{baseUrl}}/sites/{{site}}/crates?state=full%2Copen", list.URL)
	assert.JSONEq(t, `{"X-Trace":"t-1"}`, list.Headers, "path-level parameters apply")
	assert.Equal(t, domain.AuthTypeAPIKey, list.AuthType)
	assert.JSONEq(t, `{"in":"query","name":"k","value":"{{apiKey}}"}`, list.AuthConfig)
}

func TestConvertSwaggerBodies(t *testing.T) {
	root := convertSwaggerFixture(t).Collection
	add := findRequest(t, findFolder(t, root, "crates"), "Add crate")
	assert.JSONEq(t, `{"label":"Apples","weight":12.5,"lid":{"open":false}}`, add.Body)
	assert.JSONEq(t, `{"Content-Type":"application/json","X-Trace":"t-1"}`, add.Headers,
		"JSON is chosen among the accepted types")
	assert.Equal(t, domain.AuthTypeBasic, add.AuthType, "the document's security applies")

	label := findRequest(t, root, "Print label")
	assert.Equal(t, domain.BodyTypeFormURLEncoded, label.BodyType)
	assert.Equal(t, "text=Top+%26+bottom&copies=2", label.Body)
	assert.Equal(t, domain.AuthTypeNone, label.AuthType)

	upload := findRequest(t, root, "Upload label")
	assert.Equal(t, domain.BodyTypeMultipart, upload.BodyType)
	parts, err := domain.ParseMultipartParts(upload.Body)
	require.NoError(t, err)
	assert.Equal(t, []domain.MultipartPart{{Name: "note", Value: "new"}}, parts)

	assert.JSONEq(t, `{"name":"N"}`, findRequest(t, root, "Rename label").Body)
	shared := findRequest(t, root, "Print label (1)")
	assert.Equal(t, "{{baseUrl}}/tags", shared.URL)
	assert.Equal(t, label.Body, shared.Body, "a shared path item is converted once")
}

func TestConvertSwaggerWarnings(t *testing.T) {
	warnings := convertSwaggerFixture(t).Warnings
	all := strings.Join(warnings, "\n")
	for _, want := range []string{
		`GET /sites/{site}/crates: collectionFormat "multi" of parameter "state"`,
		`PUT /labels: file field "image" has no file`,
		`PUT /tags: file field "image" has no file`,
		`per-operation schemes are ignored`,
		`security scheme "oauth" (oauth2) is not supported`,
	} {
		assert.Contains(t, all, want)
	}
	assert.Len(t, warnings, 5)
}

func TestConvertSwaggerServers(t *testing.T) {
	for _, tc := range []struct{ fields, want, warning string }{
		{"host: a.test\nschemes: [http]", "http://a.test", ""},
		{"host: a.test\nbasePath: v2/", "https://a.test/v2", "document has no schemes"},
		{"host: http://a.test\nbasePath: /", "http://a.test", ""},
		{"basePath: /v2", "/v2", "is relative"},
		{"basePath: /", "", "has no servers"},
	} {
		res := convert(t, "swagger: 2.0\npaths: {/a: {get: {}}}\n"+tc.fields)
		assert.Equal(t, tc.want, res.Collection.Vars["baseUrl"], tc.fields)
		if tc.warning == "" {
			assert.Empty(t, res.Warnings, tc.fields)
		} else {
			assert.Contains(t, strings.Join(res.Warnings, "\n"), tc.warning)
		}
	}
}

func TestConvertSwaggerToleratesOddDocuments(t *testing.T) {
	for _, fields := range []string{
		"paths: {/a: {get: {parameters: [1, {$ref: '#/parameters/gone'}, {in: body}]}}}",
		"paths: {/a: {$ref: '#/paths/~1a'}, /b: {get: {parameters: {}}}}",
		"paths: {/a: {get: {consumes: x}}}\nsecurityDefinitions: [1]\nschemes: 3\nhost: [a]",
		"paths: {/a: {get: {x-quark-form: {multipart: true}, requestBody: 3}}}",
	} {
		_, err := Convert([]byte("swagger: '2.0'\n" + fields))
		require.NoError(t, err, fields)
	}
}

// Schemas that refer to each other many times must not run for hours.
func TestConvertBoundsGeneratedExamples(t *testing.T) {
	var props strings.Builder
	for i := range 30 {
		props.WriteString("      p")
		props.WriteByte(byte('a' + i%26))
		props.WriteString(strings.Repeat("x", i/26))
		props.WriteString(": {$ref: '#/definitions/T'}\n")
	}
	res := convert(t, "swagger: '2.0'\nhost: a.test\nschemes: [https]\n"+
		"definitions:\n  T:\n    type: object\n    properties:\n"+props.String()+
		"paths: {/a: {post: {parameters: [{in: body, schema: {$ref: '#/definitions/T'}}]}}}\n")
	assert.Contains(t, strings.Join(res.Warnings, "\n"), "some schemas are too large")
}
