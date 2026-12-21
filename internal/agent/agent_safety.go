package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/types"
)

// toolExecResult holds the outcome of a single tool execution.
type toolExecResult struct {
	idx     int
	callID  string
	name    string
	args    string
	content string
	dur     time.Duration
	err     error
	meta    map[string]any
	// outcome is the status the persisted result row carries. It is set by
	// the dispatch, because only the dispatch knows WHY a call produced no
	// result — a tool that failed, or a call the run cancelled before it
	// started (yaah-77f1). The zero value is types.ToolOutcomeUnknown, which
	// executeAndCollect never persists: it derives the status from err
	// instead.
	outcome types.ToolOutcome

	// truncated is the loop cap's own verdict on content: true when
	// truncateToolResultFlag cut it. Like outcome, only the dispatch knows, so
	// it travels with the result rather than being re-derived downstream by
	// matching the notice text (yaah-icem).
	truncated bool

	// decl is the call's trace declaration token, written when the call
	// STARTED (see toolDispatch.declareTrace). PostTool parents the capture to
	// it instead of writing a second declaration. Nil for a call that never
	// started and for every call in an untraced run (yaah-4nsi).
	decl *pipeline.ToolDecl
}

// parseTaskArgs extracts a display-friendly role and prompt (and whether
// the call requested background dispatch) from a task tool's JSON
// arguments. Returns ("default", "", false) when the JSON is unparseable.
func parseTaskArgs(args string) (role, prompt string, background bool) {
	var p struct {
		Description string `json:"description"`
		Prompt      string `json:"prompt"`
		Role        string `json:"role"`
		Background  bool   `json:"background"`
	}
	if err := json.Unmarshal([]byte(args), &p); err != nil {
		return "default", "", false
	}
	role = p.Role
	if role == "" {
		role = "default"
	}
	return role, abbreviateArgs(p.Description, 60), p.Background
}

// abbreviateArgs truncates JSON args to maxLen characters with ellipsis.
// Handles multi-byte UTF-8 by counting runes, not bytes.
func abbreviateArgs(args string, maxLen int) string {
	runes := []rune(args)
	if len(runes) <= maxLen {
		return args
	}
	return string(runes[:maxLen-3]) + "..."
}

// alwaysDangerous lists tool names that require approval even when they
// are absent from the registry. Shell tools are platform-gated out of the
// registry (bash on Windows, powershell elsewhere), and classifying them
// via registry lookup alone made the approval gate platform-dependent.
// Unknown names stay ungated here; MCP-tool policy is handled separately.
var alwaysDangerous = map[string]bool{
	"bash":       true,
	"powershell": true,
}

// dangerousCall reports whether a call would mutate refs, files, or processes,
// using the registry's DangerClassifier when the tool has one and the
// alwaysDangerous table for shell names no platform registry carries. It is
// the danger vocabulary the Authorize gate stages classify with, so the
// approval layer and the required dispatch gate cannot disagree about
// what is dangerous.
func (l *Loop) dangerousCall(name, args string) bool {
	if !registryNil(l.Registry) {
		if t := l.Registry.Get(name); t != nil {
			dc, ok := t.(DangerClassifier)
			return ok && dc.IsDangerous(args)
		}
	}
	return alwaysDangerous[name]
}

// approveTool prompts the user on stderr/stdin to approve a tool call.
// Returns true if the user approves. If ApproveFn is set, it delegates
// to that instead.
//
// Without ApproveFn the fallback reads os.Stdin — but only when stdin
// is an interactive character device. Headless drivers (ACP, sandboxed
// sub-agents, and other non-interactive runners) use stdin as a protocol
// stream or a closed pipe; scanning it would swallow live protocol bytes as the
// y/N answer (review: stdin-steal on protocol streams). Heads-off
// approval is therefore denied.
func (l *Loop) approveTool(name, args string) bool {
	return l.approveToolText(name, abbreviateArgs(args, 120))
}

// approveToolExact is the human-only command-consent path. It never abbreviates
// the payload: the caller may add display-only stored state for restart, while
// the execution grant remains bound to the original raw call.
func (l *Loop) approveToolExact(name, args string) bool {
	return l.approveToolText(name, args)
}

func (l *Loop) approveToolText(name, displayArgs string) bool {
	if l.ApproveFn != nil {
		return l.ApproveFn(name, displayArgs)
	}
	if fi, err := os.Stdin.Stat(); err != nil || (fi.Mode()&os.ModeCharDevice) == 0 {
		fmt.Fprintf(os.Stderr, "\n  ⚠ Denying %s(%s): approval required but stdin is not interactive\n", name, displayArgs)
		return false
	}
	fmt.Fprintf(os.Stderr, "\n  ⚠ Approve %s(%s)? [y/N]: ", name, displayArgs)
	os.Stderr.Sync()

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 1024), 1024)
	if scanner.Scan() {
		input := strings.ToLower(strings.TrimSpace(scanner.Text()))
		return input == "y" || input == "yes"
	}
	return false
}

// inheritedCeiling is the ruleset slice a dispatch of this loop hands to
// its sub-agents (parity W5.7): the effective ruleset filtered to deny
// rules on mutating file tools. Computed per dispatch — not captured at
// wiring — so a persona switch that rewrote the ruleset governs the next
// dispatch. Sub-agent loops satisfy the same contract from their own
// Config when they dispatch (multi-hop): their inherited ceiling is
// already deny+mutating-only, so re-filtering a merged set is a no-op
// that composes.
func (l *Loop) inheritedCeiling() permissions.Rules {
	return permissions.InheritedCeiling(l.Config.Permissions)
}
