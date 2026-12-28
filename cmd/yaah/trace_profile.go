package yaah

import (
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/spf13/cobra"
)

// trace_profile.go implements the "profile" subcommand: per-turn and per-tool
// execution timings, token counts, and success rates for one trace session.

func newGoatherdTraceProfileCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "profile [session-id]",
		Short: "Show execution profile for a trace session",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openGoatherdTraceStore()
			if err != nil {
				return err
			}
			defer store.Close(cmd.Context())

			out := cmd.OutOrStdout()
			var sessionID string
			if len(args) == 0 {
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
				fmt.Fprintf(out, "No facts found in session %s.\n", sessionID)
				return nil
			}

			captureByParent := make(map[string]captureRecord)
			for _, factID := range slice.FactIDs() {
				fact := slice.FactsByID[factID]
				if fact.GetEnvelope().Mode != kerneltrace.Capture {
					continue
				}
				causedBy := fact.GetEnvelope().CausedByIDs
				if len(causedBy) == 0 {
					continue
				}
				parentID := causedBy[0]
				captureByParent[parentID] = readCapturePayload(fact)
			}

			type toolRecord struct {
				name        string
				args        string
				duration    string
				paired      bool
				cancelled   bool
				success     bool
				errMsg      string
				output      string
				outputSpill string
			}
			type turnRecord struct {
				number           int
				status           string
				tools            []toolRecord
				assistant        []string
				promptTokens     int
				completionTokens int
			}

			var turns []turnRecord
			var current *turnRecord

			for _, factID := range slice.FactIDs() {
				fact := slice.FactsByID[factID]
				rec, isRecord := fact.(kerneltrace.Record)
				kind := fact.GetView().KindLabel
				if fact.GetEnvelope().Mode == kerneltrace.Capture && kind == "assistant:message" && current != nil {
					if isRecord {
						current.assistant = append(current.assistant, assistantSummary(rec.Body.Payload))
					}
					continue
				}
				if fact.GetEnvelope().Mode != kerneltrace.Declaration {
					continue
				}

				if kind == "turn:created" {
					cap := captureByParent[factID]
					turn := turnRecord{
						status:           cap.turnStatus,
						promptTokens:     cap.promptTokens,
						completionTokens: cap.completionTokens,
					}
					if rec, ok := fact.(kerneltrace.Record); ok {
						if n, ok2 := payloadNumber(rec.Body.Payload["turn"]); ok2 {
							turn.number = int(n)
						}
					}
					turns = append(turns, turn)
					current = &turns[len(turns)-1]
					continue
				}

				if current == nil {
					continue
				}

				cap, paired := captureByParent[factID]
				tool := toolRecord{
					name:        kind,
					paired:      paired,
					cancelled:   cap.cancelled,
					success:     cap.success,
					errMsg:      cap.errMsg,
					duration:    cap.duration,
					output:      cap.output,
					outputSpill: cap.outputSpill,
				}
				if isRecord {
					if args, ok2 := rec.Body.Payload["args"]; ok2 {
						tool.args = truncateString(traceValueString(args), 50)
					}
				}
				current.tools = append(current.tools, tool)
			}

			if len(turns) == 0 {
				fmt.Fprintln(out, "No turns found.")
				return nil
			}

			var totalTools, totalNoResult, totalCancelled int
			var verdictCalls, verdictSuccess int
			var totalPrompt, totalCompletion int
			// The per-tool table counts EVERY call, so its CALLS column sums to
			// the header's tool total. No-result and cancelled calls return no
			// verdict, so they are columns of their own and leave the SUCCESS
			// denominator — which is paired calls that were not cancelled
			// (yaah-4nsi, yaah-77f1.3).
			toolStats := make(map[string]struct {
				count     int
				noResult  int
				cancelled int
				success   int
				durSum    time.Duration
				durN      int
			})

			for _, t := range turns {
				for _, tool := range t.tools {
					totalTools++
					ts := toolStats[tool.name]
					ts.count++
					switch {
					case !tool.paired:
						// No observation was recorded, so there is no verdict: a
						// no-result call leaves the rate's denominator so the
						// percentage and the rows below agree (yaah-4nsi).
						totalNoResult++
						ts.noResult++
					case tool.cancelled:
						// A cancelled call never ran, so it has no verdict either —
						// but it DID return, so it is counted apart from the
						// calls that never came back (yaah-77f1.3).
						totalCancelled++
						ts.cancelled++
					default:
						verdictCalls++
						if tool.success {
							verdictSuccess++
							ts.success++
						}
						if d, dErr := time.ParseDuration(tool.duration); dErr == nil {
							ts.durSum += d
							ts.durN++
						}
					}
					toolStats[tool.name] = ts
				}
				totalPrompt += t.promptTokens
				totalCompletion += t.completionTokens
			}

			w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)

			fmt.Fprintf(w, "Session:\t%s\n", sessionID)
			// One Tools row, with the caveat folded into it: a second row
			// labelled "Tools:" repeating the same total read as two different
			// numbers that happened to agree (yaah-4nsi review).
			toolsCell := fmt.Sprintf("%d", totalTools)
			var notes []string
			if totalNoResult > 0 {
				notes = append(notes, fmt.Sprintf("%d returned no result", totalNoResult))
			}
			if totalCancelled > 0 {
				notes = append(notes, fmt.Sprintf("%d cancelled", totalCancelled))
			}
			if len(notes) > 0 {
				toolsCell = fmt.Sprintf("%d (%s)", totalTools, strings.Join(notes, ", "))
			}
			fmt.Fprintf(w, "Turns:\t%d\tTools:\t%s\n", len(turns), toolsCell)
			fmt.Fprintf(w, "Tokens:\t%s prompt\t%s completion\n",
				formatNum(totalPrompt), formatNum(totalCompletion))
			if verdictCalls > 0 {
				rate := float64(verdictSuccess) / float64(verdictCalls) * 100
				fmt.Fprintf(w, "Success:\t%d/%d (%.0f%%)\n", verdictSuccess, verdictCalls, rate)
			}

			fmt.Fprintln(w)

			for _, t := range turns {
				tag := t.status
				if tag == "" {
					tag = "continued"
				}
				fmt.Fprintf(w, "T%d\t%s", t.number+1, tag)
				if t.promptTokens > 0 {
					fmt.Fprintf(w, "\t%s + %s tokens",
						formatNum(t.promptTokens), formatNum(t.completionTokens))
				}
				fmt.Fprintln(w)

				for _, tool := range t.tools {
					status := "ok"
					switch {
					case !tool.paired:
						status = "no-result"
					case tool.cancelled:
						// A cancelled call never ran: its error text is the engine's
						// explanation, not a failure, so the status comes from the
						// outcome before the text is read (yaah-77f1.3).
						status = "cancelled"
					case tool.errMsg != "":
						status = "error: " + tool.errMsg
					}
					dur := tool.duration
					if dur != "" {
						dur = " " + dur
					}
					fmt.Fprintf(w, "  %s\t%s%s\t%s\n", tool.name, tool.args, dur, status)
					if tool.output != "" {
						fmt.Fprintf(w, "    out\t%s\n", truncateString(oneLine(tool.output), 120))
					}
					if tool.outputSpill != "" {
						fmt.Fprintf(w, "    spill\t%s\n", tool.outputSpill)
					}
				}
				for _, assistant := range t.assistant {
					fmt.Fprintf(w, "  assistant\t%s\n", assistant)
				}
			}

			if len(toolStats) > 0 {
				fmt.Fprintln(w)
				fmt.Fprintln(w, "TOOL\tCALLS\tNO RESULT\tCANCELLED\tSUCCESS\tAVG DUR")
				names := make([]string, 0, len(toolStats))
				for n := range toolStats {
					names = append(names, n)
				}
				sort.Strings(names)
				for _, n := range names {
					ts := toolStats[n]
					rate := ""
					if verdicts := ts.count - ts.noResult - ts.cancelled; verdicts > 0 {
						rate = fmt.Sprintf("%.0f%%", float64(ts.success)/float64(verdicts)*100)
					}
					avgDur := ""
					if ts.durN > 0 {
						avgDur = (ts.durSum / time.Duration(ts.durN)).String()
					}
					fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%s\t%s\n", n, ts.count, ts.noResult, ts.cancelled, rate, avgDur)
				}
			}

			w.Flush()
			return nil
		},
	}
}
