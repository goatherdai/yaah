package subagent

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// writeIsolationRole writes one role file (the file stem is the role name) for
// the isolation fixtures.
func writeIsolationRole(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s/%s.md: %v", dir, name, err)
	}
}

// isolationRegistry builds a registry from ONE directory — the shape a session
// with one project role directory gets.
func isolationRegistry(t *testing.T, dir string) *RoleRegistry {
	t.Helper()
	reg := NewRoleRegistry()
	if err := reg.LoadDir(dir); err != nil {
		t.Fatalf("LoadDir(%s): %v", dir, err)
	}
	return reg
}

// TestRoleRegistryIsolationAcrossDirectories pins yaah-ioke (the F6 tail of
// yaah-1000): a role registry is built from ONE directory set and consults no
// package-global registry, so two registries loaded from two different role
// directories cannot see each other's roles or personas. Before the per-session
// split, a process-wide union of every session's directories did exactly that
// in a multi-session process (an ACP server).
//
// The test asserts the structural isolation directly: nothing here writes a
// global, and the two registries are independent objects — so the failure this
// guards (a shared/ambient registry) would show up as one registry's role
// resolving in the other.
func TestRoleRegistryIsolationAcrossDirectories(t *testing.T) {
	// Project A defines role alpha and persona alpha-p; project B defines role
	// beta and persona beta-p. mode: subagent is delegate-only (never a
	// persona); mode: primary is orchestrator-eligible (also a persona).
	dirA, dirB := t.TempDir(), t.TempDir()
	writeIsolationRole(t, dirA, "alpha", "---\nname: Alpha\nmode: subagent\ntools: [read]\ndescription: alpha worker\n---\nalpha body\n")
	writeIsolationRole(t, dirA, "alpha-p", "---\nname: Alpha Persona\nmode: primary\ntools: [read]\ndescription: alpha persona\n---\nalpha-p body\n")
	writeIsolationRole(t, dirB, "beta", "---\nname: Beta\nmode: subagent\ntools: [read]\ndescription: beta worker\n---\nbeta body\n")
	writeIsolationRole(t, dirB, "beta-p", "---\nname: Beta Persona\nmode: primary\ntools: [read]\ndescription: beta persona\n---\nbeta-p body\n")

	regA := isolationRegistry(t, dirA)
	regB := isolationRegistry(t, dirB)
	if regA == regB {
		t.Fatal("both directories produced the same registry — the two sessions would share roles")
	}

	t.Run("each registry lists only its own roles", func(t *testing.T) {
		namesA, namesB := regA.Names(), regB.Names()
		for _, want := range []string{"alpha", "alpha-p"} {
			if !slices.Contains(namesA, want) {
				t.Errorf("registry A Names() = %v, missing its own role %q", namesA, want)
			}
			if slices.Contains(namesB, want) {
				t.Errorf("registry B Names() = %v, carries %q from directory A", namesB, want)
			}
		}
		for _, want := range []string{"beta", "beta-p"} {
			if !slices.Contains(namesB, want) {
				t.Errorf("registry B Names() = %v, missing its own role %q", namesB, want)
			}
			if slices.Contains(namesA, want) {
				t.Errorf("registry A Names() = %v, carries %q from directory B", namesA, want)
			}
		}
	})

	t.Run("each registry resolves only its own personas", func(t *testing.T) {
		hasPersona := func(reg *RoleRegistry, name string) bool {
			return slices.ContainsFunc(reg.Personas(), func(p Persona) bool { return p.Name == name })
		}
		if !hasPersona(regA, "alpha-p") {
			t.Error("registry A Personas() is missing its own persona alpha-p")
		}
		if hasPersona(regA, "beta-p") {
			t.Error("registry A Personas() carries beta-p from directory B")
		}
		if !hasPersona(regB, "beta-p") {
			t.Error("registry B Personas() is missing its own persona beta-p")
		}
		if hasPersona(regB, "alpha-p") {
			t.Error("registry B Personas() carries alpha-p from directory A")
		}
		// The shipped built-ins depend on no directory and are in both.
		for _, name := range []string{BuildPersonaName, PlanPersonaName} {
			if !hasPersona(regA, name) || !hasPersona(regB, name) {
				t.Errorf("built-in persona %q missing from a registry", name)
			}
		}
		// ResolvePersona is the same lookup the pick surfaces use.
		if _, ok := regA.ResolvePersona("alpha-p"); !ok {
			t.Error("registry A did not resolve its own persona alpha-p")
		}
		if _, ok := regA.ResolvePersona("beta-p"); ok {
			t.Error("registry A resolved beta-p — a persona from directory B leaked into A")
		}
		if _, ok := regB.ResolvePersona("alpha-p"); ok {
			t.Error("registry B resolved alpha-p — a persona from directory A leaked into B")
		}
	})

	t.Run("the other directory's role resolves the zero profile", func(t *testing.T) {
		if got := regA.ProfileFor(SubAgentRole("beta")); !reflect.DeepEqual(got, RoleProfile{}) {
			t.Errorf("registry A ProfileFor(beta) = %+v, want the zero RoleProfile", got)
		}
		if got := regB.ProfileFor(SubAgentRole("alpha")); !reflect.DeepEqual(got, RoleProfile{}) {
			t.Errorf("registry B ProfileFor(alpha) = %+v, want the zero RoleProfile", got)
		}
		if got := regA.ProfileFor(SubAgentRole("beta-p")); !reflect.DeepEqual(got, RoleProfile{}) {
			t.Errorf("registry A ProfileFor(beta-p) = %+v, want the zero RoleProfile", got)
		}
		if got := regA.Guidance(SubAgentRole("beta")); got != "" {
			t.Errorf("registry A Guidance(beta) = %q, want empty", got)
		}
		// Controls: a registry resolves ITS OWN roles for real, and the miss
		// reason tells a role it knows (delegate-only) from one it never saw.
		if got := regA.ProfileFor(SubAgentRole("alpha")); got.Description != "alpha worker" || !slices.Equal(got.Tools, []string{"read"}) {
			t.Errorf("registry A ProfileFor(alpha) = %+v, want its own role's profile", got)
		}
		if got := regA.PersonaMissReason("alpha"); got != "delegate-only" {
			t.Errorf("registry A PersonaMissReason(alpha) = %q, want delegate-only", got)
		}
		if got := regA.PersonaMissReason("beta-p"); got != "missing" {
			t.Errorf("registry A PersonaMissReason(beta-p) = %q, want missing", got)
		}
	})

	t.Run("loading a role into one registry leaves the other untouched", func(t *testing.T) {
		dirC := t.TempDir()
		writeIsolationRole(t, dirC, "gamma", "---\nname: Gamma\nmode: subagent\ntools: [read]\ndescription: gamma worker\n---\ngamma body\n")
		if err := regA.LoadDir(dirC); err != nil {
			t.Fatalf("LoadDir(%s): %v", dirC, err)
		}
		if !slices.Contains(regA.Names(), "gamma") {
			t.Fatal("registry A did not pick up the role loaded into it")
		}
		if slices.Contains(regB.Names(), "gamma") {
			t.Error("registry B lists gamma — the two registries share a backing store or a process-wide registry")
		}
	})
}
