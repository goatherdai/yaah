package yaah

import (
	"fmt"
	"sort"
	"text/tabwriter"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/spf13/cobra"
)

// trace_show.go implements the "show" subcommand: the tool calls and assistant
// messages recorded in one trace session, with each call's paired outcome.

func newGoatherdTraceShowCmd() *cobra.Command {
	var latest bool

	cmd := &cobra.Command{
		Use:   "show [session-id]",
		Short: "Show tool calls in a trace session",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openGoatherdTraceStore()
			if err != nil {
				return err
			}
			defer store.Close(cmd.Context())

			out := cmd.OutOrStdout()
			var sessionID string
			if latest || len(args) == 0 {
				slice, err := store.ReadOwnerPrefix(
					cmd.Context(),
					kerneltrace.TrustedReadContext,
					"", 99999, kerneltrace.ModeDeclarationsOnly,
				)
				if err != nil {
					return fmt.Errorf("read traces: %w", err)
				}
				if len(slice.OwnerPaths) == 0 {
					fmt.Fprintln(out, "No trace sessions found.")
					return nil
				}
				ownerIDs := make([]string, 0, len(slice.OwnerPaths))
				for k := range slice.OwnerPaths {
					ownerIDs = append(ownerIDs, k)
				}
				sort.Sort(sort.Reverse(sort.StringSlice(ownerIDs)))
				sessionID = ownerIDs[0]
			} else {
				sessionID = args[0]
			}

			slice, err := store.ReadOwnerPrefix(
				cmd.Context(),
				kerneltrace.TrustedReadContext,
				sessionID, 99999, kerneltrace.ModeBoth,
			)
			if err != nil {
				return fmt.Errorf("read session: %w", err)
			}

			if len(slice.FactIDs()) == 0 {
				fmt.Fprintf(out, "No tool calls found in session %s.\n", sessionID)
				return nil
			}

			captureByParent := make(map[string]captureRecord)
			var sessionContext map[string]any
			for _, factID := range slice.FactIDs() {
				fact := slice.FactsByID[factID]
				rec, ok := fact.(kerneltrace.Record)
				if !ok {
					continue
				}
				if rec.Envelope.Mode == kerneltrace.Capture && rec.View.KindLabel == "session:context" && sessionContext == nil {
					sessionContext = rec.Body.Payload
				}
				if rec.Envelope.Mode != kerneltrace.Capture {
					continue
				}
				if len(rec.Envelope.CausedByIDs) > 0 {
					captureByParent[rec.Envelope.CausedByIDs[0]] = readCapturePayload(fact)
				}
			}

			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintf(w, "Session: %s\n", sessionID)
			if sessionContext != nil {
				fmt.Fprintf(w, "Context: %s\n", traceContextSummary(sessionContext))
			}
			fmt.Fprintln(w)
			fmt.Fprintln(w, "#\tTOOL\tARGS\tSTATUS")

			num := 0
			for _, factID := range slice.FactIDs() {
				fact := slice.FactsByID[factID]
				rec, ok := fact.(kerneltrace.Record)
				if !ok {
					continue
				}
				if rec.Envelope.Mode == kerneltrace.Capture && rec.View.KindLabel == "assistant:message" {
					fmt.Fprintf(w, "   assistant: %s\n", assistantSummary(rec.Body.Payload))
					continue
				}
				if rec.Envelope.Mode != kerneltrace.Declaration || rec.View.KindLabel == "turn:created" {
					continue
				}

				num++
				tool := rec.View.KindLabel
				argsJSON := ""
				if args, ok2 := rec.Body.Payload["args"]; ok2 {
					argsJSON = truncateString(traceValueString(args), 60)
				}

				// A declaration with no capture has no result: the call is in
				// flight, it died before returning, it was cancelled before its
				// capture, or its capture append failed. "no-result" says
				// exactly that and claims nothing about success (yaah-4nsi).
				status := "no-result"
				cap, paired := captureByParent[factID]
				switch {
				case !paired:
				case cap.cancelled:
					status = "cancelled"
				case cap.errMsg != "":
					status = "error"
				case cap.success:
					status = "ok"
				}
				fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", num, tool, argsJSON, status)
				if cap.output != "" {
					fmt.Fprintf(w, "   output: %s\n", truncateString(oneLine(cap.output), 200))
				}
				if cap.outputSpill != "" {
					fmt.Fprintf(w, "   spill: %s\n", cap.outputSpill)
				}
			}
			w.Flush()
			return nil
		},
	}

	cmd.Flags().BoolVar(&latest, "latest", false, "Show the most recent session")

	return cmd
}
