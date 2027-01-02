package agent

import (
	"slices"
	"testing"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/tools"
)

func TestBuildPipeline_SubAgentUsesSubAgentPipeline(t *testing.T) {
	l := newTestLoopFromSpec(loopSpec{
		CtxMgr: &ContextManager{},
		Config: LoopConfig{IsSubAgent: true, SessionID: "sub-test"},
	})

	names := l.buildPipeline().MiddlewareNames()

	want := pipeline.SubAgentPipelineNames()
	if len(names) != len(want) {
		t.Fatalf("sub-agent pipeline names = %v, want %v", names, want)
	}
	for i, name := range want {
		if names[i] != name {
			t.Errorf("sub-agent pipeline[%d] = %q, want %q", i, names[i], name)
		}
	}

	for _, name := range []string{"steer", "followup", "approval", "compaction", "loop_detection", "conflict_detect"} {
		if slices.Contains(names, name) {
			t.Errorf("sub-agent pipeline should not contain orchestrator middleware %q", name)
		}
	}
}

func TestBuildPipeline_SharesToolConcurrencyInstance(t *testing.T) {
	l := newTestLoopFromSpec(loopSpec{
		CtxMgr: &ContextManager{},
		Config: LoopConfig{MaxToolConcurrency: 4},
	})
	if l.toolConcurrency == nil {
		t.Fatal("constructor did not create toolConcurrency")
	}
	p := l.buildPipeline()
	mw := p.Find("tool_concurrency")
	if mw == nil {
		t.Fatal("pipeline missing tool_concurrency")
	}
	if mw != pipeline.Middleware(l.toolConcurrency) {
		t.Error("pipeline tool_concurrency is not the Loop's semaphore instance")
	}
}

func TestToPipelineConfig_ApprovalHooksWired(t *testing.T) {
	l := newTestLoopFromSpec(loopSpec{
		CtxMgr:    &ContextManager{},
		Registry:  tools.NewRegistry(),
		Config:    LoopConfig{ApprovalMode: "ask"},
		ApproveFn: func(string, string) bool { return true },
	})
	cfg := l.toPipelineConfig()
	if cfg.ApprovalAuthorize == nil || cfg.ApprovalApprove == nil || cfg.ApprovalEmitDeny == nil {
		t.Fatal("approval callbacks not wired into PipelineConfig")
	}
	if got := cfg.ApprovalAuthorize("bash", "{}").Gate; got != pipeline.GateAsk {
		t.Errorf("authorize should flag bash (implements DangerClassifier) as asking under the default approval posture; got %v", got)
	}
	if got := cfg.ApprovalAuthorize("read", "{}").Gate; got != pipeline.GatePass {
		t.Errorf("authorize should pass read; got %v", got)
	}
	// With no approval surface the prompt is not wired at all: the
	// middleware denies asks as unavailable instead of reporting a user
	// refusal nobody made (yaah-jft9).
	headless := (newTestLoopFromSpec(loopSpec{CtxMgr: &ContextManager{}})).toPipelineConfig()
	if headless.ApprovalApprove != nil {
		t.Error("a loop without an approval surface must not wire ApprovalApprove")
	}
}

func TestBuildPipeline_OrchestratorUsesDefault(t *testing.T) {
	l := newTestLoopFromSpec(loopSpec{CtxMgr: &ContextManager{}})

	names := l.buildPipeline().MiddlewareNames()

	if !slices.Contains(names, "goatherd_trace") {
		t.Error("orchestrator pipeline must include goatherd_trace so the session transcript is durable")
	}
	for _, name := range []string{"steer", "followup", "compaction", "approval", "inline_limit", "tool_concurrency", "loop_detection", "conflict_detect"} {
		if !slices.Contains(names, name) {
			t.Errorf("orchestrator pipeline missing default middleware %q", name)
		}
	}
}
