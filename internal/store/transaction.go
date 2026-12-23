package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"github.com/crazy-vedic/quark/internal/domain"
)

// Transaction is a database transaction that implements CollectionWriter and
// RequestWriter. All operations are buffered until Commit() is called.
type Transaction struct {
	tx         *sql.Tx
	backupPath string
	logger     interface{ Warn(string, ...any) }
}

// BeginTransaction starts a new database transaction.
func (s *Store) BeginTransaction(ctx context.Context) (TransactionalWriter, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin transaction: %w", err)
	}
	return &Transaction{
		tx:         tx,
		backupPath: s.backupPath,
		logger:     s.logger,
	}, nil
}

// SaveCollection inserts or replaces a collection record within the transaction.
func (t *Transaction) SaveCollection(ctx context.Context, c *domain.Collection) error {
	if err := saveCollection(ctx, t.tx, c); err != nil {
		return err
	}
	if _, err := createDefaultEnvironment(ctx, t.tx, c.ID); err != nil {
		return fmt.Errorf("store: save collection %q: create default environment: %w", c.Name, err)
	}
	return nil
}

// RenameCollection renames a collection within the transaction.
func (t *Transaction) RenameCollection(ctx context.Context, id, name string) error {
	return renameCollection(ctx, t.tx, id, name)
}

// DeleteCollection deletes a collection within the transaction.
func (t *Transaction) DeleteCollection(ctx context.Context, id string) error {
	_, err := t.tx.ExecContext(ctx, `DELETE FROM collections WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete collection %q: %w", id, err)
	}
	return nil
}

// SaveRequest inserts or updates a request within the transaction.
func (t *Transaction) SaveRequest(ctx context.Context, req *domain.Request) error {
	if err := domain.ValidMethod(req.Method); err != nil {
		return fmt.Errorf("store: save request %q: %w", req.Name, err)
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
	_, err = t.tx.ExecContext(
		ctx,
		`INSERT INTO requests (id, collection_id, name, method, url, headers, auth_type, auth_config, body, body_type, params, sort_order, enabled, extractions, assertions,
		 pre_script, post_script, options)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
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

// DeleteRequest deletes a request within the transaction.
func (t *Transaction) DeleteRequest(ctx context.Context, id string) error {
	_, err := t.tx.ExecContext(ctx, `DELETE FROM requests WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete request %q: %w", id, err)
	}
	return nil
}

// SaveEnvironment inserts or updates an environment within the transaction.
func (t *Transaction) SaveEnvironment(ctx context.Context, env *domain.Environment) error {
	return saveEnvironment(ctx, t.tx, env)
}

// DeleteEnvironment deletes an environment within the transaction.
func (t *Transaction) DeleteEnvironment(ctx context.Context, id string) error {
	_, err := t.tx.ExecContext(ctx, `DELETE FROM environments WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete environment %q: %w", id, err)
	}
	return nil
}

// CreateDefaultEnvironment creates a default environment for a collection within the transaction.
func (t *Transaction) CreateDefaultEnvironment(
	ctx context.Context,
	collectionID string,
) (*domain.Environment, error) {
	return createDefaultEnvironment(ctx, t.tx, collectionID)
}

// Commit persists all buffered operations.
func (t *Transaction) Commit() error {
	if err := t.tx.Commit(); err != nil {
		return fmt.Errorf("store: commit transaction: %w", err)
	}
	// Backup is deferred to the main store; transactions don't trigger backup.
	return nil
}

// Rollback discards all buffered operations.
func (t *Transaction) Rollback() error {
	if err := t.tx.Rollback(); err != nil {
		return fmt.Errorf("store: rollback transaction: %w", err)
	}
	return nil
}
