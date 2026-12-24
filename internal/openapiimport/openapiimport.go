// Package openapiimport imports OpenAPI and Swagger documents into the Quark store. It owns
// reading the file, name conflicts and the transaction, and returns a
// structured Result; the CLI and TUI format that result themselves. The
// conversion itself is in internal/openapi.
package openapiimport

import (
	"context"
	"fmt"
	"os"

	"github.com/google/uuid"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/importkit"
	"github.com/crazy-vedic/quark/internal/openapi"
	"github.com/crazy-vedic/quark/internal/store"
)

// Store is what an import needs from the store.
type Store interface {
	store.CollectionLister
	BeginTransaction(ctx context.Context) (store.TransactionalWriter, error)
}

// Action is how an import treats a root collection whose name already exists.
type Action string

const (
	// ActionDuplicate imports into a new root collection with a numbered name.
	ActionDuplicate Action = "duplicate"
	// ActionReplace deletes the existing root collection and imports a new one.
	ActionReplace Action = "replace"
	// ActionSkip leaves the existing collection alone and imports nothing.
	ActionSkip Action = "skip"
)

// Valid reports whether a is one of the known actions.
func (a Action) Valid() bool {
	switch a {
	case ActionDuplicate, ActionReplace, ActionSkip:
		return true
	}
	return false
}

// Options configures one Import call.
type Options struct {
	// CollectionName overrides the name from the document's info.title.
	CollectionName string
	// OnDuplicate is used when a root collection of that name exists. Empty
	// means ActionDuplicate.
	OnDuplicate Action
}

// Result summarises one import.
type Result struct {
	// Name is the root collection that was written, or skipped.
	Name string
	// Action is the duplicate action taken. It is empty when no collection of
	// that name existed.
	Action Action
	// Skipped is true when nothing was written because the name was taken.
	Skipped  bool
	Requests int
	Folders  int
	// Warnings lists the parts of the document that could not be mapped.
	Warnings []string
}

// Service imports OpenAPI documents into a Store.
type Service struct {
	st Store
}

// New returns a Service writing to st.
func New(st Store) *Service { return &Service{st: st} }

// Import reads the document at path, converts it and writes it to the store.
// Nothing is written when it returns an error.
func (s *Service) Import(ctx context.Context, path string, opts Options) (Result, error) {
	if opts.OnDuplicate == "" {
		opts.OnDuplicate = ActionDuplicate
	}
	if !opts.OnDuplicate.Valid() {
		return Result{}, fmt.Errorf(
			"invalid duplicate action %q: must be duplicate, replace, or skip", opts.OnDuplicate,
		)
	}
	data, err := readFile(path)
	if err != nil {
		return Result{}, err
	}
	converted, err := openapi.Convert(data)
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", path, err)
	}
	root := converted.Collection
	if opts.CollectionName != "" {
		root.Name = opts.CollectionName
	}
	result, err := s.save(ctx, root, opts.OnDuplicate)
	if err != nil {
		return Result{}, err
	}
	result.Warnings = converted.Warnings
	return result, nil
}

// readFile reads path up to importkit.MaxFileSize. path may be a pipe, such as
// <(curl ...), so the size is checked while reading.
func readFile(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // The user chose the file to import.
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := importkit.ReadLimited(f, importkit.MaxFileSize)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return data, nil
}

// save writes root and its folders in one transaction.
func (s *Service) save(
	ctx context.Context,
	root *openapi.Collection,
	action Action,
) (Result, error) {
	out := Result{
		Name:     root.Name,
		Requests: root.CountRequests(),
		Folders:  countFolders(root),
	}
	// Read before the transaction opens: the store uses one SQLite connection.
	all, err := s.st.ListCollections(ctx)
	if err != nil {
		return out, fmt.Errorf("list collections: %w", err)
	}
	var existingID string
	used := map[string]bool{}
	for _, col := range all {
		if col.ParentID != "" {
			continue
		}
		used[col.Name] = true
		if col.Name == root.Name {
			existingID = col.ID
		}
	}
	if existingID != "" {
		out.Action = action
		switch action {
		case ActionSkip:
			out.Skipped = true
			return out, nil
		case ActionDuplicate:
			out.Name = uniqueName(root.Name, used)
			root.Name = out.Name
		}
	}

	tx, err := s.st.BeginTransaction(ctx)
	if err != nil {
		return out, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if existingID != "" && action == ActionReplace {
		if err := tx.DeleteCollection(ctx, existingID); err != nil {
			return out, fmt.Errorf("delete existing collection: %w", err)
		}
	}
	if err := saveFolder(ctx, tx, "", root); err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf("commit: %w", err)
	}
	return out, nil
}

func saveFolder(
	ctx context.Context,
	tx store.TransactionalWriter,
	parentID string,
	folder *openapi.Collection,
) error {
	col := &domain.Collection{
		ID:          uuid.New().String(),
		ParentID:    parentID,
		Name:        folder.Name,
		Description: folder.Description,
	}
	if err := tx.SaveCollection(ctx, col); err != nil {
		return fmt.Errorf("save folder %q: %w", folder.Name, err)
	}
	for i, req := range folder.Requests {
		saved := *req
		saved.ID = uuid.New().String()
		saved.CollectionID = col.ID
		saved.SortOrder = i
		if err := tx.SaveRequest(ctx, &saved); err != nil {
			return fmt.Errorf("save request %q: %w", req.Name, err)
		}
	}
	if folder.Vars != nil {
		// SaveCollection creates the default environment; fill it in.
		env, err := tx.CreateDefaultEnvironment(ctx, col.ID)
		if err != nil {
			return fmt.Errorf("default environment of %q: %w", folder.Name, err)
		}
		env.SetVars(folder.Vars)
		if err := tx.SaveEnvironment(ctx, env); err != nil {
			return fmt.Errorf("save environment of %q: %w", folder.Name, err)
		}
	}
	for _, child := range folder.Children {
		if err := saveFolder(ctx, tx, col.ID, child); err != nil {
			return err
		}
	}
	return nil
}

func countFolders(c *openapi.Collection) int {
	n := len(c.Children)
	for _, child := range c.Children {
		n += countFolders(child)
	}
	return n
}

// uniqueName returns name, or "name N" with the smallest N not in used.
func uniqueName(name string, used map[string]bool) string {
	if !used[name] {
		return name
	}
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s %d", name, i)
		if !used[candidate] {
			return candidate
		}
	}
}
