package tools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// revertableParamDescription is the "revertable" parameter's schema text. One
// const, two consumers: both schema builders embed it verbatim, so the two
// cannot drift (review L-r5). internal/prompts/tools/delegate.md carries the
// human-facing restatement.
const revertableParamDescription = "Optional per-dispatch override of the session's supervision posture, i.e. of whether THIS dispatch's work must be revertable. Under supervision a dispatch that WOULD run on the shared workspace, and whose role can change it, is upgraded to the isolated report lane so its work can be reverted by construction (role routing already isolates a mutating dispatch, so in practice the upgrade covers a non-standard lane source), and a dispatch that owns an isolated workspace and whose pre-run snapshot cannot be captured fails instead of running unrevertable. A read-only role keeps the shared lane, and a dispatch whose scope has no workspace of its own starts with Reversible false: there is nothing for a revert to restore. Omitted follows the session's posture; false opts this dispatch out and keeps the lane the role's routing chose; true opts it in and requires the session itself to be supervised. supervisor.require_reversible is the operator's demand and it outranks the opt-out: it refuses any dispatch that would run unrevertable. This is not an isolation switch — the lane decides where a dispatch runs, and the knob only overrides the posture that makes its work revertable."

// baseRefParamDescription is the "base_ref" parameter's schema text. One const,
// two consumers: both schema builders embed it verbatim, so the two cannot
// drift — the same reason revertableParamDescription exists. The builders were
// byte-for-byte duplicates of every property, and adding a parameter to only
// one produced an environment-dependent divergence (the inline literal serves a
// tool with no role names, i.e. an unconfigured surface) that nothing covered.
// internal/prompts/tools/delegate.md carries the human-facing restatement.
const baseRefParamDescription = "Optional ref (branch, tag or commit) to seed this dispatch's world from, resolved in the PARENT repository before the worktree exists, instead of the parent's workspace at dispatch time. The dispatch starts at that commit and its delta is measured against it. An alternative basis source to seed_from, never a modifier of it: passing both is refused. Worktree lane only (proposal or report). A base_ref proposal settles with apply whenever the ref names a commit other than the parent's HEAD, because select fails closed against a basis that is not the parent's HEAD (a base_ref naming HEAD stays selectable, but only while the parent's working tree still matches that commit: a ref carries no uncommitted state, so a pending edit makes select fail closed there too); apply lands when the parent's current content on the proposal's own paths still matches that basis (a content comparison, not a commit-time one), so a basis behind HEAD, or divergence that predates the dispatch, can be refused as a path overlap — correctly. A ref that is not already present locally cannot be used — a dispatch cannot fetch."

// continueFromParamDescription is the "continue_from" parameter's schema text.
// One const, two consumers: both schema builders embed it verbatim, so the two
// cannot drift — the same reason revertableParamDescription exists. The
// human-facing restatement lives in internal/prompts/tools/delegate.md.
const continueFromParamDescription = "Optional durable transcript id (the transcript_id a timed-out report dispatch returned) to re-run this dispatch's conversation from. Report-output roles only, and only for a dispatch that stopped early with a retained transcript. Conversation-only: the workspace is a fresh worktree at YOUR current tree, not the stopped attempt's worktree, so any edits it made are gone. Mutually exclusive with seed_from and base_ref. Each transcript can be continued once per session; a transcript that was too large to retain (transcript_omitted) cannot be continued at all."

// timeoutParamDescription is the "timeout_seconds" parameter's schema text,
// derived from maxDispatchTimeoutSeconds so the number in the prose cannot
// drift from the enforced ceiling — the same one-source reason
// revertableParamDescription exists.
var timeoutParamDescription = fmt.Sprintf("Optional wall-clock cap in seconds for the whole dispatch. 0 or omitted uses the role's configured timeout; values above %d are clamped.", maxDispatchTimeoutSeconds)

func (t *DelegateTool) Schema() json.RawMessage {
	known := t.roleNames()
	if len(known) > 0 {
		return BuildDelegateSchemaFiltered(known, t.RoleDescriptions, t.Delegatable)
	}
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"description": {"type": "string", "description": "3-5 word description of the subtask"},
			"prompt": {"type": "string", "description": "The task for the sub-agent to perform autonomously"},
			"role": {"type": "string", "description": "Sub-agent role selecting its tool set and limits. Required. Use list_subagents to see available roles."},
			"max_iterations": {"type": "integer", "minimum": 1, "maximum": 100, "description": "Optional iteration cap. Prefer omitting — roles carry tuned budgets, and the value cannot go below the role's min_iterations."},
			"timeout_seconds": {"type": "integer", "minimum": 0, "maximum": ` + fmt.Sprintf("%d", maxDispatchTimeoutSeconds) + `, "description": "` + timeoutParamDescription + `"},
			"max_turns": {"type": "integer", "minimum": 1, "maximum": 50, "description": "Optional soft cap on tool-using turns. Prefer omitting — the role knows its own budget, and the value cannot go below the role's min_turns."},
			"json_mode": {"type": "boolean", "description": "Request structured JSON output from the sub-agent."},
			"output_limit": {"type": "integer", "minimum": 1024, "description": "Optional byte cap on the sub-agent's final report."},
			"background": {"type": "boolean", "description": "When true, dispatch the sub-agent asynchronously and return immediately. Results arrive in a follow-up message. Returns a job_id you can use with subagent_jobs to check status, cancel, or wait."},
			"seed_from": {"type": "string", "description": "Optional retained proposal id whose sealed workspace seeds this dispatch (retained-result threading); the source proposal stays open. Proposal-lane only."},
			"seed_mode": {"type": "string", "enum": ["workspace", "conversation"], "description": "seed_from only: workspace (default) seeds the sealed worktree state; conversation also seeds the captured messages and is same-role only."},
			"base_ref": {"type": "string", "description": "` + baseRefParamDescription + `"},
			"continue_from": {"type": "string", "description": "` + continueFromParamDescription + `"},
			"provider": {"type": "string", "description": "Optional provider override for this dispatch (must be a configured provider name). Prefer omitting — the role file or config decides. Omitted falls back to the role's resolution chain."},
			"model": {"type": "string", "description": "Optional model override for this dispatch. Omitted falls back to the role's resolution chain (call > config role entry > role file > parent session model > config default)."},
			"revertable": {"type": "boolean", "description": "` + revertableParamDescription + `"},
			"work_unit": {"type": "string", "description": "Optional work-unit id (wu:<name>) whose isolated root worktree this dispatch is based on and settles into. Omit to use the session default. Unknown ids are refused."}
		},
		"additionalProperties": false,
		"required": ["description", "prompt", "role"]
	}`)
}

// roleNames returns the known role names for validation and schema
// generation: the cached startup snapshot layered with the live resolver
// (if any) so role create/delete via the role tool takes immediate effect.
// Primary-only roles are filtered out (yaah-21uk.4): the result feeds
// both the schema enum and execution-time role validation, and the
// orchestrator can dispatch neither itself nor another primary persona.
func (t *DelegateTool) roleNames() []string {
	// Build the set of known roles: start with the cached snapshot,
	// then layer on the live resolver so role create/delete takes
	// immediate effect.
	known := make(map[string]bool)
	for _, n := range t.RoleNames {
		known[n] = true
	}
	if t.RoleResolver != nil {
		for _, n := range t.RoleResolver() {
			known[n] = true
		}
	}
	names := make([]string, 0, len(known))
	for n := range known {
		names = append(names, n)
	}
	slices.Sort(names)
	return filterDelegatable(names, t.Delegatable)
}

// filterDelegatable keeps name order and applies the injected vocabulary
// filter. A nil filter admits every name, which is the behavior of tools
// built without a composition root (tests, hand-built registries).
func filterDelegatable(names []string, delegatable func(string) bool) []string {
	if delegatable == nil {
		return names
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if delegatable(name) {
			out = append(out, name)
		}
	}
	return out
}

// BuildDelegateSchema returns a JSON Schema for the delegate tool whose role
// enum is populated from the given list of role names, so user-defined
// roles discovered at runtime are visible to the model. Use
// BuildDelegateSchemaFiltered to exclude primary-only personas.
func BuildDelegateSchema(roleNames []string, roleDescriptions map[string]string) json.RawMessage {
	return BuildDelegateSchemaFiltered(roleNames, roleDescriptions, nil)
}

// BuildDelegateSchemaFiltered is BuildDelegateSchema with an injected
// delegatable-role filter, supplied by the composition root.
func BuildDelegateSchemaFiltered(roleNames []string, roleDescriptions map[string]string, delegatable func(string) bool) json.RawMessage {
	// Filter here too, not just roleNames: this function is exported, so a
	// primary-only name passed directly must not leak into the enum or the
	// rendered description list.
	roles := filterDelegatable(roleNames, delegatable)

	roleDesc := "Sub-agent role selecting its tool set and limits."
	if len(roleDescriptions) > 0 {
		var b strings.Builder
		b.WriteString("Sub-agent role. Available:\n")
		for _, name := range roles {
			if d, ok := roleDescriptions[name]; ok && d != "" {
				fmt.Fprintf(&b, "- %s: %s\n", name, d)
			} else {
				fmt.Fprintf(&b, "- %s\n", name)
			}
		}
		b.WriteString("Required — use list_subagents for full details.")
		roleDesc = strings.TrimSpace(b.String())
	}

	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"description": map[string]any{
				"type":        "string",
				"description": "3-5 word description of the subtask",
			},
			"prompt": map[string]any{
				"type":        "string",
				"description": "The task for the sub-agent to perform autonomously",
			},
			"role": map[string]any{
				"type":        "string",
				"enum":        roles,
				"description": roleDesc,
			},
			"max_iterations": map[string]any{
				"type":        "integer",
				"minimum":     1,
				"maximum":     100,
				"description": "Optional iteration cap. Prefer omitting — roles carry tuned budgets, and the value cannot go below the role's min_iterations.",
			},
			"timeout_seconds": map[string]any{
				"type":        "integer",
				"minimum":     0,
				"maximum":     maxDispatchTimeoutSeconds,
				"description": timeoutParamDescription,
			},
			"max_turns": map[string]any{
				"type":        "integer",
				"minimum":     1,
				"maximum":     50,
				"description": "Optional soft cap on tool-using turns. Prefer omitting — the role knows its own budget, and the value cannot go below the role's min_turns.",
			},
			"json_mode": map[string]any{
				"type":        "boolean",
				"description": "Request structured JSON output from the sub-agent.",
			},
			"output_limit": map[string]any{
				"type":        "integer",
				"minimum":     1024,
				"description": "Optional byte cap on the sub-agent's final report.",
			},
			"background": map[string]any{
				"type":        "boolean",
				"description": "When true, dispatch the sub-agent asynchronously and return immediately. Results arrive in a follow-up message. Returns a job_id to use with subagent_jobs (status/cancel/wait).",
			},
			"seed_from": map[string]any{
				"type":        "string",
				"description": "Optional retained proposal id whose sealed workspace seeds this dispatch (retained-result threading); the source proposal stays open. Proposal-lane only.",
			},
			"seed_mode": map[string]any{
				"type":        "string",
				"enum":        []string{"workspace", "conversation"},
				"description": "seed_from only: workspace (default) seeds the sealed worktree state; conversation also seeds the captured messages and is same-role only.",
			},
			"base_ref": map[string]any{
				"type":        "string",
				"description": baseRefParamDescription,
			},
			"continue_from": map[string]any{
				"type":        "string",
				"description": continueFromParamDescription,
			},
			"provider": map[string]any{
				"type":        "string",
				"description": "Optional provider override for this dispatch (must be a configured provider name). Prefer omitting — the role file or config decides; use only when this dispatch must run elsewhere. Omitted falls back to the role's resolution chain.",
			},
			"model": map[string]any{
				"type":        "string",
				"description": "Optional model override for this dispatch. Omitted falls back to the role's resolution chain (call > config role entry > role file > parent session model > config default).",
			},
			"revertable": map[string]any{
				"type":        "boolean",
				"description": revertableParamDescription,
			},
			"work_unit": map[string]any{
				"type":        "string",
				"description": "Optional work-unit id (wu:<name>) whose isolated root worktree this dispatch is based on and settles into. Omit to use the session default. Unknown ids are refused.",
			},
		},
		"additionalProperties": false,
		"required":             []string{"description", "prompt", "role"},
	}
	data, _ := json.Marshal(schema)
	return json.RawMessage(data)
}
