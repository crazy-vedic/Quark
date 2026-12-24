package bruno

import (
	"errors"
	"fmt"
	"mime"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/importkit"
)

const (
	contentTypeMark = "@contentType("
	fileMark        = "@file("
)

var methods = map[string]bool{
	"get": true, "post": true, "put": true, "delete": true, "patch": true,
	"options": true, "head": true, "connect": true, "trace": true, "http": true,
}

// requestFile is a parsed request, before it is mapped.
type requestFile struct {
	name   string
	owner  string // how warnings name the request
	meta   map[string]string
	tags   bool
	blocks []block
}

func newRequestFile(file string, blocks []block) *requestFile {
	r := &requestFile{blocks: blocks, meta: map[string]string{}}
	for _, b := range blocks {
		if b.name != "meta" {
			continue
		}
		for _, p := range b.pairs {
			r.meta[p.key] = p.value
			r.tags = r.tags || p.key == "tags" && len(p.list) > 0
		}
	}
	r.name = r.meta["name"]
	if r.name == "" {
		r.name = strings.TrimSuffix(path.Base(file), bruExt)
	}
	label := r.name
	if dir := path.Dir(file); dir != "." {
		label = dir + "/" + r.name
	}
	r.owner = fmt.Sprintf("request %q", label)
	return r
}

// request maps one file. It returns nil, with a warning, for files that hold
// something Quark cannot store, such as a gRPC call.
func (im *importer) request(r *requestFile) (*domain.Request, error) {
	var call *block
	var headers, query, pathParams []importkit.Field
	var skipped []string
	bodies := map[string]block{}
	for i := range r.blocks {
		b := r.blocks[i]
		switch {
		case b.name == "grpc" || b.name == "app":
			im.warnings.Addf("%s: %s requests are not supported; skipped", r.owner, b.name)
			return nil, nil
		case methods[b.name] || b.name == "ws":
			if call != nil {
				return nil, errors.New("more than one method block")
			}
			call = &r.blocks[i]
		case b.name == "headers":
			headers = append(headers, im.fields(r.owner, b.pairs)...)
		case b.name == "params:query" || b.name == "query":
			query = append(query, im.fields(r.owner, b.pairs)...)
		case b.name == "params:path":
			pathParams = append(pathParams, im.fields(r.owner, b.pairs)...)
		case strings.HasPrefix(b.name, "body") && b.name != "body:ws":
			bodies[strings.TrimPrefix(strings.TrimPrefix(b.name, "body"), ":")] = b
		case b.name == "body:ws":
			skipped = append(skipped, "saved WebSocket messages")
		case b.name == "vars:pre-request":
			for _, p := range b.pairs {
				if !p.disabled && p.key != "" {
					im.warnings.Addf("%s: request variable %q was not imported; "+
						"add it to an environment", r.owner, strings.TrimPrefix(p.key, "@"))
				}
			}
		case b.name == "meta" || b.name == "settings" || strings.HasPrefix(b.name, "auth:"):
		default:
			skipped = append(skipped, featureName(b.name))
		}
	}
	if call == nil {
		if r.meta["type"] == "app" {
			im.warnings.Addf("%s: app requests are not supported; skipped", r.owner)
			return nil, nil
		}
		return nil, errors.New("no method block such as \"get {\"")
	}
	if r.tags {
		skipped = append(skipped, "tags")
	}
	im.skippedFeatures(r.owner, skipped)

	method := strings.ToUpper(call.name)
	switch call.name {
	case "http":
		method = strings.ToUpper(last(call.pairs, "method"))
	case "ws":
		method = "GET"
	}
	if err := domain.ValidMethod(method); err != nil {
		return nil, errors.New("the request method is not valid")
	}

	req := &domain.Request{Name: r.name, Method: method, Options: im.settings(r)}
	req.URL = importkit.NormalizeURL(im.text(r.owner, last(call.pairs, "url")))
	var params domain.RequestParams
	req.URL, params.DisabledQuery = im.query(r.owner, req.URL, query)
	params.PathValues = importkit.PathValues(&im.warnings, r.owner, req.URL, pathParams)

	headers = im.body(r, req, bodies, headers, last(call.pairs, "body"))
	req.Headers, params.DisabledHeaders = importkit.RequestHeaders(headers)
	req.Params = params.String()

	auth := im.auth(r.owner, last(call.pairs, "auth"), newAuthBlocks(r.blocks))
	req.AuthType, req.AuthConfig = domain.NormalizeAuthType(auth.Type), auth.Config
	return req, nil
}

// query merges the params:query block into rawURL. Bruno sends the query of
// the URL and keeps the block in step with it, so the block matters only for
// switched-off params and for files written by hand without a query.
func (im *importer) query(
	owner, rawURL string,
	rows []importkit.Field,
) (string, []domain.QueryParam) {
	if strings.Contains(rawURL, "?") {
		inURL := map[string]bool{}
		for _, p := range domain.ParseURLQuery(rawURL) {
			inURL[p.Key] = true
		}
		kept := rows[:0:0]
		for _, row := range rows {
			if row.Disabled {
				kept = append(kept, row)
			} else if !inURL[row.Name] {
				im.warnings.Addf("%s: query parameter %q is not part of the URL, "+
					"so Bruno does not send it; it was not imported", owner, row.Name)
			}
		}
		rows = kept
	}
	return importkit.AddQuery(rawURL, rows)
}

// fields converts pairs to rows with Quark variables.
func (im *importer) fields(owner string, pairs []pair) []importkit.Field {
	rows := make([]importkit.Field, 0, len(pairs))
	for _, p := range pairs {
		rows = append(rows, importkit.Field{
			Name: im.text(owner, p.key), Value: im.text(owner, p.value), Disabled: p.disabled,
		})
	}
	return rows
}

func (im *importer) settings(r *requestFile) domain.RequestOptions {
	var opts domain.RequestOptions
	for _, b := range r.blocks {
		if b.name != "settings" {
			continue
		}
		for _, p := range b.pairs {
			n, err := strconv.Atoi(p.value)
			switch p.key {
			case "followRedirects":
				follow := p.value == "true"
				opts.FollowRedirects = &follow
			case "maxRedirects":
				if err == nil && n >= 0 {
					opts.MaxRedirects = &n
				}
			case "timeout":
				if err == nil && n > 0 {
					opts.TimeoutMS = n
				}
			case "encodeUrl", "keepAliveInterval":
				// Quark always sends a valid, encoded URL.
			default:
				if p.value != "false" {
					im.warnings.Addf("%s: setting %q was not imported", r.owner, p.key)
				}
			}
		}
	}
	return opts
}

// body sets the body that mode selects and returns the headers it needs.
func (im *importer) body(
	r *requestFile,
	req *domain.Request,
	bodies map[string]block,
	headers []importkit.Field,
	mode string,
) []importkit.Field {
	if mode == "" {
		if _, ok := bodies[""]; ok {
			mode = "json" // a plain "body" block is JSON
		}
	}
	// Bruno keeps the bodies of modes that are not selected.
	b := bodies[blockOfMode(mode)]
	if _, ok := bodies["json"]; mode == "json" && !ok {
		b = bodies[""]
	}
	for name := range bodies {
		if name != blockOfMode(mode) && name != "" &&
			(mode != "graphql" || name != "graphql:vars") {
			im.warnings.Addf("%s: the unused %q body was not imported", r.owner, name)
		}
	}
	switch mode {
	case "", "none":
		req.BodyType = domain.BodyTypeNone
	case "json":
		text, stripped := stripJSONComments(b.text)
		if stripped {
			im.warnings.Addf("%s: comments were removed from the JSON body, "+
				"as Bruno does when it sends it", r.owner)
		}
		req.BodyType = domain.BodyTypeJSON
		req.Body = domain.EscapeFileRef(im.text(r.owner, text))
	case "text", "xml", "sparql":
		req.BodyType = domain.BodyTypeRaw
		req.Body = domain.EscapeFileRef(im.text(r.owner, b.text))
		return importkit.WithContentType(headers, map[string]string{
			"text": "text/plain", "xml": "application/xml", "sparql": "application/sparql-query",
		}[mode])
	case "formUrlEncoded", "form-urlencoded":
		req.BodyType = domain.BodyTypeFormURLEncoded
		req.Body = importkit.FormBody(&im.warnings, r.owner, im.fields(r.owner, b.pairs))
	case "multipartForm", "multipart-form":
		req.BodyType = domain.BodyTypeMultipart
		req.Body = im.multipart(r.owner, b.pairs)
	case "graphql":
		vars, _ := stripJSONComments(bodies["graphql:vars"].text)
		body, err := domain.MarshalGraphQLBody(domain.GraphQLBody{
			Query: im.text(r.owner, b.text), Variables: im.text(r.owner, vars),
		})
		if err != nil {
			im.warnings.Addf("%s: the GraphQL body was not imported", r.owner)
		}
		req.BodyType, req.Body = domain.BodyTypeGraphQL, body
	case "file":
		return im.fileBody(r.owner, req, b.pairs, headers)
	default:
		req.BodyType = domain.BodyTypeNone
		im.warnings.Addf("%s: body mode %q is not supported; body not imported", r.owner, mode)
	}
	return headers
}

// blockOfMode returns the block that holds a mode's body.
func blockOfMode(mode string) string {
	switch mode {
	case "formUrlEncoded":
		return "form-urlencoded"
	case "multipartForm":
		return "multipart-form"
	}
	return mode
}

// splitContentType cuts a trailing "@contentType(type)" off a value.
func splitContentType(value string) (rest, contentType string) {
	i := strings.LastIndex(value, contentTypeMark)
	if i < 0 || !strings.HasSuffix(value, ")") {
		return value, ""
	}
	contentType = value[i+len(contentTypeMark) : len(value)-1]
	return strings.TrimSpace(value[:i]), strings.TrimSpace(contentType)
}

// fileNames returns the paths of "@file(a|b)".
func fileNames(value string) ([]string, bool) {
	inner, ok := strings.CutPrefix(value, fileMark)
	if !ok || !strings.HasSuffix(inner, ")") {
		return nil, false
	}
	var names []string
	for _, name := range strings.Split(strings.TrimSuffix(inner, ")"), "|") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names, true
}

func (im *importer) multipart(owner string, pairs []pair) string {
	var parts []domain.MultipartPart
	for _, p := range pairs {
		if p.disabled {
			importkit.DisabledField(&im.warnings, owner, p.key)
			continue
		}
		name := im.text(owner, p.key)
		value, contentType := splitContentType(p.value)
		files, isFile := fileNames(value)
		if !isFile {
			if contentType != "" {
				im.warnings.Addf("%s: the content type of text field %q was not imported",
					owner, p.key)
			}
			parts = append(parts, domain.MultipartPart{Name: name, Value: im.text(owner, value)})
			continue
		}
		if len(files) == 0 {
			im.warnings.Addf("%s: file field %q has no file; skipped", owner, p.key)
		}
		for _, file := range files {
			if full, ok := im.file(owner, file); ok {
				parts = append(parts, domain.MultipartPart{
					Name: name, File: full, Filename: filepath.Base(full),
					ContentType: contentType,
				})
			}
		}
	}
	body, err := domain.MarshalMultipartParts(parts)
	if err != nil {
		im.warnings.Addf("%s: the multipart body was not imported", owner)
	}
	return body
}

// fileBody maps "body:file" to a body that is read from a file on send.
func (im *importer) fileBody(
	owner string,
	req *domain.Request,
	pairs []pair,
	headers []importkit.Field,
) []importkit.Field {
	req.BodyType = domain.BodyTypeRaw
	for _, p := range pairs {
		if p.disabled {
			continue // Bruno sends only the selected file.
		}
		value, contentType := splitContentType(p.value)
		files, _ := fileNames(value)
		if len(files) == 0 {
			continue
		}
		if full, ok := im.file(owner, files[0]); ok {
			req.Body = "@" + full
		}
		if _, _, err := mime.ParseMediaType(contentType); err == nil {
			return importkit.ReplaceContentType(headers, contentType)
		}
		return importkit.WithContentType(headers, "application/octet-stream")
	}
	im.warnings.Addf("%s: the file body has no selected file", owner)
	return headers
}

// file returns the absolute path of a file that a request sends. Bruno
// resolves relative paths against the collection. A path that leaves the
// collection, directly or through a link, is refused: sending the request
// would upload a file that the author of the collection chose, not the user.
func (im *importer) file(owner, name string) (string, bool) {
	refuse := func(reason string) (string, bool) {
		im.warnings.Addf("%s: the file it sends %s, so it was not imported; "+
			"add the file in Quark", owner, reason)
		return "", false
	}
	if importkit.HasPlaceholder(name) {
		return refuse("has a variable in its path")
	}
	full := filepath.FromSlash(name)
	if !filepath.IsAbs(full) {
		full = filepath.Join(im.dir, full)
	}
	full = filepath.Clean(full)
	if !inside(im.dir, full) {
		return refuse("is outside the collection directory")
	}
	if real, err := filepath.EvalSymlinks(full); err == nil && !inside(im.dir, real) {
		return refuse("is a link to a place outside the collection directory")
	}
	return full, true
}

func inside(dir, name string) bool {
	rel, err := filepath.Rel(dir, name)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// authBlocks holds the auth:* blocks of a file by type.
type authBlocks map[string][]pair

func newAuthBlocks(blocks []block) authBlocks {
	out := authBlocks{}
	for _, b := range blocks {
		if name, ok := strings.CutPrefix(b.name, "auth:"); ok {
			out[name] = append(out[name], b.pairs...)
		}
	}
	return out
}

func (im *importer) auth(owner, mode string, blocks authBlocks) importkit.Auth {
	get := func(key string) string { return im.text(owner, last(blocks[mode], key)) }
	var src importkit.AuthSource
	switch mode {
	case "", "none":
		return importkit.NoAuth
	case "inherit":
		return importkit.InheritAuth
	case "basic", "digest":
		src.Type = mode
		src.Username, src.Password = get("username"), get("password")
	case "bearer":
		src.Type, src.Token = mode, get("token")
	case "apikey":
		src.Type, src.Name, src.Value = domain.AuthTypeAPIKey, get("key"), get("value")
		src.In = domain.AuthAPIKeyInHeader
		if get("placement") == "queryparams" {
			src.In = domain.AuthAPIKeyInQuery
		}
	case "oauth2":
		return im.oauth2(owner, get, blocks)
	default:
		return importkit.UnsupportedAuth(&im.warnings, owner, mode)
	}
	return importkit.MapAuth(&im.warnings, owner, src)
}

func (im *importer) oauth2(
	owner string,
	get func(string) string,
	blocks authBlocks,
) importkit.Auth {
	var src importkit.AuthSource
	grant := get("grant_type")
	switch grant {
	case "client_credentials":
		src.Type = domain.AuthTypeOAuth2ClientCredentials
	case "authorization_code":
		src.Type = domain.AuthTypeOAuth2AuthorizationCode
		src.AuthURL = get("authorization_url")
		if get("callback_url") != "" {
			im.warnings.Addf("%s: the OAuth 2.0 callback URL was not imported; "+
				"Quark uses its own local address", owner)
		}
	default:
		return importkit.UnsupportedAuth(&im.warnings, owner, "oauth2 "+grant)
	}
	src.TokenURL, src.Scope = get("access_token_url"), get("scope")
	src.ClientID, src.ClientSecret = get("client_id"), get("client_secret")
	if src.ClientSecret != "" && get("credentials_placement") == "body" {
		im.warnings.Addf("%s: Quark sends the OAuth 2.0 client credentials in the "+
			"Authorization header, not in the body", owner)
	}
	prefix := get("token_header_prefix")
	if get("token_placement") == "url" || prefix != "" && !strings.EqualFold(prefix, "bearer") {
		im.warnings.Addf("%s: Quark sends the OAuth 2.0 token as \"Authorization: Bearer\"", owner)
	}
	for name := range blocks {
		if strings.HasPrefix(name, "oauth2:additional_params") {
			im.warnings.Addf("%s: additional OAuth 2.0 parameters were not imported", owner)
		}
	}
	return importkit.MapAuth(&im.warnings, owner, src)
}

var bruVariable = regexp.MustCompile(`\{\{([^{}]*)\}\}`)

// text rewrites Bruno's variable syntax to Quark's. Both write {{name}};
// Bruno also has process variables, prompts and more dynamic variables.
func (im *importer) text(owner, s string) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	return bruVariable.ReplaceAllStringFunc(s, func(match string) string {
		name := strings.TrimSpace(match[2 : len(match)-2])
		switch {
		case name == "":
			return match
		case strings.HasPrefix(name, "process.env."):
			name = strings.TrimPrefix(name, "process.env.")
			im.warnings.Addf("%s: reads process.env.%s; it became {{%s}}, "+
				"so add that variable to an environment", owner, name, name)
		case strings.HasPrefix(name, "?"):
			im.warnings.Addf("%s: uses a prompt variable, which Quark does not have", owner)
		case strings.HasPrefix(name, "$"):
			if !importkit.IsDynamic(name) {
				im.warnings.Addf("%s: uses {{%s}}, which Quark cannot generate", owner, name)
			}
		default:
			importkit.CheckVariable(&im.warnings, owner, name)
		}
		return "{{" + name + "}}"
	})
}

// stripJSONComments removes // and /* */ comments outside strings.
func stripJSONComments(s string) (string, bool) {
	if !strings.Contains(s, "/") {
		return s, false
	}
	var b strings.Builder
	inString, stripped := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inString && c == '\\' && i+1 < len(s):
			b.WriteByte(c)
			i++
			c = s[i]
		case c == '"':
			inString = !inString
		case !inString && c == '/' && i+1 < len(s) && s[i+1] == '/':
			end := strings.IndexByte(s[i:], '\n')
			stripped = true
			if end < 0 {
				return b.String(), stripped
			}
			i += end
			c = '\n'
		case !inString && c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return s, false // not a comment; keep the text as it is
			}
			stripped = true
			i += 2 + end + 1
			continue
		}
		b.WriteByte(c)
	}
	return b.String(), stripped
}
