package yaah

import (
	"encoding/json"
	"fmt"
	"github.com/goatherdai/yaah/internal/textclip"
	"os"
	"sort"
	"strconv"
	"strings"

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
	defaults := config.Defaults{}
	if cfg != nil {
		defaults = cfg.Agent.Default
	}
	backend, dsn := defaults.TraceStore()
	traceCfg := tracestore.ConfigFrom(backend, dsn)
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
