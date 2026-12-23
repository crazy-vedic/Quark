package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/crazy-vedic/quark/internal/domain"
)

// parseStoredOptions decodes a request's stored options. Invalid JSON is an
// error rather than a silent fallback to defaults, because the request would
// then be sent differently from how it was saved.
func parseStoredOptions(requestID, raw string) (domain.RequestOptions, error) {
	opts, err := domain.ParseRequestOptions(raw)
	if err != nil {
		return domain.RequestOptions{}, fmt.Errorf("store: request %q options: %w", requestID, err)
	}
	return opts, nil
}

// GetRequest returns the request with the given ID.
// Returns nil, ErrNotFound if no request exists.
func (s *Store) GetRequest(ctx context.Context, id string) (*domain.Request, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+requestColumns+` FROM requests WHERE id = ?`, id)

	r, err := scanRequest(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("store: get request %q: %w", id, ErrNotFound)
		}
		return nil, fmt.Errorf("store: get request %q: %w", id, err)
	}
	return r, nil
}

// ListRequests returns all requests in a collection ordered by
// sort_order ASC, created_at ASC, id ASC (deterministic tiebreaker).
// The empty collectionID lists the scratch requests, which belong to no
// collection.
// Returns nil, nil when the collection exists but has no requests.
// Returns nil, ErrNotFound if collectionID does not exist.
func (s *Store) ListRequests(ctx context.Context, collectionID string) ([]*domain.Request, error) {
	if collectionID != "" {
		// First confirm the collection exists.
		var exists int
		row := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM collections WHERE id = ?`, collectionID)
		if err := row.Scan(&exists); err != nil {
			return nil, fmt.Errorf(
				"store: list requests check collection %q: %w", collectionID, err,
			)
		}
		if exists == 0 {
			return nil, fmt.Errorf(
				"store: list requests: collection %q: %w", collectionID, ErrNotFound,
			)
		}
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT `+requestColumns+`
		 FROM requests
		 WHERE COALESCE(collection_id, '') = ?
		 ORDER BY sort_order ASC, created_at ASC, id ASC`, collectionID)
	if err != nil {
		return nil, fmt.Errorf("store: list requests for collection %q: %w", collectionID, err)
	}
	defer rows.Close()

	var result []*domain.Request
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list requests scan: %w", err)
		}
		result = append(result, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list requests rows: %w", err)
	}

	// Return nil (not empty slice) for empty collection — per contract.
	if len(result) == 0 {
		return nil, nil
	}
	return result, nil
}

// SaveRequest inserts or updates a request. An empty CollectionID saves a
// scratch request, which belongs to no collection. Setting CollectionID on an
// existing request moves it.
// Returns ErrCollectionNotFound if a non-empty CollectionID does not exist.
func (s *Store) SaveRequest(ctx context.Context, req *domain.Request) error {
	if err := saveRequest(ctx, s.db, req); err != nil {
		return err
	}
	if s.backupPath != "" {
		if berr := s.backup(); berr != nil {
			s.logger.Warn("store: backup failed", "err", berr)
		}
	}
	return nil
}

// saveRequest is SaveRequest on db, which is the store or a transaction.
func saveRequest(ctx context.Context, db environmentSQL, req *domain.Request) error {
	if err := domain.ValidMethod(req.Method); err != nil {
		return fmt.Errorf("store: save request %q: %w", req.Name, err)
	}
	if req.CollectionID != "" {
		// Verify collection exists
		var exists int
		row := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM collections WHERE id = ?`, req.CollectionID)
		if err := row.Scan(&exists); err != nil {
			return fmt.Errorf("store: save request %q: check collection: %w", req.ID, err)
		}
		if exists == 0 {
			err := fmt.Errorf("collection %q: %w", req.CollectionID, ErrCollectionNotFound)
			return fmt.Errorf("store: save request %q: %w", req.ID, err)
		}
	}

	if req.ID == "" {
		req.ID = uuid.New().String()
	}
	req.Name, _ = NormalizeName(req.Name)
	headers := req.Headers
	if headers == "" {
		headers = "{}"
	}
	authConfig := req.AuthConfig
	if authConfig == "" {
		authConfig = "{}"
	}
	bodyType, err := domain.NormalizeBodyType(req.BodyType)
	if err != nil {
		return fmt.Errorf("store: save request: %w", err)
	}
	if err := req.Options.Validate(); err != nil {
		return fmt.Errorf("store: save request %q: %w", req.ID, err)
	}
	optionsJSON, err := req.Options.JSON()
	if err != nil {
		return fmt.Errorf("store: save request %q: encode options: %w", req.ID, err)
	}
	_, err = db.ExecContext(
		ctx,
		`INSERT INTO requests (id, collection_id, name, method, url, headers, auth_type, auth_config, body, body_type, params, sort_order, enabled, extractions, assertions,
		 pre_script, post_script, options)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		   collection_id=excluded.collection_id,
		   name=excluded.name,
		   method=excluded.method,
		   url=excluded.url,
		   headers=excluded.headers,
		   auth_type=excluded.auth_type,
		   auth_config=excluded.auth_config,
		   body=excluded.body,
		   body_type=excluded.body_type,
		   params=excluded.params,
		   sort_order=excluded.sort_order,
		   enabled=excluded.enabled,
		   extractions=excluded.extractions,
		   assertions=excluded.assertions,
		   pre_script=excluded.pre_script,
		   post_script=excluded.post_script,
		   options=excluded.options,
		   updated_at=CURRENT_TIMESTAMP`,
		req.ID,
		collectionArg(req.CollectionID),
		req.Name,
		req.Method,
		req.URL,
		headers,
		req.AuthType,
		authConfig,
		req.Body,
		bodyType,
		requestParamsColumn(req.Params),
		req.SortOrder,
		!req.Disabled,
		storedExtractions(req.Extractions),
		storedAssertions(req.Assertions),
		req.PreScript,
		req.PostScript,
		optionsJSON,
	)
	if err != nil {
		if isSQLiteUnique(err) {
			return fmt.Errorf(
				"store: save request: a request named %q already exists in this collection: %w",
				req.Name, ErrDuplicate,
			)
		}
		return fmt.Errorf("store: save request %q: %w", req.ID, err)
	}
	return nil
}

// DeleteRequest deletes a request by ID.
func (s *Store) DeleteRequest(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM requests WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete request %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete request %q: rows affected: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("store: delete request %q: %w", id, ErrNotFound)
	}
	return nil
}

// requestColumns lists the request columns in the order scanRequest reads them.
const requestColumns = `id, COALESCE(collection_id, ''), name, method, url, headers, auth_type, auth_config, body, body_type, params,
		        sort_order, COALESCE(enabled, 1) = 0, created_at, updated_at, extractions, assertions,
		        pre_script, post_script, options`

// scanRequest reads one row selected with requestColumns.
func scanRequest(row rowScanner) (*domain.Request, error) {
	r := &domain.Request{}
	var body sql.NullString
	var options string
	if err := row.Scan(
		&r.ID, &r.CollectionID, &r.Name, &r.Method, &r.URL, &r.Headers,
		&r.AuthType, &r.AuthConfig, &body, &r.BodyType, &r.Params,
		&r.SortOrder, &r.Disabled, &r.CreatedAt, &r.UpdatedAt,
		&r.Extractions, &r.Assertions, &r.PreScript, &r.PostScript, &options,
	); err != nil {
		return nil, err
	}
	var err error
	if r.Options, err = parseStoredOptions(r.ID, options); err != nil {
		return nil, err
	}
	r.Body = body.String
	return r, nil
}

// storedExtractions normalizes an empty rule list to the column default.
func storedExtractions(raw string) string {
	if raw == "" {
		return "[]"
	}
	return raw
}

// requestParamsColumn stores blank request params as an empty JSON object.
func requestParamsColumn(params string) string {
	if params == "" {
		return "{}"
	}
	return params
}

// storedAssertions normalizes an empty assertion list to the column default.
func storedAssertions(raw string) string {
	if raw == "" {
		return "[]"
	}
	return raw
}

// collectionArg stores the empty collection ID as NULL, which marks a scratch
// request.
func collectionArg(id string) any {
	if id == "" {
		return nil
	}
	return id
}
