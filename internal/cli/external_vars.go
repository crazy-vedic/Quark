package cli

import (
	"github.com/spf13/cobra"

	"github.com/crazy-vedic/quark/internal/exec"
)

// AddExternalSourceFlags adds --env-file and --shell-env to cmd.
func AddExternalSourceFlags(cmd *cobra.Command, sources *exec.ExternalSources) {
	cmd.Flags().StringArrayVar(&sources.Files, "env-file", nil,
		"Read variables from this .env file; they override the stored environments. "+
			"Can be repeated, later files win")
	cmd.Flags().BoolVar(&sources.Shell, "shell-env", false,
		"Use shell variables for names that nothing else defines")
}
