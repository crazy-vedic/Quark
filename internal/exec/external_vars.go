package exec

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/crazy-vedic/quark/internal/domain"
)

// External variables come from .env files and the shell instead of the
// database. Quark never writes their values to the database: history records
// {{NAME}} in their place (see recordedRequest).

// ExternalSources names the places outside the database that variables are read
// from. The zero value reads nothing.
type ExternalSources struct {
	// Files are .env files. A later file wins over an earlier one.
	Files []string
	// Shell also reads the variables of the process environment.
	Shell bool
}

// Load reads the sources into vars. The files are read again on each call, so
// an edited file applies to the next request.
func (s ExternalSources) Load(vars *Variables) error {
	files := make(map[string]string)
	for _, path := range s.Files {
		data, err := os.ReadFile(domain.ResolveFileRefPath(path))
		if err != nil {
			return fmt.Errorf("env file: %w", err)
		}
		parsed, err := parseDotenv(string(data))
		if err != nil {
			return fmt.Errorf("env file %s: %w", path, err)
		}
		for name, value := range parsed {
			files[name] = value
		}
	}
	vars.Files = files
	if !s.Shell {
		return nil
	}
	vars.Shell = make(map[string]string)
	for _, entry := range os.Environ() {
		if name, value, ok := strings.Cut(entry, "="); ok && variableNameRE.MatchString(name) {
			vars.Shell[name] = value
		}
	}
	return nil
}

// Variables holds the values a {{NAME}} placeholder can take. The fields are in
// order of precedence: the first one that has the name wins.
type Variables struct {
	Positionals []string          // {{1}}, {{2}}, ...
	Named       map[string]string // --var
	Files       map[string]string // --env-file
	Collection  map[string]string // the collection's environments
	Global      map[string]string // the Global environment
	// Shell comes last, so that a shell variable that happens to share a name
	// never changes a request that has a value of its own.
	Shell map[string]string // --shell-env
}

func (v Variables) empty() bool {
	return len(v.Positionals) == 0 && len(v.Named) == 0 && len(v.Files) == 0 &&
		len(v.Collection) == 0 && len(v.Global) == 0 && len(v.Shell) == 0
}

// lookup returns the value of name and whether it is external.
func (v Variables) lookup(name string) (value string, external, ok bool) {
	for _, source := range []struct {
		vars     map[string]string
		external bool
	}{{v.Named, false}, {v.Files, true}, {v.Collection, false}, {v.Global, false}, {v.Shell, true}} {
		if value, ok := source.vars[name]; ok {
			return value, source.external, true
		}
	}
	return "", false, false
}

// externalTokens stands in for external values during interpolation. The
// request is interpolated once with a unique token for each external name, and
// the tokens are then replaced twice: by the values, for the request to send,
// and by {{NAME}}, for the request to record.
type externalTokens struct {
	prefix string
	names  map[string]string // token -> name
	values map[string]string // name -> value
}

func newExternalTokens() *externalTokens {
	return &externalTokens{
		// Letters and digits only: no encoding changes them.
		prefix: "quark" + strings.ReplaceAll(uuid.NewString(), "-", "") + "v",
		names:  map[string]string{},
		values: map[string]string{},
	}
}

// add returns the token for name.
func (t *externalTokens) add(name, value string) string {
	for token, known := range t.names {
		if known == name {
			return token
		}
	}
	token := t.prefix + strconv.Itoa(len(t.names)) + "z"
	t.names[token] = name
	t.values[name] = value
	return token
}

// fill replaces the tokens in req.
func (t *externalTokens) fill(req *domain.Request) *domain.Request {
	if len(t.names) == 0 {
		return req
	}
	recorded := make([]string, 0, 2*len(t.names))
	for token, name := range t.names {
		recorded = append(recorded, token, "{{"+name+"}}")
	}
	masked := replaceInRequest(req, func(s string, _ fieldEncoding) string {
		return strings.NewReplacer(recorded...).Replace(s)
	})
	return t.fillFrom(req, masked)
}

// fillFrom replaces the tokens in req by their values. masked is what history
// records for the result.
func (t *externalTokens) fillFrom(req, masked *domain.Request) *domain.Request {
	out := replaceInRequest(req, func(s string, encoding fieldEncoding) string {
		pairs := make([]string, 0, 2*len(t.names))
		for token, name := range t.names {
			pairs = append(pairs, token, encoding.encode(t.values[name]))
		}
		// One pass: a value that looks like a token is not replaced again.
		return strings.NewReplacer(pairs...).Replace(s)
	})
	sent := *out
	sent.External = nil
	out.External = &domain.ExternalValues{Sent: &sent, Recorded: masked, Values: t.values}
	return out
}

// fieldEncoding says how a stored field holds text.
type fieldEncoding int

const (
	rawEncoding  fieldEncoding = iota
	jsonEncoding               // inside a JSON string
	formEncoding               // urlencoded
)

func (e fieldEncoding) encode(value string) string {
	switch e {
	case jsonEncoding:
		return jsonEscape(value)
	case formEncoding:
		return domain.EncodeFormValue(value)
	default:
		return value
	}
}

// jsonEscape returns value as it appears inside a JSON string.
func jsonEscape(value string) string {
	quoted, err := json.Marshal(value)
	if err != nil {
		return value // strings always marshal
	}
	return string(quoted[1 : len(quoted)-1])
}

// replaceInRequest returns a copy of req with replace applied to each field
// that interpolateFields expands.
func replaceInRequest(
	req *domain.Request,
	replace func(s string, encoding fieldEncoding) string,
) *domain.Request {
	bodyEncoding := rawEncoding
	switch req.BodyType {
	case domain.BodyTypeFormURLEncoded:
		bodyEncoding = formEncoding
	case domain.BodyTypeGraphQL, domain.BodyTypeMultipart:
		bodyEncoding = jsonEncoding
	}
	out := copyRequest(req)
	out.URL = replace(req.URL, rawEncoding)
	out.Headers = replace(req.Headers, jsonEncoding)
	out.AuthConfig = replace(req.AuthConfig, jsonEncoding)
	out.Body = replace(req.Body, bodyEncoding)
	return out
}

// RestoreExternal fills the external variables names back into a request that
// history recorded without their values. Only these names are replaced: other
// text in the request is what was sent.
func RestoreExternal(
	req *domain.Request,
	names []string,
	vars Variables,
) (*domain.Request, error) {
	if len(names) == 0 {
		return req, nil
	}
	tokens := newExternalTokens()
	for _, name := range names {
		value, _, ok := vars.lookup(name)
		if !ok {
			return nil, fmt.Errorf(
				"%w: %q came from a .env file or the shell and is not stored; "+
					"start Quark with the same --env-file or --shell-env",
				ErrUnresolvedVariable, name,
			)
		}
		tokens.names["{{"+name+"}}"] = name
		tokens.values[name] = value
	}
	return tokens.fillFrom(req, copyRequest(req)), nil
}

// recordedRequest returns what history stores for req, and the names of the
// external variables in it. A field that a pre-request script changed has no
// recorded form, so the values are looked for in its text instead.
func recordedRequest(req *domain.Request) (*domain.Request, []string) {
	ext := req.External
	if ext == nil {
		return req, nil
	}
	mask := func(text, sent, recorded string) string {
		if text == sent {
			return recorded
		}
		return maskExternal(text, ext.Values)
	}
	out := copyRequest(req)
	out.External = nil
	out.URL = mask(req.URL, ext.Sent.URL, ext.Recorded.URL)
	out.Headers = mask(req.Headers, ext.Sent.Headers, ext.Recorded.Headers)
	out.AuthConfig = mask(req.AuthConfig, ext.Sent.AuthConfig, ext.Recorded.AuthConfig)
	out.Body = mask(req.Body, ext.Sent.Body, ext.Recorded.Body)

	var names []string
	for name := range ext.Values {
		placeholder := "{{" + name + "}}"
		for _, field := range []string{out.URL, out.Headers, out.AuthConfig, out.Body} {
			if strings.Contains(field, placeholder) {
				names = append(names, name)
				break
			}
		}
	}
	sort.Strings(names)
	return out, names
}

// MaskExternalError returns err with {{NAME}} in its text for the external values
// of req. Use it for the error of a send that is written to the database.
func MaskExternalError(req *domain.Request, err error) error {
	if err == nil || req == nil || req.External == nil {
		return err
	}
	return maskedError{text: maskExternal(err.Error(), req.External.Values), err: err}
}

type maskedError struct {
	text string
	err  error
}

func (e maskedError) Error() string { return e.text }
func (e maskedError) Unwrap() error { return e.err }

// maskExternal replaces each value found in text by its {{NAME}}, also where
// the value is escaped for JSON or a URL.
func maskExternal(text string, values map[string]string) string {
	type form struct{ text, name string }
	var forms []form
	for name, value := range values {
		if value == "" {
			continue
		}
		for _, text := range []string{
			value, jsonEscape(value), url.QueryEscape(value), url.PathEscape(value),
			(&url.URL{Path: value}).EscapedPath(), // as a parsed URL prints it
		} {
			forms = append(forms, form{text, name})
		}
	}
	// The longest first, so that a value inside another one does not split it.
	sort.Slice(forms, func(i, j int) bool {
		if len(forms[i].text) != len(forms[j].text) {
			return len(forms[i].text) > len(forms[j].text)
		}
		return forms[i].name < forms[j].name
	})
	pairs := make([]string, 0, 2*len(forms))
	for _, f := range forms {
		pairs = append(pairs, f.text, "{{"+f.name+"}}")
	}
	return strings.NewReplacer(pairs...).Replace(text)
}
