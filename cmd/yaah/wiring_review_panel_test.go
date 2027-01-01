package yaah

// wiring_review_panel_test.go pins yaah-vmaz: review_panel must be
// registered AND belt-admitted exactly when the retained lane is live —
// the session shape that seals the proposals the panel reviews. The
// original wiring registered the tool but never admitted it, so the
// curated default (which does not name review_panel) refused it and
// default-config retained sessions never saw the schema. The Admit lives
// at the registration site (the supervise pattern) so sessions without
// the lane pay no floor cost; the no-lane branch keeps the name known
// for the mountable "proposal" family instead.

import (
	"testing"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/tools"
)

func TestReviewPanelAdmittedWithRetainedLane(t *testing.T) {
	cfg := &config.Config{}
	ws := &workspaceStage{cwd: t.TempDir()}
	tr, err := buildToolRegistry(cfg, SessionOptions{}, ws, subagent.Persona{}, nil)
	if err != nil {
		t.Fatalf("buildToolRegistry: %v", err)
	}
	// The proposal/review_panel block lives inside the scopeMgr guard: a
	// live scope manager is part of the retained-lane session shape.
	gh := goatherdResult{scopeMgr: &goatherd.ScopeManager{}}
	sup := supervisionResult{taskTool: &tools.DelegateTool{Retained: &dispatch.RetainedRuntime{}}}
	registerSubAgentTools(cfg, tr, "", gh, sup)

	if tr.reg.Get("review_panel") == nil {
		t.Error("a retained-lane session must hold review_panel; the lane seals the proposals it reviews")
	}
	if !tr.belt.Allows("review_panel") {
		t.Error("review_panel must be belt-admitted at its registration site (the supervise pattern); registered-but-refused is invisible to the session")
	}
}

func TestReviewPanelGateClosedWithoutRetainedLane(t *testing.T) {
	cfg := &config.Config{}
	ws := &workspaceStage{cwd: t.TempDir()}
	tr, err := buildToolRegistry(cfg, SessionOptions{}, ws, subagent.Persona{}, nil)
	if err != nil {
		t.Fatalf("buildToolRegistry: %v", err)
	}
	gh := goatherdResult{scopeMgr: &goatherd.ScopeManager{}}
	sup := supervisionResult{taskTool: &tools.DelegateTool{}}
	registerSubAgentTools(cfg, tr, "", gh, sup)

	if tr.reg.Get("review_panel") != nil {
		t.Error("gate leaked: a session with no retained lane and no work units seals no proposals, so it must not hold review_panel")
	}
	if !tr.belt.Knows("review_panel") {
		t.Error("the no-lane branch must keep review_panel known on the belt: it rides the mountable proposal family there")
	}
}
