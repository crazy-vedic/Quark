package domain_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
)

func TestParseFileRef(t *testing.T) {
	cases := []struct {
		value   string
		path    string
		isFile  bool
		literal string
	}{
		{"", "", false, ""},
		{"plain", "", false, "plain"},
		{"@", "", false, "@"},
		{"@payload.json", "payload.json", true, ""},
		{"@/abs/file", "/abs/file", true, ""},
		{"@@", "", false, "@"},
		{"@@alice", "", false, "@alice"},
		{"@@@x", "", false, "@@x"},
		{"a@b", "", false, "a@b"},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			path, isFile, literal := domain.ParseFileRef(tc.value)
			assert.Equal(t, tc.path, path)
			assert.Equal(t, tc.isFile, isFile)
			assert.Equal(t, tc.literal, literal)
		})
	}
}

func TestEscapeFileRef_RoundTripsLiterals(t *testing.T) {
	for _, literal := range []string{"", "x", "@", "@alice", "@@x", "a@b", "@channel deploy done"} {
		stored := domain.EscapeFileRef(literal)
		_, isFile, got := domain.ParseFileRef(stored)
		assert.False(t, isFile, literal)
		assert.Equal(t, literal, got, literal)
	}
	assert.Equal(t, "@@alice", domain.EscapeFileRef("@alice"))
	assert.Equal(t, "@", domain.EscapeFileRef("@"))
}

func TestResolveFileRefPath(t *testing.T) {
	t.Chdir(t.TempDir())
	wd, err := os.Getwd()
	require.NoError(t, err)
	abs := filepath.Join(t.TempDir(), "abs.json")
	home, err := os.UserHomeDir()
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(wd, "payload.json"), domain.ResolveFileRefPath("payload.json"))
	assert.Equal(t, filepath.Join(wd, "dir", "p.json"), domain.ResolveFileRefPath("dir/p.json"))
	assert.Equal(t, abs, domain.ResolveFileRefPath(abs))
	assert.Equal(t, "/data/p.json", domain.ResolveFileRefPath("/data/p.json"))
	assert.Equal(t, filepath.Join(home, "p.json"), domain.ResolveFileRefPath("~/p.json"))
}
