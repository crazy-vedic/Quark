package insomnia

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/importkit"
)

const (
	mimeForm      = "application/x-www-form-urlencoded"
	mimeMultipart = "multipart/form-data"
	mimeGraphQL   = "application/graphql"
	mimeFile      = "application/octet-stream"

	mimeJSON = "application/json"
)

// request maps one request. It returns nil, with a warning, for a kind of
// request Quark does not have.
func (im *importer) request(
	owner string,
	it *item,
	inherited map[string]bool,
) (*domain.Request, error) {
	id := string(it.Meta.ID)
	switch {
	case it.ProtoMethodName != nil || strings.HasPrefix(id, "greq"):
		im.unsupported(owner, "gRPC")
		return nil, nil
	case strings.HasPrefix(id, "socketio-req"):
		im.unsupported(owner, "Socket.IO")
		return nil, nil
	}
	im.scripts(owner, it)
	im.dropped(owner, len(it.Examples) > 0, "saved examples")
	im.dropped(owner, it.description() != "", "description")

	method := "GET" // WebSocket requests have none
	if it.Method != nil {
		method = strings.ToUpper(strings.TrimSpace(string(*it.Method)))
	}
	if err := domain.ValidMethod(method); err != nil {
		return nil, errors.New(owner + ": the request method is not valid")
	}
	req := &domain.Request{Name: string(it.Name), Method: method}

	var rawURL string
	if it.URL != nil {
		rawURL = importkit.NormalizeURL(im.text(owner, string(*it.URL)))
	}
	var params domain.RequestParams
	req.URL, params.DisabledQuery = importkit.AddQuery(rawURL, im.fields(owner, it.Parameters))
	params.PathValues = importkit.PathValues(&im.warnings, owner, req.URL,
		im.fields(owner, it.PathParameters))

	headers := im.fields(owner, it.Headers)
	im.joinedHeaders(owner, headers, inherited)
	headers = im.body(owner, it, req, headers)
	req.Headers, params.DisabledHeaders = importkit.RequestHeaders(headers)
	req.Params = params.String()

	auth := im.auth(owner, it.Authentication)
	req.AuthType, req.AuthConfig = domain.NormalizeAuthType(auth.Type), auth.Config
	req.Options = im.settings(owner, it)
	return req, nil
}

func (im *importer) settings(owner string, it *item) domain.RequestOptions {
	var opts domain.RequestOptions
	switch it.FollowRedirects + it.Settings.FollowRedirects {
	case "on":
		opts.FollowRedirects = new(bool)
		*opts.FollowRedirects = true
	case "off":
		opts.FollowRedirects = new(bool)
	}
	for _, encode := range []*bool{it.EncodeURL, it.Settings.EncodeURL} {
		im.dropped(owner, encode != nil && !*encode, "the setting to send the URL unencoded")
	}
	return opts
}

func (im *importer) fields(owner string, rows []param) []importkit.Field {
	out := make([]importkit.Field, 0, len(rows))
	for _, row := range rows {
		out = append(out, importkit.Field{
			Name:  im.text(owner, string(row.Name)),
			Value: im.text(owner, string(row.Value)), Disabled: row.Disabled,
		})
	}
	return out
}

// body sets the request body and returns the headers it needs.
func (im *importer) body(
	owner string,
	it *item,
	req *domain.Request,
	headers []importkit.Field,
) []importkit.Field {
	b := it.Body
	im.dropped(owner, b.Value != "", "saved WebSocket messages")
	mime, _, _ := strings.Cut(string(b.MimeType), ";")
	mime = strings.ToLower(strings.TrimSpace(mime))

	convert := func(s string) string { return im.text(owner, s) }
	if it.DisableRenderRequestBody ||
		it.Settings.RenderRequestBody != nil && !*it.Settings.RenderRequestBody {
		// The body is sent as written, so its {{ must stay literal.
		convert = func(s string) string { return strings.ReplaceAll(s, "{{", `\{{`) }
	}

	switch {
	case mime == mimeForm:
		rows := make([]importkit.Field, 0, len(b.Params))
		for _, p := range b.Params {
			rows = append(rows, importkit.Field{
				Name: convert(string(p.Name)), Value: convert(string(p.Value)),
				Disabled: p.Disabled,
			})
		}
		req.BodyType = domain.BodyTypeFormURLEncoded
		req.Body = importkit.FormBody(&im.warnings, owner, rows)
	case mime == mimeMultipart:
		req.BodyType, req.Body = domain.BodyTypeMultipart, im.multipart(owner, b.Params, convert)
	case mime == mimeGraphQL:
		return im.graphQL(owner, string(b.Text), convert, req, headers)
	case b.FileName != "":
		req.BodyType, req.Body = domain.BodyTypeRaw, "@"+im.file(owner, string(b.FileName))
		return importkit.WithContentType(headers, string(b.MimeType))
	case b.Text == "":
		req.BodyType = domain.BodyTypeNone
	case mime == mimeJSON:
		req.BodyType = domain.BodyTypeJSON
		req.Body = domain.EscapeFileRef(convert(string(b.Text)))
	default:
		req.BodyType = domain.BodyTypeRaw
		req.Body = domain.EscapeFileRef(convert(string(b.Text)))
		return importkit.WithContentType(headers, string(b.MimeType))
	}
	return headers
}

// file keeps the path of a file to upload. Nothing is read now, but it will
// be when the request is sent, so the user must know about it.
func (im *importer) file(owner, name string) string {
	name = im.text(owner, name)
	im.warnings.Addf("%s: sends the file %q; check that it is the one you mean to send",
		owner, name)
	return name
}

func (im *importer) multipart(owner string, rows []param, convert func(string) string) string {
	var parts []domain.MultipartPart
	for _, row := range rows {
		if row.Disabled {
			importkit.DisabledField(&im.warnings, owner, string(row.Name))
			continue
		}
		part := domain.MultipartPart{Name: convert(string(row.Name))}
		switch {
		case row.Type != "file":
			part.Value = convert(string(row.Value))
		case row.FileName == "":
			im.warnings.Addf("%s: file field %q has no file; skipped", owner, string(row.Name))
			continue
		default:
			part.File = im.file(owner, string(row.FileName))
			part.Filename = filepath.Base(part.File)
		}
		parts = append(parts, part)
	}
	encoded, err := domain.MarshalMultipartParts(parts)
	if err != nil {
		im.warnings.Addf("%s: the multipart body was not imported", owner)
	}
	return encoded
}

// graphQL maps a body that Insomnia stores as the JSON it sends.
func (im *importer) graphQL(
	owner, source string,
	convert func(string) string,
	req *domain.Request,
	headers []importkit.Field,
) []importkit.Field {
	var stored struct {
		Query         string          `json:"query"`
		Variables     json.RawMessage `json:"variables"`
		OperationName string          `json:"operationName"`
	}
	if strings.TrimSpace(source) == "" {
		req.BodyType = domain.BodyTypeGraphQL
		return headers
	}
	if json.Unmarshal([]byte(source), &stored) != nil {
		// Templates outside strings make it invalid JSON.
		im.warnings.Addf("%s: the GraphQL body was imported as plain JSON", owner)
		req.BodyType = domain.BodyTypeJSON
		req.Body = domain.EscapeFileRef(convert(source))
		return headers
	}
	im.dropped(owner, stored.OperationName != "", "GraphQL operation name")
	vars := string(stored.Variables)
	var quoted string
	if json.Unmarshal(stored.Variables, &quoted) == nil {
		vars = quoted // older versions store the variables as text
	}
	if vars == "null" {
		vars = ""
	}
	encoded, err := domain.MarshalGraphQLBody(domain.GraphQLBody{
		Query: convert(stored.Query), Variables: convert(vars),
	})
	if err != nil {
		im.warnings.Addf("%s: the GraphQL body was not imported", owner)
	}
	req.BodyType, req.Body = domain.BodyTypeGraphQL, encoded
	// Insomnia sends JSON, whatever a leftover header says.
	if importkit.HasHeader(headers, "Content-Type") {
		return importkit.ReplaceContentType(headers, mimeJSON)
	}
	return headers
}

func (im *importer) auth(owner string, a authentication) importkit.Auth {
	if a.Type == "" || a.Disabled {
		return importkit.InheritAuth
	}
	convert := func(s text) string { return im.text(owner, string(s)) }
	src := importkit.AuthSource{}
	switch a.Type {
	case "none":
		return importkit.NoAuth
	case "basic", "digest":
		src.Type = domain.AuthTypeBasic
		if a.Type == "digest" {
			src.Type = domain.AuthTypeDigest
		}
		src.Username, src.Password = convert(a.Username), convert(a.Password)
		im.dropped(owner, a.UseISO88591, "the ISO 8859-1 encoding of basic auth")
	case "bearer":
		src.Type, src.Token = domain.AuthTypeBearer, convert(a.Token)
		prefix := convert(a.Prefix)
		if prefix == "" || prefix == "Bearer" || src.Token == "" {
			break
		}
		// Quark's bearer auth always writes "Bearer".
		src = importkit.AuthSource{Type: domain.AuthTypeAPIKey, AuthConfig: domain.AuthConfig{
			In: "header", Name: "Authorization", Value: prefix + " " + src.Token,
		}}
		if prefix == "NO_PREFIX" {
			src.Value = convert(a.Token)
		}
	case "apikey":
		src.Type, src.In = domain.AuthTypeAPIKey, "header"
		src.Name, src.Value = convert(a.Key), convert(a.Value)
		switch a.AddTo {
		case "", "header":
		case "queryParams":
			src.In = "query"
		default:
			return importkit.UnsupportedAuth(&im.warnings, owner, "apikey in "+string(a.AddTo))
		}
	case "oauth2":
		return im.oauth2(owner, a, convert)
	default:
		return importkit.UnsupportedAuth(&im.warnings, owner, string(a.Type))
	}
	return importkit.MapAuth(&im.warnings, owner, src)
}

func (im *importer) oauth2(
	owner string,
	a authentication,
	convert func(text) string,
) importkit.Auth {
	src := importkit.AuthSource{AuthConfig: domain.AuthConfig{
		TokenURL: convert(a.AccessTokenURL), ClientID: convert(a.ClientID),
		ClientSecret: convert(a.ClientSecret), Scope: convert(a.Scope),
	}}
	switch a.GrantType {
	case "client_credentials":
		src.Type = domain.AuthTypeOAuth2ClientCredentials
		if a.CredentialsBody {
			im.warnings.Addf("%s: Quark sends the OAuth 2.0 client credentials in the "+
				"Authorization header, not in the body", owner)
		}
	case "authorization_code":
		src.Type = domain.AuthTypeOAuth2AuthorizationCode
		src.AuthURL = convert(a.AuthorizationURL)
		if a.RedirectURL != "" {
			im.warnings.Addf("%s: the OAuth 2.0 callback URL was not imported; "+
				"Quark uses its own local address", owner)
		}
	default:
		return importkit.UnsupportedAuth(&im.warnings, owner, "oauth2 "+string(a.GrantType))
	}
	im.dropped(owner, a.Audience+a.Resource != "", "OAuth 2.0 audience or resource")
	if a.TokenPrefix != "" && a.TokenPrefix != "Bearer" {
		im.warnings.Addf("%s: Quark sends the OAuth 2.0 token as \"Authorization: Bearer\"", owner)
	}
	return importkit.MapAuth(&im.warnings, owner, src)
}

var (
	comment    = regexp.MustCompile(`(?s)\{#.*?#\}`)
	expression = regexp.MustCompile(`(?s)\{\{(.*?)\}\}`)
	tag        = regexp.MustCompile(`(?s)\{%-?\s*(\w*)(.*?)-?%\}`)

	// variablePath is a variable, such as _.api.key or _['x-y'][0].
	variablePath = regexp.MustCompile(
		`^(?:[\p{L}_$][\p{L}\p{N}_$]*)(?:\.[\p{L}_$][\p{L}\p{N}_$]*|\[(?:\d+|'[^']*'|"[^"]*")\])*$`)
	quotedKey = regexp.MustCompile(`\[['"]([^'"]*)['"]\]`)
)

// text rewrites Nunjucks templates to Quark's {{name}}. What Quark cannot
// evaluate stays as it is and is reported without its arguments, since these
// can hold secrets.
func (im *importer) text(owner, s string) string {
	if !strings.Contains(s, "{") {
		return s
	}
	s = comment.ReplaceAllString(s, "")
	s = tag.ReplaceAllStringFunc(s, func(match string) string {
		parts := tag.FindStringSubmatch(match)
		args := tagArguments(parts[2])
		switch parts[1] + " " + args {
		case "uuid ", "uuid v4":
			return "{{$guid}}"
		case "now ", "now iso-8601":
			return "{{$isoTimestamp}}"
		case "now unix", "now seconds", "now s":
			return "{{$timestamp}}"
		}
		im.warnings.Addf("%s: uses the template tag %q, which Quark cannot evaluate; "+
			"replace it", owner, parts[1])
		return match
	})
	return expression.ReplaceAllStringFunc(s, func(match string) string {
		name := strings.TrimSpace(strings.Trim(match[2:len(match)-2], "-"))
		if importkit.IsDynamic(name) {
			return match // a tag converted above
		}
		if !variablePath.MatchString(name) {
			im.warnings.Addf("%s: uses a template expression that Quark cannot evaluate; "+
				"replace it", owner)
			return match
		}
		name = quotedKey.ReplaceAllString(name, ".$1")
		name = strings.TrimPrefix(name, "_.")
		importkit.CheckVariable(&im.warnings, owner, name)
		return "{{" + name + "}}"
	})
}

// tagArguments returns the arguments of a template tag without quotes and
// without empty ones at the end, which Insomnia writes for unset options.
func tagArguments(s string) string {
	args := strings.Split(s, ",")
	for i := range args {
		args[i] = strings.Trim(strings.TrimSpace(args[i]), `'"`)
	}
	return strings.TrimRight(strings.Join(args, ","), ",")
}
