package curl

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/crazy-vedic/quark/internal/domain"
)

type optionKind uint8

const (
	optionHeader optionKind = iota
	optionMethod
	optionData
	optionDataRaw
	optionDataBinary
	optionDataURLEncode
	optionJSON
	optionForm
	optionFormString
	optionUser
	optionCookie
	optionURL
	optionURLQuery
	optionCert
	optionCertType
	optionKey
	optionCACert
	optionHead
	optionGet
	optionUserAgent
	optionReferer
	optionDigest
	optionFollowRedirects
	optionMaxRedirects
	optionInsecure
	optionProxy
	optionMaxTime
	optionIgnore
)

type optionDefinition struct {
	kind     optionKind
	hasValue bool
	warning  string
}

const (
	warnHTTPVersionIgnored = "HTTP version selection is not imported"
	warnTLSVersionIgnored  = "minimum TLS version is not imported"
)

var supportedOptions = map[string]optionDefinition{
	"-H":               {kind: optionHeader, hasValue: true},
	"--header":         {kind: optionHeader, hasValue: true},
	"-X":               {kind: optionMethod, hasValue: true},
	"--request":        {kind: optionMethod, hasValue: true},
	"-d":               {kind: optionData, hasValue: true},
	"--data":           {kind: optionData, hasValue: true},
	"--data-ascii":     {kind: optionData, hasValue: true},
	"--data-raw":       {kind: optionDataRaw, hasValue: true},
	"--data-binary":    {kind: optionDataBinary, hasValue: true},
	"--data-urlencode": {kind: optionDataURLEncode, hasValue: true},
	"--json":           {kind: optionJSON, hasValue: true},
	"-F":               {kind: optionForm, hasValue: true},
	"--form":           {kind: optionForm, hasValue: true},
	"--form-string":    {kind: optionFormString, hasValue: true},
	"-u":               {kind: optionUser, hasValue: true},
	"--user":           {kind: optionUser, hasValue: true},
	"-b":               {kind: optionCookie, hasValue: true},
	"--cookie":         {kind: optionCookie, hasValue: true},
	"--url":            {kind: optionURL, hasValue: true},
	"--url-query":      {kind: optionURLQuery, hasValue: true},
	"-E":               {kind: optionCert, hasValue: true},
	"--cert":           {kind: optionCert, hasValue: true},
	"--cert-type":      {kind: optionCertType, hasValue: true},
	"--key":            {kind: optionKey, hasValue: true},
	"--cacert":         {kind: optionCACert, hasValue: true},
	"-I":               {kind: optionHead},
	"--head":           {kind: optionHead},
	"-G":               {kind: optionGet},
	"--get":            {kind: optionGet},
	"-A":               {kind: optionUserAgent, hasValue: true},
	"--user-agent":     {kind: optionUserAgent, hasValue: true},
	"-e":               {kind: optionReferer, hasValue: true},
	"--referer":        {kind: optionReferer, hasValue: true},
	"--digest":         {kind: optionDigest},

	"-L":           {kind: optionFollowRedirects},
	"--location":   {kind: optionFollowRedirects},
	"--max-redirs": {kind: optionMaxRedirects, hasValue: true},
	"-k":           {kind: optionInsecure},
	"--insecure":   {kind: optionInsecure},
	"-x":           {kind: optionProxy, hasValue: true},
	"--proxy":      {kind: optionProxy, hasValue: true},
	"-m":           {kind: optionMaxTime, hasValue: true},
	"--max-time":   {kind: optionMaxTime, hasValue: true},
	"--location-trusted": {
		kind:    optionIgnore,
		warning: "trusted redirect behavior is not imported",
	},
	"--compressed": {
		kind:    optionIgnore,
		warning: "compression behavior is delegated to Quark's HTTP transport",
	},
	"-f": {
		kind:    optionIgnore,
		warning: "curl failure/output behavior is not imported",
	},
	"--fail": {
		kind:    optionIgnore,
		warning: "curl failure/output behavior is not imported",
	},
	"--fail-with-body": {
		kind:    optionIgnore,
		warning: "curl failure/output behavior is not imported",
	},
	"-s": {
		kind:    optionIgnore,
		warning: "curl terminal output behavior is not imported",
	},
	"--silent": {
		kind:    optionIgnore,
		warning: "curl terminal output behavior is not imported",
	},
	"-S": {
		kind:    optionIgnore,
		warning: "curl terminal output behavior is not imported",
	},
	"--show-error": {
		kind:    optionIgnore,
		warning: "curl terminal output behavior is not imported",
	},
	"-v": {
		kind:    optionIgnore,
		warning: "curl verbose output behavior is not imported",
	},
	"--verbose": {
		kind:    optionIgnore,
		warning: "curl verbose output behavior is not imported",
	},
	"--resolve": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "DNS override is not imported",
	},
	"--connect-to": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "connection routing override is not imported",
	},
	"--interface": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "interface binding is not imported",
	},
	"--retry": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "retry behavior is not imported",
	},
	"--retry-delay": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "retry behavior is not imported",
	},
	"--connect-timeout": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "timeout behavior is not imported",
	},
	"-o": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "output file behavior is not imported",
	},
	"--output": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "output file behavior is not imported",
	},
	"-c": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "cookie-jar persistence is not imported",
	},
	"--cookie-jar": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "cookie-jar persistence is not imported",
	},

	// Flags that only change curl's own output or connection handling.
	// Nothing to import, so they are skipped with a warning.
	"-i": {
		kind:    optionIgnore,
		warning: "response headers are always shown in Quark; --include is ignored",
	},
	"--include": {
		kind:    optionIgnore,
		warning: "response headers are always shown in Quark; --include is ignored",
	},
	"-N": {
		kind:    optionIgnore,
		warning: "output buffering does not apply; --no-buffer is ignored",
	},
	"--no-buffer": {
		kind:    optionIgnore,
		warning: "output buffering does not apply; --no-buffer is ignored",
	},
	"-g": {
		kind:    optionIgnore,
		warning: "URL globbing is never applied; --globoff is ignored",
	},
	"--globoff": {
		kind:    optionIgnore,
		warning: "URL globbing is never applied; --globoff is ignored",
	},
	"-#": {
		kind:    optionIgnore,
		warning: "progress display is ignored",
	},
	"--progress-bar": {
		kind:    optionIgnore,
		warning: "progress display is ignored",
	},
	"--no-progress-meter": {
		kind:    optionIgnore,
		warning: "progress display is ignored",
	},
	"-4": {
		kind:    optionIgnore,
		warning: "IP version selection is not imported",
	},
	"--ipv4": {
		kind:    optionIgnore,
		warning: "IP version selection is not imported",
	},
	"-6": {
		kind:    optionIgnore,
		warning: "IP version selection is not imported",
	},
	"--ipv6": {
		kind:    optionIgnore,
		warning: "IP version selection is not imported",
	},
	"--http1.0": {
		kind:    optionIgnore,
		warning: warnHTTPVersionIgnored,
	},
	"--http1.1": {
		kind:    optionIgnore,
		warning: warnHTTPVersionIgnored,
	},
	"--http2": {
		kind:    optionIgnore,
		warning: warnHTTPVersionIgnored,
	},
	"--http2-prior-knowledge": {
		kind:    optionIgnore,
		warning: warnHTTPVersionIgnored,
	},
	"--http3": {
		kind:    optionIgnore,
		warning: warnHTTPVersionIgnored,
	},
	"--tlsv1": {
		kind:    optionIgnore,
		warning: warnTLSVersionIgnored,
	},
	"--tlsv1.0": {
		kind:    optionIgnore,
		warning: warnTLSVersionIgnored,
	},
	"--tlsv1.1": {
		kind:    optionIgnore,
		warning: warnTLSVersionIgnored,
	},
	"--tlsv1.2": {
		kind:    optionIgnore,
		warning: warnTLSVersionIgnored,
	},
	"--tlsv1.3": {
		kind:    optionIgnore,
		warning: warnTLSVersionIgnored,
	},
	"--path-as-is": {
		kind:    optionIgnore,
		warning: "path normalisation control is not imported",
	},
	"-w": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "curl output formatting is ignored",
	},
	"--write-out": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "curl output formatting is ignored",
	},
	"-D": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "writing response headers to a file is not imported",
	},
	"--dump-header": {
		kind:     optionIgnore,
		hasValue: true,
		warning:  "writing response headers to a file is not imported",
	},
}

type formField struct {
	name  string
	value string
	// file is set for a name=@path field; the other fields then describe it.
	file        string
	filename    string
	contentType string
}

// commandParser holds what a curl command has set so far. Some options depend
// on others that may come later, so finish applies those at the end.
type commandParser struct {
	result            *ImportResult
	options           domain.RequestOptions
	suppressedHeaders map[string]bool
	explicitMethod    bool
	useGet            bool

	queryParts []string
	bodyParts  []string
	bodyMode   string
	fields     []formField
	// Set when the body, not the user, chose the header.
	autoContentType bool
	autoAccept      bool

	userValue      string
	digest         bool
	cert           CertificateSpec
	hasCertOptions bool
}

func parseCommand(command string) (*ImportResult, error) {
	tokens, err := shellWords(command)
	if err != nil {
		return nil, err
	}
	tokens, err = expandShortOptions(tokens)
	if err != nil {
		return nil, err
	}
	p := &commandParser{
		result:            &ImportResult{Method: http.MethodGet, Headers: make(http.Header)},
		suppressedHeaders: make(map[string]bool),
	}
	if err := p.parseTokens(tokens); err != nil {
		return nil, err
	}
	if err := p.finish(); err != nil {
		return nil, err
	}
	return p.result, nil
}

func (p *commandParser) parseTokens(tokens []string) error {
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if token == "--" {
			if i+1 >= len(tokens) || p.result.URL != "" || i+2 != len(tokens) {
				return errors.New("curl: -- must be followed by the only URL")
			}
			p.result.URL = tokens[i+1]
			break
		}
		if !strings.HasPrefix(token, "-") || token == "-" {
			if p.result.URL != "" {
				return fmt.Errorf(
					"curl: multiple URLs or unexpected positional argument %q",
					token,
				)
			}
			p.result.URL = token
			continue
		}

		name, value, attached := splitLongOption(token)
		definition, found := supportedOptions[name]
		if !found {
			return fmt.Errorf("curl: unsupported option %q", name)
		}
		if definition.hasValue && !attached {
			if i+1 >= len(tokens) {
				return fmt.Errorf("curl: option %s requires a value", name)
			}
			i++
			value = tokens[i]
		}
		if !definition.hasValue && attached {
			return fmt.Errorf("curl: option %s does not accept a value", name)
		}

		if err := p.applyOption(definition, value); err != nil {
			return err
		}
	}
	return nil
}

// applyOption records one option. Body options are handled by applyBodyOption.
func (p *commandParser) applyOption(definition optionDefinition, value string) error {
	switch definition.kind {
	case optionHeader:
		if err := applyHeader(p.result, p.suppressedHeaders, value); err != nil {
			return err
		}
	case optionMethod:
		p.result.Method = strings.ToUpper(strings.TrimSpace(value))
		p.explicitMethod = true
	case optionUser:
		p.userValue = value
		p.result.Headers.Set(
			"Authorization",
			"Basic "+base64.StdEncoding.EncodeToString([]byte(value)),
		)
		upgradeSecurityTo(p.result)
	case optionCookie:
		if strings.HasPrefix(value, "@") {
			return errors.New("curl: file-backed cookies are not imported")
		}
		p.result.Headers.Add("Cookie", value)
		upgradeSecurityTo(p.result)
	case optionURL:
		if p.result.URL != "" {
			return errors.New("curl: multiple URLs are not imported")
		}
		p.result.URL = value
	case optionURLQuery:
		encoded := ""
		if strings.HasPrefix(value, "+") {
			encoded = strings.TrimPrefix(value, "+")
		} else {
			var encodeErr error
			encoded, encodeErr = encodeData(value)
			if encodeErr != nil {
				return fmt.Errorf("curl: --url-query: %w", encodeErr)
			}
		}
		p.queryParts = append(p.queryParts, encoded)
	case optionCert:
		p.cert.File = value
		p.hasCertOptions = true
		upgradeSecurityTo(p.result)
	case optionCertType:
		p.cert.Type = strings.ToUpper(strings.TrimSpace(value))
		p.hasCertOptions = true
	case optionKey:
		p.cert.KeyFile = value
		p.hasCertOptions = true
	case optionCACert:
		p.cert.CAFile = value
		p.hasCertOptions = true
	case optionHead:
		p.result.Method = http.MethodHead
		p.explicitMethod = true
	case optionGet:
		p.useGet = true
	case optionUserAgent:
		p.result.Headers.Set("User-Agent", value)
	case optionReferer:
		p.result.Headers.Set("Referer", value)
	case optionDigest:
		p.digest = true
	case optionFollowRedirects:
		p.options.FollowRedirects = new(true)
	case optionMaxRedirects:
		limit, convErr := strconv.Atoi(strings.TrimSpace(value))
		if convErr != nil || limit < -1 {
			return fmt.Errorf("curl: --max-redirs needs a number, got %q", value)
		}
		if limit < 0 {
			addWarning(p.result, "unlimited redirects (--max-redirs -1) is not imported; "+
				"Quark's configured redirect limit applies")
		} else {
			p.options.MaxRedirects = &limit
		}
	case optionInsecure:
		p.options.SkipTLSVerify = true
		upgradeSecurityTo(p.result)
	case optionProxy:
		proxy, proxyErr := domain.NormalizeProxyURL(value)
		if proxyErr != nil {
			return fmt.Errorf("curl: --proxy: %w", proxyErr)
		}
		p.options.Proxy = proxy
		upgradeSecurityTo(p.result)
	case optionMaxTime:
		timeoutMS, timeErr := parseMaxTime(value)
		if timeErr != nil {
			return timeErr
		}
		p.options.TimeoutMS = timeoutMS
	case optionIgnore:
		addWarning(p.result, definition.warning)
	default:
		return p.applyBodyOption(definition.kind, value)
	}
	return nil
}

func (p *commandParser) applyBodyOption(kind optionKind, value string) error {
	switch kind {
	case optionData, optionDataRaw, optionDataBinary:
		if len(p.fields) != 0 {
			return errors.New("curl: multipart form and data options cannot be mixed")
		}
		if strings.HasPrefix(value, "@") && kind != optionDataRaw {
			body, readErr := readBodyFile(strings.TrimPrefix(value, "@"))
			if readErr != nil {
				return readErr
			}
			value = body
			markDangerous(p.result)
		}
		p.bodyMode = "data"
		p.bodyParts = append(p.bodyParts, value)
		upgradeSecurityTo(p.result)
	case optionDataURLEncode:
		if len(p.fields) != 0 {
			return errors.New("curl: multipart form and data options cannot be mixed")
		}
		encoded, encodeErr := encodeData(value)
		if encodeErr != nil {
			return encodeErr
		}
		p.bodyMode = "data"
		p.bodyParts = append(p.bodyParts, encoded)
		upgradeSecurityTo(p.result)
	case optionJSON:
		if len(p.fields) != 0 || strings.HasPrefix(value, "@") {
			return errors.New(
				"curl: file-backed JSON and mixed multipart bodies are not imported",
			)
		}
		p.bodyMode = "json"
		p.bodyParts = append(p.bodyParts, value)
		upgradeSecurityTo(p.result)
	case optionForm, optionFormString:
		if len(p.bodyParts) != 0 {
			return errors.New("curl: multipart form and data options cannot be mixed")
		}
		field, fieldErr := parseFormField(value, kind == optionFormString)
		if fieldErr != nil {
			return fieldErr
		}
		p.fields = append(p.fields, field)
		upgradeSecurityTo(p.result)
	}
	return nil
}

// finish builds the request from the collected options.
func (p *commandParser) finish() error {
	if p.result.URL == "" {
		return errors.New("curl: no URL found in command")
	}
	if err := p.finishBody(); err != nil {
		return err
	}
	p.finishMethodAndQuery()

	if p.digest && p.userValue != "" {
		applyDigestUser(p.result, p.userValue)
	}
	if p.hasCertOptions {
		upgradeSecurityTo(p.result)
		finalizeCertificate(&p.cert, p.result)
		p.result.Certificate = &p.cert
	}
	p.result.Options = p.options
	if err := validateRequest(p.result); err != nil {
		return err
	}
	if p.result.BodyType == "" && p.result.Body != "" &&
		isURLEncodedContentType(p.result.Headers.Get("Content-Type")) {
		p.result.BodyType = domain.BodyTypeFormURLEncoded
	}
	return nil
}

// finishBody sets the body and the headers that curl derives from it.
func (p *commandParser) finishBody() error {
	if len(p.fields) != 0 {
		if p.useGet {
			return errors.New("curl: --get cannot be combined with multipart form data")
		}
		body, formErr := multipartBody(p.fields)
		if formErr != nil {
			return formErr
		}
		p.result.Body = body
		p.result.BodyType = domain.BodyTypeMultipart
	} else {
		// A stored "@..." body is a file reference; curl sends it as literal text.
		p.result.Body = domain.EscapeFileRef(strings.Join(p.bodyParts, "&"))
		if p.result.Body != "" {
			contentType := "application/x-www-form-urlencoded"
			if p.bodyMode == "json" {
				contentType = "application/json"
				p.autoAccept = setDefaultHeader(
					p.result.Headers,
					p.suppressedHeaders,
					"Accept",
					"application/json",
				)
			}
			p.autoContentType = setDefaultHeader(
				p.result.Headers,
				p.suppressedHeaders,
				"Content-Type",
				contentType,
			)
		}
	}

	return nil
}

// finishMethodAndQuery moves the body to the query for --get and picks the
// method when the command did not name one.
func (p *commandParser) finishMethodAndQuery() {
	if p.useGet {
		if p.result.Body != "" {
			p.queryParts = append(p.queryParts, p.result.Body)
			p.result.Body = ""
			if p.autoContentType {
				p.result.Headers.Del("Content-Type")
			}
			if p.autoAccept {
				p.result.Headers.Del("Accept")
			}
		}
		if !p.explicitMethod {
			p.result.Method = http.MethodGet
		}
	} else if p.result.Body != "" && !p.explicitMethod {
		p.result.Method = http.MethodPost
	}
	if len(p.queryParts) != 0 {
		p.result.URL = appendQuery(p.result.URL, strings.Join(p.queryParts, "&"))
	}
}

// parseMaxTime converts curl's --max-time seconds (decimals allowed) to
// milliseconds. Zero means no limit in curl, which is Quark's default too.
func parseMaxTime(value string) (int, error) {
	seconds, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return 0, fmt.Errorf("curl: --max-time needs a number of seconds, got %q", value)
	}
	if seconds == 0 {
		return 0, nil
	}
	return max(1, int(math.Round(seconds*1000))), nil
}

func isURLEncodedContentType(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	return strings.EqualFold(strings.TrimSpace(mediaType), "application/x-www-form-urlencoded")
}

func shellWords(command string) ([]string, error) {
	command = strings.TrimSpace(normalizeContinuations(command))
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).
		Parse(strings.NewReader(command), "curl")
	if err != nil {
		return nil, fmt.Errorf("curl: shell syntax: %w", err)
	}
	if len(file.Stmts) != 1 {
		return nil, errors.New("curl: exactly one command is required")
	}
	stmt := file.Stmts[0]
	if stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown ||
		stmt.Semicolon.IsValid() ||
		len(stmt.Redirs) != 0 {
		return nil, errors.New("curl: shell control operators and redirections are not imported")
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) != 0 {
		return nil, errors.New("curl: only one simple command without assignments is accepted")
	}
	words := make([]string, 0, len(call.Args))
	for _, word := range call.Args {
		literal, literalErr := literalWord(word)
		if literalErr != nil {
			return nil, fmt.Errorf("curl: %w", literalErr)
		}
		words = append(words, literal)
	}
	if len(words) == 0 ||
		(strings.ToLower(words[0]) != "curl" && strings.ToLower(words[0]) != "curl.exe") {
		return nil, errors.New("curl: command must start with curl or curl.exe")
	}
	return words[1:], nil
}

func normalizeContinuations(command string) string {
	var out strings.Builder
	inSingle := false
	inDouble := false
	for i := 0; i < len(command); i++ {
		ch := command[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
		}
		marker := !inSingle && (ch == '`' || (ch == '^' && !inDouble))
		if marker && i+1 < len(command) && command[i+1] == '\n' {
			out.WriteString("\\\n")
			i++
			continue
		}
		if marker && i+2 < len(command) && command[i+1] == '\r' && command[i+2] == '\n' {
			out.WriteString("\\\n")
			i += 2
			continue
		}
		if ch == '\\' && i+2 < len(command) && command[i+1] == '\r' && command[i+2] == '\n' &&
			!inSingle {
			out.WriteString("\\\n")
			i += 2
			continue
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func literalWord(word *syntax.Word) (string, error) {
	var out strings.Builder
	var appendParts func([]syntax.WordPart, bool) error
	appendParts = func(parts []syntax.WordPart, doubleQuoted bool) error {
		for _, part := range parts {
			switch part := part.(type) {
			case *syntax.Lit:
				out.WriteString(decodeLiteral(part.Value, doubleQuoted))
			case *syntax.SglQuoted:
				if part.Dollar {
					return errors.New("ANSI-C quoted words are not imported")
				}
				out.WriteString(part.Value)
			case *syntax.DblQuoted:
				if part.Dollar {
					return errors.New("locale-translated quoted words are not imported")
				}
				if err := appendParts(part.Parts, true); err != nil {
					return err
				}
			default:
				return fmt.Errorf("shell expansion is not imported (%T)", part)
			}
		}
		return nil
	}
	if err := appendParts(word.Parts, false); err != nil {
		return "", err
	}
	return out.String(), nil
}

func decodeLiteral(value string, doubleQuoted bool) string {
	var out strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' || i+1 >= len(value) {
			out.WriteByte(value[i])
			continue
		}
		next := value[i+1]
		if !doubleQuoted || next == '$' || next == '`' || next == '"' || next == '\\' ||
			next == '\n' {
			i++
			if next != '\n' {
				out.WriteByte(next)
			}
			continue
		}
		out.WriteByte(value[i])
	}
	return out.String()
}

func expandShortOptions(tokens []string) ([]string, error) {
	expanded := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if len(token) <= 2 || !strings.HasPrefix(token, "-") || strings.HasPrefix(token, "--") {
			expanded = append(expanded, token)
			continue
		}
		if _, exact := supportedOptions[token]; exact {
			expanded = append(expanded, token)
			continue
		}
		cluster := make([]string, 0, len(token)-1)
		valid := true
		for pos := 1; pos < len(token); pos++ {
			name := "-" + token[pos:pos+1]
			definition, found := supportedOptions[name]
			if !found {
				valid = false
				break
			}
			cluster = append(cluster, name)
			if definition.hasValue {
				if pos+1 < len(token) {
					cluster = append(cluster, token[pos+1:])
				}
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("curl: unsupported option %q", token)
		}
		expanded = append(expanded, cluster...)
	}
	return expanded, nil
}

func splitLongOption(token string) (name, value string, attached bool) {
	if strings.HasPrefix(token, "--") {
		name, value, attached = strings.Cut(token, "=")
		return name, value, attached
	}
	return token, "", false
}

func applyHeader(result *ImportResult, suppressed map[string]bool, value string) error {
	if strings.HasPrefix(value, "@") {
		return errors.New("curl: file-backed headers are not imported")
	}
	key, headerValue, found := strings.Cut(value, ":")
	forceEmpty := false
	if !found && strings.HasSuffix(value, ";") {
		key = strings.TrimSuffix(value, ";")
		headerValue = ""
		found = true
		forceEmpty = true
	}
	key = strings.TrimSpace(key)
	if !found || key == "" {
		return fmt.Errorf("curl: invalid header %q", value)
	}
	if strings.TrimSpace(headerValue) == "" && !forceEmpty {
		result.Headers.Del(key)
		suppressed[strings.ToLower(key)] = true
		return nil
	}
	delete(suppressed, strings.ToLower(key))
	// A stored "@..." header value is a file reference; curl sends it as literal text.
	result.Headers.Add(key, domain.EscapeFileRef(strings.TrimSpace(headerValue)))
	classifyHeader(key, result)
	return nil
}

func encodeData(value string) (string, error) {
	if strings.HasPrefix(value, "@") {
		return "", errors.New("curl: file/stdin-backed --data-urlencode is not imported")
	}
	if at := strings.IndexByte(value, '@'); at >= 0 && !strings.Contains(value[:at], "=") {
		return "", errors.New("curl: file-backed --data-urlencode is not imported")
	}
	if eq := strings.IndexByte(value, '='); eq >= 0 {
		if eq == 0 {
			return curlEscape(value[1:]), nil
		}
		return value[:eq+1] + curlEscape(value[eq+1:]), nil
	}
	return curlEscape(value), nil
}

func curlEscape(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

func parseFormField(value string, literal bool) (formField, error) {
	name, fieldValue, found := strings.Cut(value, "=")
	if !found || strings.TrimSpace(name) == "" {
		return formField{}, fmt.Errorf("curl: invalid multipart form field %q", value)
	}
	if literal {
		return formField{name: name, value: fieldValue}, nil
	}
	if strings.HasPrefix(fieldValue, "<") {
		return formField{}, errors.New(
			"curl: multipart fields read from a file (<) are not imported",
		)
	}
	if !strings.HasPrefix(fieldValue, "@") {
		return formField{name: name, value: fieldValue}, nil
	}
	// name=@path[;type=mime][;filename=name]
	options := strings.Split(fieldValue[1:], ";")
	field := formField{name: name, file: options[0]}
	if field.file == "" {
		return formField{}, fmt.Errorf("curl: multipart file field %q has no path", name)
	}
	for _, option := range options[1:] {
		key, optionValue, _ := strings.Cut(option, "=")
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "type":
			field.contentType = optionValue
		case "filename":
			field.filename = optionValue
		default:
			return formField{}, fmt.Errorf("curl: multipart option %q is not imported", key)
		}
	}
	return field, nil
}

// multipartBody encodes -F fields as the parts of a multipart body. File
// fields keep their path, which is read when the request is sent.
func multipartBody(fields []formField) (string, error) {
	parts := make([]domain.MultipartPart, 0, len(fields))
	for _, field := range fields {
		if field.file != "" {
			parts = append(parts, domain.MultipartPart{
				Name:        field.name,
				File:        field.file,
				Filename:    field.filename,
				ContentType: field.contentType,
			})
			continue
		}
		parts = append(parts, domain.MultipartPart{Name: field.name, Value: field.value})
	}
	body, err := domain.MarshalMultipartParts(parts)
	if err != nil {
		return "", fmt.Errorf("curl: multipart body: %w", err)
	}
	return body, nil
}

func setDefaultHeader(headers http.Header, suppressed map[string]bool, key, value string) bool {
	if headers.Get(key) == "" && !suppressed[strings.ToLower(key)] {
		headers.Set(key, value)
		return true
	}
	return false
}

func appendQuery(rawURL, query string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		// URL validation later reports malformed URLs; retain the original
		// value here rather than moving a fragment accidentally.
		return rawURL
	}
	if parsed.RawQuery == "" {
		parsed.RawQuery = query
	} else {
		parsed.RawQuery += "&" + query
	}
	return parsed.String()
}

func finalizeCertificate(cert *CertificateSpec, result *ImportResult) {
	if cert.File != "" {
		if colon := strings.LastIndexByte(cert.File, ':'); colon > 1 {
			cert.File, cert.Password = cert.File[:colon], cert.File[colon+1:]
		}
		if cert.Type == "" {
			lower := strings.ToLower(cert.File)
			if strings.HasSuffix(lower, ".p12") || strings.HasSuffix(lower, ".pfx") {
				cert.Type = "P12"
			} else {
				cert.Type = "PEM"
			}
		}
	}
	if cert.File == "" && cert.KeyFile != "" {
		addWarning(result, "--key cannot be used without --cert")
	}
	if cert.Type != "" && cert.Type != "P12" && cert.Type != "PEM" {
		addWarning(result, fmt.Sprintf("certificate type %s is not supported by Quark", cert.Type))
	}
	if cert.Type == "P12" && cert.KeyFile != "" {
		addWarning(result, "--key is not used with a P12 certificate")
	}
}

func validateRequest(result *ImportResult) error {
	parsedURL, err := url.Parse(result.URL)
	if err != nil {
		return fmt.Errorf("curl: invalid URL: %w", err)
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return fmt.Errorf("curl: URL scheme %q is not supported", parsedURL.Scheme)
	}
	if parsedURL.Host == "" {
		return errors.New("curl: URL host is required")
	}
	request, err := http.NewRequest(result.Method, result.URL, strings.NewReader(result.Body))
	if err != nil {
		return fmt.Errorf("curl: invalid HTTP request: %w", err)
	}
	request.Header = result.Headers.Clone()
	return nil
}

func classifyHeader(key string, result *ImportResult) {
	if domain.IsCredentialHeader(key) {
		upgradeSecurityTo(result)
	}
}

func addWarning(result *ImportResult, warning string) {
	if warning == "" {
		return
	}
	for _, existing := range result.Warnings {
		if existing == warning {
			return
		}
	}
	result.Warnings = append(result.Warnings, warning)
	upgradeSecurityTo(result)
}

func upgradeSecurityTo(result *ImportResult) {
	if Review > result.Security {
		result.Security = Review
	}
}

const maxImportedBodyFileBytes = 10 << 20

func readBodyFile(path string) (string, error) {
	if path == "-" {
		return "", errors.New("curl: stdin-backed request bodies are not supported during import")
	}
	if path == "" {
		return "", errors.New("curl: empty body file path")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("curl: read body file %q: %w", path, err)
	}
	defer f.Close()
	if info, statErr := f.Stat(); statErr == nil && info.Size() > maxImportedBodyFileBytes {
		return "", fmt.Errorf("curl: body file %q exceeds %d bytes", path, maxImportedBodyFileBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxImportedBodyFileBytes+1))
	if err != nil {
		return "", fmt.Errorf("curl: read body file %q: %w", path, err)
	}
	if len(data) > maxImportedBodyFileBytes {
		return "", fmt.Errorf("curl: body file %q exceeds %d bytes", path, maxImportedBodyFileBytes)
	}
	return string(data), nil
}

func markDangerous(result *ImportResult) {
	result.Security = Dangerous
}

// applyDigestUser turns `-u user:pass --digest` into Digest request auth.
// The Basic header -u set is removed unless a later -H replaced it.
func applyDigestUser(result *ImportResult, userValue string) {
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(userValue))
	if result.Headers.Get("Authorization") == basic {
		result.Headers.Del("Authorization")
	}
	username, password, _ := strings.Cut(userValue, ":")
	result.AuthType = domain.AuthTypeDigest
	result.AuthConfig = domain.MustAuthConfigJSON(domain.AuthConfig{
		Username: username,
		Password: password,
	})
}
