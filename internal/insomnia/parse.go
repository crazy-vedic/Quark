package insomnia

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	// maxNesting bounds the nesting of mappings and lists in the file.
	maxNesting = 256
	// maxValues bounds the values a file expands to. YAML aliases can make a
	// tiny file expand without end.
	maxValues = 5_000_000
)

// export is an export file, version 4 or 5.
type export struct {
	// Version 4
	ExportFormat json.Number `json:"__export_format"`
	Resources    []item      `json:"resources"`

	// Version 5
	Type         text           `json:"type"`
	Collection   []item         `json:"collection"`
	Environments *environment   `json:"environments"`
	CookieJar    *cookieJar     `json:"cookieJar"`
	Certificates []any          `json:"certificates"`
	TestSuites   []any          `json:"testSuites"`
	Spec         map[string]any `json:"spec"`
	item
}

type cookieJar struct {
	Cookies []any `json:"cookies"`
}

type environment struct {
	Name            text           `json:"name"`
	Data            map[string]any `json:"data"`
	KVPairData      []kvPair       `json:"kvPairData"`
	SubEnvironments []environment  `json:"subEnvironments"`
}

type kvPair struct {
	Name    text  `json:"name"`
	Enabled *bool `json:"enabled"`
}

// item is a workspace, folder or request. Version 4 lists them flat, with
// parent IDs; version 5 nests them.
type item struct {
	// Version 4
	ID                       text           `json:"_id"`
	Kind                     string         `json:"_type"`
	ParentID                 text           `json:"parentId"`
	Scope                    text           `json:"scope"`
	SortKey                  float64        `json:"metaSortKey"`
	PreRequestScript         text           `json:"preRequestScript"`
	AfterResponseScript      text           `json:"afterResponseScript"`
	FollowRedirects          text           `json:"settingFollowRedirects"`
	EncodeURL                *bool          `json:"settingEncodeUrl"`
	DisableRenderRequestBody bool           `json:"settingDisableRenderRequestBody"`
	Data                     map[string]any `json:"data"`
	KVPairData               []kvPair       `json:"kvPairData"`
	Cookies                  []any          `json:"cookies"`

	// Version 5
	Meta     meta     `json:"meta"`
	Children []item   `json:"children"`
	Scripts  scripts  `json:"scripts"`
	Settings settings `json:"settings"`
	Examples []any    `json:"examples"`

	// Both
	Name            text           `json:"name"`
	Description     text           `json:"description"`
	URL             *text          `json:"url"`
	Method          *text          `json:"method"`
	Headers         []param        `json:"headers"`
	Parameters      []param        `json:"parameters"`
	PathParameters  []param        `json:"pathParameters"`
	Body            body           `json:"body"`
	Authentication  authentication `json:"authentication"`
	Environment     map[string]any `json:"environment"`
	ProtoMethodName *text          `json:"protoMethodName"`
}

type meta struct {
	ID          text    `json:"id"`
	SortKey     float64 `json:"sortKey"`
	Description text    `json:"description"`
}

type scripts struct {
	PreRequest    text `json:"preRequest"`
	AfterResponse text `json:"afterResponse"`
}

type settings struct {
	RenderRequestBody *bool `json:"renderRequestBody"`
	EncodeURL         *bool `json:"encodeUrl"`
	FollowRedirects   text  `json:"followRedirects"`
}

type param struct {
	Name     text `json:"name"`
	Value    text `json:"value"`
	Disabled bool `json:"disabled"`
	Type     text `json:"type"`
	FileName text `json:"fileName"`
}

type body struct {
	MimeType text    `json:"mimeType"`
	Text     text    `json:"text"`
	Params   []param `json:"params"`
	FileName text    `json:"fileName"`
	Value    text    `json:"value"` // the saved message of a WebSocket request
}

type authentication struct {
	Type             text `json:"type"`
	Disabled         bool `json:"disabled"`
	Username         text `json:"username"`
	Password         text `json:"password"`
	UseISO88591      bool `json:"useISO88591"`
	Token            text `json:"token"`
	Prefix           text `json:"prefix"`
	Key              text `json:"key"`
	Value            text `json:"value"`
	AddTo            text `json:"addTo"`
	GrantType        text `json:"grantType"`
	AuthorizationURL text `json:"authorizationUrl"`
	AccessTokenURL   text `json:"accessTokenUrl"`
	ClientID         text `json:"clientId"`
	ClientSecret     text `json:"clientSecret"`
	Scope            text `json:"scope"`
	RedirectURL      text `json:"redirectUrl"`
	Audience         text `json:"audience"`
	Resource         text `json:"resource"`
	TokenPrefix      text `json:"tokenPrefix"`
	CredentialsBody  bool `json:"credentialsInBody"`
}

// text is a string that may be written as a number, a boolean or null, as
// YAML files written by hand often do.
type text string

func (t *text) UnmarshalJSON(data []byte) error {
	switch data[0] {
	case '"':
		return json.Unmarshal(data, (*string)(t))
	case '{', '[':
		return errors.New("a text value is expected, but there is a mapping or a list")
	case 'n':
		*t = ""
	default:
		*t = text(data)
	}
	return nil
}

// parse reads JSON or YAML. Errors give a place in the file and not its
// content.
func parse(data []byte) (*export, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return parseYAML(data)
	}
	out, err := decode(data)
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		// A YAML document can start with "{" too.
		if out, yamlErr := parseYAML(data); yamlErr == nil {
			return out, nil
		}
	}
	return out, err
}

func parseYAML(data []byte) (*export, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("the file is not valid YAML: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil, errors.New("the file is empty")
	}
	c := yamlConverter{left: maxValues}
	value, err := c.value(doc.Content[0], 0)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("the file could not be read: %w", err)
	}
	return decode(encoded)
}

func decode(data []byte) (*export, error) {
	var out export
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return nil, fmt.Errorf("%q has the wrong type: %s", typeErr.Field, typeErr.Value)
		}
		return nil, fmt.Errorf("the file is not valid: %w", err)
	}
	if dec.More() {
		return nil, errors.New("the file holds more than one document")
	}
	return &out, nil
}

// yamlConverter turns YAML into what the same document is in JSON. Insomnia
// writes YAML 1.2, where a date is plain text.
type yamlConverter struct {
	left int
}

func (c *yamlConverter) value(n *yaml.Node, depth int) (any, error) {
	if c.left--; c.left < 0 {
		return nil, errors.New("the file expands to too many values")
	}
	if depth > maxNesting {
		return nil, fmt.Errorf("line %d: values are nested too deeply", n.Line)
	}
	switch n.Kind {
	case yaml.AliasNode:
		return c.value(n.Alias, depth+1)
	case yaml.MappingNode:
		out := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind == yaml.AliasNode {
				key = key.Alias
			}
			if key.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("line %d: a key must be plain text", key.Line)
			}
			value, err := c.value(n.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			out[key.Value] = value
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			value, err := c.value(child, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		}
		return out, nil
	}
	return scalar(n), nil
}

func scalar(n *yaml.Node) any {
	switch n.ShortTag() {
	case "!!null":
		return nil
	case "!!bool":
		var v bool
		if n.Decode(&v) == nil {
			return v
		}
	case "!!int", "!!float":
		if json.Valid([]byte(n.Value)) {
			return json.Number(n.Value)
		}
		var v float64
		if n.Decode(&v) == nil && !math.IsInf(v, 0) && !math.IsNaN(v) {
			return v
		}
	}
	return n.Value
}

// variableText is the text a template prints for an environment value.
func variableText(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		if !strings.ContainsAny(v.String(), ".eE") {
			return v.String()
		}
		f, err := v.Float64()
		if err != nil {
			return v.String()
		}
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return ""
}
