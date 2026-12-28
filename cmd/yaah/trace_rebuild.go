package yaah

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/spf13/cobra"
)

// trace_rebuild.go implements the "rebuild" subcommand: reconstruct one owner's
// transcript from trace facts alone.

// newGoatherdTraceRebuildCmd reconstructs one owner's conversation from trace
// facts alone. It is the acceptance proof for yaah-o86: a crash between a turn
// and state.db's debounced write no longer loses the transcript.
func newGoatherdTraceRebuildCmd() *cobra.Command {
	var outPath string
	cmd := &cobra.Command{
		Use:   "rebuild [session-id]",
		Short: "Reconstruct a session transcript from trace facts",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openGoatherdTraceStore()
			if err != nil {
				return err
			}
			defer store.Close(cmd.Context())

			var sessionID string
			if len(args) > 0 {
				sessionID = args[0]
			} else {
				slice, err := store.ReadOwnerPrefix(cmd.Context(), kerneltrace.TrustedReadContext, "", 99999, kerneltrace.ModeDeclarationsOnly)
				if err != nil {
					return fmt.Errorf("read traces: %w", err)
				}
				if len(slice.OwnerPaths) == 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "No trace sessions found.")
					return nil
				}
				owners := make([]string, 0, len(slice.OwnerPaths))
				for owner := range slice.OwnerPaths {
					owners = append(owners, owner)
				}
				sort.Sort(sort.Reverse(sort.StringSlice(owners)))
				sessionID = owners[0]
			}

			transcript, err := pipeline.RebuildTranscript(cmd.Context(), store, sessionID)
			if err != nil {
				return err
			}
			raw, err := json.MarshalIndent(transcript, "", "  ")
			if err != nil {
				return err
			}
			raw = append(raw, '\n')
			if outPath != "" {
				if err := os.WriteFile(outPath, raw, 0o600); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "wrote %s (%d messages)\n", outPath, len(transcript.Messages))
				return nil
			}
			_, err = cmd.OutOrStdout().Write(raw)
			return err
		},
	}
	cmd.Flags().StringVar(&outPath, "out", "", "write the transcript JSON to this file instead of stdout")
	return cmd
}
