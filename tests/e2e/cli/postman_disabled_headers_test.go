//go:build e2e

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/store"
)

// importDisabledHeaderFixture imports a collection with an active header, one
// with "disabled": false, one with "disabled": true and an empty-valued
// disabled one, and returns the command output, the stored headers and the
// headers stored as disabled.
func importDisabledHeaderFixture(t *testing.T, flags ...string) (
	out string, headers map[string]any, disabled []domain.DisabledHeader,
) {
	t.Helper()
	home := t.TempDir()
	dbPath := createQuarkDBPath(t, home)
	st, err := store.New(dbPath, store.WithCacheSize(100))
	require.NoError(t, err)
	require.NoError(t, st.Close())

	exportDir := filepath.Join(t.TempDir(), "postman-export")
	collectionDir := filepath.Join(exportDir, "collection")
	require.NoError(t, os.MkdirAll(collectionDir, 0o700))
	writeJSONFile(t, filepath.Join(collectionDir, "headers.json"), map[string]any{
		"info": map[string]any{
			"name":   "Header API",
			"schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json",
		},
		"item": []map[string]any{{
			"name": "With headers",
			"request": map[string]any{
				"method": "GET",
				"url":    map[string]any{"raw": "https://api.example.test/things"},
				"header": []map[string]any{
					{"key": "X-Active", "value": "yes"},
					{"key": "X-Explicitly-On", "value": "also-yes", "disabled": false},
					{"key": "X-Switched-Off", "value": "stale-secret-value", "disabled": true},
					{"key": "X-Off-And-Empty", "value": "", "disabled": true},
				},
			},
		}},
	})

	args := append([]string{"import-postman", exportDir}, flags...)
	stdout, stderr, code := runQuarkWithHome(t, home, args...)
	require.Equal(t, 0, code, "import failed: %s %s", stdout, stderr)

	st, err = store.New(dbPath, store.WithCacheSize(100))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	cols, err := st.ListCollections(ctx)
	require.NoError(t, err)

	var raw, rawParams string
	for _, col := range cols {
		reqs, listErr := st.ListRequests(ctx, col.ID)
		require.NoError(t, listErr)
		for _, req := range reqs {
			if req.Name == "With headers" {
				raw, rawParams = req.Headers, req.Params
			}
		}
	}
	require.NotEmpty(t, raw, "the imported request must exist")
	require.NoError(t, json.Unmarshal([]byte(raw), &headers))
	params, err := domain.ParseRequestParams(rawParams)
	require.NoError(t, err)
	return stdout + stderr, headers, params.DisabledHeaders
}

// A header switched off in Postman is imported switched off, value included.
func TestE2E_PostmanImport_KeepsDisabledHeadersDisabled(t *testing.T) {
	out, got, disabled := importDisabledHeaderFixture(t)

	assert.Contains(t, got, "X-Active")
	assert.Contains(t, got, "X-Explicitly-On")
	assert.NotContains(t, got, "X-Switched-Off", "a disabled header must not be active")
	assert.Equal(t, []domain.DisabledHeader{
		{Key: "X-Switched-Off", Value: "stale-secret-value"}, {Key: "X-Off-And-Empty"},
	}, disabled)

	assert.NotContains(t, out, "Warning", "nothing was dropped")
	assert.NotContains(t, out, "stale-secret-value", "a header value is never printed")
}

// --include-disabled imports them as active headers and tells the user that
// it did, since they will be sent.
func TestE2E_PostmanImport_IncludeDisabledImportsAndSaysSo(t *testing.T) {
	out, got, disabled := importDisabledHeaderFixture(t, "--include-disabled")

	assert.Contains(t, got, "X-Active")
	assert.Equal(t, "stale-secret-value", got["X-Switched-Off"], "the disabled header is imported")
	assert.Empty(t, disabled)

	assert.Contains(t, out, `header "X-Switched-Off" is disabled in Postman but was imported as an active header`)
	assert.NotContains(t, out, "was not imported", "nothing was dropped")
	assert.NotContains(t, out, "stale-secret-value", "a header value is never printed")
}
