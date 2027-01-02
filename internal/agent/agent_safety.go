package agent

import (
	"encoding/json"
	"time"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/toolcontract"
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

// alwaysDangerous reports whether name requires approval even when it
// is absent from the registry. Shell tools are platform-gated out of the
// registry (bash on Windows, powershell elsewhere), and classifying them
// via registry lookup alone made the approval gate platform-dependent.
// The set is derived from the capability table's DangerPolicyAlways entries.
func alwaysDangerous(name string) bool {
	p, ok := toolcontract.PolicyFor(name)
	return ok && p.Danger == toolcontract.DangerPolicyAlways
}

// dangerousCall reports whether a call would mutate refs, files, or processes,
// using the capability table for the declared danger policy and the registry's
// DangerClassifier when the tool has one. It is the danger vocabulary the
// Authorize gate stages classify with, so the approval layer and the required
// dispatch gate cannot disagree about what is dangerous.
//
// Classification fails closed: a tool the capability table does not declare is
// dangerous, and a policy that claims a classifier the registry's tool lacks is
// dangerous too.
func (l *Loop) dangerousCall(name, args string) bool {
	p, ok := toolcontract.PolicyFor(name)
	if !ok {
		// Fail closed: an undeclared tool gets no benefit of the doubt.
		return true
	}
	if !registryNil(l.Registry) {
		if t := l.Registry.Get(name); t != nil {
			switch p.Danger {
			case toolcontract.DangerPolicyAlways:
				return true
			case toolcontract.DangerPolicyClassifier:
				dc, ok := t.(DangerClassifier)
				if !ok {
					// The table claims a classifier the tool lacks: fail closed.
					return true
				}
				return dc.IsDangerous(args)
			}
			return false
		}
	}
	// Registry miss: the derived alwaysDangerous set still gates the
	// platform-gated shell names, and a declared classifier the registry
	// cannot supply fails closed.
	if alwaysDangerous(name) {
		return true
	}
	return p.Danger == toolcontract.DangerPolicyClassifier
}

// approveTool consults the session's approval surface for a tool call.
// If ApproveFn is set, it delegates to that; without one the call is
// denied.
//
// The loop never touches the terminal: headless drivers (ACP, sandboxed
// sub-agents, and other non-interactive runners) use stdin as a protocol
// stream, so scanning it would swallow live protocol bytes as the y/N
// answer (review: stdin-steal on protocol streams), and a prompt written
// from the engine would corrupt TUI output. An interactive prompt is the
// composition root's job — cmd/yaah installs one — so a handler-less loop
// denies heads-off (yaah-jft9).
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
	// No approval surface is attached, so there is nobody to ask. The loop
	// does not own a terminal: headless drivers use stdin as a protocol
	// stream, and a prompt written from the engine would corrupt TUI
	// output and cannot be tested. Deny, and let the composition root
	// supply an interactive prompt where one is wanted (yaah-jft9). The
	// pipeline already gates wiring on a nil approve, so this denial is
	// the loop's own backstop for direct callers.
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
