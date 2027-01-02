package engine

// role_registry_isolation_test.go pins yaah-ioke at the session level: two
// AgentSessions built over two different role directories resolve roles and
// personas from their OWN registry, and no process-wide registry is consulted.
// The process-wide role-registry global is gone (yaah-1000); the registry is a
// construction input (Init.RoleRegistry), so this is structural — the test is
// the regression that would catch a shared/ambient registry coming back.

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/goatherdai/yaah/internal/subagent"
)

// TestTwoSessionsDoNotShareRoleRegistry builds two sessions over two
// different role directories — A defining role alpha and persona alpha-p, B
// defining role beta and persona beta-p — and asserts that neither session can
// see the other's roles: Names(), Personas(), ProfileFor() and the persona
// switch all resolve against the session's own registry.
func TestTwoSessionsDoNotShareRoleRegistry(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	writePersonaRoleFile(t, filepath.Join(dirA, "alpha.md"), `---
name: Alpha
mode: subagent
tools: [read]
description: alpha worker
---
alpha body
`)
	writePersonaRoleFile(t, filepath.Join(dirA, "alpha-p.md"), `---
name: Alpha Persona
mode: primary
tools: [read]
description: alpha persona
---
alpha-p body
`)
	writePersonaRoleFile(t, filepath.Join(dirB, "beta.md"), `---
name: Beta
mode: subagent
tools: [read]
description: beta worker
---
beta body
`)
	writePersonaRoleFile(t, filepath.Join(dirB, "beta-p.md"), `---
name: Beta Persona
mode: primary
tools: [read]
description: beta persona
---
beta-p body
`)

	// The same funnel the composition root uses: built-in role files plus the
	// session's own search directories.
	regA := reloadPersonaRegistry(t, dirA)
	regB := reloadPersonaRegistry(t, dirB)
	sessA := NewAgentSession(Init{RoleRegistry: regA})
	sessB := NewAgentSession(Init{RoleRegistry: regB})

	if sessA.RoleRegistry() == sessB.RoleRegistry() {
		t.Fatal("both sessions hold the same role registry — one session's roles would be visible to the other")
	}

	t.Run("each session lists only its own roles and personas", func(t *testing.T) {
		namesA, namesB := sessA.RoleRegistry().Names(), sessB.RoleRegistry().Names()
		if !slices.Contains(namesA, "alpha") {
			t.Errorf("session A registry Names() = %v, missing its own role alpha", namesA)
		}
		if slices.Contains(namesA, "beta") || slices.Contains(namesA, "beta-p") {
			t.Errorf("session A registry Names() = %v, carries a role from session B's directory", namesA)
		}
		if !slices.Contains(namesB, "beta") {
			t.Errorf("session B registry Names() = %v, missing its own role beta", namesB)
		}
		if slices.Contains(namesB, "alpha") || slices.Contains(namesB, "alpha-p") {
			t.Errorf("session B registry Names() = %v, carries a role from session A's directory", namesB)
		}

		personasA, personasB := sessA.PersonaNames(), sessB.PersonaNames()
		if !slices.Contains(personasA, "alpha-p") {
			t.Errorf("session A PersonaNames() = %v, missing its own persona alpha-p", personasA)
		}
		if slices.Contains(personasA, "beta-p") {
			t.Errorf("session A PersonaNames() = %v, carries session B's persona beta-p", personasA)
		}
		if !slices.Contains(personasB, "beta-p") {
			t.Errorf("session B PersonaNames() = %v, missing its own persona beta-p", personasB)
		}
		if slices.Contains(personasB, "alpha-p") {
			t.Errorf("session B PersonaNames() = %v, carries session A's persona alpha-p", personasB)
		}

		descsA := sessA.PersonaDescriptions()
		if descsA["alpha-p"] == "" {
			t.Errorf("session A PersonaDescriptions() = %v, missing its own persona", descsA)
		}
		if _, leaked := descsA["beta-p"]; leaked {
			t.Errorf("session A PersonaDescriptions() = %v, carries session B's persona", descsA)
		}
	})

	t.Run("the other session's role resolves the zero profile", func(t *testing.T) {
		if got := sessA.RoleRegistry().ProfileFor(subagent.SubAgentRole("beta")); !reflect.DeepEqual(got, subagent.RoleProfile{}) {
			t.Errorf("session A ProfileFor(beta) = %+v, want the zero RoleProfile", got)
		}
		if got := sessB.RoleRegistry().ProfileFor(subagent.SubAgentRole("alpha")); !reflect.DeepEqual(got, subagent.RoleProfile{}) {
			t.Errorf("session B ProfileFor(alpha) = %+v, want the zero RoleProfile", got)
		}
		// Control: a session resolves its OWN role for real.
		if got := sessA.RoleRegistry().ProfileFor(subagent.SubAgentRole("alpha")); got.Description != "alpha worker" || !slices.Equal(got.Tools, []string{"read"}) {
			t.Errorf("session A ProfileFor(alpha) = %+v, want its own role's profile", got)
		}
	})

	t.Run("a session cannot switch to the other session's persona", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			sess    *AgentSession
			persona string
		}{
			{"A onto B's persona", sessA, "beta-p"},
			{"B onto A's persona", sessB, "alpha-p"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := tc.sess.SetPersona(tc.persona); err == nil {
					t.Fatalf("SetPersona(%q) succeeded — a persona from another session's role directory must not resolve", tc.persona)
				}
				if got := tc.sess.PersonaName(); got != "" {
					t.Errorf("PersonaName() = %q after a refused switch, want the session's persona unchanged", got)
				}
			})
		}
	})
}
