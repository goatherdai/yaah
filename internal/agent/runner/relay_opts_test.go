package runner

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/coop"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/tools"
)

// relay_opts pins the coop relay's wiring boundary (yaah-cny5): the default
// posture has no relay at all, a role opts in by naming it, and the tool a
// dispatch gets is bound to that dispatch's own address so two workers cannot
// post as each other.

// relayOpts is the minimum a registry build needs: containment off keeps the
// test off the platform jail.
func relayOpts(bus *coop.Bus, relayID string) taskRunnerOpts {
	return taskRunnerOpts{
		roles:   testRoles(),
		subCfg:  config.SubAgentConfig{Containment: "off"},
		coop:    bus,
		relayID: relayID,
	}
}

func TestBuildSubAgentRegistry_RelayBoundToTheDispatchAddress(t *testing.T) {
	initTestRoles(t)
	bus := coop.NewBus()
	addr := bus.Join("developer")
	profile := subagent.RoleProfileFor("developer")
	if !profileWantsRelay(profile) {
		t.Fatalf("the developer role no longer opts in to the relay; tools = %v", profile.Tools)
	}
	reg, _, err := buildSubAgentRegistry(relayOpts(bus, addr), profile, "developer", 0, t.TempDir())
	if err != nil {
		t.Fatalf("buildSubAgentRegistry: %v", err)
	}
	tool := reg.Get("relay")
	if tool == nil {
		t.Fatal("relay is not registered on the coop arm")
	}
	rt, ok := tool.(*tools.RelayTool)
	if !ok {
		t.Fatalf("relay tool is %T, want *tools.RelayTool", tool)
	}
	if rt.From != addr {
		t.Errorf("relay From = %q, want this dispatch's address %q", rt.From, addr)
	}
	if rt.Bus == nil {
		t.Error("relay has no bus")
	}
}

// TestBuildSubAgentRegistry_NoRelayWithoutTheArm is the default-posture pin: no
// bus, no tool, exactly the pre-cny5 registry.
func TestBuildSubAgentRegistry_NoRelayWithoutTheArm(t *testing.T) {
	initTestRoles(t)
	reg, _, err := buildSubAgentRegistry(relayOpts(nil, ""), subagent.RoleProfileFor("developer"), "developer", 0, t.TempDir())
	if err != nil {
		t.Fatalf("buildSubAgentRegistry: %v", err)
	}
	if tool := reg.Get("relay"); tool != nil {
		t.Fatalf("relay is registered with the coop arm off: %T", tool)
	}
	if reg.Get("read") == nil {
		t.Error("read is missing, so the profile was dropped wholesale")
	}
}

// TestBuildSubAgentRegistry_RelayRequiresRoleOptIn: a bus exists, but a role
// that did not name `relay` does not get it.
func TestBuildSubAgentRegistry_RelayRequiresRoleOptIn(t *testing.T) {
	bus := coop.NewBus()
	addr := bus.Join("analyst")
	reg, _, err := buildSubAgentRegistry(relayOpts(bus, addr),
		subagent.RoleProfile{Specialty: "analyst", Tools: []string{"read"}}, "analyst", 0, t.TempDir())
	if err != nil {
		t.Fatalf("buildSubAgentRegistry: %v", err)
	}
	if tool := reg.Get("relay"); tool != nil {
		t.Fatalf("a role that did not opt in got the relay: %T", tool)
	}
}

// TestRelayIsNotAHostNetworkTool pins the reason a deny_all dispatch — the coop
// arm's own configuration — still coordinates: the relay is not in the host
// network set, so the egress filter does not drop it.
func TestRelayIsNotAHostNetworkTool(t *testing.T) {
	if tools.LeafToolUsesHostNetwork("relay") {
		t.Fatal("relay is marked as a host-network tool; it makes no network call and must survive a restrictive egress posture")
	}
}

func TestSubAgentSysPromptNamesTheRelayAddress(t *testing.T) {
	initTestRoles(t)
	bus := coop.NewBus()
	addr := bus.Join("developer")
	profile := subagent.RoleProfileFor("developer")
	got := buildSubAgentSysPrompt(relayOpts(bus, addr), "developer", profile, false, "", nil)
	if !strings.Contains(got, addr) {
		t.Fatalf("the sub-agent prompt does not name its relay address %q", addr)
	}
	if !strings.Contains(got, "## Relay") {
		t.Fatal("the sub-agent prompt has no relay block")
	}

	// Arm off: no block, and certainly no address. A worker must never be told
	// it can coordinate when nothing is wired.
	off := buildSubAgentSysPrompt(relayOpts(nil, ""), "developer", profile, false, "", nil)
	if strings.Contains(off, "## Relay") || strings.Contains(off, addr) {
		t.Fatal("the prompt advertises a relay on a run with no relay")
	}

	// A role that did not opt in gets no block even when the arm is on.
	other := buildSubAgentSysPrompt(relayOpts(bus, addr),
		"analyst", subagent.RoleProfile{Specialty: "analyst", Tools: []string{"read"}}, false, "", nil)
	if strings.Contains(other, "## Relay") {
		t.Fatal("a role that did not opt in was told about the relay")
	}
}

// TestNewDelegateTool_ExposesTheCoopBus pins the bench's reach on the relay
// (yaah-cny5): the bus the runner creates for the arm is readable from the tool
// the composition root already holds, and nil — never an empty bus — is what
// says the arm was off. Without this the bus's transcript has no reachable
// caller and the arm cannot be measured at all.
func TestNewDelegateTool_ExposesTheCoopBus(t *testing.T) {
	initTestRoles(t)
	on := NewDelegateTool(DelegateToolOpts{SubCfg: config.SubAgentConfig{Coop: true}})
	bus := on.CoopBus()
	if bus == nil {
		t.Fatal("the coop arm is on but the tool exposes no relay bus")
	}
	// The exposed handle is the bus the dispatches join, not a copy of it: a
	// join made through the transcript's handle is on the same bus.
	addr := bus.Join("developer")
	if !bus.Has(addr) {
		t.Fatalf("the exposed bus does not carry the join %q", addr)
	}

	if off := NewDelegateTool(DelegateToolOpts{}); off.CoopBus() != nil {
		t.Fatal("the coop arm is off but the tool exposes a bus")
	}

	injected := coop.NewBus()
	if got := NewDelegateTool(DelegateToolOpts{CoopBus: injected}).CoopBus(); got != injected {
		t.Fatal("an injected bus is not the one the tool exposes")
	}
}

// TestBuildSubAgentRegistry_TodoWriteRefusedForSubAgents pins yaah-dax8
// AC5: the todo list is host-session state, so a role profile that names
// todowrite anyway gets nothing for it — the rest of the profile survives.
func TestBuildSubAgentRegistry_TodoWriteRefusedForSubAgents(t *testing.T) {
	reg, _, err := buildSubAgentRegistry(relayOpts(nil, ""),
		subagent.RoleProfile{Specialty: "developer", Tools: []string{"todowrite", "read"}},
		"developer", 0, t.TempDir())
	if err != nil {
		t.Fatalf("buildSubAgentRegistry: %v", err)
	}
	if reg.Get("todowrite") != nil {
		t.Fatal("todowrite is registered for a sub-agent; the host session owns the list")
	}
	if reg.Get("read") == nil {
		t.Fatal("read is missing, so the rest of the profile was dropped wholesale")
	}
}
