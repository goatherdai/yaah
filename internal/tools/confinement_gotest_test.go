package tools

// confinement_gotest_test.go is the corrected yaah-1006 probe: the dispatch
// lane's execution tools (go_test, staticcheck/go vet) driving the REAL
// confinement seam, with assertions on what they report.
//
// The first probe (internal/tools/substrate/zz_1006_repro_test.go, since
// removed as residue) hand-rolled the confinement env and read its own
// strings.Cut backwards: it created directories literally named HOME and
// TMPDIR beside the test and never the real scratch, so the "confined go test
// denied" it reported was its own missing TMPDIR. It also only t.Logf'd a
// failing run, so a broken lane looked green. The discipline here is the one
// the bead's comment settled:
//
//   - the lane's own redirect (ConfinementScratchEnv), not a hand-rolled env;
//   - assertions (t.Fatalf/t.Errorf) on the tools' structured results, never
//     logs — a probe that cannot fail cannot prove anything;
//   - a deliberately failing leg, so "the tests ran" is proven by an honest
//     failure report, which a refused or never-started run cannot fake;
//   - a tiny throwaway module, never this repository: a confined `go test`
//     over the yaah module re-enters its own test binary through the
//     confinement trampoline and recursed a whole suite into a machine-wide
//     OOM (yaah-nbk1, PR #509).
//
// The world under test is the retained dispatch lane's shape: a linked git
// worktree (the only writable root) and HOME/TMPDIR/GOCACHE redirected into
// the worktree scratch — the same layout resolveSubAgentConfinement installs
// for a workdir dispatch. Placement is paddock rather than the config
// default's auto deliberately: paddock fails closed at Exec, so a backend
// that silently degrades to advisory cannot pass the legs below the way an
// auto-placed probe could.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/goatherd-runtime/sandbox/containment"
	"github.com/goatherdai/goatherd-runtime/sandbox/landlock"
	"github.com/goatherdai/yaah/internal/jail"
)

// confinedGoTestWorld builds the dispatch lane's world: a main repo plus a
// linked worktree holding a tiny Go module with one passing and one failing
// test, and the confined workspace over it with the lane's real redirect.
func confinedGoTestWorld(t *testing.T) *localWorkspace {
	t.Helper()

	// The real retained layout: a linked worktree, whose git metadata lives
	// outside the jail's writable root (see confinement_acceptance_test.go).
	repo := filepath.Join(t.TempDir(), "repo")
	worktree := filepath.Join(t.TempDir(), "worktree")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	hostGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, gerr := cmd.CombinedOutput(); gerr != nil {
			t.Fatalf("git %v: %v\n%s", args, gerr, out)
		}
	}
	hostGit("init", "-q", "-b", "main", ".")
	hostGit("-c", "user.email=probe@example.com", "-c", "user.name=Probe", "commit", "-q", "--allow-empty", "-m", "seed")
	hostGit("worktree", "add", "-q", "-b", "retained", worktree, "main")

	write := func(rel, body string) {
		t.Helper()
		if werr := os.WriteFile(filepath.Join(worktree, rel), []byte(body), 0o644); werr != nil {
			t.Fatalf("seed %s: %v", rel, werr)
		}
	}
	// A dependency-free module (no module-cache writes for the jail to
	// refuse) with an old enough go directive that no toolchain download is
	// attempted. One passing test and one failing test: the passing leg
	// proves a green run is reachable, the failing leg proves the report is
	// honest — the distinction yaah-1006 turns on.
	write("go.mod", "module confined-gotest\n\ngo 1.21\n")
	write("calc.go", "package probe\n\nfunc Add(a, b int) int { return a + b }\n")
	write("calc_test.go", "package probe\n\nimport \"testing\"\n\nfunc TestAddPass(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatal(\"Add(1,2) != 3\")\n\t}\n}\n\nfunc TestAddFail(t *testing.T) {\n\tif Add(1, 1) != 3 {\n\t\tt.Error(\"Add(1,1) != 3\")\n\t}\n}\n")

	// The lane's redirect, exactly as the runner attaches it — never a
	// hand-rolled env block (that substitution is the invalidated probe's
	// own bug).
	env, err := ConfinementScratchEnv(worktree)
	if err != nil {
		t.Fatalf("build confinement scratch: %v", err)
	}
	return confinedTestWorkspace(worktree, landlock.Detect(), containment.PlacementPaddock).WithEnv(env)
}

func TestConfinedGoTest_Acceptance(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Landlock is Linux-only")
	}
	backend := landlock.Detect()
	if backend == nil {
		t.Skip("no Landlock on this host")
	}
	if ok, _ := backend.Available(); !ok {
		t.Skip("Landlock present but unusable on this host")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no Go toolchain on PATH")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}

	ws := confinedGoTestWorld(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// Start from an empty marker so a confined body inherits a clean tree,
	// exactly as the build acceptance does (yaah-nbk1's guard reads it).
	t.Setenv(jail.TrampolineActiveEnv, "")

	runGoTest := func(name, args string) goTestResult {
		t.Helper()
		tool := NewGoTestTool()
		tool.SetWorkspace(ws)
		out, err := tool.Execute(ctx, args)
		if err != nil {
			t.Fatalf("%s: go_test could not run: %v\noutput: %s", name, err, out)
		}
		var res goTestResult
		if jerr := json.Unmarshal([]byte(out), &res); jerr != nil {
			t.Fatalf("%s: go_test returned unparseable output: %v\n%s", name, jerr, out)
		}
		return res
	}

	// 1. A green run: go_test executes inside the jail and reports ok. A
	// lane that denies execution reports error or cannot run at all; both
	// fail these assertions.
	res := runGoTest("passing leg", `{"packages":"./...","timeout_seconds":240,"flags":["-run","TestAddPass"]}`)
	if res.Status != goTestOK {
		t.Errorf("passing leg: status %q, want %q — the lane denied or could not run go test\nstderr: %s", res.Status, goTestOK, res.Stderr)
	}
	if res.Passed != 1 || res.Failed != 0 {
		t.Errorf("passing leg: passed=%d failed=%d, want 1/0 (exit=%d)\nstderr: %s", res.Passed, res.Failed, res.ExitCode, res.Stderr)
	}
	if res.ExitCode != 0 {
		t.Errorf("passing leg: exit=%d, want 0\nstderr: %s", res.ExitCode, res.Stderr)
	}

	// 2. A deliberately failing run: the honest report is a FAILED test
	// count and a non-zero exit, not a launch refusal. This is the leg a
	// log-only probe could not make: it turns "green" into evidence that
	// tests actually executed and their outcomes were reported.
	res = runGoTest("failing leg", `{"packages":"./...","timeout_seconds":240,"flags":["-run","TestAddFail"]}`)
	if res.Status != goTestFailed {
		t.Errorf("failing leg: status %q, want %q — a failed test must be reported as failed\nstderr: %s", res.Status, goTestFailed, res.Stderr)
	}
	if res.Failed != 1 {
		t.Errorf("failing leg: failed=%d, want 1 (passed=%d, exit=%d)\nstderr: %s", res.Failed, res.Passed, res.ExitCode, res.Stderr)
	}
	if res.ExitCode == 0 {
		t.Errorf("failing leg: exit=0, want non-zero for a failing test run\nstderr: %s", res.Stderr)
	}

	// 3. staticcheck (go vet analyzer) inside the same jail: the other
	// execution tool the golang-developer lane needs. vet over the clean
	// module must report ok with the analyzer available and no findings.
	sc := NewStaticcheckTool()
	sc.SetWorkspace(ws)
	out, err := sc.Execute(ctx, `{"packages":"./...","analyzers":"vet"}`)
	if err != nil {
		t.Fatalf("staticcheck could not run: %v\noutput: %s", err, out)
	}
	var scRes staticcheckResult
	if jerr := json.Unmarshal([]byte(out), &scRes); jerr != nil {
		t.Fatalf("staticcheck returned unparseable output: %v\n%s", jerr, out)
	}
	if scRes.Status != staticcheckOK {
		t.Errorf("staticcheck: status %q, want %q (vet_available=%v)\nstdout: %s\nstderr: %s", scRes.Status, staticcheckOK, scRes.VetAvailable, scRes.Stdout, scRes.Stderr)
	}
	if !scRes.VetAvailable {
		t.Errorf("staticcheck: go vet did not run inside the jail: %s", scRes.Stderr)
	}
	if scRes.Count != 0 {
		t.Errorf("staticcheck: %d diagnostics on a clean module: %+v", scRes.Count, scRes.Diagnostics)
	}

	// 4. The boundary held through all of it: an out-of-root write is still
	// refused by the kernel — the jail go test ran under never opened. The
	// refusal text is asserted too, so a non-zero exit from an unrelated
	// failure (a shell that never ran, say) cannot pass for a denial.
	shell, flag := ws.Shell()
	outside := filepath.Join(t.TempDir(), "escaped.txt")
	execRes, rerr := ws.Exec(ctx, ExecRequest{Command: shell, Args: []string{flag, "echo no > " + outside}, SeparateStreams: true})
	if execRes.ExitCode == -1 {
		t.Fatalf("the jail must establish, so the refusal is a denial and not a launch failure: %v", rerr)
	}
	if execRes.ExitCode == 0 {
		t.Fatalf("the boundary must hold; %s was written", outside)
	}
	if !strings.Contains(execRes.Stderr, "Permission denied") {
		t.Fatalf("the refusal must be a kernel denial, got exit=%d stderr=%q", execRes.ExitCode, execRes.Stderr)
	}
	if _, statErr := os.Stat(outside); !os.IsNotExist(statErr) {
		t.Fatalf("the out-of-root file must not exist (stat err = %v)", statErr)
	}
}
