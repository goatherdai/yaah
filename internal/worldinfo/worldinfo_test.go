package worldinfo

import (
	"runtime"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
)

func TestStatusIsZero(t *testing.T) {
	if !(Status{}).IsZero() {
		t.Fatal("zero Status must report IsZero")
	}
	if (Status{Backend: "local"}).IsZero() {
		t.Fatal("populated Status must not report IsZero")
	}
	if !(Status{WorkUnitRepos: []string{}}).IsZero() {
		t.Fatal("empty work-unit repos must not make Status non-zero")
	}
	if (Status{WorkUnitRepos: []string{"/repo/a"}}).IsZero() {
		t.Fatal("a work-unit repo must make Status non-zero")
	}
}

func TestDeriveLocalDefault(t *testing.T) {
	s := Derive(&config.Config{}, "", false)
	if s.Backend != config.BackendLocal {
		t.Fatalf("Backend = %q, want local", s.Backend)
	}
	if s.Isolated {
		t.Fatal("Isolated = true, want false")
	}
	if s.Root != "" {
		t.Fatalf("Root = %q, want unrestricted", s.Root)
	}
	if s.Mode != "retained" || s.Containment != "auto" || s.Network != "allow_all" {
		t.Fatalf("defaults = %+v", s)
	}
	if s.WorldReq != "auto" {
		t.Fatalf("WorldReq = %q, want auto", s.WorldReq)
	}
	if s.ProposalWorld != "worktree" || s.ReportWorld != "worktree" {
		t.Fatalf("resolved = proposal %q report %q, want worktree/worktree", s.ProposalWorld, s.ReportWorld)
	}
	if s.Degraded {
		t.Fatalf("Degraded = true on the default local session: %+v", s)
	}
}

func TestDeriveWorkspaceRoot(t *testing.T) {
	s := Derive(&config.Config{}, "/tmp/agent-root", false)
	if s.Root != "/tmp/agent-root" {
		t.Fatalf("Root = %q, want the --workspace path", s.Root)
	}
}

func TestDeriveIsolated(t *testing.T) {
	cfg := &config.Config{}
	cfg.Workspace.Backend = config.BackendContainerd
	cfg.Workspace.Root = "/work"
	cfg.Workspace.Containerd.Image = "registry.example/yaah:1"
	s := Derive(cfg, "/ignored", true)
	if s.Backend != config.BackendContainerd || !s.Isolated {
		t.Fatalf("workspace = %+v", s)
	}
	if s.Root != "/work" {
		t.Fatalf("Root = %q, want the in-sandbox root", s.Root)
	}
	if s.Image != "registry.example/yaah:1" {
		t.Fatalf("Image = %q", s.Image)
	}
}

func TestDeriveModeSharedHasNoWorld(t *testing.T) {
	cfg := &config.Config{}
	cfg.Agent.SubAgent.Mode = "shared"
	s := Derive(cfg, "", false)
	if s.Mode != "shared" {
		t.Fatalf("Mode = %q", s.Mode)
	}
	if s.ProposalWorld != "shared" || s.ReportWorld != "shared" {
		t.Fatalf("resolved = %q/%q, want shared/shared", s.ProposalWorld, s.ReportWorld)
	}
	if s.Degraded {
		t.Fatalf("shared mode degraded: %+v", s)
	}
}

func TestDeriveExplicitContainerWithoutImageUnavailable(t *testing.T) {
	cfg := &config.Config{}
	cfg.Agent.SubAgent.World = "container"
	s := Derive(cfg, "", false)
	if s.ProposalWorld != "unavailable" || s.ReportWorld != "unavailable" {
		t.Fatalf("resolved = %q/%q, want unavailable", s.ProposalWorld, s.ReportWorld)
	}
	if !s.Degraded || !strings.Contains(s.Reason, "container") {
		t.Fatalf("degradation = %v %q", s.Degraded, s.Reason)
	}
}

func TestDeriveImageOffersContainer(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("per-dispatch containers are offered on Linux only")
	}
	cfg := &config.Config{}
	cfg.Workspace.Containerd.Image = "registry.example/yaah:1"
	s := Derive(cfg, "", false)
	if s.ProposalWorld != "container" || s.ReportWorld != "container" {
		t.Fatalf("resolved = %q/%q, want container/container", s.ProposalWorld, s.ReportWorld)
	}
	if s.Degraded {
		t.Fatalf("Degraded = true with a container available: %+v", s)
	}
}

func TestDeriveContainerSession(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("per-dispatch containers are offered on Linux only")
	}
	cfg := &config.Config{}
	cfg.Workspace.Backend = config.BackendContainerd
	cfg.Workspace.Containerd.Image = "registry.example/yaah:1"
	s := Derive(cfg, "", true)
	if s.ProposalWorld != "container" || s.ReportWorld != "container" {
		t.Fatalf("resolved = %q/%q, want container/container", s.ProposalWorld, s.ReportWorld)
	}
}

// TestDeriveContainerSessionUnavailable pins the no-worktree error: a
// container session cannot satisfy an explicit worktree request in either
// lane, and the reason reaches the surfaces.
func TestDeriveContainerSessionUnavailable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("per-dispatch containers are offered on Linux only")
	}
	cfg := &config.Config{}
	cfg.Workspace.Backend = config.BackendContainerd
	cfg.Workspace.Containerd.Image = "registry.example/yaah:1"
	cfg.Agent.SubAgent.World = "worktree"
	s := Derive(cfg, "", true)
	if s.ProposalWorld != "unavailable" || s.ReportWorld != "unavailable" {
		t.Fatalf("resolved = %q/%q, want unavailable/unavailable", s.ProposalWorld, s.ReportWorld)
	}
	if !s.Degraded || s.Reason == "" {
		t.Fatalf("report-lane error not surfaced: %+v", s)
	}
}

func TestDeriveBrokerHosts(t *testing.T) {
	cfg := &config.Config{}
	cfg.Agent.SubAgent.Network = "broker"
	cfg.Agent.SubAgent.NetworkHosts = []string{"a.example", "b.example"}
	s := Derive(cfg, "", false)
	if s.Network != "broker" || s.NetworkHosts != 2 {
		t.Fatalf("network = %q hosts = %d", s.Network, s.NetworkHosts)
	}
}

func TestDeriveNeverIncludesSocket(t *testing.T) {
	cfg := &config.Config{}
	cfg.Workspace.Backend = config.BackendContainerd
	cfg.Workspace.Containerd.Address = "/run/containerd/secret.sock"
	cfg.Workspace.Containerd.Image = "img"
	s := Derive(cfg, "", true)
	rendered := strings.Join([]string{
		s.Backend, s.Root, s.Image, s.Mode, s.Containment,
		s.Network, s.WorldReq, s.ProposalWorld, s.ReportWorld, s.Reason,
	}, " ")
	if strings.Contains(rendered, "secret.sock") {
		t.Fatalf("status leaked the containerd socket: %q", rendered)
	}
}

func TestResolveRequestedDefaults(t *testing.T) {
	if got := RequestedWorld(&config.Config{}); got != "auto" {
		t.Fatalf("RequestedWorld = %q", got)
	}
	cfg := &config.Config{}
	cfg.Agent.SubAgent.World = " Container "
	if got := RequestedWorld(cfg); got != "container" {
		t.Fatalf("RequestedWorld = %q, want normalized container", got)
	}
}

func TestContainmentNormalization(t *testing.T) {
	cases := map[string]string{
		"":         "auto",
		"auto":     "auto",
		"off":      "off",
		"advisory": "off",
		"paddock":  "paddock",
		"jail":     "paddock",
	}
	for in, want := range cases {
		cfg := &config.Config{}
		cfg.Agent.SubAgent.Containment = in
		if got := Containment(cfg); got != want {
			t.Errorf("Containment(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolvedContainment(t *testing.T) {
	cases := []struct {
		setting string
		jailOK  bool
		want    string
	}{
		{setting: "off", jailOK: true, want: "off"},
		{setting: "off", jailOK: false, want: "off"},
		{setting: "auto", jailOK: true, want: "paddock"},
		{setting: "auto", jailOK: false, want: "advisory"},
		{setting: "", jailOK: true, want: "paddock"},
		{setting: "paddock", jailOK: true, want: "paddock"},
		{setting: "paddock", jailOK: false, want: "refused"},
	}
	for _, tc := range cases {
		t.Run(tc.setting+"/"+boolWord(tc.jailOK), func(t *testing.T) {
			if got := resolvedContainment(tc.setting, tc.jailOK); got != tc.want {
				t.Errorf("resolvedContainment(%q, %v) = %q, want %q", tc.setting, tc.jailOK, got, tc.want)
			}
		})
	}
}

func boolWord(v bool) string {
	if v {
		return "jail"
	}
	return "nojail"
}

func TestContainmentLine(t *testing.T) {
	cases := []struct {
		name string
		s    Status
		want string
	}{
		{name: "auto resolves to paddock", s: Status{Containment: "auto", ContainmentResolved: "paddock"}, want: "paddock"},
		{name: "auto degrades to advisory", s: Status{Containment: "auto", ContainmentResolved: "advisory"}, want: "advisory"},
		{name: "off stays off", s: Status{Containment: "off", ContainmentResolved: "off"}, want: "off"},
		{name: "croft lane names the container boundary", s: Status{Containment: "auto", ContainmentResolved: "paddock", ProposalWorld: "container"}, want: "croft"},
		{name: "paddock refused names the failure", s: Status{Containment: "paddock", ContainmentResolved: "refused"}, want: "refused (no paddock on this host — dispatches fail closed)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.s.ContainmentLine(); got != tc.want {
				t.Errorf("ContainmentLine() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestContainmentMechanism(t *testing.T) {
	tests := []struct {
		name string
		s    Status
		want string
	}{
		{name: "croft lane names the container boundary", s: Status{ProposalWorld: "container"}, want: "Croft"},
		{name: "paddock placement names the host backend", s: Status{ContainmentResolved: "paddock", JailOK: true, JailName: "WinACL"}, want: "WinACL"},
		{name: "paddock placement without a backend name falls back", s: Status{ContainmentResolved: "paddock", JailOK: true}, want: "paddock"},
		{name: "multi-word backend name falls back to the placement word", s: Status{ContainmentResolved: "paddock", JailOK: true, JailName: "Experimental Sandbox v2"}, want: "paddock"},
		{name: "advisory keeps the placement vocabulary", s: Status{Containment: "auto", ContainmentResolved: "advisory"}, want: "advisory"},
		{name: "off keeps the placement vocabulary", s: Status{Containment: "off", ContainmentResolved: "off"}, want: "off"},
		{name: "refused placement is one word", s: Status{Containment: "paddock", ContainmentResolved: "refused"}, want: "Refused"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.s.ContainmentMechanism(); got != tc.want {
				t.Errorf("ContainmentMechanism() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestJailLine(t *testing.T) {
	cases := []struct {
		name string
		s    Status
		want string
	}{
		{name: "available names backend and tier", s: Status{JailOK: true, JailName: "Seatbelt", JailTier: "native-syscall-deny"}, want: "Seatbelt · native-syscall-deny"},
		{name: "available without tier", s: Status{JailOK: true, JailName: "Landlock"}, want: "Landlock"},
		{name: "unavailable keeps the reason", s: Status{JailOK: false, JailWhy: "landlock is unusable: probe failed"}, want: "unavailable · landlock is unusable: probe failed"},
		{name: "nil backend keeps the reason", s: Status{JailOK: false, JailWhy: "no paddock backend on this host"}, want: "unavailable · no paddock backend on this host"},
		{name: "unavailable without reason", s: Status{JailOK: false}, want: "unavailable on this host"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.s.JailLine(); got != tc.want {
				t.Errorf("JailLine() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProbeJailWording(t *testing.T) {
	name, tier, why, _ := probeJail()
	for _, v := range []string{name, tier, why} {
		if strings.Contains(v, "jail") || strings.Contains(v, "Jail") {
			t.Errorf("probeJail() leaks the jail wording: name=%q tier=%q why=%q", name, tier, why)
		}
	}
}
