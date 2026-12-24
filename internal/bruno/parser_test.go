package bruno

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseReadsEveryPairForm(t *testing.T) {
	src := "\ufeffheaders {\r\n" +
		"  plain: value: with colon\r\n" +
		"  ~off: 1\r\n" +
		"  \"quoted \\\"key\\\"\": x\r\n" +
		"  ~\"off: too\": y\r\n" +
		"  empty:\r\n" +
		"  @local: kept\r\n" +
		"  @description('note (1)')\r\n" +
		"  @other(\"a \\\" b\")\r\n" +
		"  @bare\r\n" +
		"  @many('''\n    two\n    lines\n  ''')\r\n" +
		"  @plain(arg)\r\n" +
		"  noted: v\r\n" +
		"  text: '''\r\n    one\r\n      two\r\n  ''' @contentType(text/plain)\r\n" +
		"  bracket: [\r\n" +
		"  list: [\r\n    a-1\r\n\r\n    b_2\r\n  ]\r\n" +
		"}\r\n"
	blocks, err := parseBru([]byte(src))
	require.NoError(t, err)
	require.Len(t, blocks, 1)
	assert.Equal(t, "headers", blocks[0].name)
	assert.Equal(t, []pair{
		{key: "plain", value: "value: with colon"},
		{key: "off", value: "1", disabled: true},
		{key: `quoted "key"`, value: "x"},
		{key: "off: too", value: "y", disabled: true},
		{key: "empty"},
		{key: "@local", value: "kept"},
		{
			key: "noted", value: "v",
			annotations: []string{"description", "other", "bare", "many", "plain"},
		},
		{key: "text", value: "one\n  two @contentType(text/plain)"},
		{key: "bracket", value: "["},
		{key: "list", list: []string{"a-1", "b_2"}},
	}, blocks[0].pairs)
}

func TestParseTextBlocks(t *testing.T) {
	blocks, err := parseBru([]byte(
		"body:json {\n  {\n    \"a\": {\n    }\n  }\n}\n\nfuture:thing {\n  anything } goes\n}\n"))
	require.NoError(t, err)
	require.Len(t, blocks, 2)
	assert.Equal(t, "{\n  \"a\": {\n  }\n}", blocks[0].text)
	assert.Equal(t, "future:thing", blocks[1].name)
	assert.Equal(t, "anything } goes", blocks[1].text)
}

func TestParseEnvironment(t *testing.T) {
	blocks, err := parseEnv([]byte("extends [Base, \"My, env\"]\ncolor: #fff\n" +
		"vars {\n  key: '''\n    a ''' b\n    c\n  '''\n  inline: '''x\n}\n" +
		"vars:secret [\n  @description('d')\n  one,\n  ~two\n]\nextends: Other\n"))
	require.NoError(t, err)
	require.Len(t, blocks, 5)
	assert.Equal(t, []string{"Base", "My, env"}, blocks[0].items)
	assert.Equal(t, []string{"#fff"}, blocks[1].items)
	assert.Equal(t, []pair{{key: "key", value: "a ''' b\nc"}, {key: "inline", value: "'''x"}},
		blocks[2].pairs)
	assert.Equal(t, []string{"one", "~two"}, blocks[3].items)
	assert.Equal(t, []string{"Other"}, blocks[4].items)
}

func TestParseRejectsMalformedFiles(t *testing.T) {
	const secret = "hunter2"
	for name, tc := range map[string]struct {
		src  string
		env  bool
		want string
	}{
		"no block name":       {src: "{\n}", want: "line 1: expected a block"},
		"free text":           {src: "meta {\n}\n" + secret + " = x", want: "line 3: expected"},
		"open dictionary":     {src: "headers {\n  a: " + secret, want: "not closed"},
		"open text":           {src: "body:json {\n  " + secret, want: "not closed"},
		"pair without colon":  {src: "headers {\n  " + secret + "\n}", want: "line 2: expected \"key: value\""},
		"open quoted key":     {src: "headers {\n  \"" + secret + "\n}", want: "quoted key"},
		"open multi-line":     {src: "headers {\n  a: '''\n  " + secret + "\n}", want: "''' value is not closed"},
		"text after '''":      {src: "headers {\n  a: '''x''' " + secret + "\n}", want: "after a ''' value"},
		"open annotation":     {src: "headers {\n  @a('" + secret + "\n  a: b\n}", want: "annotation"},
		"open annotation 2":   {src: "headers {\n  @a(\"" + secret + "\\", want: "annotation"},
		"open annotation 3":   {src: "headers {\n  @a('''" + secret, want: "annotation"},
		"env open multi-line": {src: "vars {\n  a: '''\n  " + secret + "'''\n}", env: true, want: "not closed"},
		"env open list":       {src: "vars:secret [\n  " + secret, env: true, want: "list is not closed"},
		"env nested list":     {src: "vars:secret [\n  [" + secret + "]", env: true, want: "in a list"},
		"env open name":       {src: "extends [\"" + secret + "\n]", env: true, want: "quoted name"},
		"env bad annotation":  {src: "vars:secret [\n@a('" + secret, env: true, want: "annotation"},
		"list outside env":    {src: "vars:secret [\n  a\n]", want: "expected \"{\""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parse([]byte(tc.src), tc.env)
			require.ErrorContains(t, err, tc.want)
			assert.NotContains(t, err.Error(), secret, "errors must not quote the file")
		})
	}
}

// A parser of untrusted files must end, and must not panic, on any input.
func FuzzParse(f *testing.F) {
	f.Add("meta {\n  name: a\n  tags: [\n    x\n  ]\n}\nbody:json {\n  {}\n}\n")
	f.Add("vars {\n  @object\n  a: '''\n    b\n  '''\n}\nvars:secret [a, ~b]\nextends: x\n")
	f.Add("headers {\n  ~\"a\\\"b\": '''x''' @contentType(y)\n}")
	f.Fuzz(func(t *testing.T, src string) {
		for _, env := range []bool{false, true} {
			blocks, err := parse([]byte(src), env)
			if err != nil {
				continue
			}
			for _, b := range blocks {
				if !isBlockName(b.name) {
					t.Fatalf("block name %q", b.name)
				}
				for _, p := range b.pairs {
					if strings.ContainsRune(p.key, '\n') {
						t.Fatalf("key %q spans lines", p.key)
					}
				}
			}
		}
	})
}
