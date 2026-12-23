package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/crazy-vedic/quark/internal/bruno"
	"github.com/crazy-vedic/quark/internal/fileformat"
)

// NewImportBrunoCmd returns the 'quark import-bruno' command.
func NewImportBrunoCmd(st fileformat.ApplyStore, logger *DebugLogger) *cobra.Command {
	imp := &treeImport{st: st, logger: logger}
	cmd := &cobra.Command{
		Use:   "import-bruno <directory>",
		Short: "Import a Bruno collection directory (.bru files)",
		Long: "Import a Bruno collection: the directory that holds bruno.json. Folders,\n" +
			"environments, and collection and folder auth, headers and variables are kept.\n" +
			"Scripts, tests and other parts that cannot be mapped are listed as warnings.\n" +
			"Nothing outside the directory is read.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := imp.checkFlags(cmd); err != nil {
				return err
			}
			res, err := bruno.Read(args[0])
			if err != nil {
				return fmt.Errorf("import-bruno: %w", err)
			}
			if err := imp.save(cmd, []*fileformat.Collection{res.Collection}); err != nil {
				return fmt.Errorf("import-bruno: %w", err)
			}
			printWarnings(cmd, res.Warnings)
			return nil
		},
	}
	imp.addFlags(cmd)
	cmd.ValidArgsFunction = func(
		*cobra.Command, []string, string,
	) ([]cobra.Completion, cobra.ShellCompDirective) {
		return nil, cobra.ShellCompDirectiveFilterDirs
	}
	return cmd
}
