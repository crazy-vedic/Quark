package importkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
)

func TestReadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "in.json")
	require.NoError(t, os.WriteFile(path, []byte("{}"), 0o600))
	data, err := ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "{}", string(data))
	_, err = ReadFile(filepath.Dir(path))
	require.ErrorContains(t, err, "not a regular file")
	_, err = ReadFile(path + ".missing")
	require.ErrorIs(t, err, os.ErrNotExist)

	_, err = ReadLimited(strings.NewReader("12345"), 5)
	require.NoError(t, err)
	_, err = ReadLimited(strings.NewReader("123456"), 5)
	require.ErrorIs(t, err, ErrFileTooLarge)
}

func TestWarningsAreDistinctAndSorted(t *testing.T) {
	var w Warnings
	assert.Empty(t, w.List())
	w.Addf("b %d", 1)
	w.Addf("a")
	w.Addf("b %d", 1)
	assert.Equal(t, []string{"a", "b 1"}, w.List())

	var hostile Warnings
	hostile.Addf("x %s", "\x1b]0;title\a\n")
	assert.Equal(t, []string{"x \uFFFD]0;title\uFFFD\uFFFD"}, hostile.List())
}

func TestHeaders(t *testing.T) {
	rows := []Field{
		{Name: "X-A", Value: "1"},
		{Name: "x-a", Value: "2"},
		{Name: "X-At", Value: "@file"},
		{Name: " ", Value: "no name"},
		{Name: "X-Off", Value: "s3cret", Disabled: true},
		{Name: "X-Off", Value: "@s3cret", Disabled: true},
		{Name: "", Value: "no name", Disabled: true},
	}
	got, disabled := RequestHeaders(rows)
	assert.JSONEq(t, `{"X-A":["1","2"],"X-At":"@@file"}`, got)
	assert.Equal(t, []domain.DisabledHeader{
		{Key: "X-Off", Value: "s3cret"}, {Key: "X-Off", Value: "@@s3cret"},
	}, disabled, "each value is kept, and none is read as a file")

	var w Warnings
	assert.Equal(t, got, FolderHeaders(&w, `folder "x"`, rows))
	assert.Equal(t, []string{`folder "x": header "X-Off" is disabled and was not imported`},
		w.List())
	assert.Equal(t, "{}", FolderHeaders(&w, "", nil))
}

func TestContentTypeRows(t *testing.T) {
	rows := []Field{{Name: "content-type", Value: "a/b"}}
	assert.Equal(t, rows, WithContentType(rows, "c/d"))
	assert.Empty(t, WithContentType(nil, ""))
	off := []Field{{Name: "Content-Type", Value: "a/b", Disabled: true}}
	assert.Len(t, WithContentType(off, "c/d"), 2, "a disabled header does not count")
	assert.Equal(t, []Field{{Name: "Content-Type", Value: "c/d"}}, ReplaceContentType(rows, "c/d"))
	assert.Len(t, ReplaceContentType(off, "c/d"), 2, "a disabled header is kept")
}

func TestNormalizeURL(t *testing.T) {
	assert.Equal(t, "http://a.test/x", NormalizeURL(" a.test/x "))
	for in, want := range map[string]string{
		"":                     "",
		"https://a.test":       "https://a.test",
		"{{base}}/x":           "{{base}}/x",
		"a.test?next=http://b": "http://a.test?next=http://b",
	} {
		assert.Equal(t, want, NormalizeURL(in), in)
	}
}

func TestAddQueryAndPathValues(t *testing.T) {
	got, off := AddQuery("http://a.test/:id?x=%2F#f", []Field{
		{Name: "q", Value: "a&{{b}}"}, {}, {Name: "off", Value: "1", Disabled: true},
	})
	assert.Equal(t, "http://a.test/:id?x=%2F&q=a%26{{b}}#f", got)
	assert.Equal(t, []domain.QueryParam{{Key: "off", Value: "1", Disabled: true}}, off)
	got, _ = AddQuery("http://a.test?", nil)
	assert.Equal(t, "http://a.test?", got, "an untouched URL keeps its bytes")

	var w Warnings
	values := PathValues(&w, "request \"x\"", "http://a.test/:id/:empty",
		[]Field{{Name: "id", Value: "7"}, {Name: "empty"}, {}, {Name: "nope", Value: "s3cret"}})
	assert.Equal(t, map[string]string{"id": "7"}, values)
	require.Len(t, w.List(), 1)
	assert.Contains(t, w.List()[0], `path parameter "nope"`)
	assert.Nil(t, PathValues(&w, "", "http://a.test", nil))
}

func TestFormBody(t *testing.T) {
	var w Warnings
	got := FormBody(&w, "request \"x\"", []Field{
		{Name: "a b", Value: "{{v}}&"}, {Name: "off", Value: "s3cret", Disabled: true},
	})
	assert.Equal(t, "a+b={{v}}%26", got)
	assert.Equal(
		t,
		[]string{`request "x": body field "off" is disabled and was not imported`},
		w.List(),
	)
}

func TestMapAuthRefusesWhatQuarkCannotSend(t *testing.T) {
	var w Warnings
	ok := MapAuth(&w, "o", AuthSource{
		Type: domain.AuthTypeBasic, AuthConfig: domain.AuthConfig{Username: "u"},
	})
	assert.Equal(t, Auth{Type: "basic", Config: `{"username":"u"}`}, ok)
	assert.Empty(t, w.List())
	for _, src := range []AuthSource{
		{Type: domain.AuthTypeBearer},
		{Type: domain.AuthTypeDigest},
		{Type: domain.AuthTypeAPIKey},
		{Type: domain.AuthTypeAPIKey, AuthConfig: domain.AuthConfig{Name: "k"}},
	} {
		assert.Equal(t, NoAuth, MapAuth(&w, "o", src))
	}
	assert.Equal(t, NoAuth, UnsupportedAuth(&w, "o", "hawk"))
	assert.Len(t, w.List(), 5)
}

func TestCheckVariable(t *testing.T) {
	var w Warnings
	for _, name := range []string{"ok", "a.b[0]", "a-b"} {
		CheckVariable(&w, "o", name)
	}
	assert.Empty(t, w.List())
	for _, name := range []string{"", "12", "a|b"} {
		CheckVariable(&w, "o", name)
	}
	assert.Len(t, w.List(), 3)
}

// quarkDynamic repeats the names internal/exec resolves.
func TestDynamicVariablesMatchTheExecutor(t *testing.T) {
	for _, name := range []string{
		"$guid", "$randomUUID", "$timestamp", "$isoTimestamp", "$randomInt", "$randomEmail", "$x",
	} {
		_, err := exec.InterpolateRequest(&domain.Request{URL: "{{" + name + "}}"}, nil, nil)
		assert.Equal(t, err == nil, IsDynamic(name), name)
	}
}
