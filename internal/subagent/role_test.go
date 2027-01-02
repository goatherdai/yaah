package subagent

import (
	"testing"
)

func TestRoleProfileFor(t *testing.T) {
	t.Run("unknown role is zero-value (no tools)", func(t *testing.T) {
		p := NewRoleRegistry().ProfileFor(SubAgentRole("bogus"))
		if len(p.Tools) != 0 {
			t.Errorf("unknown role should fall back to zero-value profile, got %v", p.Tools)
		}
		if contains(p.Tools, "delegate") {
			t.Error("unknown role should not be spawn-capable")
		}
	})

	t.Run("no registry is zero-value for every role", func(t *testing.T) {
		var reg *RoleRegistry
		if p := reg.ProfileFor(SubAgentRole("analyst")); len(p.Tools) != 0 {
			t.Errorf("no registry: expected zero-value profile, got %v", p.Tools)
		}
	})
}

func TestRoleGuidance(t *testing.T) {
	reg := NewRoleRegistry()
	if g := reg.Guidance(SubAgentRole("bogus")); g != "" {
		t.Errorf("Guidance(bogus) should be empty, got %q", g)
	}
	var nilReg *RoleRegistry
	if g := nilReg.Guidance(SubAgentRole("analyst")); g != "" {
		t.Errorf("no registry: Guidance should be empty, got %q", g)
	}
}

func TestRoleDisplayNameFallback(t *testing.T) {
	if got := NewRoleRegistry().RoleDisplayName(SubAgentRole("custom_role")); got != "custom_role" {
		t.Errorf("display name should fall back to the role identifier, got %q", got)
	}
	var nilReg *RoleRegistry
	if got := nilReg.RoleDisplayName(SubAgentRole("custom_role")); got != "custom_role" {
		t.Errorf("nil registry: display name should fall back to the role identifier, got %q", got)
	}
}

func contains(slice []string, want string) bool {
	for _, s := range slice {
		if s == want {
			return true
		}
	}
	return false
}
