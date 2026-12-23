package insomnia

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const v5Head = "type: collection.insomnia.rest/5.0\nname: T\n"

func TestReadRejectsOtherFiles(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"empty":            {"", "empty"},
		"plain text":       {"hello", "wrong type"},
		"broken json":      {`{"_type": "export", "x": "hunter2`, "not valid"},
		"broken yaml":      {"a: [b\nc: hunter2", "not valid YAML"},
		"list":             {"- hunter2", "wrong type"},
		"other document":   {"name: hunter2", "not an Insomnia export"},
		"old export":       {`{"_type":"export","__export_format":3}`, "is not supported"},
		"future version":   {"type: collection.insomnia.rest/6.0", "reads version 5"},
		"environment only": {"type: environment.insomnia.rest/5.0", "only a global environment"},
		"mock server":      {"type: mock.insomnia.rest/5.0", "does not hold a collection"},
		"mcp client":       {"type: mcpClient.insomnia/5.0", "does not hold a collection"},
		"no workspace":     {`{"__export_format":4,"resources":[]}`, "does not hold a collection"},
		"collection type":  {v5Head + "collection: hunter2", `"collection" has the wrong type`},
		"text type":        {v5Head + "collection:\n  - url: [hunter2]", "a text value is expected"},
		"list key":         {"[hunter2]: a", "a key must be plain text"},
		"two documents":    {`{"__export_format":4}{}`, "more than one document"},
		"method": {
			v5Head + "collection:\n  - {url: x, method: 'hunter2 x', name: Odd}",
			`request "Odd": the request method is not valid`,
		},
		"only env workspace": {
			`{"__export_format":4,"resources":[{"_id":"w","_type":"workspace","scope":"environment"}]}`,
			"only a global environment",
		},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Read([]byte(tc.in))
			require.ErrorContains(t, err, tc.want)
			assert.Nil(t, res)
			assert.NotContains(t, err.Error(), "hunter2", "errors must not quote the file")
		})
	}
}

func TestReadStopsAtHostileYAML(t *testing.T) {
	bomb := strings.Builder{}
	bomb.WriteString("a0: &a0 [x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i < 12; i++ {
		ref := strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d, ", i-1), 9), ", ")
		fmt.Fprintf(&bomb, "a%d: &a%d [%s]\n", i, i, ref)
	}
	_, err := Read([]byte(bomb.String()))
	require.ErrorContains(t, err, "too many values")

	_, err = Read([]byte("a: &a [*a]\n"))
	require.Error(t, err, "a value that contains itself")
	_, err = Read([]byte("a: " + strings.Repeat("[", 1000) + strings.Repeat("]", 1000)))
	require.ErrorContains(t, err, "nested too deeply")

	deep := v5Head + "collection: "
	for i := 0; i < 70; i++ {
		deep += "[{name: d, children: "
	}
	deep += "[]" + strings.Repeat("}]", 70)
	_, err = Read([]byte(deep))
	require.ErrorContains(t, err, "folders are nested")
}

func TestReadAcceptsYAMLInFlowStyle(t *testing.T) {
	res, err := Read([]byte("{type: collection.insomnia.rest/5.0, name: 12, collection: []}"))
	require.NoError(t, err)
	assert.Equal(t, "12", res.Collections[0].Name, "a number is a fine name")
	_, err = Read([]byte("\ufeff{\"type\":\"collection.insomnia.rest/5.0\",\"name\":\"J\"}"))
	require.NoError(t, err)
}

func TestVariableText(t *testing.T) {
	for want, in := range map[string]any{
		"":                     nil,
		"a":                    "a",
		"false":                false,
		"12345678901234567890": json.Number("12345678901234567890"),
		"1.5":                  json.Number("1.50"),
		"1000":                 json.Number("1e3"),
	} {
		assert.Equal(t, want, variableText(in))
	}
}

func FuzzRead(f *testing.F) {
	f.Add(v5Head + "collection:\n  - {url: a, method: GET, name: '{{ _.a }}'}\n")
	f.Add(`{"__export_format":4,"resources":[{"_id":"a","parentId":"a","_type":"request_group"}]}`)
	f.Add("a: &a\n  <<: *a\n")
	f.Fuzz(func(t *testing.T, src string) {
		res, err := Read([]byte(src))
		if (res == nil) == (err == nil) {
			t.Fatal("a result or an error is expected")
		}
	})
}
