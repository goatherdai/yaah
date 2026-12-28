package yaah

import (
	"fmt"
	"text/tabwriter"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/spf13/cobra"
)

// trace_list.go implements the "list" subcommand: recent trace sessions with
// the number of facts recorded under each owner.

func newGoatherdTraceListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List recent trace sessions",
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openGoatherdTraceStore()
			if err != nil {
				return err
			}
			defer store.Close(cmd.Context())

			out := cmd.OutOrStdout()
			slice, err := store.ReadOwnerPrefix(
				cmd.Context(),
				kerneltrace.TrustedReadContext,
				"", 99999, kerneltrace.ModeDeclarationsOnly,
			)
			if err != nil {
				return fmt.Errorf("read traces: %w", err)
			}

			owners := make(map[string]bool)
			for owner := range slice.OwnerPaths {
				owners[owner] = true
			}

			if len(owners) == 0 {
				fmt.Fprintln(out, "No trace sessions found.")
				return nil
			}

			sorted := sortedKeys(owners)

			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "SESSION\tFACTS")
			for _, owner := range sorted {
				fmt.Fprintf(w, "%s\t%d\n", owner, len(slice.OwnerPaths[owner]))
			}
			w.Flush()
			return nil
		},
	}
}
