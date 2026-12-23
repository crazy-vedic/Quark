package store_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/store"
)

func TestScratchRequests_ListedApartFromCollections(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	col := &domain.Collection{ID: "col", Name: "Col"}
	require.NoError(t, s.SaveCollection(ctx, col))

	scratch := &domain.Request{Name: "loose", Method: "GET", URL: "http://x"}
	filed := &domain.Request{CollectionID: col.ID, Name: "filed", Method: "GET", URL: "http://x"}
	require.NoError(t, s.SaveRequest(ctx, scratch))
	require.NoError(t, s.SaveRequest(ctx, filed))

	got, err := s.GetRequest(ctx, scratch.ID)
	require.NoError(t, err)
	assert.Empty(t, got.CollectionID)

	loose, err := s.ListRequests(ctx, "")
	require.NoError(t, err)
	require.Len(t, loose, 1)
	assert.Equal(t, "loose", loose[0].Name)

	inCol, err := s.ListRequests(ctx, col.ID)
	require.NoError(t, err)
	require.Len(t, inCol, 1)
	assert.Equal(t, "filed", inCol[0].Name)
}

func TestScratchRequests_NamesAreUniqueAmongScratch(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	dup := func() *domain.Request {
		return &domain.Request{Name: "dup", Method: "GET", URL: "http://x"}
	}
	require.NoError(t, s.SaveRequest(ctx, dup()))

	err := s.SaveRequest(ctx, dup())
	require.Error(t, err)
	assert.ErrorIs(t, err, store.ErrDuplicate)
}

func TestScratchRequests_MoveIntoAndOutOfCollection(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	col := &domain.Collection{ID: "col", Name: "Col"}
	require.NoError(t, s.SaveCollection(ctx, col))

	req := &domain.Request{Name: "mover", Method: "GET", URL: "http://x"}
	require.NoError(t, s.SaveRequest(ctx, req))

	req.CollectionID = col.ID
	require.NoError(t, s.SaveRequest(ctx, req))
	loose, err := s.ListRequests(ctx, "")
	require.NoError(t, err)
	assert.Empty(t, loose)
	inCol, err := s.ListRequests(ctx, col.ID)
	require.NoError(t, err)
	require.Len(t, inCol, 1)

	req.CollectionID = ""
	require.NoError(t, s.SaveRequest(ctx, req))
	loose, err = s.ListRequests(ctx, "")
	require.NoError(t, err)
	require.Len(t, loose, 1)
	inCol, err = s.ListRequests(ctx, col.ID)
	require.NoError(t, err)
	assert.Empty(t, inCol)
}

func TestScratchRequests_NotAddressableByPath(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	col := &domain.Collection{ID: "col", Name: "API"}
	require.NoError(t, s.SaveCollection(ctx, col))
	require.NoError(t, s.SaveRequest(ctx, &domain.Request{
		CollectionID: col.ID, Name: "filed", Method: "GET", URL: "http://x",
	}))
	require.NoError(t, s.SaveRequest(ctx, &domain.Request{
		Name: "loose", Method: "GET", URL: "http://x",
	}))

	resolved, err := s.ResolveRequestPath(ctx, "API/filed")
	require.NoError(t, err, "a scratch request must not break path resolution")
	assert.Equal(t, "filed", resolved.Name)

	_, err = s.ResolveRequestPath(ctx, "loose")
	assert.ErrorIs(t, err, store.ErrNotFound)
}

// Databases created before v10 have requests.collection_id NOT NULL. Opening
// one must keep every request and its ID, and allow scratch requests after.
func TestMigration_ScratchRequestsRebuildKeepsRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := store.New(path)
	require.NoError(t, err)
	require.NoError(t, s.SaveCollection(ctx, &domain.Collection{ID: "col-1", Name: "Col"}))
	require.NoError(t, s.SaveRequest(ctx, &domain.Request{
		ID: "r1", CollectionID: "col-1", Name: "legacy", Method: "POST", URL: "http://x",
		Headers: `{"A":"1"}`, Body: "body", AuthType: "bearer", AuthConfig: `{"bearer":{}}`,
	}))
	require.NoError(t, s.Close())

	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	// Put the table back as migration 19 left it: collection_id NOT NULL.
	_, err = db.ExecContext(ctx, `PRAGMA foreign_keys = OFF; PRAGMA legacy_alter_table = ON;
ALTER TABLE requests RENAME TO requests_v19;
DROP INDEX idx_requests_scratch_name;
CREATE TABLE requests (
    id TEXT PRIMARY KEY,
    collection_id TEXT NOT NULL,
    name TEXT NOT NULL,
    method TEXT NOT NULL,
    url TEXT NOT NULL,
    headers TEXT DEFAULT '{}',
    body TEXT,
    sort_order INTEGER DEFAULT 0,
    enabled BOOLEAN DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    auth_type TEXT NOT NULL DEFAULT '',
    auth_config TEXT NOT NULL DEFAULT '{}',
    params TEXT NOT NULL DEFAULT '{}',
    extractions TEXT NOT NULL DEFAULT '[]',
    assertions TEXT NOT NULL DEFAULT '[]',
    pre_script TEXT NOT NULL DEFAULT '',
    post_script TEXT NOT NULL DEFAULT '',
    body_type TEXT NOT NULL DEFAULT 'raw',
    options TEXT NOT NULL DEFAULT '{}',
    FOREIGN KEY (collection_id) REFERENCES collections(id) ON DELETE CASCADE,
    UNIQUE(collection_id, name)
);
INSERT INTO requests SELECT * FROM requests_v19;
DROP TABLE requests_v19;
DELETE FROM schema_versions WHERE version = 20;
PRAGMA legacy_alter_table = OFF; PRAGMA foreign_keys = ON;`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	s, err = store.New(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	got, err := s.GetRequest(ctx, "r1")
	require.NoError(t, err)
	assert.Equal(t, "col-1", got.CollectionID)
	assert.Equal(t, "legacy", got.Name)
	assert.Equal(t, "body", got.Body)
	assert.Equal(t, "bearer", got.AuthType)

	require.NoError(t, s.SaveRequest(ctx, &domain.Request{
		Name: "after", Method: "GET", URL: "http://x",
	}))
	loose, err := s.ListRequests(ctx, "")
	require.NoError(t, err)
	require.Len(t, loose, 1)
}

func saveOptionsTestRequest(
	t *testing.T,
	s *store.Store,
	opts domain.RequestOptions,
) *domain.Request {
	t.Helper()
	ctx := context.Background()
	col := &domain.Collection{ID: uuid.New().String(), Name: "Options"}
	require.NoError(t, s.SaveCollection(ctx, col))
	req := &domain.Request{
		CollectionID: col.ID,
		Name:         "Slow",
		Method:       "GET",
		URL:          "https://example.com/slow",
		Headers:      "{}",
		Options:      opts,
	}
	require.NoError(t, s.SaveRequest(ctx, req))
	return req
}

func TestRequestOptions_PersistAndReloadThroughEveryReadPath(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	follow := false
	maxRedirects := 2
	want := domain.RequestOptions{
		TimeoutMS:       1500,
		FollowRedirects: &follow,
		MaxRedirects:    &maxRedirects,
		Proxy:           "http://proxy.internal:3128",
		SkipTLSVerify:   true,
	}
	req := saveOptionsTestRequest(t, s, want)

	got, err := s.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	assert.Equal(t, want.TimeoutMS, got.Options.TimeoutMS)
	require.NotNil(t, got.Options.FollowRedirects)
	assert.False(t, *got.Options.FollowRedirects)
	require.NotNil(t, got.Options.MaxRedirects)
	assert.Equal(t, 2, *got.Options.MaxRedirects)
	assert.Equal(t, want.Proxy, got.Options.Proxy)
	assert.True(t, got.Options.SkipTLSVerify)

	listed, err := s.ListRequests(ctx, req.CollectionID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, want.Proxy, listed[0].Options.Proxy, "list must load options too")

	// quark run resolves requests by path, which has its own query.
	resolved, err := s.ResolveRequestPath(ctx, "Slow")
	require.NoError(t, err)
	assert.Equal(t, want.TimeoutMS, resolved.Options.TimeoutMS,
		"path resolution must load options too, or quark run would drop them")
	assert.True(t, resolved.Options.SkipTLSVerify)
}

func TestRequestOptions_DefaultRequestStoresEmptyObject(t *testing.T) {
	s := newTestStore(t)
	req := saveOptionsTestRequest(t, s, domain.RequestOptions{})

	got, err := s.GetRequest(context.Background(), req.ID)
	require.NoError(t, err)
	assert.True(t, got.Options.IsZero())
}

func TestRequestOptions_UpdateClearsOptions(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	req := saveOptionsTestRequest(t, s, domain.RequestOptions{TimeoutMS: 900})

	req.Options = domain.RequestOptions{}
	require.NoError(t, s.SaveRequest(ctx, req))

	got, err := s.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	assert.True(t, got.Options.IsZero())
}

func TestRequestOptions_InvalidOptionsAreNotSaved(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	col := &domain.Collection{ID: uuid.New().String(), Name: "Bad"}
	require.NoError(t, s.SaveCollection(ctx, col))
	req := &domain.Request{
		CollectionID: col.ID,
		Name:         "Bad proxy",
		Method:       "GET",
		URL:          "https://example.com",
		Options:      domain.RequestOptions{Proxy: "ftp://files.example"},
	}

	err := s.SaveRequest(ctx, req)
	require.Error(t, err)
	assert.True(t, errors.Is(err, domain.ErrInvalidRequestOptions))

	listed, err := s.ListRequests(ctx, col.ID)
	require.NoError(t, err)
	assert.Empty(t, listed)
}

func TestRequestOptions_CorruptStoredOptionsFailClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt.db")
	s, err := store.New(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	req := saveOptionsTestRequest(t, s, domain.RequestOptions{TimeoutMS: 900})

	_, err = s.DB().Exec(
		`UPDATE requests SET options = '{"no_such_option":true}' WHERE id = ?`, req.ID,
	)
	require.NoError(t, err)

	_, err = s.GetRequest(context.Background(), req.ID)
	require.Error(t, err, "options that cannot be applied must not be silently dropped")
	assert.True(t, errors.Is(err, domain.ErrInvalidRequestOptions))
}

func TestSaveRequest_RoundTripsDisabled(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	col := &domain.Collection{ID: "col", Name: "Col"}
	require.NoError(t, s.SaveCollection(ctx, col))

	on := &domain.Request{CollectionID: col.ID, Name: "on", Method: "GET", URL: "http://x"}
	off := &domain.Request{
		CollectionID: col.ID, Name: "off", Method: "GET", URL: "http://x", Disabled: true,
	}
	require.NoError(t, s.SaveRequest(ctx, on))
	require.NoError(t, s.SaveRequest(ctx, off))

	got, err := s.GetRequest(ctx, on.ID)
	require.NoError(t, err)
	assert.False(t, got.Disabled, "a new request is enabled by default")
	got, err = s.GetRequest(ctx, off.ID)
	require.NoError(t, err)
	assert.True(t, got.Disabled)

	list, err := s.ListRequests(ctx, col.ID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	byName := map[string]bool{list[0].Name: list[0].Disabled, list[1].Name: list[1].Disabled}
	assert.Equal(t, map[string]bool{"on": false, "off": true}, byName)

	resolved, err := s.ResolveRequestPath(ctx, "Col/off")
	require.NoError(t, err)
	assert.True(t, resolved.Disabled)

	// Re-enabling persists too.
	off.Disabled = false
	require.NoError(t, s.SaveRequest(ctx, off))
	got, err = s.GetRequest(ctx, off.ID)
	require.NoError(t, err)
	assert.False(t, got.Disabled)
}

// Before migration v10 every request Quark saved was written with enabled = 0
// even though nobody disabled it. Opening such a database must not turn every
// saved request into a disabled one.
func TestMigration_ReenablesLegacyRequests(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := store.New(path)
	require.NoError(t, err)
	require.NoError(t, s.Close())

	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `
ALTER TABLE executions DROP COLUMN response_size;
ALTER TABLE executions DROP COLUMN response_body_truncated;
ALTER TABLE collections DROP COLUMN auth_type;
ALTER TABLE collections DROP COLUMN auth_config;
ALTER TABLE collections DROP COLUMN headers;
DELETE FROM schema_versions WHERE version >= 10`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO collections (id, name) VALUES ('col-1', 'Col')`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx,
		`INSERT INTO requests (id, collection_id, name, method, url, enabled)
		 VALUES ('r1', 'col-1', 'legacy', 'GET', 'http://x', 0)`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	s, err = store.New(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	got, err := s.GetRequest(ctx, "r1")
	require.NoError(t, err)
	assert.False(t, got.Disabled)
}
