package runner

// revert.go owns the live-revert substrate facts (yaah-1050.1.3,
// yaah-k0x1): whether a dispatch's workspace can be rolled back at all,
// the pre-run snapshot a rollback restores, and the rollback itself.

import (
	"context"
	"log/slog"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
)

// revertOwnsSandbox reports whether the dispatch's sub-agent scope owns
// an ISOLATED sandbox — a workspace a revert could reset wholesale
// because no other writer shares it. A shared-lane dispatch (a plain fork
// inherits the session's sandbox; a container session's root is every
// sub-agent's workspace) fails this: a full-tree Apply would remove OTHER
// writers' changes made after the capture (yaah-1050.1.3, PR #398 review
// finding #5).
func revertOwnsSandbox(subScope *goatherd.Scope) bool {
	return subScope != nil && subScope.Sandbox() != nil && subScope.Sandbox().Capabilities().Isolated
}

// revertCanRollBack is the one reversibility predicate (yaah-k0x1): a
// revert can restore this dispatch's workspace only when the pre-run
// capture succeeded AND the scope owns an isolated sandbox. It gates both
// MarkReversible calls and the adoption path's rollback, so the snapshot's
// Reversible flag and the revert's actual capability cannot drift apart:
// a dispatch on a shared sandbox proceeds with Reversible false (design
// §4.2), and a revert claimed against it is dropped as not reversible,
// never downgraded to a redirect (design §4.6).
func revertCanRollBack(subScope *goatherd.Scope, captured bool) bool {
	return captured && revertOwnsSandbox(subScope)
}

// preRunCapture is the live-revert snapshot state (yaah-1050.1.3): the
// pre-run workspace snapshot of the CURRENT generation — captured right
// after its bridge registration, before its runOnce, and re-captured after
// every adopted handoff, so it always names the state the workspace held
// before the run that is about to start. A scope with no sandbox
// (isolated/container session, pure-causal fork) has no rollback substrate:
// ok stays false and the adoption loop surfaces a note instead of failing
// the run.
type preRunCapture struct {
	scope     *goatherd.Scope
	state     kerneltrace.WorkspaceState
	ok        bool
	attempted bool
}

// capture snapshots the workspace the current generation starts from. It
// returns the capture error instead of only warning, because a SUPERVISED
// dispatch treats it as fatal (design §4.2, yaah-ugtl): the caller decides,
// so an unsupervised dispatch keeps today's warn-and-continue behavior
// unchanged.
//
// A failed capture also CLEARS the snapshot it could not replace
// (review M4): the successor path re-captures on the same scope, so
// a stale state left behind by the prior generation is a tree some
// later read could apply — rolling the workspace back to a state an
// older incarnation started from. ok already gates every
// reader, and the state is zeroed anyway so the flag is not the only
// thing standing between a stale snapshot and an Apply.
func (c *preRunCapture) capture(ctx context.Context) error {
	c.ok = false
	c.state = kerneltrace.WorkspaceState{}
	if c.scope == nil || c.scope.Sandbox() == nil {
		return nil
	}
	// Counted even when it fails: "attempted" is what the start gate
	// needs to tell a skipped capture from a successful one.
	c.attempted = true
	state, err := c.scope.Sandbox().Capture(ctx)
	if err != nil {
		slog.Warn("live revert: pre-run workspace capture failed; a revert handoff will have no snapshot to restore",
			"scope", c.scope.ID(), "err", err)
		return err
	}
	c.state = state
	c.ok = true
	return nil
}

// rollbackForRedirect rolls the workspace back to the previous generation's
// pre-run snapshot, the rollback that separates revert from plain redirect.
// Ownership of the workspace this rollback would touch (review finding #5):
// only an isolated worktree belongs to THIS dispatch. A container or
// shared-root sandbox is shared with other writers — a wholesale Apply would
// roll THEIR changes back too. The gate is revertCanRollBack, the same
// predicate both MarkReversible sites use, so the snapshot's Reversible flag
// and this rollback cannot drift apart; the cases below only choose WHICH
// note to surface when it does not hold.
//
// A missing substrate or snapshot skips the rollback with a warning and
// returns nil: the successor starts on the workspace as it is. A non-nil
// return is a FAILED Apply, which may already have reset part of the tree
// (the runtime resets before restore): a successor must not start "as if"
// rolled back against a partially reset workspace (review finding). The
// caller ends the dispatch and leaves the workspace for explicit inspection.
func rollbackForRedirect(baseCtx context.Context, subScope *goatherd.Scope, capture *preRunCapture, scopeID string) error {
	switch {
	case subScope == nil || subScope.Sandbox() == nil:
		slog.Warn("live revert: workspace rollback skipped — the sub-agent scope has no sandbox (isolated/container sessions have no per-sub-agent rollback substrate); the successor loop starts on the workspace as it is",
			"scope", scopeID)
	case !revertOwnsSandbox(subScope):
		// A shared sandbox is not ours to roll back: the
		// snapshot covers the full tree and applying it would
		// remove OTHER writers' changes made after capture
		// (PR #398 review finding).
		slog.Warn("live revert: workspace rollback skipped — this dispatch shares its sandbox with the root workspace and a full-tree rollback could remove other writers' changes; the successor loop starts on the workspace as it is",
			"scope", scopeID)
	case !revertCanRollBack(subScope, capture.ok): // the capture is the missing half
		slog.Warn("live revert: workspace rollback skipped — no pre-run snapshot was captured for this run; the successor loop starts on the workspace as it is",
			"scope", scopeID)
	default:
		// A fresh context for the rollback: the handoff
		// already cancelled the current generation's run
		// context, and the successor's does not exist yet,
		// so the rollback runs on its own slice of baseCtx.
		rollbackCtx, cancelRollback := context.WithCancel(baseCtx)
		err := subScope.Sandbox().Apply(rollbackCtx, capture.state)
		cancelRollback()
		if err != nil {
			return err
		}
	}
	return nil
}
