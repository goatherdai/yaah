package runner

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/goatherd-runtime/sandbox/confinement"
	"github.com/goatherdai/goatherd-runtime/sandbox/containment"
	"github.com/goatherdai/goatherd-runtime/sandbox/landlock"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/jail"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/tools/substrate"
)

// A scratch that cannot be prepared must FAIL the dispatch, not be silently
// downgraded: without the redirect the jailed body's HOME/TMPDIR writes land
// outside the writable root and are denied, and dropping the jail instead would
// silently lose containment. A planted symlink is the hostile case that
// motivates it (and is real: the redirect's own writes happen unconfined).
func TestResolveSubAgentConfinement_RefusalFailsTheDispatch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	pv := tools.NewPathValidator(t.TempDir(), false, nil)
	workdir := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(workdir, ".yaah-scratch")); err != nil {
		t.Fatalf("plant the symlink: %v", err)
	}
	// paddock fails closed even with no backend, so this reaches the redirect.
	ws, rec, err := resolveSubAgentConfinement(pv, config.SubAgentConfig{Containment: "paddock"}, "", workdir, allowAllNetwork())
	if err == nil {
		t.Fatalf("an unredirectable scratch must fail the dispatch, got ws=%v rec=%+v", ws, rec)
	}
	if !strings.Contains(err.Error(), ".yaah-scratch") {
		t.Errorf("the error must name the offending path, got %v", err)
	}

	// And the registry build surfaces it rather than confining without the
	// redirect.
	if _, _, rerr := buildSubAgentRegistry(
		taskRunnerOpts{roles: testRoles(), pathValidator: pv, subCfg: config.SubAgentConfig{Containment: "paddock"}},
		subagent.RoleProfile{Tools: []string{"read", "grep"}}, "", 0, workdir); rerr == nil {
		t.Fatal("buildSubAgentRegistry must fail on an unredirectable scratch")
	}
}

// allowAllNetwork is the default posture, so confinement tests exercise the jail
// rather than an egress rule.
func allowAllNetwork() confinement.NetworkPolicy {
	return confinement.NetworkPolicy{Mode: confinement.NetAllowAll}
}

// stubBackend stands in for a syscall-jail backend so both sides of the
// availability decision are testable; `nil` stands in for "none on this host".
// A live backend cannot produce "present but unusable".
type stubBackend struct {
	usable     bool
	netCapable bool
}

func (stubBackend) Name() string                               { return "stub" }
func (stubBackend) EnforcementTier() string                    { return "stub-tier" }
func (b stubBackend) Available() (bool, string)                { return b.usable, "" }
func (b stubBackend) SupportsNetwork(confinement.NetMode) bool { return b.netCapable }
func (stubBackend) ProfileFor([]string, confinement.NetworkPolicy) string {
	return ""
}
func (stubBackend) Probe(string, string, []string) error { return nil }
func (stubBackend) Launch(string, containment.LaunchRequest) (containment.LaunchResult, error) {
	return containment.LaunchResult{}, nil
}

// The recorded placement must describe what the dispatch will actually do — the
// bug Kilo caught was recording "paddock" for an unusable backend, which Exec
// would silently run advisory (or refuse), so an advisory run read as jailed.
func TestConfinementRecord_Placement(t *testing.T) {
	cases := []struct {
		name         string
		placement    containment.Placement
		available    bool
		backend      containment.Backend
		wantResolved string
		wantEnforced bool
		wantConfine  bool // build a workspace (so Exec can jail or fail closed)
	}{
		{"auto, no backend", containment.PlacementAuto, false, nil, "advisory", false, false},
		{"auto, unusable backend", containment.PlacementAuto, false, stubBackend{}, "advisory", false, false},
		{"paddock, no backend", containment.PlacementPaddock, false, nil, "paddock", false, true},
		{"paddock, unusable backend", containment.PlacementPaddock, false, stubBackend{}, "paddock", false, true},
		{"auto, usable backend", containment.PlacementAuto, true, stubBackend{usable: true, netCapable: true}, "paddock", true, true},
		{"paddock, usable backend", containment.PlacementPaddock, true, stubBackend{usable: true, netCapable: true}, "paddock", true, true},
	}
	for _, c := range cases {
		rec, confine := confinementRecord("auto", c.placement, c.available, c.backend, "/work", allowAllNetwork())
		if rec.Resolved != c.wantResolved {
			t.Errorf("%s: resolved = %q, want %q", c.name, rec.Resolved, c.wantResolved)
		}
		if rec.Enforced != c.wantEnforced {
			t.Errorf("%s: enforced = %v, want %v", c.name, rec.Enforced, c.wantEnforced)
		}
		if confine != c.wantConfine {
			t.Errorf("%s: confine = %v, want %v", c.name, confine, c.wantConfine)
		}
		if !rec.Enforced && (rec.Backend != "" || rec.Tier != "") {
			t.Errorf("%s: an unenforced record must not name a backend/tier, got %q/%q", c.name, rec.Backend, rec.Tier)
		}
		if c.wantEnforced && (rec.Backend == "" || rec.Tier == "") {
			t.Errorf("%s: an enforced record must name the backend and tier", c.name)
		}
		// Only a jail claims a writable root; advisory claims nothing.
		if (rec.Writable != "") != (rec.Resolved == "paddock") {
			t.Errorf("%s: writable = %q with resolved %q", c.name, rec.Writable, rec.Resolved)
		}
	}
}

// Plan 7 Phase 3: the workdir lane attaches a confiner when configured, and
// buildSubAgentRegistry hands back the resolution so the dispatch can record it —
// including the advisory case, which returns no workspace but DOES have a record
// (the very resolution the trace must show).
func TestBuildSubAgentRegistry_ReturnsConfinementRecord(t *testing.T) {
	pv := tools.NewPathValidator(t.TempDir(), false, nil)
	profile := subagent.RoleProfile{Tools: []string{"read", "grep"}}

	// "off" records nothing: no jail was requested, so there is no placement to
	// report.
	if _, conf, err := buildSubAgentRegistry(
		taskRunnerOpts{roles: testRoles(), pathValidator: pv, subCfg: config.SubAgentConfig{Containment: "off"}},
		profile, "", 0, t.TempDir()); err != nil {
		t.Fatalf("off: %v", err)
	} else if conf != nil {
		t.Errorf("off must not record a resolution, got %+v", conf)
	}

	// An unset setting (the zero value — what an untouched config produces) is
	// the auto default, and must record.
	if _, conf, err := buildSubAgentRegistry(
		taskRunnerOpts{roles: testRoles(), pathValidator: pv, subCfg: config.SubAgentConfig{}},
		profile, "", 0, t.TempDir()); err != nil {
		t.Fatalf("default: %v", err)
	} else if conf == nil {
		t.Error("the default (auto) must record a resolution")
	}

	_, conf, err := buildSubAgentRegistry(
		taskRunnerOpts{roles: testRoles(), pathValidator: pv, subCfg: config.SubAgentConfig{Containment: "auto"}},
		profile, "", 0, t.TempDir())
	if err != nil {
		t.Fatalf("auto: %v", err)
	}
	if conf == nil {
		t.Fatal("auto must record a resolution (advisory included)")
	}
	wantResolved := "advisory"
	if jail.Backend() != nil {
		wantResolved = "paddock"
	}
	if conf.Resolved != wantResolved {
		t.Errorf("auto: resolved = %q, want %q", conf.Resolved, wantResolved)
	}
	if conf.Resolved == "advisory" && conf.Writable != "" {
		t.Errorf("an advisory resolution must not claim a writable root, got %q", conf.Writable)
	}
}

// The workdir lane attaches a confiner only when agents.subagent.containment
// asks for one, and records the resolution either way (Plan 7 Phase 3). The
// default (and "off"/"advisory") leaves the host path — the guardrail that the
// orchestrator's lane and an unconfigured sub-agent stay unconfined.
func TestResolveSubAgentConfinement_Placement(t *testing.T) {
	pv := tools.NewPathValidator(t.TempDir(), false, nil)

	cases := []struct {
		setting string
		confine bool // a confined workspace is returned
		record  bool // a resolution record is returned
	}{
		{"off", false, false},
		{"none", false, false},
		{"advisory", false, false},
		{"paddock", true, true}, // fails closed even with no backend
		{"jail", true, true},
	}
	for _, c := range cases {
		ws, rec, rerr := resolveSubAgentConfinement(pv, config.SubAgentConfig{Containment: c.setting}, "", t.TempDir(), allowAllNetwork())
		if rerr != nil {
			t.Errorf("containment=%q: %v", c.setting, rerr)
			continue
		}
		if (ws != nil) != c.confine {
			t.Errorf("containment=%q: confined=%v, want %v", c.setting, ws != nil, c.confine)
		}
		if (rec != nil) != c.record {
			t.Errorf("containment=%q: record=%v, want %v", c.setting, rec != nil, c.record)
		}
		if rec != nil && rec.Resolved == "" {
			t.Errorf("containment=%q: empty resolved placement", c.setting)
		}
	}

	// "auto" jails only where a backend exists; elsewhere it degrades to
	// advisory — and either way records the resolution, so a reader can tell the
	// two apart.
	autoWS, autoRec, autoErr := resolveSubAgentConfinement(pv, config.SubAgentConfig{Containment: "auto"}, "", t.TempDir(), allowAllNetwork())
	if autoErr != nil {
		t.Fatalf("auto: %v", autoErr)
	}
	wantJail := jail.Backend() != nil
	if (autoWS != nil) != wantJail {
		t.Errorf("auto: confined=%v, want %v", autoWS != nil, wantJail)
	}
	if autoRec == nil {
		t.Fatal("auto must record a resolution")
	}
	wantResolved := "advisory"
	if wantJail {
		wantResolved = "paddock"
	}
	if autoRec.Resolved != wantResolved {
		t.Errorf("auto: resolved = %q, want %q", autoRec.Resolved, wantResolved)
	}
	if wantJail && (autoRec.Backend == "" || autoRec.Tier == "") {
		t.Errorf("auto (jailed): backend/tier must be recorded, got %q / %q", autoRec.Backend, autoRec.Tier)
	}

	// An unset setting is the same default and must resolve identically.
	defWS, defRec, defErr := resolveSubAgentConfinement(pv, config.SubAgentConfig{}, "", t.TempDir(), allowAllNetwork())
	if defErr != nil {
		t.Fatalf("default: %v", defErr)
	}
	if (defWS != nil) != wantJail {
		t.Errorf("the default must resolve like auto: confined=%v, want %v", defWS != nil, wantJail)
	}
	if defRec == nil || defRec.Resolved != wantResolved {
		t.Errorf("the default must resolve like auto: rec=%+v, want resolved %q", defRec, wantResolved)
	}
}

// The egress posture is lowered from config, and the one mode that cannot be
// honoured without session state (a live broker) is refused rather than
// downgraded to open egress.
func TestNetworkPolicy_Lowering(t *testing.T) {
	for _, tc := range []struct {
		mode     string
		broker   int
		wantMode confinement.NetMode
		wantPort int
		wantErr  bool
	}{
		{"", 0, confinement.NetAllowAll, 0, false},
		{"allow_all", 0, confinement.NetAllowAll, 0, false},
		{"deny_all", 0, confinement.NetDenyAll, 0, false},
		{"DENY_ALL", 0, confinement.NetDenyAll, 0, false},
		{"broker", 41234, confinement.NetBroker, 41234, false},
		{"broker", 0, "", 0, true}, // no broker to pin to
		{"borker", 0, "", 0, true}, // unknown mode
	} {
		got, err := SubAgentNetworkPolicy(tc.mode, tc.broker)
		if tc.wantErr {
			if err == nil {
				t.Errorf("SubAgentNetworkPolicy(%q, %d): want an error, got %+v", tc.mode, tc.broker, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("SubAgentNetworkPolicy(%q, %d): %v", tc.mode, tc.broker, err)
			continue
		}
		if got.Mode != tc.wantMode || got.BrokerPort != tc.wantPort {
			t.Errorf("SubAgentNetworkPolicy(%q, %d) = %+v, want mode %q port %d", tc.mode, tc.broker, got, tc.wantMode, tc.wantPort)
		}
	}
}

// An unset policy means "no posture configured", which is the config default —
// allow_all — and resolveSubAgentConfinement normalizes it so the recorded
// posture is the one actually applied. Handing an empty mode through would mean
// deny_all (the runtime's own default), i.e. a jail that refuses every connect
// because nobody set a key.
func TestResolveSubAgentConfinement_UnsetNetworkIsTheConfigDefault(t *testing.T) {
	if b := landlock.Detect(); b == nil {
		t.Skip("no Landlock on this host")
	} else if ok, _ := b.Available(); !ok {
		t.Skip("Landlock present but unusable on this host")
	}
	pv := tools.NewPathValidator(t.TempDir(), false, nil)
	_, rec, err := resolveSubAgentConfinement(pv, config.SubAgentConfig{Containment: "auto"}, "", t.TempDir(), confinement.NetworkPolicy{})
	if err != nil {
		t.Fatalf("an unset network must not refuse the dispatch: %v", err)
	}
	if rec.Network != string(confinement.NetAllowAll) {
		t.Errorf("an unset network records %q, want allow_all", rec.Network)
	}
}

// A restrictive egress posture cannot ride the advisory fallback, and cannot be
// claimed on a host whose jail has no network rules: in both cases the dispatch
// refuses rather than running — or recording — open egress.
func TestRequireEnforceableEgress(t *testing.T) {
	deny := confinement.NetworkPolicy{Mode: confinement.NetDenyAll}
	allow := confinement.NetworkPolicy{Mode: confinement.NetAllowAll}
	broker := confinement.NetworkPolicy{Mode: confinement.NetBroker, BrokerPort: 41234}
	usableNoNet := stubBackend{usable: true, netCapable: false}
	usableNet := stubBackend{usable: true, netCapable: true}

	const workdir = "/work/wt"
	cases := []struct {
		name      string
		available bool
		backend   containment.Backend
		network   confinement.NetworkPolicy
		placement containment.Placement
		workdir   string
		wantErr   bool
		wantHint  string
	}{
		{"allow_all needs nothing", false, nil, allow, containment.PlacementAuto, workdir, false, ""},
		{"allow_all with no placement needs nothing", false, nil, allow, "", "", false, ""},
		{"deny_all with no backend refuses", false, nil, deny, containment.PlacementAuto, workdir, true, "no usable paddock backend"},
		{"broker with no backend refuses", false, nil, broker, containment.PlacementAuto, workdir, true, "no usable paddock backend"},
		{"deny_all without network rules refuses", true, usableNoNet, deny, containment.PlacementAuto, workdir, true, "ABI >= 4"},
		{"broker without network rules refuses", true, usableNoNet, broker, containment.PlacementAuto, workdir, true, "ABI >= 4"},
		{"deny_all with rules is fine", true, usableNet, deny, containment.PlacementAuto, workdir, false, ""},
		{"broker with rules is fine", true, usableNet, broker, containment.PlacementPaddock, workdir, false, ""},
		// paddock already fails closed at Exec with its own message.
		{"paddock with no backend keeps its own refusal", false, nil, deny, containment.PlacementPaddock, workdir, false, ""},
		// The fail-open combinations the review caught: a posture that would be
		// dropped because the dispatch is not jailed at all.
		{"containment off + deny_all refuses", true, usableNet, deny, "", workdir, true, "containment is"},
		{"containment off + broker refuses", true, usableNet, broker, "", workdir, true, "containment is"},
		{"no workdir + deny_all refuses", true, usableNet, deny, containment.PlacementAuto, "", true, "no workdir"},
	}
	for _, c := range cases {
		err := requireEnforceableEgress(c.available, c.backend, c.network, c.placement, c.workdir, "auto")
		if c.wantErr && err == nil {
			t.Errorf("%s: want a refusal, got none", c.name)
			continue
		}
		if !c.wantErr && err != nil {
			t.Errorf("%s: unexpected refusal: %v", c.name, err)
			continue
		}
		if c.wantHint != "" && err != nil && !strings.Contains(err.Error(), c.wantHint) {
			t.Errorf("%s: error %q should mention %q", c.name, err, c.wantHint)
		}
	}
}

// The broker is advertised the way HTTP proxies are advertised: a pin without
// routing would permit only the broker's port while every ordinary fetch still
// went direct and was refused.
func TestBrokerProxyEnv(t *testing.T) {
	if got := brokerProxyEnv(confinement.NetworkPolicy{Mode: confinement.NetAllowAll}); got != nil {
		t.Errorf("allow_all must set no proxy, got %v", got)
	}
	env := brokerProxyEnv(confinement.NetworkPolicy{Mode: confinement.NetBroker, BrokerPort: 41234})
	joined := strings.Join(env, " ")
	for _, want := range []string{"HTTPS_PROXY=http://127.0.0.1:41234", "http_proxy=http://127.0.0.1:41234", "NO_PROXY="} {
		if !strings.Contains(joined, want) {
			t.Errorf("broker proxy env must contain %q, got %v", want, env)
		}
	}
}

// A restrictive egress posture omits the tools that would make their request from
// THIS process, because the jail governs the dispatch's own processes and not
// yaah's — otherwise deny_all would have a one-call hole in it.
func TestBuildSubAgentRegistry_RestrictiveEgressOmitsHostNetworkTools(t *testing.T) {
	pv := tools.NewPathValidator(t.TempDir(), false, nil)
	profile := subagent.RoleProfile{Tools: []string{"read", "webfetch", "http", "grep"}}

	// Default posture: the tools stay, as they always have.
	open, _, err := buildSubAgentRegistry(
		taskRunnerOpts{roles: testRoles(), pathValidator: pv, subCfg: config.SubAgentConfig{}, subNetwork: allowAllNetwork()},
		profile, "", 0, t.TempDir())
	if err != nil {
		t.Fatalf("allow_all: %v", err)
	}
	for _, name := range []string{"http", "webfetch"} {
		if open.Get(name) == nil {
			t.Errorf("allow_all must keep %s", name)
		}
	}

	// A restrictive posture on a host that can jail: they are gone.
	if b := landlock.Detect(); b == nil {
		t.Skip("no Landlock on this host")
	} else if ok, _ := b.Available(); !ok {
		t.Skip("Landlock present but unusable on this host")
	} else if !b.SupportsNetwork(confinement.NetDenyAll) {
		t.Skip("no Landlock network support on this host")
	}
	closed, _, err := buildSubAgentRegistry(taskRunnerOpts{
		roles:         testRoles(),
		pathValidator: pv,
		subCfg:        config.SubAgentConfig{},
		subNetwork:    confinement.NetworkPolicy{Mode: confinement.NetDenyAll},
	},
		profile, "", 0, t.TempDir())
	if err != nil {
		t.Fatalf("deny_all: %v", err)
	}
	for _, name := range []string{"http", "webfetch"} {
		if closed.Get(name) != nil {
			t.Errorf("a restrictive dispatch must omit %s (it would run outside the jail)", name)
		}
	}
	if closed.Get("read") == nil {
		t.Error("only the host-network tools are omitted")
	}
}

// A container netns covers the dispatch's shell children, not the HTTP clients
// that run in yaah's own process. A restrictive posture must omit those tools
// in the container lane too, rather than leaving them silently host-networked.
func TestBuildSubAgentRegistry_ContainerRestrictiveEgressOmitsHostNetworkTools(t *testing.T) {
	profile := subagent.RoleProfile{Tools: []string{"read", "webfetch", "http"}}
	for _, mode := range []confinement.NetMode{confinement.NetDenyAll, confinement.NetBroker} {
		opts := taskRunnerOpts{
			roles:      testRoles(),
			workspace:  fakeSandboxWorkspace{},
			subNetwork: confinement.NetworkPolicy{Mode: mode, BrokerPort: 41234},
			subCfg:     config.SubAgentConfig{},
		}
		reg, _, err := buildSubAgentRegistry(opts, profile, "", 0, "/workspace")
		if err != nil {
			t.Fatalf("%s: buildSubAgentRegistry: %v", mode, err)
		}
		for _, name := range []string{"webfetch", "http"} {
			if reg.Get(name) != nil {
				t.Errorf("%s: container dispatch must omit %s; it would reach the host network", mode, name)
			}
		}
		if reg.Get("read") == nil {
			t.Errorf("%s: only the host-network tools should be omitted", mode)
		}
	}

	// The open posture keeps them: the rule follows the declared network.
	open, _, err := buildSubAgentRegistry(taskRunnerOpts{
		roles:      testRoles(),
		workspace:  fakeSandboxWorkspace{},
		subNetwork: allowAllNetwork(),
	}, profile, "", 0, "/workspace")
	if err != nil {
		t.Fatalf("allow_all: %v", err)
	}
	for _, name := range []string{"webfetch", "http"} {
		if open.Get(name) == nil {
			t.Errorf("allow_all must keep %s", name)
		}
	}
}

// The container prompt must name the omitted host-network tools rather than
// leaving the sub-agent to discover a missing tool as a failed fetch.
func TestBuildSubAgentSysPrompt_ContainerRestrictiveEgressNamesOmittedTools(t *testing.T) {
	profile := subagent.RoleProfile{Tools: []string{"read", "webfetch", "http"}}
	got := buildSubAgentSysPrompt(taskRunnerOpts{
		roles:      testRoles(),
		workspace:  fakeSandboxWorkspace{},
		subNetwork: confinement.NetworkPolicy{Mode: confinement.NetDenyAll},
	}, "developer", profile, false, "/workspace", nil)
	for _, want := range []string{"webfetch", "http", "outside the container network namespace"} {
		if !strings.Contains(got, want) {
			t.Errorf("container prompt does not mention %q:\n%s", want, got)
		}
	}
}

// The prompt must name the omission, so a missing tool does not read as a broken
// profile.
func TestBuildSubAgentSysPrompt_NamesOmittedHostNetworkTools(t *testing.T) {
	opts := taskRunnerOpts{roles: testRoles()}
	profile := subagent.RoleProfile{Tools: []string{"read", "webfetch", "http"}}
	opts.subNetwork = confinement.NetworkPolicy{Mode: confinement.NetDenyAll}
	got := buildSubAgentSysPrompt(opts, "developer", profile, false, "/wt",
		&subAgentConfinement{Requested: "auto", Resolved: "paddock", Enforced: true, Network: "deny_all"})
	if !strings.Contains(got, "webfetch") || !strings.Contains(got, "http") {
		t.Errorf("the omission must be named:\\n%s", got)
	}
}

// The posture is a property of the DISPATCH: a workdir-less dispatch (shared mode,
// or a model-supplied empty workdir) never reaches the confinement path, so a
// restrictive posture there must be refused and its host-network tools omitted —
// otherwise the rule is dropped exactly where nothing jails the sub-agent.
func TestBuildSubAgentRegistry_RestrictiveEgressOnTheUnjailedLane(t *testing.T) {
	pv := tools.NewPathValidator(t.TempDir(), false, nil)
	profile := subagent.RoleProfile{Tools: []string{"read", "webfetch", "http"}}
	opts := taskRunnerOpts{
		roles:         testRoles(),
		pathValidator: pv,
		subCfg:        config.SubAgentConfig{},
		subNetwork:    confinement.NetworkPolicy{Mode: confinement.NetDenyAll},
	}

	// No workdir: the lane does not jail, so the posture is refused outright.
	if _, _, err := buildSubAgentRegistry(opts, profile, "", 0, ""); err == nil {
		t.Fatal("a restrictive posture with no workdir to jail against must be refused")
	} else if !strings.Contains(err.Error(), "no workdir") {
		t.Errorf("the refusal should say why, got %v", err)
	}

	// Containment off is the same contradiction, named differently.
	off := opts
	off.subCfg = config.SubAgentConfig{Containment: "off"}
	if _, _, err := buildSubAgentRegistry(off, profile, "", 0, t.TempDir()); err == nil {
		t.Fatal("a restrictive posture with containment off must be refused")
	} else if !strings.Contains(err.Error(), "containment is") {
		t.Errorf("the refusal should name the containment setting, got %v", err)
	}
}

// The omission follows the POSTURE, not whether a jail was established: a paddock
// placement with no usable backend refuses at Exec, but nothing stops the
// host-process tools from reaching the network in the meantime.
func TestBuildSubAgentRegistry_RefusedJailStillOmitsHostNetworkTools(t *testing.T) {
	pv := tools.NewPathValidator(t.TempDir(), false, nil)
	profile := subagent.RoleProfile{Tools: []string{"read", "webfetch", "http"}}
	// A stub backend that is present but unusable, with paddock: the jail refuses
	// at Exec, so Enforced is false.
	opts := taskRunnerOpts{
		roles:         testRoles(),
		pathValidator: pv,
		subCfg:        config.SubAgentConfig{Containment: "paddock"},
		subNetwork:    confinement.NetworkPolicy{Mode: confinement.NetDenyAll},
	}
	reg, _, err := buildSubAgentRegistry(opts, profile, "", 0, t.TempDir())
	if err != nil {
		// A host whose jail cannot carry the rule refuses the posture outright —
		// also correct, and there is no registry to inspect.
		if !strings.Contains(err.Error(), "network") {
			t.Fatalf("unexpected refusal: %v", err)
		}
		return
	}
	// Whatever the enforcement outcome, the host-network tools are gone: the
	// omission follows the posture, so it must not hinge on the jail having
	// established.
	for _, name := range []string{"webfetch", "http"} {
		if reg.Get(name) != nil {
			t.Errorf("a restrictive posture must omit %s regardless of whether the jail established", name)
		}
	}
}

// TestResolveSubAgentConfinement_RestrictiveGrantsNeedAJail pins the honesty
// rule for world-relative grants: a declared set cannot run with containment
// off (the whole host would be writable) instead of being silently ignored.
func TestResolveSubAgentConfinement_RestrictiveGrantsNeedAJail(t *testing.T) {
	pv := tools.NewPathValidator(t.TempDir(), false, nil)
	pv.WorkDir = pv.WorkspaceRoot
	grants := []config.GrantConfig{{Path: "src", Access: "readwrite"}}

	for _, setting := range []string{"off", "none", "advisory"} {
		_, _, err := resolveSubAgentConfinement(pv,
			config.SubAgentConfig{Containment: setting, Grants: grants},
			"", t.TempDir(), allowAllNetwork())
		if err == nil {
			t.Errorf("containment=%q with restrictive grants must fail closed, not run unconfined", setting)
		}
	}
}

// TestBuildSubAgentRegistry_UnknownRoleToolWarns pins the deferred-from-W5
// consideration: a role file that names a tool this harness does not have
// is dropped at dispatch (never fails the dispatch), but the drop is
// logged so a role belt cannot drift silently for months. The warning
// lives here — at registration time, where the harness can see which
// tools actually exist — because the file loaders cannot (a load-time
// check would need the registry).
func TestBuildSubAgentRegistry_UnknownRoleToolWarns(t *testing.T) {
	pv := tools.NewPathValidator(t.TempDir(), false, nil)
	profile := subagent.RoleProfile{Tools: []string{"read", "no_such_tool"}}

	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	reg, _, err := buildSubAgentRegistry(
		taskRunnerOpts{roles: testRoles(), pathValidator: pv, subCfg: config.SubAgentConfig{Containment: "off"}},
		profile, "", 0, t.TempDir())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if reg == nil {
		t.Fatal("registry is nil")
	}
	if !strings.Contains(buf.String(), "no_such_tool") {
		t.Errorf("unknown role tool not warned:\n%s", buf.String())
	}
}

// TestResolveSubAgentConfinement_AttachesScratchEnv pins the composition site
// (yaah-90zc): the workspace resolveSubAgentConfinement returns must CARRY the
// ConfinementScratchEnv redirect, so a confined body's housekeeping writes
// land inside the worktree scratch. The seam tests prove the helper builds
// the right env and the placement tests prove a workspace is built, but
// nothing joined the two: dropping the WithEnv call left every test green
// while jailed bodies lost HOME/TMPDIR and died on their first go command
// with a missing scratch tmp — the exact failure shape that manufactured the
// first yaah-1006 repro. The assertion is behavioral (a confined process must
// SEE the redirect), so it fails at the composition site rather than against
// a re-derived expectation. The expected values come from the lane's own
// helper — the production source of truth — so this test cannot drift from
// what the runner should attach; it can only catch the attachment going
// missing. Linux/Landlock required; elsewhere the jail does not establish
// and the probe would prove nothing.
func TestResolveSubAgentConfinement_AttachesScratchEnv(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Landlock is Linux-only")
	}
	backend := landlock.Detect()
	if backend == nil {
		t.Skip("no Landlock on this host")
	}
	if ok, _ := backend.Available(); !ok {
		t.Skip("Landlock present but unusable on this host")
	}

	// A confined Exec re-enters this test binary. Clear any inherited trampoline
	// marker so a parent yaah lane cannot make the probe read as a nested
	// confinement and refuse it (the tools acceptance tests do the same).
	t.Setenv(jail.TrampolineActiveEnv, "")
	workdir := t.TempDir()
	// The validator the registry builds for a workdir dispatch: rooted at the
	// worktree (WithWorkspaceRoot also sets WorkDir, which Exec runs against).
	pv := tools.NewPathValidator(t.TempDir(), false, nil).WithWorkspaceRoot(workdir)
	ws, rec, err := resolveSubAgentConfinement(pv, config.SubAgentConfig{Containment: "auto"}, "", workdir, allowAllNetwork())
	if err != nil {
		t.Fatalf("auto on a landlock host: %v", err)
	}
	if ws == nil {
		t.Fatal("auto on a landlock host must return a confined workspace")
	}
	if rec == nil || !rec.Enforced {
		t.Fatalf("the jail must be enforced for the probe to prove anything: %+v", rec)
	}

	// The composition site must have prepared the scratch BEFORE this test
	// derives its expectations: ConfinementScratchEnv creates the directories
	// as a side effect, so deriving first would mask a composition bug where
	// the env values are attached but the scratch they point at was never
	// built — the probe below only prints variables, it never writes through
	// them. Stat the redirect's directories here, against the composition
	// site's own preparation.
	scratch := filepath.Join(workdir, substrate.ConfinementScratchName)
	for _, sub := range []string{"home", "tmp", "cache", "go-build", "npm"} {
		if _, serr := os.Stat(filepath.Join(scratch, sub)); serr != nil {
			t.Fatalf("the composition site must prepare %s before the test derives expectations: %v", sub, serr)
		}
	}

	wantEnv, err := tools.ConfinementScratchEnv(workdir)
	if err != nil {
		t.Fatalf("build the expected redirect: %v", err)
	}
	want := make(map[string]string, len(wantEnv))
	for _, kv := range wantEnv {
		key, val, _ := strings.Cut(kv, "=")
		want[key] = val
	}

	// A confined body must see the redirect. The Windows-specific keys
	// (TEMP/TMP/APPDATA/...) are unreachable here — the test is Linux-only —
	// so the probe prints the POSIX housekeeping set the redirect owns.
	keys := []string{"HOME", "TMPDIR", "XDG_CACHE_HOME", "GOCACHE", "npm_config_cache"}
	var script strings.Builder
	for _, k := range keys {
		script.WriteString("printf '%s\\n' \"$" + k + "\"\n")
	}
	// The probe is bounded like the tools acceptance tests' exec: a hung
	// trampoline fails the leg promptly instead of holding the suite until
	// the global go test timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, rerr := ws.Exec(ctx, tools.ExecRequest{
		Command: "sh", Args: []string{"-c", script.String()}, Cwd: workdir, SeparateStreams: true,
	})
	if rerr != nil || res.ExitCode != 0 {
		t.Fatalf("the env probe must run confined: exit=%d err=%v\nstderr: %s", res.ExitCode, rerr, res.Stderr)
	}
	got := strings.Split(strings.TrimSpace(res.Stdout), "\n")
	for i, k := range keys {
		if i >= len(got) {
			t.Fatalf("%s: the probe printed no value (stdout: %q)", k, res.Stdout)
		}
		if got[i] != want[k] {
			t.Errorf("%s inside the jail = %q, want the redirect's %q — the workspace no longer carries the scratch env", k, got[i], want[k])
		}
	}
}
