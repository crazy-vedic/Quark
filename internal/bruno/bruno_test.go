package bruno

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/fileformat"
	"github.com/crazy-vedic/quark/internal/importkit"
)

// writeCollection writes files, plus a bruno.json unless files has one, into
// a fresh directory.
func writeCollection(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "collection")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	if _, ok := files["bruno.json"]; !ok {
		writeFile(t, dir, "bruno.json", `{"version":"1","name":"Test","type":"collection"}`)
	}
	for name, content := range files {
		writeFile(t, dir, name, content)
	}
	return dir
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
}

func readShop(t *testing.T) *Result {
	t.Helper()
	res, err := Read(filepath.Join("testdata", "shop"))
	require.NoError(t, err)
	return res
}

func envVars(c *fileformat.Collection, name string) map[string]string {
	for _, env := range c.Environments {
		if env.Name == name {
			return env.Vars
		}
	}
	return nil
}

func TestReadKeepsFoldersOrderAndDefaults(t *testing.T) {
	root := readShop(t).Collection
	assert.Equal(t, "Shop API", root.Name)
	assert.Equal(t, "# Shop\n\nAll shop endpoints.", root.Description)
	assert.Equal(t, "bearer", root.AuthType)
	assert.JSONEq(t, `{"token":"{{apiToken}}"}`, root.AuthConfig)
	assert.JSONEq(t, `{"X-Client":"quark"}`, root.Headers)
	require.Len(t, root.Requests, 2, "ignored and node_modules files are not read")
	assert.Equal(t, "Log in", root.Requests[0].Name, "requests follow seq, not file names")
	assert.Equal(t, "Health", root.Requests[1].Name)

	require.Len(t, root.Children, 1)
	desk := root.Children[0]
	assert.Equal(t, "Order desk", desk.Name, "folder.bru names the folder")
	assert.Equal(t, "api_key", desk.AuthType)
	assert.JSONEq(t, `{"in":"header","name":"X-Shop-Key","value":"{{shopKey}}"}`, desk.AuthConfig)
	assert.JSONEq(t, `{"X-Desk":"orders"}`, desk.Headers)
	assert.Equal(t, map[string]string{"shopKey": "desk-key"}, envVars(desk, "default"))
	require.Len(t, desk.Children, 1, "a folder without .bru files is not a collection")
	assert.Equal(t, "Refunds", desk.Children[0].Name)
}

func TestReadEnvironments(t *testing.T) {
	res := readShop(t)
	root := res.Collection
	require.Len(t, root.Environments, 3)
	assert.Equal(t, map[string]string{"baseUrl": "http://shop.test", "region": "eu"},
		envVars(root, "default"))
	assert.Equal(t, map[string]string{
		"baseUrl": "http://127.0.0.1:8080", "shopName": "Corner: Shop",
		"limits": "{\n  \"max\": 5\n}", "apiToken": "",
	}, envVars(root, "Local"))
	staging := envVars(root, "Staging")
	assert.Equal(t, "https://staging.shop.test", staging["baseUrl"], "own values win")
	assert.Equal(t, "Corner: Shop", staging["shopName"], "extended values are kept")
}

func TestReadReportsEverythingItDrops(t *testing.T) {
	res := readShop(t)
	all := strings.Join(res.Warnings, "\n")
	for _, want := range []string{
		`collection: client certificates were not imported`,
		`collection: the proxy setting was not imported`,
		`collection: header "X-Debug" is disabled`,
		`collection: not imported: pre-request script`,
		`collection: variable "old" is disabled`,
		`environment "Local": secret variable "apiToken" has no value`,
		`environment "Local": variable "limits" is an object`,
		`environment "Local": variable "oldToken" is disabled`,
		`environment "Staging": "vars:externalsecrets:vault" block`,
		`environment "Staging": the value of variable "callback" uses another variable`,
		`request "Log in": comments were removed`,
		`request "Log in": header "X-Trace" is disabled`,
		`request "Log in": not imported: assertions, documentation, post-response script, ` +
			`post-response variables, saved examples, tags, tests`,
		`request "Log in": reads process.env.HOSTNAME`,
		`request "Log in": request variable "attempt" was not imported`,
		`request "Log in": the unused "text" body`,
		`request "Orders/Refunds/Create": body field "internal" is disabled`,
		`request "Orders/Search": Quark sends the OAuth 2.0 client credentials`,
		`request "Orders/Stream": grpc requests are not supported; skipped`,
		`request "Orders/Upload": body field "draft" is disabled`,
		`request "Orders/Upload": the file it sends is outside the collection`,
	} {
		assert.Contains(t, all, want)
	}
	assert.Len(t, res.Warnings, 22)
	for _, secret := range []string{"secret-trace-value", "pw-digest", "desk-key", "path/to/secret"} {
		assert.NotContains(t, all, secret)
	}
}

func TestReadRejectsWhatIsNotACollection(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x.json")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	_, err := Read(file)
	require.ErrorContains(t, err, "is not a directory")
	_, err = Read(filepath.Join(t.TempDir(), "missing"))
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = Read(t.TempDir())
	require.ErrorContains(t, err, "bruno.json was not found")
	_, err = Read(writeCollection(t, map[string]string{"opencollection.yml": "info:\n"}))
	require.ErrorIs(t, err, ErrYAMLCollection)
	_, err = Read(writeCollection(t, map[string]string{"bruno.json": "{"}))
	require.ErrorContains(t, err, "bruno.json:")
	_, err = Read(writeCollection(t, map[string]string{"bruno.json": `{"type":"workspace"}`}))
	require.ErrorContains(t, err, "type must be")
}

func TestReadNamesTheFileThatIsMalformed(t *testing.T) {
	for name, content := range map[string]string{
		"a/b.bru":            "get {\n  url: x\n",
		"a/folder.bru":       "auth {",
		"collection.bru":     "headers",
		"environments/e.bru": "vars {\n  x\n}",
	} {
		_, err := Read(writeCollection(t, map[string]string{name: content}))
		require.ErrorContains(t, err, name+": line")
	}
}

func TestReadUsesTheDirectoryNameWhenBrunoJSONHasNone(t *testing.T) {
	res, err := Read(writeCollection(t, map[string]string{"bruno.json": `{}`}))
	require.NoError(t, err)
	assert.Equal(t, "collection", res.Collection.Name)
}

func TestReadDoesNotFollowLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating links needs extra rights on Windows")
	}
	dir := writeCollection(t, map[string]string{
		"ok.bru": "post {\n  url: http://a.test\n  body: file\n}\n" +
			"body:file {\n  file: @file(link.txt)\n}",
	})
	outside := t.TempDir()
	writeFile(t, outside, "leak.bru", "get {\n  url: http://leak.test\n}")
	writeFile(t, outside, "secret.txt", "secret")
	require.NoError(
		t,
		os.Symlink(filepath.Join(outside, "leak.bru"), filepath.Join(dir, "leak.bru")),
	)
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "folder")))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "environments")))
	require.NoError(
		t,
		os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "link.txt")),
	)

	res, err := Read(dir)
	require.NoError(t, err)
	require.Len(t, res.Collection.Requests, 1)
	assert.Empty(t, res.Collection.Requests[0].Body, "a linked upload must not be kept")
	assert.Empty(t, res.Collection.Children)
	assert.Empty(t, res.Collection.Environments)
	all := strings.Join(res.Warnings, "\n")
	for _, name := range []string{"leak.bru", "folder", "environments"} {
		assert.Contains(t, all, name+" is a link or a special file and was skipped")
	}
	assert.Contains(t, all, "is a link to a place outside the collection directory")

	require.NoError(t, os.Remove(filepath.Join(dir, "bruno.json")))
	require.NoError(
		t,
		os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "bruno.json")),
	)
	_, err = Read(dir)
	require.ErrorContains(t, err, "bruno.json is not a regular file")
}

func TestReadLimits(t *testing.T) {
	_, err := Read(writeCollection(t, map[string]string{
		"big.bru": "docs {\n  " + strings.Repeat("x", maxBruSize) + "\n}",
	}))
	require.ErrorIs(t, err, importkit.ErrFileTooLarge)

	deep := strings.Repeat("d/", importkit.MaxDepth+1)
	_, err = Read(writeCollection(t, map[string]string{deep + "a.bru": "get {\n  url: x\n}"}))
	require.ErrorContains(t, err, "nested more than")
}

func TestEnvironmentInheritanceLoopsAndGaps(t *testing.T) {
	res, err := Read(writeCollection(t, map[string]string{
		"collection.bru":           "vars:pre-request {\n  a: collection\n  only: here\n}",
		"environments/default.bru": "vars {\n  a: env\n}",
		"environments/one.bru":     "extends: two\nvars {\n  one: 1\n}",
		"environments/two.bru":     "extends: one\nvars {\n  two: 2\n}",
		"environments/list.bru":    "extends [default, one, gone]\nvars {\n  a: own\n}",
		"environments/note.txt":    "not an environment",
	}))
	require.NoError(t, err)
	root := res.Collection
	assert.Equal(t, map[string]string{"a": "env", "only": "here"}, envVars(root, "default"),
		"a Bruno environment called default wins over collection variables")
	assert.Equal(t, "own", envVars(root, "list")["a"])
	assert.Equal(t, "1", envVars(root, "list")["one"])
	all := strings.Join(res.Warnings, "\n")
	assert.Contains(t, all, "forms a loop")
	assert.Contains(t, all, `environment "list": extends "gone", which does not exist`)
}
