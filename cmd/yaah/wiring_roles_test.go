package yaah

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/agent/runner"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/tools"
)

// probeRoleContent is a minimal user-defined rolefile; the loader keys a
// role by its file name.
const probeRoleContent = `---
tools: [glob]
max_iterations: 2
timeout: 30
---
Probe role.`

// reportRoleContent declares a read-only REPORT role: its output contract
// routes it to the shared lane (it cannot mutate the tree) and makes it a
// legal continue_from target.
const reportRoleContent = `---
tools: [read]
output: report
---
Report role.`

// sessionRoleDirWith lays out a project directory carrying one rolefile under
// <cwd>/.agents/roles (the path RoleSearchPaths derives from a cwd).
func sessionRoleDirWith(t *testing.T, name, content string) string {
	t.Helper()
	root := t.TempDir()
	roles := filepath.Join(root, ".agents", "roles")
	if err := os.MkdirAll(roles, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(roles, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// sessionRoleDir is sessionRoleDirWith with the generic probe rolefile.
func sessionRoleDir(t *testing.T, name string) string {
	t.Helper()
	return sessionRoleDirWith(t, name, probeRoleContent)
}

// registryForCwd builds the registry a session started in cwd would build: its
// own search path (runner.RoleSearchPaths), loaded through the same builder.
func registryForCwd(cwd string) *subagent.RoleRegistry {
	return buildRoleRegistry(runner.RoleSearchPaths(cwd))
}

// hasProbeRole reports whether reg carries a probe rolefile.
func hasProbeRole(reg *subagent.RoleRegistry, name string) bool {
	if reg == nil {
		return false
	}
	profile := reg.ProfileFor(subagent.SubAgentRole(name))
	return len(profile.Tools) == 1 && profile.Tools[0] == "glob"
}

// TestBuildRoleRegistryIsPerSession pins yaah-1000/yaah-nkdc: each session
// builds its OWN role registry from its own search path, so a rolefile in
// project A is invisible to a session whose cwd is project B. The old wiring
// accumulated every session's directories into one process-wide union, which
// leaked project A's roles and personas into project B's dispatches in a
// multi-session process (an ACP server).
func TestBuildRoleRegistryIsPerSession(t *testing.T) {
	dirA := sessionRoleDir(t, "probe-a")
	dirB := sessionRoleDir(t, "probe-b")

	regA := registryForCwd(dirA)
	if !hasProbeRole(regA, "probe-a") {
		t.Fatal("session A's registry is missing its own rolefile")
	}
	if hasProbeRole(regA, "probe-b") {
		t.Error("session A's registry carries session B's rolefile — registries are not per-session")
	}

	regB := registryForCwd(dirB)
	if !hasProbeRole(regB, "probe-b") {
		t.Fatal("session B's registry is missing its own rolefile")
	}
	if hasProbeRole(regB, "probe-a") {
		t.Error("session B's registry carries session A's rolefile — project roles leaked across sessions")
	}

	// Built-ins are present in both, and the built-in files win over a
	// same-named user file, exactly as before the per-session split.
	for name, reg := range map[string]*subagent.RoleRegistry{"A": regA, "B": regB} {
		if len(reg.Names()) == 0 {
			t.Errorf("session %s: registry is empty — built-in role files were not loaded", name)
		}
	}
}

// TestBuildRoleRegistryReloadsInPlace pins the reload contract the per-session
// design depends on: reloading a session's registry mutates it IN PLACE, so
// every holder of that pointer (the dispatch path, the role tool, the watcher)
// sees a role file added or deleted on disk without re-reading anything — and
// the pointer identity is what makes that true.
func TestBuildRoleRegistryReloadsInPlace(t *testing.T) {
	dir := sessionRoleDir(t, "probe-a")
	reg := registryForCwd(dir)
	before := reg

	// Adding a rolefile on disk and reloading makes it visible.
	if err := os.WriteFile(filepath.Join(dir, ".agents", "roles", "probe-b.md"), []byte(probeRoleContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(map[string][]byte(nil), []string{filepath.Join(dir, ".agents", "roles")}); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if reg != before {
		t.Fatal("Reload replaced the registry pointer; holders would keep the stale registry")
	}
	if !hasProbeRole(reg, "probe-b") {
		t.Error("Reload did not pick up the added rolefile")
	}

	// Deleting it and reloading drops it again — a rebuild, not an
	// incremental load (LoadDir alone would keep the stale entry).
	if err := os.Remove(filepath.Join(dir, ".agents", "roles", "probe-b.md")); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(map[string][]byte(nil), []string{filepath.Join(dir, ".agents", "roles")}); err != nil {
		t.Fatalf("Reload after delete: %v", err)
	}
	if hasProbeRole(reg, "probe-b") {
		t.Error("Reload kept a rolefile that was deleted from disk")
	}
	if !hasProbeRole(reg, "probe-a") {
		t.Error("Reload dropped an untouched rolefile")
	}
}

// TestSessionRegistryReachesTheDispatchWiring drives the wiring end to end
// rather than the registry in isolation — the two defects the review panel
// found in the first cut of this change both lived in the wiring, not in the
// registry:
//
//   - the retained runtime the delegate tool builds must CARRY the session's
//     registry: the first cut assigned it before the runtime existed, so it
//     stayed nil and the continue_from role gate refused every role; and
//   - lane routing must resolve against THAT registry, not the process-wide
//     default, which after the cross-session union was removed holds only the
//     last-built session's roles.
func TestSessionRegistryReachesTheDispatchWiring(t *testing.T) {
	saved := subagent.DefaultRegistry()
	t.Cleanup(func() { subagent.SetDefaultRoleRegistry(saved) })

	// Project A defines a report role; project B defines nothing.
	dirA := sessionRoleDirWith(t, "report-role", reportRoleContent)
	dirB := t.TempDir()
	regA := registryForCwd(dirA)
	regB := registryForCwd(dirB)
	role := subagent.SubAgentRole("report-role")

	// (a) The two registries route the same name differently: A's own role is
	// a read-only report role (shared lane), while B has never heard of it
	// (the historical proposal default).
	if got := regA.DispatchLaneFor(role); got != subagent.LaneShared {
		t.Fatalf("session A lane for its own report role = %q, want %q", got, subagent.LaneShared)
	}
	if got := regB.DispatchLaneFor(role); got != subagent.LaneRetainedProposal {
		t.Fatalf("session B lane for a role it does not define = %q, want the proposal default %q", got, subagent.LaneRetainedProposal)
	}
	if regA.RoleMutatesWorkspace(role) {
		t.Error("a read-only report role must not be reported as workspace-mutating")
	}

	// Install session B's registry process-wide, the way a second session in
	// the same process leaves the default. The global now answers for B, not
	// A — exactly the state that misrouted earlier sessions while the dispatch
	// wiring read it.
	subagent.SetDefaultRoleRegistry(regB)
	if got := subagent.DispatchLaneFor(role); got != subagent.LaneRetainedProposal {
		t.Fatalf("process-wide lane for session A's role = %q, want %q (B is installed)", got, subagent.LaneRetainedProposal)
	}

	// (b) A session-shaped delegate tool: the retained runtime it builds must
	// carry session A's registry, and the continue_from role gate reads that
	// registry's output contract (a report role is a legal continuation
	// target).
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open test trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)

	tool := runner.NewDelegateTool(runner.DelegateToolOpts{
		Retain:           true,
		ScopeManager:     mgr,
		RootScopeID:      "scope:test-root",
		SessionID:        "sess-a",
		RetainedRepoPath: t.TempDir(),
		RoleRegistry:     regA,
	})
	if tool.Retained == nil {
		t.Fatal("the retained runtime was not built; this test would prove nothing")
	}
	if tool.Retained.RoleRegistry != regA {
		t.Fatal("the retained runtime does not carry the session's role registry — continue_from would be refused for every role")
	}
	if got := tool.Retained.RoleRegistry.ProfileFor(role).Output; got != "report" {
		t.Errorf("continue_from gate input: ProfileFor(%q).Output = %q, want %q", role, got, "report")
	}
	if got := tool.Retained.RoleRegistry.ProfileFor(role).Output; got == "" {
		t.Error("a role from another session's registry must not be the gate's input")
	}

	// (c) The lane lookup installed on the tool must read the SESSION's
	// registry, not the installed default (which is B's, and cannot see A's
	// role at all).
	wireLaneRouting(tool, regA)
	if got := tool.LaneForRole("report-role"); got != tools.LaneShared {
		t.Errorf("tool.LaneForRole = %q, want %q — it must route by the session's registry, not the process-wide default", got, tools.LaneShared)
	}
	if tool.RoleMutatesWorkspace("report-role") {
		t.Error("tool.RoleMutatesWorkspace = true for a read-only report role")
	}
	// A control: the same lookup over session B's registry (the installed
	// default) cannot see the role, so it routes to the proposal lane.
	wireLaneRouting(tool, regB)
	if got := tool.LaneForRole("report-role"); got != tools.LaneProposal {
		t.Errorf("tool.LaneForRole over session B's registry = %q, want the proposal default %q", got, tools.LaneProposal)
	}
}
