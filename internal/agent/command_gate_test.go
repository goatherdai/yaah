package agent

import (
	"strconv"
	"testing"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/tools"
)

func newCommandGateTestLoop(mode string, subagent bool) *Loop {
	reg := tools.NewEmptyRegistry()
	// Register explicitly so the AST authorization tests are platform-neutral;
	// no command is executed in this file.
	reg.Register(&tools.BashTool{})
	return newTestLoopFromSpec(loopSpec{
		Registry: reg,
		Config: LoopConfig{
			ApprovalMode: mode,
			ToolsLevel:   FullTools,
			IsSubAgent:   subagent,
		},
	})
}

func TestAuthorizeCommandGateTriState(t *testing.T) {
	for _, tc := range []struct {
		name          string
		mode          string
		command       string
		rules         permissions.Rules
		wantGate      pipeline.GateDecision
		wantOrigin    pipeline.RuleOrigin
		wantHumanOnly bool
		wantGrant     bool
	}{
		{
			name: "confident safe command keeps ordinary allow posture", mode: "allow", command: "echo hi",
			wantGate: pipeline.GatePass, wantOrigin: pipeline.OriginNone,
		},
		{
			name: "strict allow prefix returns ordinary allow", mode: "allow", command: "git status --short",
			rules: permissions.Rules{
				{Tool: "bash", Resource: "*", Effect: permissions.Deny},
				{Tool: "bash", Resource: "git status", Effect: permissions.AllowPrefix},
			},
			wantGate: pipeline.GatePass, wantOrigin: pipeline.OriginNone,
		},
		{
			name: "strict allow prefix does not inherit by a chain", mode: "allow", command: "git status; echo hi",
			rules: permissions.Rules{
				{Tool: "bash", Resource: "*", Effect: permissions.Deny},
				{Tool: "bash", Resource: "git status", Effect: permissions.AllowPrefix},
			},
			wantGate: pipeline.GateDeny, wantOrigin: pipeline.OriginRuleset,
		},
		{
			name: "strict allow prefix does not preapprove dangerous bash", mode: "ask", command: "git status --short",
			rules:    permissions.Rules{{Tool: "bash", Resource: "git status", Effect: permissions.AllowPrefix}},
			wantGate: pipeline.GateAsk, wantOrigin: pipeline.OriginDanger,
		},
		{
			name: "uncertain command passes under explicit allow", mode: "allow", command: "echo $(id)",
			wantGate: pipeline.GatePass, wantOrigin: pipeline.OriginNone, wantHumanOnly: true, wantGrant: true,
		},
		{
			name: "uncertain command asks under ask posture", mode: "ask", command: "echo $(id)",
			wantGate: pipeline.GateAsk, wantOrigin: pipeline.OriginCommandGate, wantHumanOnly: true, wantGrant: true,
		},
		{
			name: "ungrouped power argument passes under explicit allow", mode: "allow", command: "ssh buildhost shutdown",
			wantGate: pipeline.GatePass, wantOrigin: pipeline.OriginNone, wantHumanOnly: true, wantGrant: true,
		},
		{
			name: "git execution argument passes under explicit allow", mode: "allow", command: "git bisect run shutdown",
			wantGate: pipeline.GatePass, wantOrigin: pipeline.OriginNone, wantHumanOnly: true, wantGrant: true,
		},
		{
			name: "strict allow prefix cannot clear command uncertainty under ask", mode: "ask", command: "git status $(id)",
			rules:      permissions.Rules{{Tool: "bash", Resource: "git status", Effect: permissions.AllowPrefix}},
			wantGate:   pipeline.GateAsk,
			wantOrigin: pipeline.OriginCommandGate, wantHumanOnly: true, wantGrant: true,
		},
		{
			name: "uncertain command remains terminal under deny", mode: "deny", command: "echo $(id)",
			wantGate: pipeline.GateDeny, wantOrigin: pipeline.OriginDanger, wantHumanOnly: true, wantGrant: true,
		},
		{
			name: "ruleset deny is stricter than command ask", mode: "allow", command: "echo $(id)",
			rules:      permissions.Rules{{Tool: "bash", Effect: permissions.Deny}},
			wantGate:   pipeline.GateDeny,
			wantOrigin: pipeline.OriginRuleset, wantHumanOnly: true, wantGrant: true,
		},
		{
			name: "certain deny preserves allow posture for tool double gate", mode: "allow", command: "rm -rf /",
			wantGate: pipeline.GatePass, wantOrigin: pipeline.OriginNone, wantHumanOnly: true,
		},
		{
			name: "certain deny preserves ordinary ask posture", mode: "ask", command: "rm -rf /",
			wantGate: pipeline.GateAsk, wantOrigin: pipeline.OriginDanger, wantHumanOnly: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newCommandGateTestLoop(tc.mode, false)
			l.Config.Permissions = tc.rules
			d := l.Authorize("bash", `{"command":`+strconv.Quote(tc.command)+`}`)
			if d.Gate != tc.wantGate {
				t.Errorf("gate = %v, want %v", d.Gate, tc.wantGate)
			}
			if d.Origin != tc.wantOrigin {
				t.Errorf("origin = %v (%s), want %v", d.Origin, d.Origin, tc.wantOrigin)
			}
			if d.HumanOnly != tc.wantHumanOnly {
				t.Errorf("HumanOnly = %v, want %v", d.HumanOnly, tc.wantHumanOnly)
			}
			if d.GrantRequired != tc.wantGrant {
				t.Errorf("GrantRequired = %v, want %v", d.GrantRequired, tc.wantGrant)
			}
		})
	}
}

func TestAuthorizeWakeCommandResources(t *testing.T) {
	reg := tools.NewEmptyRegistry()
	reg.Register(&tools.WatchTool{})
	reg.Register(&tools.WaitForTool{})
	newLoop := func(mode string, rules permissions.Rules) *Loop {
		return newTestLoopFromSpec(loopSpec{Registry: reg, Config: LoopConfig{ApprovalMode: mode, ToolsLevel: FullTools, Permissions: rules}})
	}

	for _, tool := range []string{"watch", "wait_for"} {
		t.Run(tool+" command deny rule", func(t *testing.T) {
			args := `{"on":"command:git push origin main"}`
			if tool == "watch" {
				args = `{"action":"arm","on":"command:git push origin main"}`
			}
			l := newLoop("allow", permissions.Rules{{Tool: tool, Resource: "git push*", Effect: permissions.Deny}})
			d := l.Authorize(tool, args)
			if d.Resource != "git push origin main" || d.Gate != pipeline.GateDeny || d.Origin != pipeline.OriginRuleset {
				t.Fatalf("decision = %+v, want command resource and ruleset deny", d)
			}
		})
	}

	t.Run("uncertain wait asks even under allow", func(t *testing.T) {
		l := newLoop("allow", nil)
		d := l.Authorize("wait_for", `{"on":"command:echo $(id)"}`)
		if d.Gate != pipeline.GateAsk || !d.HumanOnly || !d.GrantRequired {
			t.Fatalf("decision = %+v, want human-only grant-requiring ask", d)
		}
	})
}

func TestResourceForWrappedToolWithoutExtractorKeepsLegacyFallback(t *testing.T) {
	reg := tools.NewEmptyRegistry()
	reg.Register(tools.NewRecordingTool(&tools.BashTool{}, nil))
	l := newTestLoopFromSpec(loopSpec{Registry: reg, Config: LoopConfig{ToolsLevel: FullTools}})
	args := `{"command":"git push origin main"}`
	if got := l.resourceFor("bash", args); got != "git push origin main" {
		t.Fatalf("wrapped resource = %q, want legacy command resource", got)
	}
}

func TestAuthorizeCommandGateSkipsSavedAllow(t *testing.T) {
	for _, command := range []string{"echo $(id)", "rm -rf /"} {
		t.Run(command, func(t *testing.T) {
			l := newCommandGateTestLoop("ask", false)
			consulted := 0
			l.Config.SavedAllow = func(name, resource string) bool {
				consulted++
				return true
			}
			d := l.Authorize("bash", `{"command":`+strconv.Quote(command)+`}`)
			if d.Gate != pipeline.GateAsk {
				t.Errorf("gate = %v, want ask", d.Gate)
			}
			if consulted != 0 {
				t.Errorf("saved allow consulted %d times for human-only command", consulted)
			}
		})
	}

	t.Run("ordinary confident command still uses saved allow", func(t *testing.T) {
		l := newCommandGateTestLoop("ask", false)
		consulted := 0
		l.Config.SavedAllow = func(name, resource string) bool {
			consulted++
			return true
		}
		d := l.Authorize("bash", `{"command":"echo hi"}`)
		if d.Gate != pipeline.GatePass || consulted != 1 {
			t.Errorf("gate = %v, consultations = %d; want pass and one", d.Gate, consulted)
		}
	})
}

func TestAdmitToolCommandGrant(t *testing.T) {
	const uncertain = `{"command":"echo $(id)"}`
	l := newCommandGateTestLoop("ask", false)
	if ok, err := l.admitTool("bash", uncertain); ok || err == nil {
		t.Fatalf("uncertain command dispatched without a grant: (%v, %v)", ok, err)
	}
	if ok, err := l.admitToolGrant("bash", uncertain, true); !ok || err != nil {
		t.Fatalf("exact grant did not admit uncertain command: (%v, %v)", ok, err)
	}

	sub := newCommandGateTestLoop("ask", true)
	if ok, err := sub.admitToolGrant("bash", uncertain, true); ok || err == nil {
		t.Fatalf("sub-agent ask dispatched even with a grant: (%v, %v)", ok, err)
	}

	allowed := newCommandGateTestLoop("allow", false)
	if ok, err := allowed.admitTool("bash", uncertain); !ok || err != nil {
		t.Fatalf("explicit allow refused uncertain command at dispatch: (%v, %v)", ok, err)
	}

	// A certain deny does not become a new auth-layer deny under allow; the
	// tool's own execution gate remains the terminal enforcement point.
	certain := newCommandGateTestLoop("allow", false)
	if ok, err := certain.admitToolGrant("bash", `{"command":"rm -rf /"}`, true); !ok || err != nil {
		t.Fatalf("certain deny changed the existing dispatch posture: (%v, %v)", ok, err)
	}
}
