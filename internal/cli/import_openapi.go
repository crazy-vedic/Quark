package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/crazy-vedic/quark/internal/openapiimport"
)

// ImportOpenAPIStore is what 'import-openapi' needs from the store.
type ImportOpenAPIStore = openapiimport.Store

// NewImportOpenAPICmd returns the 'quark import-openapi' command.
func NewImportOpenAPICmd(st ImportOpenAPIStore) *cobra.Command {
	var collectionName, onDuplicate string
	cmd := &cobra.Command{
		Use:   "import-openapi <file>",
		Short: "Import an OpenAPI 3.x or Swagger 2.0 document (JSON or YAML) as a collection",
		Long: "Import an OpenAPI 3.x or Swagger 2.0 document as a collection. Each tag becomes a\n" +
			"folder, the first server becomes the baseUrl variable of the default environment,\n" +
			"and path parameters become {{name}} placeholders. JSON request bodies are\n" +
			"generated from examples or schemas. Constructs that cannot be mapped are listed\n" +
			"as warnings.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			action := openapiimport.Action(onDuplicate)
			if !action.Valid() {
				return fmt.Errorf(
					"invalid --on-duplicate %q: must be duplicate, replace, or skip", onDuplicate,
				)
			}
			opts := openapiimport.Options{CollectionName: collectionName, OnDuplicate: action}
			result, err := openapiimport.New(st).Import(cmd.Context(), args[0], opts)
			if err != nil {
				return fmt.Errorf("import-openapi: %w", err)
			}
			printOpenAPIResult(cmd, result)
			return nil
		},
	}
	cmd.Flags().StringVarP(&collectionName, "collection-name", "n", "",
		"Override the collection name (default: the document's info.title)")
	cmd.Flags().StringVar(&onDuplicate, "on-duplicate", "duplicate",
		"Action when a collection of that name exists: duplicate, replace or skip")
	cmd.ValidArgsFunction = func(
		*cobra.Command, []string, string,
	) ([]cobra.Completion, cobra.ShellCompDirective) {
		return nil, cobra.ShellCompDirectiveFilterFileExt
	}
	return cmd
}

func printOpenAPIResult(cmd *cobra.Command, out openapiimport.Result) {
	w := cmd.OutOrStdout()
	if out.Skipped {
		fmt.Fprintf(w, "Skipped %q (%d requests)\n", out.Name, out.Requests)
	} else {
		label := ""
		switch out.Action {
		case openapiimport.ActionDuplicate:
			label = " (duplicated)"
		case openapiimport.ActionReplace:
			label = " (replaced)"
		}
		fmt.Fprintf(w, "Imported %d requests (%d folders) into %q%s\n",
			out.Requests, out.Folders, out.Name, label)
	}
	for _, msg := range out.Warnings {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s\n", msg)
	}
}
