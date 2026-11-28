package jail

import (
	"errors"
	"os"
	"runtime"
	"slices"
	"sort"
	"testing"

	"github.com/goatherdai/goatherd-runtime/sandbox/containment"
	"github.com/goatherdai/goatherd-runtime/sandbox/landlock"
	"github.com/goatherdai/goatherd-runtime/sandbox/seatbelt"
)

type fakeBackend struct {
	containment.Backend
	name string
}

func (f fakeBackend) Name() string { return f.name }

// TestBackendFollowsDetectorEntry pins the pure selection function against
// all three shapes on every host: an entry yields its backend, an absent
// entry and a nil entry yield nil. Nothing is host-conditional and no package
// state is touched.
func TestBackendFollowsDetectorEntry(t *testing.T) {
	stub := func() containment.Backend { return fakeBackend{name: "any"} }

	present := map[string]func() containment.Backend{"linux": stub, "windows": stub}
	for _, goos := range []string{"linux", "windows"} {
		if b := backendFor(goos, present); b == nil || b.Name() != "any" {
			t.Errorf("backendFor(%q): = %v, want the stub backend", goos, b)
		}
	}

	// An entry the host lacks — Windows has no Landlock kernel and Linux has
	// no winacl token shape — is advisory, as is a nil entry.
	missing := map[string]func() containment.Backend{"windows": stub}
	for _, goos := range []string{"linux", "darwin"} {
		if b := backendFor(goos, missing); b != nil {
			t.Errorf("backendFor(%q) with no entry: = %v, want nil", goos, b)
		}
	}
	nilEntry := map[string]func() containment.Backend{"linux": nil}
	for _, goos := range []string{"linux", "darwin"} {
		if b := backendFor(goos, nilEntry); b != nil {
			t.Errorf("backendFor(%q) with a nil entry: = %v, want nil", goos, b)
		}
	}
	// A table missing darwin selects nothing, exactly like any other absent
	// entry; production's table now has one.
	if b := backendFor("darwin", present); b != nil {
		t.Errorf("backendFor(%q): = %v, want nil — no detector entry", "darwin", b)
	}
}

// TestDetectorKeySet pins the exact production table: the three members the
// containment family ships. A removed key would silently demote a platform to
// advisory; this names the drift.
func TestDetectorKeySet(t *testing.T) {
	got := make([]string, 0, len(detectors))
	for k := range detectors {
		got = append(got, k)
	}
	sort.Strings(got)
	want := []string{"darwin", "linux", "windows"}
	if !slices.Equal(got, want) {
		t.Errorf("detectors keys = %v, want exactly %v", got, want)
	}
}

// TestBackendOnThisHost pins Runtime's real selection against the member's
// own Detect on the platforms CI runs: a platform whose entry yields a
// backend gets one, and a platform whose mechanism is unavailable gets nil —
// no key wrongly substitutes for another's mechanism.
func TestBackendOnThisHost(t *testing.T) {
	switch runtime.GOOS {
	case "linux":
		if got, want := Backend() != nil, landlock.Detect() != nil; got != want {
			t.Errorf("Backend() != nil = %v, want %v (the host's Landlock availability)", got, want)
		}
	case "windows":
		// Windows asserts itself in the runner/doctor confinement tests: the
		// placement resolution exercises the winacl path end to end on CI.
		return
	case "darwin":
		if got, want := Backend() != nil, seatbelt.Detect() != nil; got != want {
			t.Errorf("Backend() != nil = %v, want %v (the host's Seatbelt availability)", got, want)
		}
	default:
		if Backend() != nil {
			t.Errorf("Backend() = %v on %s, want nil (no detector entry)", Backend(), runtime.GOOS)
		}
	}
}

// TestMaybeRunTrampoline_NestingGuard pins the guard that stops a confined
// `go test` from recursively re-entering its own test binary — the failure that
// left 1942 runner.test processes live and OOMed the machine on 2026-11-28.
func TestMaybeRunTrampoline_NestingGuard(t *testing.T) {
	// Stub the delegation seam so the assertions are about this wrapper's
	// decision, not about host Landlock availability or an argv shape.
	withStub := func(t *testing.T, calls *int, code int, handled bool, wantMarker string) {
		t.Helper()
		prev := runTrampoline
		runTrampoline = func([]string) (int, bool) {
			*calls++
			if got := os.Getenv(TrampolineActiveEnv); got != wantMarker {
				t.Errorf("delegate saw marker %q, want %q", got, wantMarker)
			}
			return code, handled
		}
		t.Cleanup(func() { runTrampoline = prev })
	}

	t.Run("ordinary argv is delegated unchanged", func(t *testing.T) {
		t.Setenv(TrampolineActiveEnv, "")
		calls := 0
		withStub(t, &calls, 0, false, "")
		if code, handled := MaybeRunTrampoline([]string{"exe", "not-a-sentinel"}); handled || code != 0 {
			t.Fatalf("ordinary argv = (%d, %v), want (0, false)", code, handled)
		}
		if calls != 1 {
			t.Errorf("ordinary argv delegated %d times, want 1", calls)
		}
		if got := os.Getenv(TrampolineActiveEnv); got != "" {
			t.Errorf("ordinary argv marked the tree: %q", got)
		}
	})

	t.Run("refuses nested exec sentinel before delegating", func(t *testing.T) {
		t.Setenv(TrampolineActiveEnv, "1")
		calls := 0
		withStub(t, &calls, 9, true, "1")
		if code, handled := MaybeRunTrampoline([]string{"exe", landlock.ExecSentinel, "{}", "go", "version"}); !handled || code != landlock.ConfineFailedRC {
			t.Fatalf("nested exec = (%d, %v), want (%d, true)", code, handled, landlock.ConfineFailedRC)
		}
		if calls != 0 {
			t.Errorf("nested exec delegated %d times, want 0 (refused before delegation)", calls)
		}
	})

	for _, sentinel := range []string{landlock.ProbeSentinel, landlock.NetProbeSentinel, "__landlock_future__"} {
		t.Run("delegates "+sentinel+" even when nested", func(t *testing.T) {
			t.Setenv(TrampolineActiveEnv, "1")
			calls := 0
			withStub(t, &calls, 7, true, "1")
			if code, handled := MaybeRunTrampoline([]string{"exe", sentinel, "{}", "/tmp/probe"}); !handled || code != 7 {
				t.Fatalf("nested %s = (%d, %v), want (7, true)", sentinel, code, handled)
			}
			if calls != 1 {
				t.Errorf("nested %s delegated %d times, want 1", sentinel, calls)
			}
		})
	}

	t.Run("marks the tree before delegating", func(t *testing.T) {
		t.Setenv(TrampolineActiveEnv, "")
		calls := 0
		withStub(t, &calls, 5, true, "1")
		if code, handled := MaybeRunTrampoline([]string{"exe", landlock.ExecSentinel}); !handled || code != 5 {
			t.Fatalf("exec sentinel = (%d, %v), want (5, true)", code, handled)
		}
		if calls != 1 {
			t.Errorf("exec sentinel delegated %d times, want 1", calls)
		}
		if got := os.Getenv(TrampolineActiveEnv); got != "1" {
			t.Errorf("process tree not marked: got %q, want %q", got, "1")
		}
	})

	t.Run("clears the marker when the delegate does not handle it", func(t *testing.T) {
		t.Setenv(TrampolineActiveEnv, "")
		calls := 0
		withStub(t, &calls, 0, false, "1")
		if code, handled := MaybeRunTrampoline([]string{"exe", landlock.ExecSentinel, "{}", "go", "version"}); handled || code != 0 {
			t.Fatalf("unhandled exec sentinel = (%d, %v), want (0, false)", code, handled)
		}
		if calls != 1 {
			t.Errorf("unhandled exec sentinel delegated %d times, want 1", calls)
		}
		if got := os.Getenv(TrampolineActiveEnv); got != "" {
			t.Errorf("marker left behind by an unhandled delegate: %q", got)
		}
	})

	t.Run("fails closed when the tree cannot be marked", func(t *testing.T) {
		t.Setenv(TrampolineActiveEnv, "")
		prev := setTrampolineMarker
		setTrampolineMarker = func(string, string) error { return errors.New("env unavailable") }
		t.Cleanup(func() { setTrampolineMarker = prev })
		calls := 0
		withStub(t, &calls, 9, true, "")
		if code, handled := MaybeRunTrampoline([]string{"exe", landlock.ExecSentinel, "{}", "go", "version"}); !handled || code != landlock.ConfineFailedRC {
			t.Fatalf("unmarkable tree = (%d, %v), want (%d, true)", code, handled, landlock.ConfineFailedRC)
		}
		if calls != 0 {
			t.Errorf("unmarkable tree delegated %d times, want 0", calls)
		}
	})
}
