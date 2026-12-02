package runner

// supervised_start.go is the supervised-dispatch start gate (design §4.2,
// yaah-ugtl): a supervised dispatch either can roll back or it never
// starts. The refusal sentinels are aliased from supervisionapi so the
// dispatch boundary can classify them without importing this package.

import (
	"fmt"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/supervisionapi"
)

// Refusals a supervised dispatch can fail at start with. They are values so a
// caller can tell a supervision refusal from an ordinary dispatch failure
// (design §4.2, yaah-ugtl), and they are DEFINED in supervisionapi so the
// dispatch boundary can classify them without importing this package; these
// aliases keep errors.Is identity on the runner side, where they are raised.
var (
	// ErrSupervisedCaptureFailed: the pre-run workspace capture failed, so
	// the revert supervision promises has nothing to restore. Today's
	// unsupervised behavior downgrades this to a warning. The dispatch
	// boundary classifies it preflight_transient: a retry provisions a
	// fresh world and takes a fresh capture in it.
	ErrSupervisedCaptureFailed = supervisionapi.ErrSupervisedCaptureFailed

	// ErrSupervisedCaptureSkipped: a dispatch that owns a workspace, with the
	// runs registry that arms the capture present, never ATTEMPTED it. That
	// is a wiring invariant violation, so the boundary classifies it
	// configuration (final) — a retry would skip the capture again (yaah-ugtl
	// review M4). A dispatch with no registry never had the seam; its refusal
	// under require_reversible is ErrSupervisedNotReversible (review M2).
	ErrSupervisedCaptureSkipped = supervisionapi.ErrSupervisedCaptureSkipped

	// ErrSupervisedNotReversible: supervisor.require_reversible is on and
	// this dispatch owns no isolated workspace, so a revert has nothing it
	// could roll back without touching other writers' work.
	ErrSupervisedNotReversible = supervisionapi.ErrSupervisedNotReversible
)

// supervisedStart is one dispatch's start posture, as the gate reads it
// (design §4.2, yaah-ugtl). The struct exists because the deciding fields are
// two bools that are easy to confuse at a call site — "a capture was
// attempted" and "the capture succeeded" — and because the impossible
// combination (a success AND an error) then has one stated reading.
type supervisedStart struct {
	// supervised is whether THIS dispatch runs under supervision. False
	// switches the whole gate off before any other field is read.
	supervised bool
	// requireReversible is the session's supervisor.require_reversible:
	// refuse a dispatch that can never roll back, rather than run it with
	// Reversible false.
	requireReversible bool
	role              subagent.SubAgentRole
	subScope          *goatherd.Scope
	// runsAvailable records that the dispatch HAD the seam that arms the
	// capture: capture.capture() is called from inside the supervision bridge
	// block, which is entered only when the dispatch has both a scope and a
	// runs registry. It is the fact rule 2 reads alongside captureAttempted
	// (yaah-ugtl review M2): without the registry the capture was never
	// armed, so "not attempted" says nothing about the wiring.
	runsAvailable bool
	// captureAttempted records that the pre-run capture actually ran.
	// INVARIANT: a supervised dispatch that entered the bridge block — a
	// scope with a sandbox AND a runs registry — always attempts it,
	// because capture.capture() is called unconditionally right after the run
	// registers, before anything else can start the loop. A false here with
	// a sandbox and the registry present means an edit routed around that
	// call, and the gate fails closed rather than start a run nothing
	// snapshotted. A false with the registry ABSENT is not that: the seam
	// never existed for this session, which rule 3 handles (Reversible is
	// false with no capture, so require_reversible is what refuses it).
	captureAttempted bool
	// captured records that the capture succeeded; captureErr names why it
	// did not. captureErr WINS if both are set: capture.capture() clears
	// captured before it returns an error, so only a hand-assembled value
	// can set both, and reading the success first would pass a failed
	// capture.
	captured   bool
	captureErr error
}

// hasSandbox reports whether this dispatch's scope owns a workspace at all.
func (in supervisedStart) hasSandbox() bool {
	return in.subScope != nil && in.subScope.Sandbox() != nil
}

// supervisedStartRefusal decides whether a SUPERVISED dispatch may start
// (design §4.2, yaah-ugtl): a supervised dispatch either can roll back or it
// never starts.
//
// Three rules, in that order:
//
//  1. A failed pre-run capture is fatal WHERE THE CAPTURE DECIDES ANYTHING:
//     a scope that owns an isolated sandbox. There, the run would otherwise
//     proceed with Reversible false while the supervisor believes the revert
//     capability it observed at dispatch start still holds — exactly the
//     silent downgrade gap 7 of the design closes — and this applies with
//     require_reversible off too: the flag is about scopes that can never
//     roll back, not about snapshots that failed to land. A plain fork on
//     the session's SHARED sandbox is the other case: it was never revertable
//     with or without the snapshot (revertCanRollBack requires an isolated
//     world), so a transient snapshot failure there breaks no guarantee and
//     must not abort a dispatch deliberately kept shared (a read-only role,
//     mode: shared). Rule 3 still refuses it under require_reversible, and
//     without the flag it runs with Reversible false — capture.capture()'s
//     warning on the record (review M-r5).
//
//  2. A dispatch that HAS a workspace, HAD the seam that arms the capture
//     (a runs registry — the supervision bridge), and never attempted it is
//     refused for the same reason, read from the other side: the gate cannot
//     tell a capture that was skipped from one that succeeded, so it treats
//     "never asked" as "no snapshot" rather than assuming the better case.
//     A scope with no sandbox at all (a pure-causal fork) is not this rule's
//     case — it has nothing to capture, and rule 3 decides it.
//
//     The runsAvailable conjunct is what makes the rule honest (yaah-ugtl
//     review M2). The capture is taken unconditionally ONLY inside the bridge
//     block, which the runner enters when the dispatch has a scope AND a runs
//     registry; a session with supervisor.enabled: true but no registry
//     (tracing never came up, a non-session construction) has a sandboxed
//     scope and a capture that was never ARMED. Reading that as a skipped
//     capture made every such dispatch fail as a final configuration error —
//     a wiring bug reported against the operator. With the registry absent
//     the dispatch proceeds and reads Reversible false, which is the true
//     statement: no snapshot was taken, so a revert has nothing to restore.
//     Rule 3 is then the rule that refuses it under require_reversible,
//     because revertCanRollBack is false without a capture.
//
//     This rule has its own sentinel (ErrSupervisedCaptureSkipped), and the
//     message no longer has to name which refusal fired. Given the guard
//     above, "never asked" can only mean the wiring that arms the capture did
//     not run although the registry was there — a deterministic bug, which the
//     dispatch boundary classifies `configuration` and does NOT retry. Rule
//     1's failure is the opposite: a real capture against a world a fresh
//     attempt may capture cleanly, so it is a retryable preflight transient.
//
//  3. With require_reversible on, a scope that owns no isolated sandbox (a
//     container session's root is every sub-agent's workspace, a shared root
//     is the session's, a pure-causal fork has none) is refused. Off, it
//     proceeds with Reversible false, which is the honest report and the
//     pre-yaah-ugtl behavior.
//
// An unsupervised dispatch returns nil before any rule, so the non-supervised
// lane is byte-for-byte unaffected.
func supervisedStartRefusal(in supervisedStart) error {
	if !in.supervised {
		return nil
	}
	if in.captureErr != nil && revertOwnsSandbox(in.subScope) {
		return fmt.Errorf("sub-agent %s: %w: %v — without the snapshot a revert has nothing to restore, so the dispatch stops here rather than run unrevertable", in.role, ErrSupervisedCaptureFailed, in.captureErr)
	}
	if in.hasSandbox() && in.runsAvailable && !in.captureAttempted {
		return fmt.Errorf("sub-agent %s: %w: the gate cannot prove this run is revertable, so it stops here", in.role, ErrSupervisedCaptureSkipped)
	}
	if in.requireReversible && !revertCanRollBack(in.subScope, in.captured) {
		scopeID := ""
		if in.subScope != nil {
			scopeID = in.subScope.ID()
		}
		return fmt.Errorf("sub-agent %s: %w: scope %s runs on a workspace this dispatch does not own (a pure-causal fork, a container session's shared root, or a session with no retained runtime) — supervisor.require_reversible is on, so give the dispatch an isolated lane or turn the key off", in.role, ErrSupervisedNotReversible, scopeID)
	}
	return nil
}
