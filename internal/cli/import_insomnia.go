package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/crazy-vedic/quark/internal/fileformat"
	"github.com/crazy-vedic/quark/internal/insomnia"
)

// NewImportInsomniaCmd returns the 'quark import-insomnia' command.
func NewImportInsomniaCmd(st fileformat.ApplyStore, logger *DebugLogger) *cobra.Command {
	imp := &treeImport{st: st, logger: logger}
	cmd := &cobra.Command{
		Use:   "import-insomnia <file>",
		Short: "Import an Insomnia export file (version 4 or 5)",
		Long: "Import an Insomnia export: version 4 (JSON or YAML) or version 5 (YAML).\n" +
			"Each workspace becomes a collection. Folders, environments, and collection and\n" +
			"folder auth and headers are kept. Scripts, tests, cookies and other parts that\n" +
			"cannot be mapped are listed as warnings.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := imp.checkFlags(cmd); err != nil {
				return err
			}
			res, err := insomnia.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("import-insomnia: %w", err)
			}
			if err := imp.save(cmd, res.Collections); err != nil {
				return fmt.Errorf("import-insomnia: %w", err)
			}
			printWarnings(cmd, res.Warnings)
			return nil
		},
	}
	imp.addFlags(cmd)
	cmd.ValidArgsFunction = func(
		*cobra.Command, []string, string,
	) ([]cobra.Completion, cobra.ShellCompDirective) {
		return []cobra.Completion{"json", "yaml", "yml"}, cobra.ShellCompDirectiveFilterFileExt
	}
	return cmd
}
