package store

import (
	"context"
	"database/sql"
	"fmt"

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
	return saveRequest(ctx, t.tx, req)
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
