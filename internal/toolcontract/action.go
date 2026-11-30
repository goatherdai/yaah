// action.go — the one workspace-mutation table shared by the pipeline's
// evidence guard, the intent loop's progress classifier, and the tool
// approval gates (yaah-70ay.15). Before this table the "did this call
// change the workspace" decision lived independently in evidence_guard's
// mutationSucceeded, intentloop's madeProgress, and each tool's
// IsDangerous, and they had drifted (json_query's set path, dry_run on
// bulk).
//
// This file answers from the action and dry_run fields ALONE. Verdicts
// that need the result text — a replace that matched nothing, a proposal
// apply the settlement refused — stay with the pipeline, which layers
// them on top of MutatingAction.
//
// Scope: the table covers the tools the old pipeline classifiers and
// approval gates distinguished by action or dry_run. The unconditionally
// mutating file tools — copy, move, append, mkdir, rmdir, copy_tree,
// move_tree, and the arbitrary-command bash/powershell — are absent on
// purpose: their approval gates are hardcoded IsDangerous true, and
// neither mutationSucceeded nor madeProgress ever classified them (a
// pre-existing read-invalidation gap this table preserves, tracked for
// follow-up).
package toolcontract

import (
	"encoding/json"
	"strings"
)

// MutatingAction reports whether a successful call of the named tool with
// these arguments changes the workspace: file contents, the file set, or
// an in-place document state that reads can observe. Unknown tools and
// tools whose actions only change process or plan state (git's repo
// state, plan and skill documents, background_process) report false —
// those classifications belong to their owners and are pinned by the
// pipeline's conformance test.
//
// Malformed JSON cannot be attributed and reports false. The approval
// gates must still fail closed on their own: go_mod and proposal keep an
// explicit unparseable-args branch, bulk_files and apply_out fail closed
// by negating DryRun's false-on-error verdict, and json_query's
// not-dangerous default is safe because Execute's strict decoding
// rejects malformed args before anything runs.
func MutatingAction(tool, argsJSON string) bool {
	// apply_out's Execute normalizes empty arguments to {} — a real
	// apply (toolargs), matching its fail-closed approval gate.
	if tool == "apply_out" && strings.TrimSpace(argsJSON) == "" {
		return true
	}
	switch tool {
	case "write", "edit", "patch", "delete":
		return true
	case "replace", "apply_out", "bulk_files":
		// Strict parse: a dry-run request that cannot even be read is
		// not attributable to either side.
		var p struct {
			DryRun bool `json:"dry_run"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &p); err != nil {
			return false
		}
		return !p.DryRun
	case "go_refactor":
		return actionIs(argsJSON, "format")
	case "go_mod":
		var p struct {
			Action string `json:"action"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &p); err != nil {
			return false
		}
		switch p.Action {
		case "add", "remove", "upgrade", "tidy":
			return !DryRun(argsJSON)
		}
		return false
	case "json_query":
		// The set path counts only as the default action: Execute turns
		// an empty action plus set into a write, but an explicit read
		// ignores set entirely. (json_query.go's own IsDangerous has
		// always included the set path.)
		var p struct {
			Action string `json:"action"`
			Set    string `json:"set"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &p); err != nil {
			return false
		}
		return p.Action == "write" || p.Action == "delete" || (p.Action == "" && p.Set != "")
	case "proposal":
		return actionIs(argsJSON, "apply") || actionIs(argsJSON, "select")
	}
	return false
}

// DryRun reports whether the arguments request a dry run. Malformed JSON
// reports false, so a caller using it to fail closed (an approval gate
// treating an unparseable call as the real thing) keeps its behavior
// with a plain negation.
func DryRun(argsJSON string) bool {
	var p struct {
		DryRun bool `json:"dry_run"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &p); err != nil {
		return false
	}
	return p.DryRun
}

// actionIs reports whether the arguments name the given action. Malformed
// JSON names nothing.
func actionIs(argsJSON, action string) bool {
	var p struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &p); err != nil {
		return false
	}
	return p.Action == action
}
