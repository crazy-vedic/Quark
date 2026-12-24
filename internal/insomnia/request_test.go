package insomnia

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/fileformat"
)

func findRequest(c *fileformat.Collection, name string) *domain.Request {
	for _, req := range c.Requests {
		if req.Name == name {
			return req
		}
	}
	for _, child := range c.Children {
		if req := findRequest(child, name); req != nil {
			return req
		}
	}
	return nil
}

// readOne imports a collection with one version 5 request. fields is JSON.
func readOne(t *testing.T, fields string) (*domain.Request, string) {
	t.Helper()
	res, err := Read([]byte(`{"type":"collection.insomnia.rest/5.0","name":"T","collection":` +
		`[{"name":"one","method":"POST",` + fields + `}]}`))
	require.NoError(t, err)
	require.Len(t, res.Collections[0].Requests, 1)
	return res.Collections[0].Requests[0], strings.Join(res.Warnings, "\n")
}

func TestRequestURLParamsAndSettings(t *testing.T) {
	list := findRequest(readFixture(t, "v5.yaml").Collections[0], "List plants")
	assert.Equal(t, "{{baseUrl}}/beds/:bed/plants?page=1&q=red%20%26%20green", list.URL)
	assert.Equal(t, "GET", list.Method)
	assert.Equal(t, domain.AuthTypeInherit, list.AuthType)
	params, err := domain.ParseRequestParams(list.Params)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"bed": "{{bed-id}}"}, params.PathValues)
	assert.Equal(t, []domain.QueryParam{{Key: "debug", Value: "true", Disabled: true}},
		params.DisabledQuery)
	require.NotNil(t, list.Options.FollowRedirects)
	assert.False(t, *list.Options.FollowRedirects)

	book := findRequest(readFixture(t, "v4.json").Collections[0], "Get book")
	require.NotNil(t, book.Options.FollowRedirects)
	assert.True(t, *book.Options.FollowRedirects)
}

func TestRequestBodies(t *testing.T) {
	root := readFixture(t, "v5.yaml").Collections[0]
	add := findRequest(root, "Add bed")
	assert.Equal(t, domain.BodyTypeJSON, add.BodyType)
	assert.JSONEq(t, `{"id":"{{$guid}}","name":"{{names[1]}}"}`, add.Body)
	assert.JSONEq(t, `{"Content-Type":"application/json","x-zone":"south",`+
		`"X-When":"{{$isoTimestamp}}"}`, add.Headers)
	params, err := domain.ParseRequestParams(add.Params)
	require.NoError(t, err)
	assert.Equal(t, []domain.DisabledHeader{{Key: "X-Trace", Value: "hidden-trace-value"}},
		params.DisabledHeaders)

	login := findRequest(root, "Log in")
	assert.Equal(t, domain.BodyTypeFormURLEncoded, login.BodyType)
	assert.Equal(t, "user=ada+%26+co", login.Body)

	parts, err := domain.ParseMultipartParts(findRequest(root, "Upload photo").Body)
	require.NoError(t, err)
	assert.Equal(t, []domain.MultipartPart{
		{Name: "caption", Value: "Roses"},
		{Name: "photo", File: "/srv/photos/rose.png", Filename: "rose.png"},
	}, parts)

	count := findRequest(root, "Count")
	assert.Equal(t, domain.BodyTypeGraphQL, count.BodyType)
	graphql, err := domain.ParseGraphQLBody(count.Body)
	require.NoError(t, err)
	assert.Equal(t, "query Count($bed: ID!) { count(bed: $bed) }", graphql.Query)
	assert.JSONEq(t, `{"bed":"{{bed-id}}"}`, graphql.Variables)
	assert.JSONEq(t, `{"Content-Type":"application/json"}`, count.Headers)

	raw := findRequest(readFixture(t, "v4.json").Collections[0], "Raw")
	assert.Equal(t, `@@literal \{{ kept }}`, raw.Body, "an unrendered body is literal text")
	sent, err := exec.InterpolateRequest(raw, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "@@literal {{ kept }}", sent.Body)
	assert.JSONEq(t, `{"Content-Type":"text/plain"}`, raw.Headers)

	file := findRequest(readFixture(t, "v4.json").Collections[1], "Send file")
	assert.Equal(t, "@/srv/in.bin", file.Body)
}

func TestGraphQLBodyForms(t *testing.T) {
	body := func(text string) string {
		encoded, err := json.Marshal(text)
		require.NoError(t, err)
		return `"url":"a.test","body":{"mimeType":"application/graphql","text":` + string(
			encoded,
		) + `}`
	}
	req, warnings := readOne(t, body(`{"query":"{a}","variables":"{\"x\":1}"}`))
	graphql, err := domain.ParseGraphQLBody(req.Body)
	require.NoError(t, err)
	assert.Equal(t, `{"x":1}`, graphql.Variables, "variables may be stored as text")
	assert.Empty(t, warnings)

	req, _ = readOne(t, body(`{"query":"{a}","variables":null}`))
	graphql, err = domain.ParseGraphQLBody(req.Body)
	require.NoError(t, err)
	assert.Empty(t, graphql.Variables)

	req, _ = readOne(t, body(""))
	assert.Equal(t, domain.BodyTypeGraphQL, req.BodyType)

	req, warnings = readOne(t, body(`{"query":"{a}","variables":{"x":{{ _.x }}}}`))
	assert.Equal(t, domain.BodyTypeJSON, req.BodyType)
	assert.Equal(t, `{"query":"{a}","variables":{"x":{{x}}}}`, req.Body)
	assert.Contains(t, warnings, "imported as plain JSON")
}

func TestRequestAuthTypes(t *testing.T) {
	auth := func(fields string) string {
		return `"url":"a.test","authentication":{` + fields + `}`
	}
	for name, tc := range map[string]struct{ in, typ, config string }{
		"none":     {`"type":"none"`, "", ""},
		"empty":    {``, "inherit", ""},
		"disabled": {`"type":"basic","username":"u","disabled":true`, "inherit", ""},
		"basic":    {`"type":"basic","username":"{{ _.u }}"`, "basic", `{"username":"{{u}}"}`},
		"digest":   {`"type":"digest","username":"u"`, "digest", `{"username":"u"}`},
		"bearer":   {`"type":"bearer","token":"t","prefix":"Bearer"`, "bearer", `{"token":"t"}`},
		"no prefix": {
			`"type":"bearer","token":"t","prefix":"NO_PREFIX"`, "api_key",
			`{"in":"header","name":"Authorization","value":"t"}`,
		},
		"query key": {
			`"type":"apikey","key":"k","value":"v","addTo":"queryParams"`, "api_key",
			`{"in":"query","name":"k","value":"v"}`,
		},
		"authorization code": {
			`"type":"oauth2","grantType":"authorization_code","authorizationUrl":"http://a",` +
				`"accessTokenUrl":"http://t","clientId":"c"`, "oauth2_authorization_code",
			`{"auth_url":"http://a","token_url":"http://t","client_id":"c"}`,
		},
	} {
		req, warnings := readOne(t, auth(tc.in))
		assert.Equal(t, tc.typ, req.AuthType, name)
		if tc.config != "" {
			assert.JSONEq(t, tc.config, req.AuthConfig, name)
		}
		assert.Empty(t, warnings, name)
	}
	for in, want := range map[string]string{ //nolint:gosec // Made-up values.
		`"type":"iam","secretAccessKey":"s3cret"`:                     `auth type "iam"`,
		`"type":"oauth2","grantType":"password","password":"s3cret"`:  `auth type "oauth2 password"`,
		`"type":"apikey","key":"k","value":"s3cret","addTo":"cookie"`: `auth type "apikey in cookie"`,
		`"type":"bearer","prefix":"X"`:                                "bearer auth has no token",
		`"type":"oauth2","grantType":"authorization_code","redirectUrl":"http://s3cret",` +
			`"tokenPrefix":"X"`: "callback URL was not imported",
	} {
		_, warnings := readOne(t, auth(in))
		assert.Contains(t, warnings, want)
		assert.NotContains(t, warnings, "s3cret")
	}
}

func TestTemplates(t *testing.T) {
	for in, want := range map[string]string{
		"{{ _.a.b[0] }}{{- c -}}":        "{{a.b[0]}}{{c}}",
		`{{ _["x-y"].z }}`:               "{{x-y.z}}",
		"{% now 'unix' %}{% uuid %}":     "{{$timestamp}}{{$guid}}",
		"{% now \"iso-8601\", \"\" %}":   "{{$isoTimestamp}}",
		"a{# note {{ _.x }} #}b { c } {": "ab { c } {",
	} {
		req, warnings := readOne(
			t,
			`"url":"","body":{"mimeType":"text/plain","text":`+quote(t, in)+`}`,
		)
		assert.Equal(t, want, req.Body)
		assert.Empty(t, warnings, in)
	}
	for in, want := range map[string]string{
		"{% response 'body', 's3cret' %}": `uses the template tag "response"`,
		"{% uuid 'v1' %}":                 `uses the template tag "uuid"`,
		"{{ _.s3cret | upper }}":          "uses a template expression",
	} {
		req, warnings := readOne(
			t,
			`"url":"","body":{"mimeType":"text/plain","text":`+quote(t, in)+`}`,
		)
		assert.Equal(t, in, req.Body, "what cannot be evaluated stays visible")
		assert.Contains(t, warnings, want)
		assert.NotContains(t, warnings, "s3cret")
	}
}

func quote(t *testing.T, s string) string {
	t.Helper()
	data, err := json.Marshal(s)
	require.NoError(t, err)
	return string(data)
}
