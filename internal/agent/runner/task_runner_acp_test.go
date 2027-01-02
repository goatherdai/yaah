package runner

import (
	"context"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/tools/substrate"
)

func TestResolveDispatchRouteACPBackend(t *testing.T) {
	opts := taskRunnerOpts{
		roles: testRoles(),
		subCfg: config.SubAgentConfig{Roles: map[string]config.RoleConfig{
			"developer": {Backend: "acp", ACPAgent: "vibe"},
		}},
	}
	route := resolveDispatchRoute(opts, "developer", tools.SubAgentParams{}, subagent.RoleProfile{})
	if route.backend != "acp" || route.agent != "vibe" {
		t.Fatalf("route = %+v, want backend acp / agent vibe", route)
	}
}

func TestMakeTaskRunnerACPBackend(t *testing.T) {
	called := false
	var seenParams tools.SubAgentParams
	opts := taskRunnerOpts{
		roles:       testRoles(),
		outputLimit: 7,
		subCfg: config.SubAgentConfig{Roles: map[string]config.RoleConfig{
			"developer": {Backend: "acp", ACPAgent: "vibe"},
		}},
		resolveTaskRunner: func(backend, agent string) tools.TaskRunner {
			if backend != "acp" || agent != "vibe" {
				t.Fatalf("resolver got %q/%q", backend, agent)
			}
			return func(_ context.Context, _ jobs.SubAgentRun, prompt string, params tools.SubAgentParams) (jobs.SubAgentResult, error) {
				called = true
				seenParams = params
				return jobs.SubAgentResult{Text: "ACP:" + prompt}, nil
			}
		},
	}
	run := makeTaskRunner(opts, 1)
	got, err := run(context.Background(), jobs.SubAgentRun{}, "hi", tools.SubAgentParams{Role: "developer"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !called || got.Text != "ACP:hi" {
		t.Fatalf("called=%v text=%q", called, got.Text)
	}
	if seenParams.OutputLimit != 7 {
		t.Fatalf("ACP runner saw output limit %d, want resolved cap 7", seenParams.OutputLimit)
	}
}

func TestMakeTaskRunnerACPUsesWorkspaceWorkdir(t *testing.T) {
	var seen tools.SubAgentParams
	opts := taskRunnerOpts{
		roles:         testRoles(),
		pathValidator: &substrate.PathValidator{WorkDir: "/session/worktree"},
		subCfg: config.SubAgentConfig{Roles: map[string]config.RoleConfig{
			"developer": {Backend: "acp", ACPAgent: "vibe"},
		}},
		resolveTaskRunner: func(backend, agent string) tools.TaskRunner {
			return func(_ context.Context, _ jobs.SubAgentRun, _ string, params tools.SubAgentParams) (jobs.SubAgentResult, error) {
				seen = params
				return jobs.SubAgentResult{Text: "ok"}, nil
			}
		},
	}
	run := makeTaskRunner(opts, 1)
	if _, err := run(context.Background(), jobs.SubAgentRun{}, "hi", tools.SubAgentParams{Role: "developer"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if seen.Workdir != "/session/worktree" {
		t.Fatalf("ACP runner workdir = %q, want the session workspace", seen.Workdir)
	}
}

type workdirWorkspace struct {
	substrate.Workspace
	dir   string
	local bool
}

func (w workdirWorkspace) WorkDir() string         { return w.dir }
func (w workdirWorkspace) Local() bool             { return w.local }
func (w workdirWorkspace) Shell() (string, string) { return "sh", "-c" }

func TestMakeTaskRunnerACPPrefersWorkspaceWorkdir(t *testing.T) {
	var seen tools.SubAgentParams
	opts := taskRunnerOpts{
		roles:         testRoles(),
		workspace:     workdirWorkspace{dir: "/sandbox/workspace", local: true},
		pathValidator: &substrate.PathValidator{WorkDir: "/host/worktree"},
		subCfg: config.SubAgentConfig{Roles: map[string]config.RoleConfig{
			"developer": {Backend: "acp", ACPAgent: "vibe"},
		}},
		resolveTaskRunner: func(backend, agent string) tools.TaskRunner {
			return func(_ context.Context, _ jobs.SubAgentRun, _ string, params tools.SubAgentParams) (jobs.SubAgentResult, error) {
				seen = params
				return jobs.SubAgentResult{Text: "ok"}, nil
			}
		},
	}
	run := makeTaskRunner(opts, 1)
	if _, err := run(context.Background(), jobs.SubAgentRun{}, "hi", tools.SubAgentParams{Role: "developer"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if seen.Workdir != "/sandbox/workspace" {
		t.Fatalf("ACP runner workdir = %q, want the sandbox workspace", seen.Workdir)
	}
}

func TestMakeTaskRunnerACPRefusesProposalLane(t *testing.T) {
	opts := taskRunnerOpts{
		roles: testRoles(),
		subCfg: config.SubAgentConfig{Roles: map[string]config.RoleConfig{
			"developer": {Backend: "acp", ACPAgent: "vibe"},
		}},
		resolveTaskRunner: func(backend, agent string) tools.TaskRunner {
			return func(context.Context, jobs.SubAgentRun, string, tools.SubAgentParams) (jobs.SubAgentResult, error) {
				return jobs.SubAgentResult{Text: "ok"}, nil
			}
		},
	}
	run := makeTaskRunner(opts, 1)
	// A background job has no lane on ctx; the concrete lane must ride in
	// SubAgentParams so the guard still fires.
	_, err := run(context.Background(), jobs.SubAgentRun{}, "hi", tools.SubAgentParams{
		Role: "developer", Lane: "retained", DispatchLane: string(dispatch.LaneProposal),
	})
	if err == nil {
		t.Fatal("proposal lane must be refused for an ACP backend")
	}
}

func TestMakeTaskRunnerACPAllowsRetainedReportLane(t *testing.T) {
	opts := taskRunnerOpts{
		roles: testRoles(),
		subCfg: config.SubAgentConfig{Roles: map[string]config.RoleConfig{
			"developer": {Backend: "acp", ACPAgent: "vibe"},
		}},
		resolveTaskRunner: func(backend, agent string) tools.TaskRunner {
			return func(context.Context, jobs.SubAgentRun, string, tools.SubAgentParams) (jobs.SubAgentResult, error) {
				return jobs.SubAgentResult{Text: "ok"}, nil
			}
		},
	}
	run := makeTaskRunner(opts, 1)
	if _, err := run(context.Background(), jobs.SubAgentRun{}, "hi", tools.SubAgentParams{
		Role: "developer", Lane: "retained", DispatchLane: string(dispatch.LaneReport),
	}); err != nil {
		t.Fatalf("report lane on a retained world should be allowed: %v", err)
	}
}

func TestMakeTaskRunnerACPRefusesNonLocalWorkspace(t *testing.T) {
	opts := taskRunnerOpts{
		roles:     testRoles(),
		workspace: workdirWorkspace{dir: "/container/workspace", local: false},
		subCfg: config.SubAgentConfig{Roles: map[string]config.RoleConfig{
			"developer": {Backend: "acp", ACPAgent: "vibe"},
		}},
		resolveTaskRunner: func(backend, agent string) tools.TaskRunner {
			return func(context.Context, jobs.SubAgentRun, string, tools.SubAgentParams) (jobs.SubAgentResult, error) {
				return jobs.SubAgentResult{Text: "ok"}, nil
			}
		},
	}
	run := makeTaskRunner(opts, 1)
	if _, err := run(dispatch.WithLane(context.Background(), dispatch.LaneReport), jobs.SubAgentRun{}, "hi", tools.SubAgentParams{Role: "developer"}); err == nil {
		t.Fatal("a container workdir must not be handed to a host child process")
	}
}

func TestMakeTaskRunnerMissingACPAgentFailsClosed(t *testing.T) {
	opts := taskRunnerOpts{
		roles: testRoles(),
		subCfg: config.SubAgentConfig{Roles: map[string]config.RoleConfig{
			"developer": {Backend: "acp", ACPAgent: "missing"},
		}},
		resolveTaskRunner: func(backend, agent string) tools.TaskRunner { return nil },
	}
	run := makeTaskRunner(opts, 1)
	if _, err := run(context.Background(), jobs.SubAgentRun{}, "hi", tools.SubAgentParams{Role: "developer"}); err == nil {
		t.Fatal("unknown ACP agent should fail closed")
	}
}
