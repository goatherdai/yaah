package yaah

import (
	"encoding/json"
	"fmt"
	"github.com/goatherdai/yaah/internal/textclip"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/tracestore"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(newGoatherdTraceCmd())
}

func newGoatherdTraceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "goatherd-trace",
		Short: "Inspect and manage Goatherd execution traces",
	}

	cmd.AddCommand(newGoatherdTraceListCmd())
	cmd.AddCommand(newGoatherdTraceShowCmd())
	cmd.AddCommand(newGoatherdTraceProfileCmd())
	cmd.AddCommand(newGoatherdTraceRebuildCmd())
	cmd.AddCommand(newGoatherdTraceConflictsCmd())

	return cmd
}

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

type captureRecord struct {
	success          bool
	cancelled        bool
	errMsg           string
	duration         string
	turnStatus       string
	promptTokens     int
	completionTokens int
	output           string
	outputSpill      string
}

func readCapturePayload(fact kerneltrace.VisibleRecord) captureRecord {
	rec, ok := fact.(kerneltrace.Record)
	if !ok {
		return captureRecord{}
	}
	success, _ := rec.Body.Payload["success"].(bool)
	errMsg := ""
	if e, ok2 := rec.Body.Payload["error"].(string); ok2 {
		errMsg = e
	}
	// A cancelled call carries the engine's explanation as its error text,
	// so the status must come from the outcome before the text is read
	// (yaah-77f1.3).
	outcome, hasOutcome := pipeline.CaptureOutcome(rec.Body.Payload)
	duration := ""
	if d, ok2 := rec.Body.Payload["duration"].(string); ok2 {
		duration = d
	}

	cr := captureRecord{
		success:   success,
		cancelled: hasOutcome && outcome == types.ToolOutcomeCancelled,
		errMsg:    errMsg,
		duration:  duration,
	}
	if out, ok2 := rec.Body.Payload["output"].(string); ok2 {
		cr.output = out
	}
	if spill, ok2 := rec.Body.Payload["output_spill"].(string); ok2 {
		cr.outputSpill = spill
	}

	kind := rec.View.KindLabel
	if kind == "turn:completed" {
		cr.turnStatus = "completed"
	} else if kind == "turn:failed" {
		cr.turnStatus = "failed"
	}
	if kind == "turn:completed" || kind == "turn:failed" {
		if pt, ok2 := payloadNumber(rec.Body.Payload["prompt_tokens"]); ok2 {
			cr.promptTokens = int(pt)
		}
		if ct, ok2 := payloadNumber(rec.Body.Payload["completion_tokens"]); ok2 {
			cr.completionTokens = int(ct)
		}
	}

	return cr
}

func formatNum(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

func openGoatherdTraceStore() (*kerneltrace.SQLiteTraceStore, error) {
	cfg, _ := config.Load()
	traceCfg := (config.Defaults{}).TraceStoreConfig()
	if cfg != nil {
		traceCfg = cfg.Agent.Default.TraceStoreConfig()
	}
	// A missing SQLite file means nothing has traced yet; a server backend
	// always exists, so only the file backend gets the existence probe.
	if traceCfg.IsSQLite() {
		if _, err := os.Stat(traceCfg.DSN); os.IsNotExist(err) {
			return nil, fmt.Errorf("no trace store at %s (it is created on first use)", traceCfg.DSN)
		}
	}
	store, err := tracestore.Open(traceCfg)
	if err != nil {
		return nil, fmt.Errorf("open trace store (%s): %w", traceCfg.Describe(), err)
	}
	return store, nil
}

// payloadNumber reads a numeric payload field across the kernel's encodings:
// records stored before the canonical-parity work (kernel v0.5.0) hold
// float64, newer ones hold the canonical string form. Both parse; anything
// else reports absent.
func payloadNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	case json.Number:
		f, err := strconv.ParseFloat(n.String(), 64)
		return f, err == nil
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func truncateString(s string, maxLen int) string {
	return textclip.HeadWithin(s, maxLen, "...")
}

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

func traceValueString(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case json.RawMessage:
		return string(x)
	case string:
		return x
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func traceContextSummary(payload map[string]any) string {
	parts := make([]string, 0, 3)
	if cwd := traceValueString(payload["cwd"]); cwd != "" {
		parts = append(parts, "cwd="+cwd)
	}
	if model := traceValueString(payload["model"]); model != "" {
		parts = append(parts, "model="+model)
	}
	if digest := traceValueString(payload["config_digest"]); digest != "" {
		parts = append(parts, "config="+digest)
	}
	if len(parts) == 0 {
		return "(recorded)"
	}
	return strings.Join(parts, " ")
}

func assistantSummary(payload map[string]any) string {
	content := traceValueString(payload["content"])
	if calls, ok := payload["tool_calls"]; ok && calls != nil {
		names := toolCallNamesFromPayload(calls)
		if content != "" {
			content += " "
		}
		if len(names) > 0 {
			content += "[tool calls: " + strings.Join(names, ", ") + "]"
		}
	}
	if content == "" {
		if reasoning := traceValueString(payload["reasoning_content"]); reasoning != "" {
			content = "(reasoning) " + reasoning
		}
	}
	return truncateString(oneLine(content), 200)
}

func toolCallNamesFromPayload(v any) []string {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var calls []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if json.Unmarshal(raw, &calls) != nil {
		return nil
	}
	names := make([]string, 0, len(calls))
	for _, c := range calls {
		if c.Function.Name != "" {
			names = append(names, c.Function.Name)
		}
	}
	return names
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ")), " ")
}
