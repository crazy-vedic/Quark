package postman

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/google/uuid"

	"github.com/crazy-vedic/quark/internal/domain"
)

// ImportCollection converts a Postman collection into Quark domain requests.
// It preserves nested folders as request groups. Requests retain their own
// Postman item names; the CLI decides how groups map to stored collections.
func ImportCollection(c *Collection) *ImportResult {
	return importCollection(c, false)
}

func importCollection(c *Collection, includeDisabledHeaders bool) *ImportResult {
	result := &ImportResult{
		CollectionName:      c.Info.Name,
		CollectionVariables: make(map[string]string),
	}
	for _, variable := range c.Variable {
		if variable.Disabled {
			continue
		}
		if strings.TrimSpace(variable.Key) == "" {
			result.Warnings = append(result.Warnings, "collection variable with empty key skipped")
			continue
		}
		value := variable.Value.String()
		if existing, duplicate := result.CollectionVariables[variable.Key]; duplicate {
			if existing != value {
				result.Warnings = append(
					result.Warnings,
					fmt.Sprintf("duplicate collection variable %q ignored", variable.Key),
				)
			}
			continue
		}
		result.CollectionVariables[variable.Key] = value
	}

	if c.Info.Name == "" {
		result.CollectionName = "Imported"
	}

	var authWarnings []string
	result.AuthType, result.AuthConfig, authWarnings = collectionAuth(c.Auth, "collection")
	result.Warnings = append(result.Warnings, authWarnings...)

	var idx int
	groups := make(map[string]*RequestGroup)
	var groupOrder []string
	getGroup := func(folderPath string) *RequestGroup {
		if group, ok := groups[folderPath]; ok {
			return group
		}
		group := &RequestGroup{Path: folderPath}
		groups[folderPath] = group
		groupOrder = append(groupOrder, folderPath)
		return group
	}
	var walk func(items []Item, prefix string)
	walk = func(items []Item, prefix string) {
		for _, item := range items {
			if item.Request != nil {
				req, warnings := mapRequest(item, "", idx, includeDisabledHeaders)
				if req != nil {
					result.Requests = append(result.Requests, req)
					getGroup(prefix).Requests = append(getGroup(prefix).Requests, req)
					result.Warnings = append(result.Warnings, warnings...)
					idx++
				}
			} else if len(item.Item) > 0 {
				// Nested folder: recurse with updated prefix
				newPrefix := prefix
				if newPrefix != "" {
					newPrefix += "/"
				}
				newPrefix += item.Name
				folder := getGroup(newPrefix)
				var folderWarnings []string
				folder.AuthType, folder.AuthConfig, folderWarnings = collectionAuth(
					item.Auth,
					"folder",
				)
				result.Warnings = append(result.Warnings, folderWarnings...)
				walk(item.Item, newPrefix)
			}
		}
	}

	walk(c.Item, "")
	for _, folderPath := range groupOrder {
		result.Groups = append(result.Groups, *groups[folderPath])
	}

	return result
}

func mapRequest(
	item Item,
	prefix string,
	sortOrder int,
	includeDisabledHeaders bool,
) (*domain.Request, []string) {
	if item.Request == nil {
		return nil, nil
	}

	req := item.Request

	// Build name: prefix/ItemName or just ItemName
	name := item.Name
	if prefix != "" {
		name = prefix + "/" + name
	}

	// Extract URL
	requestURL := req.URL.Raw
	if requestURL == "" {
		// Try to reconstruct from host + path
		requestURL = buildURL(req.URL)
	}

	// Extract headers as JSON object
	// A header switched off in Postman stays switched off, unless the caller
	// asked for it to be active. A warning then names it (never its value, which
	// may be a secret), because it will be sent.
	headersMap := make(map[string]string)
	var params domain.RequestParams
	var warnings []string
	for _, h := range req.Header {
		if h.Disabled && !includeDisabledHeaders && h.Key != "" {
			params.DisabledHeaders = append(params.DisabledHeaders, domain.DisabledHeader{
				Key: h.Key, Value: domain.EscapeFileRef(h.Value.String()),
			})
			continue
		}
		if h.Key == "" || h.Value == "" {
			continue
		}
		if h.Disabled {
			warnings = append(warnings, fmt.Sprintf(
				"request %q: header %q is disabled in Postman but was imported as an active "+
					"header because --include-disabled was given",
				name, h.Key))
		}
		headersMap[h.Key] = h.Value.String()
	}

	// Extract authentication: most types become headers; Digest needs a
	// challenge round-trip, so it is stored as request auth.
	authType, authConfig := mapRequestAuth(req.Auth)
	warnings = append(warnings, mapAuth(req.Auth, headersMap)...)
	// Postman requests without their own auth inherit from their folders and
	// collection, so they map to Quark's inherit type.
	if req.Auth == nil || req.Auth.Type == "inherit" {
		authType = domain.AuthTypeInherit
	}

	// Body
	body := ""
	bodyType := domain.BodyTypeRaw
	switch req.Body.Mode {
	case "raw":
		body = req.Body.Raw
		// Auto-set Content-Type from body language if not already present
		if _, ok := headersMap["Content-Type"]; !ok && req.Body.Options.Raw.Language != "" {
			ct := contentTypeFromLanguage(req.Body.Options.Raw.Language)
			if ct != "" {
				headersMap["Content-Type"] = ct
			}
		}
	case "urlencoded":
		body = encodeURLEncodedBody(req.Body.URLEncoded)
		bodyType = domain.BodyTypeFormURLEncoded
		if _, ok := headersMap["Content-Type"]; !ok {
			headersMap["Content-Type"] = "application/x-www-form-urlencoded"
		}
	case "formdata":
		parts, partWarnings := formDataParts(req.Body.FormData, name)
		warnings = append(warnings, partWarnings...)
		encoded, err := domain.MarshalMultipartParts(parts)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("form-data body of %q: %v", name, err))
		}
		body = encoded
		bodyType = domain.BodyTypeMultipart
	case "", "none":
		// No body.
	default:
		// Unsupported body mode: mark with warning but still import without body
		warnings = append(
			warnings,
			fmt.Sprintf("unsupported body mode %q for request %q", req.Body.Mode, name),
		)
	}

	// A stored "@..." value is a file reference (see domain.ParseFileRef);
	// Postman sends it as literal text, so escape it to keep that meaning.
	for key, value := range headersMap {
		headersMap[key] = domain.EscapeFileRef(value)
	}
	body = domain.EscapeFileRef(body)

	headersJSON := "{}"
	if len(headersMap) > 0 {
		b, _ := json.Marshal(headersMap)
		headersJSON = string(b)
	}

	return &domain.Request{
		ID:         uuid.New().String(),
		Name:       name,
		Method:     strings.ToUpper(req.Method),
		URL:        requestURL,
		Headers:    headersJSON,
		Params:     params.String(),
		Body:       body,
		AuthType:   authType,
		AuthConfig: authConfig,
		BodyType:   bodyType,
		SortOrder:  sortOrder,
	}, warnings
}

func encodeURLEncodedBody(params []BodyParam) string {
	parts := make([]string, 0, len(params))
	for _, p := range params {
		if p.Disabled {
			continue
		}
		parts = append(
			parts,
			escapeFormComponent(p.Key)+"="+escapeFormComponent(p.Value.String()),
		)
	}
	return strings.Join(parts, "&")
}

func escapeFormComponent(s string) string {
	var out strings.Builder
	for {
		start := strings.Index(s, "{{")
		if start == -1 {
			out.WriteString(url.QueryEscape(s))
			return out.String()
		}
		endRel := strings.Index(s[start+2:], "}}")
		if endRel == -1 {
			out.WriteString(url.QueryEscape(s))
			return out.String()
		}
		end := start + 2 + endRel + 2
		out.WriteString(url.QueryEscape(s[:start]))
		out.WriteString(s[start:end])
		s = s[end:]
	}
}

// formDataParts maps Postman form-data rows to multipart parts. A file row
// keeps its source path and is read when the request is sent; Postman does
// not store file contents, so a row without a source is skipped with a warning.
func formDataParts(params []FormDataParam, requestName string) ([]domain.MultipartPart, []string) {
	var parts []domain.MultipartPart
	var warnings []string
	for _, p := range params {
		if p.Disabled {
			continue
		}
		if p.Type != "file" {
			parts = append(parts, domain.MultipartPart{Name: p.Key, Value: p.Value.String()})
			continue
		}
		sources := formDataSources(p.Src)
		if len(sources) == 0 {
			warnings = append(warnings, fmt.Sprintf(
				"form-data file %q of %q has no source path; skipped", p.Key, requestName))
			continue
		}
		for _, src := range sources {
			filename := path.Base(strings.ReplaceAll(src, `\`, `/`))
			if filename == "." || filename == "/" {
				filename = p.Key
			}
			parts = append(parts, domain.MultipartPart{Name: p.Key, File: src, Filename: filename})
		}
	}
	return parts, warnings
}

func formDataSources(raw json.RawMessage) []string {
	var src string
	if err := json.Unmarshal(raw, &src); err == nil && src != "" {
		return []string{src}
	}

	var srcs []string
	if err := json.Unmarshal(raw, &srcs); err == nil {
		out := make([]string, 0, len(srcs))
		for _, src := range srcs {
			if src != "" {
				out = append(out, src)
			}
		}
		return out
	}

	return nil
}

// buildURL reconstructs a URL from Postman's structured URL fields.
func buildURL(u URL) string {
	if u.Raw != "" {
		return u.Raw
	}

	var parts []string
	if len(u.Host) > 0 {
		parts = append(parts, strings.Join(u.Host, "."))
	}
	for _, p := range u.Path {
		switch v := p.(type) {
		case string:
			parts = append(parts, v)
		case map[string]any:
			if key, ok := v["key"].(string); ok {
				parts = append(parts, key)
			}
		}
	}

	scheme := u.Protocol
	if scheme == "" {
		scheme = "https"
	}
	path := strings.Join(parts, "/")
	if path == "" {
		path = "/"
	}

	// Check if URL already has a scheme
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}

	// Add query parameters
	if len(u.Query) > 0 {
		q := url.Values{}
		for _, qp := range u.Query {
			q.Add(qp.Key, qp.Value.String())
		}
		path += "?" + q.Encode()
	}

	return scheme + "://" + path
}

// mapRequestAuth returns the Quark request auth for Postman auth types that
// cannot be expressed as a static header. Postman's digest realm, nonce and
// algorithm fields are ignored: Quark reads them from the server's challenge.
func mapRequestAuth(auth *Auth) (authType, authConfig string) {
	if auth == nil || auth.Type != authDigest {
		return "", ""
	}
	var cfg domain.AuthConfig
	for _, p := range auth.Digest {
		switch p.Key {
		case paramUsername:
			cfg.Username = p.Value.String()
		case paramPassword:
			cfg.Password = p.Value.String()
		}
	}
	if cfg.Username == "" && cfg.Password == "" {
		return "", ""
	}
	return domain.AuthTypeDigest, domain.MustAuthConfigJSON(cfg)
}

// mapAuth converts Postman authentication to Authorization headers.
// Returns warnings for unsupported auth types.
func mapAuth(auth *Auth, headers map[string]string) []string {
	if auth == nil {
		return nil
	}

	var warnings []string

	switch auth.Type {
	case "bearer":
		var token string
		for _, p := range auth.Bearer {
			if p.Key == "token" {
				token = p.Value.String()
			}
		}
		if token != "" {
			headers["Authorization"] = "Bearer " + token
		} else {
			warnings = append(warnings, "bearer auth token is empty; Authorization header not set")
		}
	case "basic":
		var username, password string
		for _, p := range auth.Basic {
			if p.Key == paramUsername {
				username = p.Value.String()
			}
			if p.Key == paramPassword {
				password = p.Value.String()
			}
		}
		if username != "" {
			// Basic auth: base64-encode per RFC 7617, consistent with curl importer.
			creds := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
			headers["Authorization"] = "Basic " + creds
		}
	case "apikey":
		var keyName, value, in string
		for _, p := range auth.APIKey {
			switch p.Key {
			case "key":
				keyName = p.Value.String()
			case "value":
				value = p.Value.String()
			case "in":
				in = p.Value.String()
			}
		}
		switch {
		case keyName == "":
			warnings = append(warnings, "apikey auth missing key name; header not set")
		case in != "header":
			warnings = append(
				warnings,
				fmt.Sprintf("apikey auth location %q not supported; header import only", in),
			)
		default:
			headers[keyName] = value
		}
	case authDigest:
		// Mapped to request auth by mapRequestAuth.
		if t, _ := mapRequestAuth(auth); t == "" {
			warnings = append(warnings, "digest auth has no username or password; auth not set")
		}
	case "noauth":
		// No auth, nothing to do
	case "":
		// Empty auth type
	default:
		warnings = append(warnings, fmt.Sprintf("unsupported auth type %q (skipped)", auth.Type))
	}

	return warnings
}

// contentTypeFromLanguage maps Postman body language identifiers to Content-Type headers.
func contentTypeFromLanguage(lang string) string {
	switch lang {
	case "json":
		return "application/json"
	case "xml":
		return "application/xml"
	case "text":
		return "text/plain"
	case "html":
		return "text/html"
	case "javascript":
		return "application/javascript"
	default:
		return ""
	}
}

// collectionAuth maps Postman collection or folder auth to the auth a
// collection can store. Types that cannot be stored are reported as warnings
// and left inherited. kind names the level for those warnings.
func collectionAuth(auth *Auth, kind string) (authType, authConfig string, warnings []string) {
	if auth == nil || auth.Type == "" || auth.Type == "inherit" {
		return "", "", nil
	}
	param := func(params []AuthParam, key string) string {
		for _, p := range params {
			if p.Key == key {
				return p.Value.String()
			}
		}
		return ""
	}
	switch auth.Type {
	case "noauth":
		return domain.AuthTypeNone, "", nil
	case "bearer":
		token := param(auth.Bearer, "token")
		if token == "" {
			return "", "", []string{kind + " bearer auth has no token; auth not set"}
		}
		return domain.AuthTypeBearer, domain.MustAuthConfigJSON(
			domain.AuthConfig{Token: token},
		), nil
	case "basic":
		cfg := domain.AuthConfig{
			Username: param(auth.Basic, paramUsername),
			Password: param(auth.Basic, paramPassword),
		}
		if cfg.Username == "" && cfg.Password == "" {
			return "", "", []string{kind + " basic auth has no username or password; auth not set"}
		}
		return domain.AuthTypeBasic, domain.MustAuthConfigJSON(cfg), nil
	case authDigest:
		authType, authConfig = mapRequestAuth(auth)
		if authType == "" {
			return "", "", []string{kind + " digest auth has no username or password; auth not set"}
		}
		return authType, authConfig, nil
	case "apikey":
		in := domain.AuthAPIKeyInHeader
		if strings.EqualFold(param(auth.APIKey, "in"), "query") {
			in = domain.AuthAPIKeyInQuery
		}
		cfg := domain.AuthConfig{
			In:    in,
			Name:  param(auth.APIKey, "key"),
			Value: param(auth.APIKey, "value"),
		}
		if cfg.Name == "" {
			return "", "", []string{kind + " API key has no key name; auth not set"}
		}
		return domain.AuthTypeAPIKey, domain.MustAuthConfigJSON(cfg), nil
	default:
		return "", "", []string{fmt.Sprintf(
			"%s auth type %q is not supported and is not imported",
			kind, auth.Type)}
	}
}
