package cmd

import (
	"github.com/spf13/cobra"

	"kairo/internal/mcp"
)

var mcpCmd = &cobra.Command{
	Use:    "mcp <socket>",
	Short:  "Connect Claude Code or Codex to the tools of a running request",
	Hidden: true,
	Args:   cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return mcp.Bridge(args[0])
	},
}

func init() {
	rootCmd.AddCommand(mcpCmd)
}
