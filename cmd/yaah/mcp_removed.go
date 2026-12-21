package yaah

import (
	"fmt"

	"github.com/spf13/cobra"
)

// newRemovedMCPServeCmd returns a hidden migration stub, not a server. Flag
// parsing is disabled so every legacy serve invocation reaches the same error
// instead of failing earlier on a removed --listen/--http/--token flag.
func newRemovedMCPServeCmd(commandPath string) *cobra.Command {
	return &cobra.Command{
		Use:                "serve",
		Hidden:             true,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return removedMCPServeError(commandPath)
		},
	}
}

var (
	removedServeCmd    = newRemovedMCPServeCmd("yaah serve")
	removedMCPServeCmd = newRemovedMCPServeCmd("yaah mcp serve")
)

func init() {
	rootCmd.AddCommand(removedServeCmd)
	mcpCmd.AddCommand(removedMCPServeCmd)
}

// removedMCPServeError keeps old service invocations from falling through to
// another command (notably the root one-shot prompt) while giving the caller
// the ACP replacement.
func removedMCPServeError(command string) error {
	return fmt.Errorf("%s was removed; MCP serving is no longer supported; use `yaah acp serve` instead", command)
}
