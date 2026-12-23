package fileformat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
}

func TestReadIncludesHandAddedFilesAfterListedOnes(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"collection.yaml":     "format: 1\nname: Hand\nrequests:\n  - z.yaml\n",
		"z.yaml":              "name: Zed\nmethod: post\nurl: http://z\n",
		"a.yaml":              "url: http://a\nheaders:\n  X-Num: 5\n",
		"notes.txt":           "ignored",
		"sub/collection.yaml": "name: Sub\n",
		"sub/r.yaml":          "name: R\nmethod: GET\nurl: http://r\n",
		"plain/readme.yaml":   "not a collection",
		"environments/x.yaml": "variables:\n  k: v\n",
	})
	c, err := Read(dir)
	require.NoError(t, err)
	assert.Equal(t, "Hand", c.Name)
	require.Len(t, c.Requests, 2)
	assert.Equal(t, "Zed", c.Requests[0].Name)
	assert.Equal(t, "POST", c.Requests[0].Method)
	assert.Equal(t, "a", c.Requests[1].Name, "name defaults to the file name")
	assert.Equal(t, "GET", c.Requests[1].Method)
	assert.JSONEq(t, `{"X-Num":"5"}`, c.Requests[1].Headers)
	require.Len(t, c.Children, 1)
	assert.Equal(t, "Sub", c.Children[0].Name)
	require.Len(t, c.Environments, 1)
	assert.Equal(t, Environment{Name: "x", Vars: map[string]string{"k": "v"}}, c.Environments[0])
}

func TestReadRejectsBadFiles(t *testing.T) {
	cases := map[string]map[string]string{
		"unknown field": {
			"collection.yaml": "name: C\nrequests: [r.yaml]\n",
			"r.yaml":          "name: R\nmethd: GET\n",
		},
		"newer format": {"collection.yaml": "format: 99\nname: C\n"},
		"path in list": {"collection.yaml": "name: C\nrequests: [../x.yaml]\n"},
		"missing file": {"collection.yaml": "name: C\nrequests: [gone.yaml]\n"},
		"both header forms": {
			"collection.yaml": "name: C\n",
			"r.yaml":          "name: R\nheaders: {A: b}\nheaders_json: '{}'\n",
		},
		"nested header list": {
			"collection.yaml": "name: C\n",
			"r.yaml":          "name: R\nheaders:\n  A:\n    - [x]\n",
		},
		"nested disabled header": {
			"collection.yaml": "name: C\n",
			"r.yaml":          "name: R\nurl: http://r\ndisabled_headers:\n  A: {b: c}\n",
		},
		"header map": {
			"collection.yaml": "name: C\n",
			"r.yaml":          "name: R\nheaders:\n  A: {b: c}\n",
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, files)
			_, err := Read(dir)
			require.Error(t, err)
		})
	}
}

func TestReadEmptyCollectionFileUsesDirectoryName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "orders")
	writeFiles(t, dir, map[string]string{"collection.yaml": ""})
	c, err := Read(dir)
	require.NoError(t, err)
	assert.Equal(t, "orders", c.Name)
}

func TestFindCollections(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"b/collection.yaml":       "name: B\n",
		"a/collection.yaml":       "name: A\n",
		".hidden/collection.yaml": "name: H\n",
		"other/x.txt":             "",
	})
	dirs, err := FindCollections(root)
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(root, "a"), filepath.Join(root, "b")}, dirs)

	dirs, err = FindCollections(filepath.Join(root, "a"))
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(root, "a")}, dirs)

	_, err = FindCollections(filepath.Join(root, "other"))
	require.ErrorContains(t, err, "no collection.yaml")
	_, err = FindCollections(filepath.Join(root, "missing"))
	require.Error(t, err)
}

// Every string must read back exactly, including multi-line ones that start
// with white space.
func TestWriteRead_RoundTripsAwkwardStrings(t *testing.T) {
	for _, value := range []string{
		"\ttab\nx", "\n\ttab", " lead\nx", "\nlead", "a\r\nb\r\n", "trail  \nx", "x\n\n\n", "a\n",
	} {
		collection := &Collection{
			Name: "C", Description: value,
			Requests: []*domain.Request{{
				Name: "r", Method: "POST", URL: "u", Body: value,
				Headers: `{"X":` + strconv.Quote(value) + `}`,
			}},
			Environments: []Environment{{Name: "default", Vars: map[string]string{"k": value}}},
		}
		path, err := Write(t.TempDir(), collection)
		require.NoError(t, err, "%q", value)

		got, err := Read(path)
		require.NoError(t, err, "%q", value)
		assert.Equal(t, value, got.Description)
		assert.Equal(t, value, got.Requests[0].Body)
		assert.Equal(t, value, got.Environments[0].Vars["k"])
		var headers map[string]string
		require.NoError(t, json.Unmarshal([]byte(got.Requests[0].Headers), &headers))
		assert.Equal(t, value, headers["X"])
	}
}

func TestWriteRead_RoundTripsOAuth2Auth(t *testing.T) {
	//nolint:gosec // G101: placeholder client credentials.
	want := domain.AuthConfig{
		AuthURL: "https://id.example/authorize", TokenURL: "https://id.example/token",
		ClientID: "client", ClientSecret: "secret", Scope: "read write",
	}
	path, err := Write(t.TempDir(), &Collection{
		Name: "C",
		Requests: []*domain.Request{{
			Name: "r", Method: "GET", URL: "u",
			AuthType:   domain.AuthTypeOAuth2AuthorizationCode,
			AuthConfig: domain.MustAuthConfigJSON(want),
		}},
	})
	require.NoError(t, err)

	got, err := Read(path)

	require.NoError(t, err)
	assert.Equal(t, domain.AuthTypeOAuth2AuthorizationCode, got.Requests[0].AuthType)
	assert.JSONEq(t, domain.MustAuthConfigJSON(want), got.Requests[0].AuthConfig)
}

func TestWrite_KeepsAFileItDidNotWrite(t *testing.T) {
	dir := t.TempDir()
	collection := &Collection{Name: "C"}
	path, err := Write(dir, collection)
	require.NoError(t, err)
	mine := filepath.Join(path, "a.yaml")
	require.NoError(t, os.WriteFile(mine, []byte("mine\n"), 0o600))

	collection.Requests = []*domain.Request{{Name: "a", Method: "GET", URL: "u"}}
	_, err = Write(dir, collection)

	require.ErrorContains(t, err, "was not written by a previous export")
	kept, err := os.ReadFile(mine)
	require.NoError(t, err)
	assert.Equal(t, "mine\n", string(kept))
}

func TestRead_IgnoresUnrelatedYAML(t *testing.T) {
	path, err := Write(t.TempDir(), &Collection{Name: "C"})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(
		filepath.Join(path, "docker-compose.yaml"), []byte("version: \"3\"\n"), 0o600))

	got, err := Read(path)

	require.NoError(t, err)
	assert.Empty(t, got.Requests)
	require.Len(t, got.Ignored, 1)
	assert.Contains(t, got.Ignored[0], "docker-compose.yaml")
}
