package supervision

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/supervisionapi"
)

func TestRootScopes(t *testing.T) {
	roots := NewRootScopes("scope:wu:b", "", "scope:session")
	if !roots.Contains("scope:wu:b") || !roots.Contains("scope:session") {
		t.Error("constructor did not keep the supplied IDs")
	}
	if roots.Contains("") || roots.Contains("scope:child") {
		t.Error("empty and unknown IDs should not be protected")
	}
	roots.Add("scope:wu:a")
	want := []string{"scope:session", "scope:wu:a", "scope:wu:b"}
	got := roots.IDs()
	if len(got) != len(want) {
		t.Fatalf("IDs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("IDs = %v, want %v", got, want)
		}
	}
	var nilSet *RootScopes
	if nilSet.Contains("scope:anything") || len(nilSet.IDs()) != 0 {
		t.Error("nil set must protect nothing")
	}
}

func TestRootScopesConcurrentAccess(t *testing.T) {
	roots := NewRootScopes()
	done := make(chan struct{})
	go func() {
		for range 100 {
			roots.Add("scope:wu:alpha")
		}
		close(done)
	}()
	for range 100 {
		_ = roots.Contains("scope:wu:alpha")
		_ = roots.IDs()
	}
	<-done
	if !roots.Contains("scope:wu:alpha") {
		t.Error("concurrent Add/Contains lost the protected root")
	}
}

func TestBatchConfigProtectsWorkUnitRoots(t *testing.T) {
	cfg := BatchConfig{
		RootScopeID: "scope:session",
		RootScopes:  NewRootScopes("scope:wu:alpha"),
	}
	for _, id := range []string{"scope:session", "scope:wu:alpha"} {
		if !cfg.isRootScope(id) {
			t.Errorf("%s should be a protected root", id)
		}
	}
	if cfg.isRootScope("scope:child") {
		t.Error("a subagent scope must not be a protected root")
	}
	roots := cfg.rootScopes()
	if !roots.Contains("scope:session") || !roots.Contains("scope:wu:alpha") {
		t.Errorf("merged roots = %v", roots.IDs())
	}

	snap := supervisionapi.Snapshot{Agents: []supervisionapi.AgentSnapshot{
		{ScopeID: "scope:session", StillRunning: true},
		{ScopeID: "scope:wu:alpha", StillRunning: true},
		{ScopeID: "scope:child", StillRunning: true},
	}}
	members := membersOf(snap, roots)
	if _, ok := members["scope:child"]; !ok || len(members) != 1 {
		t.Errorf("members = %v, want only scope:child", members)
	}
}

func TestReaperProtectsWorkUnitRoots(t *testing.T) {
	r := NewReaper(nil, NewRegistry(), "scope:session", 0)
	r.ProtectRootScopes("scope:wu:alpha", "scope:wu:beta")
	live := strings.Join(r.liveSet(), ",")
	for _, id := range []string{"scope:session", "scope:wu:alpha", "scope:wu:beta"} {
		if !strings.Contains(live, id) {
			t.Errorf("liveSet = %q, missing %s", live, id)
		}
	}
}

func TestServiceProtectsWorkUnitRoots(t *testing.T) {
	s := &Service{rootScopeID: "scope:session", rootScopes: NewRootScopes()}
	s.ProtectRootScopes("scope:wu:alpha")
	if !s.isRootScope("scope:session") || !s.isRootScope("scope:wu:alpha") {
		t.Error("session and work-unit roots must both be protected")
	}
	if s.isRootScope("scope:child") {
		t.Error("a subagent scope must not be protected")
	}
}
