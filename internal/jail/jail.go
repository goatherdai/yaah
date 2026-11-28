// Package jail selects yaah's per-platform containment backend.
//
// goatherd-runtime ships one containment.Backend per mechanism, each in its
// own nested module, and a host passes the one that fits into the sandbox
// constructor. The runtime never imports a member, and build tags are
// prohibited in this repo, so selection is a runtime.GOOS lookup into a
// detector table: landlock on Linux, winacl on Windows, seatbelt on macOS,
// no entry elsewhere (advisory tier only).
//
// Availability is what Backend() reports, not presence: every member's
// Detect() returns nil unless the mechanism's Available() succeeds at call
// time, so a present-but-broken platform degrades to advisory here. Callers
// that must be certain still re-check Available() on the returned backend —
// kernel state can change between selection and use, and the placement
// record claims enforcement, not selection.
package jail

import (
	"fmt"
	"os"
	"runtime"

	"github.com/goatherdai/goatherd-runtime/sandbox/containment"
	"github.com/goatherdai/goatherd-runtime/sandbox/landlock"
	"github.com/goatherdai/goatherd-runtime/sandbox/seatbelt"
	"github.com/goatherdai/goatherd-runtime/sandbox/winacl"
)

// TrampolineActiveEnv marks a process tree that is already inside a
// confine-then-exec trampoline. landlock.Backend.invoke re-execs os.Executable()
// with the sentinel in argv and passes os.Environ() to the confined body, so
// the marker reaches every descendant — including a `go test` run that builds
// and starts another test binary with the same trampoline entry point.
const TrampolineActiveEnv = "YAAH_CONFINEMENT_TRAMPOLINE_ACTIVE"

// detectors maps a GOOS to the member module's Detect. Read-only in
// production; backendFor is the seam tests inject tables into, so nothing
// here is reassigned after init.
var detectors = map[string]func() containment.Backend{
	"linux":   landlock.Detect,
	"windows": winacl.Detect,
	"darwin":  seatbelt.Detect,
}

// backendFor resolves the detector entry for goos and calls it, returning nil
// when the platform has no entry (or a nil entry). Pure over its arguments.
func backendFor(goos string, table map[string]func() containment.Backend) containment.Backend {
	d, ok := table[goos]
	if !ok || d == nil {
		return nil
	}
	return d()
}

// Backend returns the containment backend for the running platform, or nil
// where the host has none (advisory tier only).
func Backend() containment.Backend { return backendFor(runtime.GOOS, detectors) }

// MaybeRunTrampoline handles the confine-then-exec trampoline sentinels used
// by the Landlock backend: the confining process re-enters this binary with
// a sentinel argv slot. Only Linux uses the trampoline path (winacl confines
// by launching a restricted token directly), so delegation is unconditional —
// off-Linux the sentinels never appear in argv.
//
// It also refuses to nest a real confinement. A trampoline child re-execs this
// binary with the command in argv and inherits the marker below; if that command
// starts yet another confined exec (a `go test` whose suite itself launches
// one, for example), the second trampoline would re-enter the same binary
// again. That recursion is what produced 1942 live runner.test processes and a
// machine-wide OOM on 2026-11-28. Landlock domains are not composable here
// anyway — the inner body is already inside the outer jail — so nesting has no
// legitimate use; fail closed with the backend's "confinement not established"
// code.
//
// This is a guard against accidental recursion, not a security boundary: the
// marker is an inherited environment variable and a caller can unset it. Only
// the backend's own confinement is authoritative.
//
// Everything except the confine-then-exec sentinel is delegated unchanged, so
// capability probes (write and network) keep working inside a confined tree —
// they are how doctor/worldinfo learn what the host's backend can enforce — and
// a sentinel added by the pinned landlock module needs no change here.
func MaybeRunTrampoline(args []string) (int, bool) {
	if len(args) < 2 || args[1] != landlock.ExecSentinel {
		return runTrampoline(args)
	}
	if os.Getenv(TrampolineActiveEnv) != "" {
		fmt.Fprintln(os.Stderr, "jail: nested confinement trampoline refused — this process tree is already confined")
		return landlock.ConfineFailedRC, true
	}
	// Set before delegating: landlock forwards os.Environ() to the confined
	// body, so the marker travels with it. A failed os.Setenv must fail closed
	// too — an unmarked tree is precisely the case this guard cannot police.
	if err := setTrampolineMarker(TrampolineActiveEnv, "1"); err != nil {
		fmt.Fprintf(os.Stderr, "jail: cannot mark confined process tree: %v\n", err)
		return landlock.ConfineFailedRC, true
	}
	code, handled := runTrampoline(args)
	if !handled {
		// The delegate did not actually enter a trampoline. Do not leave a
		// marker behind that would refuse a later legitimate confinement in
		// this process (a TestMain that goes on to run the suite, say).
		_ = os.Unsetenv(TrampolineActiveEnv)
	}
	return code, handled
}

// runTrampoline is the seam tests swap to observe delegation without depending
// on the host's Landlock availability or on a sentinel's argument shape.
var runTrampoline = landlock.MaybeRunTrampoline

// setTrampolineMarker is the seam that pins the fail-closed branch when the
// process tree cannot be marked.
var setTrampolineMarker = os.Setenv
