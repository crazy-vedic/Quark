package openapiimport

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/importkit"
	"github.com/crazy-vedic/quark/internal/store"
)

const petsSpec = `openapi: 3.0.3
info:
  title: Pets
  description: Pet service
servers:
  - url: https://pets.example.com
paths:
  /health:
    get:
      summary: Health
  /pets/{id}:
    get:
      tags: [animals]
      summary: Get pet
      parameters:
        - {name: id, in: path, required: true, example: p-1}
        - {name: sid, in: cookie}
    delete:
      tags: [animals]
      summary: Delete pet
`

func newStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.New(filepath.Join(t.TempDir(), "quark.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func writeDocument(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spec.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func roots(t *testing.T, st *store.Store) map[string]*domain.Collection {
	t.Helper()
	all, err := st.ListCollections(context.Background())
	require.NoError(t, err)
	out := map[string]*domain.Collection{}
	for _, c := range all {
		if c.ParentID == "" {
			require.NotContains(t, out, c.Name)
			out[c.Name] = c
		}
	}
	return out
}

func TestImportWritesFoldersRequestsAndVariables(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)

	result, err := New(st).Import(ctx, writeDocument(t, petsSpec), Options{})
	require.NoError(t, err)
	assert.Equal(t, "Pets", result.Name)
	assert.Empty(t, result.Action, "no collection of that name existed")
	assert.False(t, result.Skipped)
	assert.Equal(t, 3, result.Requests)
	assert.Equal(t, 1, result.Folders)
	require.Len(t, result.Warnings, 1)
	assert.Contains(t, result.Warnings[0], "cookie parameters")

	root := roots(t, st)["Pets"]
	require.NotNil(t, root)
	assert.Equal(t, "Pet service", root.Description)
	folders, err := st.ListChildCollections(ctx, root.ID)
	require.NoError(t, err)
	require.Len(t, folders, 1)
	assert.Equal(t, "animals", folders[0].Name)
	reqs, err := st.ListRequests(ctx, folders[0].ID)
	require.NoError(t, err)
	assert.Len(t, reqs, 2)
	envs, err := st.ListCollectionEnvironments(ctx, root.ID)
	require.NoError(t, err)
	require.Len(t, envs, 1)
	assert.Equal(t, map[string]string{
		"baseUrl": "https://pets.example.com", "id": "p-1",
	}, envs[0].Vars())
}

func TestImportNameConflicts(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	svc := New(st)
	path := writeDocument(t, petsSpec)

	_, err := svc.Import(ctx, path, Options{})
	require.NoError(t, err)
	original := roots(t, st)["Pets"].ID

	for _, want := range []string{"Pets 1", "Pets 2"} {
		result, err := svc.Import(ctx, path, Options{})
		require.NoError(t, err)
		assert.Equal(t, want, result.Name)
		assert.Equal(t, ActionDuplicate, result.Action, "a numbered copy is the default")
	}
	assert.Equal(t, original, roots(t, st)["Pets"].ID, "the existing collection is kept")

	result, err := svc.Import(ctx, path, Options{OnDuplicate: ActionSkip})
	require.NoError(t, err)
	assert.True(t, result.Skipped)
	assert.Len(t, roots(t, st), 3)

	result, err = svc.Import(ctx, path, Options{OnDuplicate: ActionReplace})
	require.NoError(t, err)
	assert.Equal(t, ActionReplace, result.Action)
	assert.Len(t, roots(t, st), 3)
	assert.NotEqual(t, original, roots(t, st)["Pets"].ID)

	result, err = svc.Import(ctx, path, Options{CollectionName: "Mine"})
	require.NoError(t, err)
	assert.Equal(t, "Mine", result.Name)
	assert.Contains(t, roots(t, st), "Mine")
}

func TestImportRejectsBadInputWithoutWriting(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	svc := New(st)

	_, err := svc.Import(ctx, filepath.Join(t.TempDir(), "missing.yaml"), Options{})
	require.ErrorIs(t, err, os.ErrNotExist)

	bad := writeDocument(t, "- not a document\n")
	_, err = svc.Import(ctx, bad, Options{})
	require.ErrorContains(t, err, bad)

	_, err = svc.Import(ctx, writeDocument(t, petsSpec), Options{OnDuplicate: "merge"})
	require.ErrorContains(t, err, `invalid duplicate action "merge"`)
	assert.Empty(t, roots(t, st))
}

// failingStore fails the second SaveRequest of an import.
type failingStore struct{ *store.Store }

func (s failingStore) BeginTransaction(ctx context.Context) (store.TransactionalWriter, error) {
	tx, err := s.Store.BeginTransaction(ctx)
	return &failingTx{TransactionalWriter: tx}, err
}

type failingTx struct {
	store.TransactionalWriter
	saved int
}

func (tx *failingTx) SaveRequest(ctx context.Context, req *domain.Request) error {
	if tx.saved++; tx.saved > 1 {
		return errors.New("disk full")
	}
	return tx.TransactionalWriter.SaveRequest(ctx, req)
}

func TestFailedReplaceKeepsTheExistingCollection(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	path := writeDocument(t, petsSpec)
	_, err := New(st).Import(ctx, path, Options{})
	require.NoError(t, err)
	original := roots(t, st)["Pets"].ID

	_, err = New(failingStore{st}).Import(ctx, path, Options{OnDuplicate: ActionReplace})
	require.ErrorContains(t, err, "disk full")
	after := roots(t, st)
	require.Len(t, after, 1)
	assert.Equal(t, original, after["Pets"].ID, "the transaction is rolled back")
}

func TestImportLimitsTheFileSize(t *testing.T) {
	st := newStore(t)
	path := writeDocument(t, petsSpec)
	require.NoError(t, os.Truncate(path, importkit.MaxFileSize+1))
	_, err := New(st).Import(context.Background(), path, Options{})
	require.ErrorIs(t, err, importkit.ErrFileTooLarge)
	assert.Empty(t, roots(t, st))
}

// quark import-openapi <(curl ...) passes a pipe, which has no size.
func TestImportReadsAPipe(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs /dev/fd")
	}
	r, w, err := os.Pipe()
	require.NoError(t, err)
	defer r.Close()
	go func() {
		_, _ = w.WriteString(petsSpec)
		_ = w.Close()
	}()
	st := newStore(t)
	result, err := New(
		st,
	).Import(context.Background(), fmt.Sprintf("/dev/fd/%d", r.Fd()), Options{})
	require.NoError(t, err)
	assert.Equal(t, 3, result.Requests)
}
