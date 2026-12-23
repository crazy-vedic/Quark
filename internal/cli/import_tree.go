package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/crazy-vedic/quark/internal/fileformat"
	"github.com/crazy-vedic/quark/internal/postmanimport"
)

// treeImport is the shared part of the commands that read another app's
// files into a collection tree: the flags, the duplicate handling and the
// report. It behaves like import-postman.
type treeImport struct {
	st             fileformat.ApplyStore
	logger         *DebugLogger
	collectionName string
	onDuplicate    string
	resolve        postmanimport.Resolver
	allAction      postmanimport.Action
}

func (t *treeImport) addFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&t.collectionName, "collection-name", "n", "",
		"Override the imported collection name")
	cmd.Flags().StringVar(&t.onDuplicate, "on-duplicate", string(fileformat.ActionDuplicate),
		"Action when collection name already exists: replace, duplicate, merge, skip")
}

// checkFlags validates the flags before any file is read.
func (t *treeImport) checkFlags(cmd *cobra.Command) error {
	if _, err := fileformat.ParseDuplicateAction(t.onDuplicate); err != nil {
		return err
	}
	// As for import-postman, a terminal is asked about each conflict unless
	// the flag says what to do.
	if !cmd.Flags().Changed("on-duplicate") && isTerminal(cmd.InOrStdin()) {
		t.resolve = promptDuplicateResolver(cmd, t.logger)
	}
	return nil
}

// save writes each tree in its own transaction and prints the outcome.
func (t *treeImport) save(cmd *cobra.Command, trees []*fileformat.Collection) error {
	if t.collectionName != "" {
		if len(trees) > 1 {
			return fmt.Errorf("--collection-name needs a single collection; the file holds %d",
				len(trees))
		}
		trees[0].Name = t.collectionName
	}
	for _, tree := range trees {
		action, err := t.action(cmd.Context(), tree)
		if err != nil {
			return err
		}
		res, err := fileformat.Apply(cmd.Context(), t.st, tree, action)
		if err != nil {
			return fmt.Errorf("save %q: %w", tree.Name, err)
		}
		printDirImportResult(cmd, res)
	}
	return nil
}

func (t *treeImport) action(
	ctx context.Context,
	tree *fileformat.Collection,
) (fileformat.DuplicateAction, error) {
	if t.resolve == nil {
		return fileformat.ParseDuplicateAction(t.onDuplicate)
	}
	if t.allAction != "" {
		return fileformat.ParseDuplicateAction(string(t.allAction))
	}
	all, err := t.st.ListCollections(ctx)
	if err != nil {
		return "", fmt.Errorf("list collections: %w", err)
	}
	for _, col := range all {
		if col.ParentID != "" || col.Name != tree.Name {
			continue
		}
		existing, err := t.st.ListRequests(ctx, col.ID)
		if err != nil {
			return "", fmt.Errorf("list requests of %q: %w", col.Name, err)
		}
		action, all, err := t.resolve(ctx, postmanimport.Conflict{
			Name: col.Name, ExistingID: col.ID,
			ExistingRequests: existing, IncomingRequests: tree.Requests,
		})
		if err != nil {
			return "", err
		}
		if all {
			t.allAction = action
		}
		return fileformat.ParseDuplicateAction(string(action))
	}
	return fileformat.ActionDuplicate, nil
}

// printWarnings lists what an import could not map.
func printWarnings(cmd *cobra.Command, warnings []string) {
	for _, msg := range warnings {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s\n", msg)
	}
}
