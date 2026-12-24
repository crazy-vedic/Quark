package bruno

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/fileformat"
)

func findRequest(t *testing.T, c *fileformat.Collection, name string) *domain.Request {
	t.Helper()
	for _, req := range c.Requests {
		if req.Name == name {
			return req
		}
	}
	for _, child := range c.Children {
		for _, req := range child.Requests {
			if req.Name == name {
				return req
			}
		}
		for _, grandchild := range child.Children {
			for _, req := range grandchild.Requests {
				if req.Name == name {
					return req
				}
			}
		}
	}
	require.Fail(t, "request not found", name)
	return nil
}

// readOne imports a collection that holds one request file.
func readOne(t *testing.T, content string) (*domain.Request, string) {
	t.Helper()
	res, err := Read(writeCollection(t, map[string]string{"one.bru": content}))
	require.NoError(t, err)
	require.Len(t, res.Collection.Requests, 1)
	return res.Collection.Requests[0], strings.Join(res.Warnings, "\n")
}

func TestRequestURLParamsAndOptions(t *testing.T) {
	root := readShop(t).Collection
	find := findRequest(t, root, "Find order")
	assert.Equal(t, "GET", find.Method)
	assert.Equal(t, "{{baseUrl}}/orders/:id/lines?page=1&sort=asc", find.URL)
	assert.Equal(t, domain.AuthTypeInherit, find.AuthType)
	params, err := domain.ParseRequestParams(find.Params)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"id": "{{orderId}}"}, params.PathValues)
	assert.Equal(t, []domain.QueryParam{{Key: "verbose", Value: "true", Disabled: true}},
		params.DisabledQuery)

	login := findRequest(t, root, "Log in")
	assert.Equal(t, "{{baseUrl}}/login", login.URL, "spaces inside {{ }} are removed")
	assert.JSONEq(t, `{"X-Request-Id":"{{$guid}}","X-Machine":"{{HOSTNAME}}","X-Quoted":"kept"}`,
		login.Headers)
	params, err = domain.ParseRequestParams(login.Params)
	require.NoError(t, err)
	assert.Equal(t, []domain.DisabledHeader{{Key: "X-Trace", Value: "secret-trace-value"}},
		params.DisabledHeaders)
	require.NotNil(t, login.Options.FollowRedirects)
	assert.False(t, *login.Options.FollowRedirects)
	require.NotNil(t, login.Options.MaxRedirects)
	assert.Equal(t, 3, *login.Options.MaxRedirects)
	assert.Equal(t, 2500, login.Options.TimeoutMS)
	assert.Equal(t, domain.AuthTypeNone, login.AuthType)
}

func TestRequestBodies(t *testing.T) {
	root := readShop(t).Collection
	login := findRequest(t, root, "Log in")
	assert.Equal(t, domain.BodyTypeJSON, login.BodyType)
	assert.JSONEq(t, `{"user":"ada","site":"http://shop.test","nested":{}}`, login.Body)

	create := findRequest(t, root, "Create")
	assert.Equal(t, "REFUND", create.Method)
	assert.Equal(t, domain.BodyTypeFormURLEncoded, create.BodyType)
	assert.Equal(t, "reason=broken+%26+late&order+id={{orderId}}", create.Body)

	search := findRequest(t, root, "Search")
	assert.Equal(t, domain.BodyTypeGraphQL, search.BodyType)
	graphql, err := domain.ParseGraphQLBody(search.Body)
	require.NoError(t, err)
	assert.Contains(t, graphql.Query, "query Find($id: ID!)")
	assert.JSONEq(t, `{"id":"{{orderId}}"}`, graphql.Variables)

	upload := findRequest(t, root, "Upload")
	assert.Equal(t, domain.BodyTypeMultipart, upload.BodyType)
	parts, err := domain.ParseMultipartParts(upload.Body)
	require.NoError(t, err)
	scan, err := filepath.Abs(filepath.Join("testdata", "shop", "Orders", "assets", "scan.txt"))
	require.NoError(t, err)
	assert.Equal(t, []domain.MultipartPart{
		{Name: "note", Value: "hello world"},
		{Name: "scan", File: scan, Filename: "scan.txt", ContentType: "text/plain"},
	}, parts)
}

func TestRequestAuthTypes(t *testing.T) {
	root := readShop(t).Collection
	for name, want := range map[string]struct{ typ, config string }{
		"Upload": {domain.AuthTypeBasic, `{"username":"clerk","password":"{{clerkPassword}}"}`},
		"Create": {domain.AuthTypeDigest, `{"username":"ada","password":"pw-digest"}`},
		"Search": {domain.AuthTypeOAuth2ClientCredentials, `{"token_url":"{{baseUrl}}/token",` +
			`"client_id":"shop","client_secret":"{{clientSecret}}","scope":"orders"}`},
	} {
		req := findRequest(t, root, name)
		assert.Equal(t, want.typ, req.AuthType, name)
		assert.JSONEq(t, want.config, req.AuthConfig, name)
	}

	req, warnings := readOne(t, "get {\n  url: a.test\n  auth: apikey\n}\n"+
		"auth:apikey {\n  key: k\n  value: s3cret\n  placement: queryparams\n}")
	assert.JSONEq(t, `{"in":"query","name":"k","value":"s3cret"}`, req.AuthConfig)
	assert.Empty(t, warnings)

	req, warnings = readOne(t, "get {\n  url: a.test\n  auth: oauth2\n}\n"+
		"auth:oauth2 {\n  grant_type: authorization_code\n  callback_url: http://cb\n"+
		"  authorization_url: http://auth\n  access_token_url: http://token\n"+
		"  client_id: id\n  token_header_prefix: Token\n}\n"+
		"auth:oauth2:additional_params:auth_req:headers {\n  a: s3cret\n}")
	assert.Equal(t, domain.AuthTypeOAuth2AuthorizationCode, req.AuthType)
	assert.JSONEq(t, `{"auth_url":"http://auth","token_url":"http://token","client_id":"id"}`,
		req.AuthConfig)
	assert.Contains(t, warnings, "callback URL was not imported")
	assert.Contains(t, warnings, `as "Authorization: Bearer"`)
	assert.Contains(t, warnings, "additional OAuth 2.0 parameters")
	assert.NotContains(t, warnings, "s3cret")

	for _, mode := range []string{"awsv4", "ntlm", "wsse", "oauth1"} {
		req, warnings = readOne(t, "get {\n  url: a.test\n  auth: "+mode+"\n}\n"+
			"auth:"+mode+" {\n  secret: s3cret\n}")
		assert.Equal(t, domain.AuthTypeNone, req.AuthType)
		assert.Contains(t, warnings, `request "one": auth type "`+mode+`" is not supported`)
		assert.NotContains(t, warnings, "s3cret")
	}
	_, warnings = readOne(t, "get {\n  url: a.test\n  auth: oauth2\n}\n"+
		"auth:oauth2 {\n  grant_type: password\n}")
	assert.Contains(t, warnings, `"oauth2 password" is not supported`)
	_, warnings = readOne(t, "get {\n  url: a.test\n  auth: bearer\n}")
	assert.Contains(t, warnings, "bearer auth has no token")
}

func TestRequestRawAndFileBodies(t *testing.T) {
	req, _ := readOne(t, "post {\n  url: a.test\n  body: xml\n}\nbody:xml {\n  <a/>\n}")
	assert.Equal(t, "http://a.test", req.URL, "Bruno sends a URL without a scheme over http")
	assert.Equal(t, "<a/>", req.Body)
	assert.Equal(t, domain.BodyTypeRaw, req.BodyType)
	assert.JSONEq(t, `{"Content-Type":"application/xml"}`, req.Headers)

	req, _ = readOne(t, "post {\n  url: a.test\n  body: text\n}\n"+
		"headers {\n  content-type: text/csv\n}\nbody:text {\n  @/etc/passwd\n}")
	assert.Equal(t, "@@/etc/passwd", req.Body, "text must not turn into a file reference")
	assert.JSONEq(t, `{"content-type":"text/csv"}`, req.Headers)

	req, _ = readOne(t, "post {\n  url: a.test\n}\nbody {\n  {\"a\":1}\n}")
	assert.Equal(t, `{"a":1}`, req.Body, "a plain body block is JSON")

	const file = "post {\n  url: a.test\n  body: file\n}\nheaders {\n  Content-Type: x/y\n}\nbody:file {\n"
	req, _ = readOne(
		t,
		file+"  ~file: @file(no.bin)\n  file: @file(in.bin) @contentType(image/png)\n}",
	)
	require.True(t, strings.HasPrefix(req.Body, "@"))
	assert.True(t, filepath.IsAbs(req.Body[1:]))
	assert.Equal(t, "in.bin", filepath.Base(req.Body))
	assert.JSONEq(t, `{"Content-Type":"image/png"}`, req.Headers)

	req, warnings := readOne(t, file+"  ~file: @file(no.bin)\n}")
	assert.Empty(t, req.Body)
	assert.Contains(t, warnings, "no selected file")

	for _, name := range []string{"../up.txt", "/etc/passwd", "a/../../up.txt", ".", "{{home}}/x"} {
		req, warnings = readOne(t, file+"  file: @file("+name+")\n}")
		assert.Empty(t, req.Body, name)
		assert.Contains(t, warnings, "so it was not imported", name)
	}

	req, warnings = readOne(t, "post {\n  url: a.test\n  body: hologram\n}")
	assert.Equal(t, domain.BodyTypeNone, req.BodyType)
	assert.Contains(t, warnings, `body mode "hologram" is not supported`)
}

func TestRequestQueryBlockWithoutAMatchInTheURL(t *testing.T) {
	req, warnings := readOne(t, "get {\n  url: a.test\n}\nparams:query {\n  q: a b\n  ~r: 1\n}")
	assert.Equal(t, "http://a.test?q=a%20b", req.URL)
	assert.Empty(t, warnings)

	req, warnings = readOne(t, "get {\n  url: a.test?x=1\n}\nparams:query {\n  x: 1\n  y: 2\n}\n"+
		"params:path {\n  gone: 1\n}")
	assert.Equal(t, "http://a.test?x=1", req.URL)
	assert.Contains(t, warnings, `query parameter "y" is not part of the URL`)
	assert.Contains(t, warnings, `path parameter "gone"`)
}

func TestRequestWebSocketIsKeptWithoutItsMessages(t *testing.T) {
	req, warnings := readOne(t, "ws {\n  url: ws://a.test\n}\nbody:ws {\n  name: m\n}")
	assert.Equal(t, "ws://a.test", req.URL)
	assert.Equal(t, "GET", req.Method)
	assert.Contains(t, warnings, "saved WebSocket messages")
}

func TestRequestRejectsFilesWithoutOneMethod(t *testing.T) {
	for content, want := range map[string]string{
		"meta {\n  name: x\n}":                    "no method block",
		"get {\n  url: a\n}\npost {\n  url: b\n}": "more than one method block",
		"http {\n  method: a b\n  url: x\n}":      "method is not valid",
	} {
		_, err := Read(writeCollection(t, map[string]string{"bad.bru": content}))
		require.ErrorContains(t, err, "bad.bru: ")
		require.ErrorContains(t, err, want)
	}
	res, err := Read(writeCollection(t, map[string]string{"app.bru": "meta {\n  type: app\n}"}))
	require.NoError(t, err)
	assert.Empty(t, res.Collection.Requests)
	assert.Contains(t, res.Warnings[0], "app requests are not supported")
}

func TestVariableSyntaxQuarkCannotResolveIsReported(t *testing.T) {
	req, warnings := readOne(
		t,
		"get {\n  url: {{host}}/{{?Your name}}/{{$randomEmail}}/{{ }}/{{7}}\n}",
	)
	assert.Equal(t, "{{host}}/{{?Your name}}/{{$randomEmail}}/{{ }}/{{7}}", req.URL)
	assert.Contains(t, warnings, "prompt variable")
	assert.Contains(t, warnings, "{{$randomEmail}}")
	assert.Contains(t, warnings, `variable name "7"`)
}

func TestStripJSONComments(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":"//x\"//y"} // z`: `{"a":"//x\"//y"} `,
		"[1, /* two */ 3]":      "[1,  3]",
		"[1] /* open":           "[1] /* open",
		"// a\n1":               "\n1",
	} {
		got, _ := stripJSONComments(in)
		assert.Equal(t, want, got)
	}
}

// The imported tree must be what Quark can send: every placeholder resolves
// once the environment supplies its values.
func TestImportedRequestInterpolates(t *testing.T) {
	root := readShop(t).Collection
	out, err := exec.InterpolateRequest(findRequest(t, root, "Find order"),
		map[string]string{"baseUrl": "http://shop.test", "orderId": "a/7"}, nil)
	require.NoError(t, err)
	assert.Equal(t, "http://shop.test/orders/a/7/lines?page=1&sort=asc", out.URL)
}
