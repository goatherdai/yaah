package dispatch

// dispatch_container_live_test.go runs the per-dispatch container proposal
// lane against a real containerd daemon: resolve `world: container`, create a
// dispatch container, run the body inside it, seal a GitDelta manifest, destroy
// the container, then settle the manifest onto the host tree with `select`.
//
// It is inert unless the same knobs the session live test uses name a daemon
// and an image. Unlike TestLive_ActivatedSession it does not need root: an
// unprivileged user with access to the containerd socket (for example, the
// `containerd` group) is enough.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/config"
)

// TestLive_DispatchContainerProposal is the live acceptance test for the
// container proposal slice: a real dispatch container produces a durable
// manifest, the container is destroyed at seal, and settlement lands the
// change on the host.
func TestLive_DispatchContainerProposal(t *testing.T) {
	addr := strings.TrimSpace(os.Getenv(liveAddrEnv))
	image := strings.TrimSpace(os.Getenv(liveImageEnv))
	if addr == "" || image == "" {
		t.Skipf("set %s and %s to run the dispatch-container live verification", liveAddrEnv, liveImageEnv)
	}

	timeout, err := time.ParseDuration(liveActivationEnv(liveTimeoutEnv, "10m"))
	if err != nil || timeout <= 0 {
		timeout = 10 * time.Minute
	}

	cfg := config.WorkspaceConfig{
		Backend: config.BackendLocal,
		Root:    liveActivationEnv(liveRootEnv, "/workspace"),
		Containerd: config.ContainerdWorkspaceConfig{
			Address:     addr,
			Namespace:   liveActivationEnv(liveNamespaceEnv, "yaah-live"),
			Image:       image,
			Snapshotter: liveActivationEnv(liveSnapshotterEnv, ""),
			FIFODir:     filepath.Join(t.TempDir(), "fifo"),
		},
	}

	fx, repo, rootID := newSessionFixtures(t)
	run := func(ctx context.Context, _ SubAgentRun, _ string, params SubAgentParams) (SubAgentResult, error) {
		ws := DispatchWorkspace(ctx)
		if ws == nil {
			return SubAgentResult{}, errors.New("dispatch workspace missing from context")
		}
		if ws.Local() {
			return SubAgentResult{}, errors.New("dispatch workspace must not be the host tree")
		}
		if params.Workdir != ws.WorkDir() {
			return SubAgentResult{}, errors.New("sub-agent workdir differs from the dispatch workspace root")
		}
		if err := ws.WriteFile(ctx, "smoke.txt", []byte("hello from the container\n"), 0o644); err != nil {
			return SubAgentResult{}, err
		}
		return SubAgentResult{Text: "wrote smoke.txt"}, nil
	}

	rt := RetainedRuntime{
		Runner:          run,
		RepoPath:        repo,
		ScopeManager:    fx.mgr,
		RootScopeID:     rootID,
		WorktreeRoot:    t.TempDir(),
		Proposals:       NewProposalRegistry(),
		World:           "container",
		ContainerWorlds: true,
		Containment:     "auto",
		Network:         "allow_all",
		DispatchWorlds: &DispatchWorlds{
			Config: cfg,
			Opener: OpenContainerdWorkspaceSandbox,
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	envelope, err := StartRetainedRun(ctx, rt, "write smoke.txt", SubAgentParams{Role: "developer"}, timeout, false)
	if err != nil {
		t.Fatalf("StartRetainedRun: %v", err)
	}
	if !strings.Contains(envelope, `"world":"container"`) {
		t.Fatalf("envelope does not name the container world: %s", envelope)
	}

	// Teardown failures are caveats on a still-proposal envelope, not errors:
	// a leaked container or stranded scope must fail this acceptance test.
	// An explicit container request never degrades (ResolveWorld fails closed
	// instead of returning a degraded container), so a warning cannot appear.
	var parsed struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Notes  string `json:"notes"`
	}
	if err := json.Unmarshal([]byte(envelope), &parsed); err != nil {
		t.Fatalf("parse proposal envelope: %v", err)
	}
	if parsed.Status != "proposal" {
		t.Fatalf("envelope status = %q, want proposal (%s)", parsed.Status, envelope)
	}
	if parsed.Error != "" {
		t.Fatalf("dispatch reported an error: %s", parsed.Error)
	}
	if parsed.Notes != "" {
		t.Fatalf("dispatch teardown left a caveat (container or scope left behind): %s", parsed.Notes)
	}

	assertProposalFact(t, fx, rootID, SchemaProposalSealed)

	proposals := rt.Proposals.all()
	if len(proposals) != 1 {
		t.Fatalf("proposals = %d, want 1", len(proposals))
	}
	proposal := proposals[0]
	if proposal.delta == nil {
		t.Fatal("proposal has no GitDelta manifest")
	}
	if proposal.world != "container" {
		t.Errorf("proposal world = %q, want container", proposal.world)
	}
	if _, err := os.Stat(proposal.artifactDir); err != nil {
		t.Fatalf("manifest artifact dir %s: %v", proposal.artifactDir, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "smoke.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the host tree changed before settlement: %v", err)
	}

	if _, err := rt.Proposals.settleRetainedProposal(ctx, proposal.id, "select"); err != nil {
		t.Fatalf("select: %v", err)
	}
	if _, err := os.Stat(proposal.artifactDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the artifact dir should be consumed by settlement; stat err = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(repo, "smoke.txt"))
	if err != nil {
		t.Fatalf("read host smoke.txt: %v", err)
	}
	if string(got) != "hello from the container\n" {
		t.Errorf("host smoke.txt = %q", got)
	}
	assertProposalFact(t, fx, rootID, SchemaProposalSettled)
}

// assertProposalFact checks the durable causal record for one proposal fact on
// the session root's owner path. The live lane is the only place both the seal
// and settle facts are produced by the real dispatch path.
func assertProposalFact(t *testing.T, fx *sessionFixtures, rootID, schema string) {
	t.Helper()
	parent, ok := fx.mgr.Get(rootID)
	if !ok {
		t.Fatalf("root scope %s not found", rootID)
	}
	slice, err := fx.store.ReadOwnerPrefix(context.Background(), kerneltrace.TrustedReadContext, parent.OwnerID(), 999, kerneltrace.ModeBoth)
	if err != nil {
		t.Fatalf("read trace owner %s: %v", parent.OwnerID(), err)
	}
	for _, id := range slice.FactIDs() {
		rec, ok := slice.FactsByID[id]
		if !ok {
			continue
		}
		if rec.GetEnvelope().SchemaRef == schema {
			return
		}
	}
	t.Fatalf("no %s fact on the root owner path", schema)
}

// TestLive_ContainerSessionSiblingReport proves a sibling container in a
// container session is seeded from the session's captured state, not the host
// tree, and that the session container survives the dispatch.
func TestLive_ContainerSessionSiblingReport(t *testing.T) {
	addr := strings.TrimSpace(os.Getenv(liveAddrEnv))
	image := strings.TrimSpace(os.Getenv(liveImageEnv))
	if addr == "" || image == "" {
		t.Skipf("set %s and %s to run the container-session sibling verification", liveAddrEnv, liveImageEnv)
	}

	timeout, err := time.ParseDuration(liveActivationEnv(liveTimeoutEnv, "10m"))
	if err != nil || timeout <= 0 {
		timeout = 10 * time.Minute
	}
	cfg := config.WorkspaceConfig{
		Backend: config.BackendContainerd,
		Root:    liveActivationEnv(liveRootEnv, "/workspace"),
		Containerd: config.ContainerdWorkspaceConfig{
			Address:     addr,
			Namespace:   liveActivationEnv(liveNamespaceEnv, "yaah-live"),
			Image:       image,
			Snapshotter: liveActivationEnv(liveSnapshotterEnv, ""),
			FIFODir:     filepath.Join(t.TempDir(), "fifo"),
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	fx, repo, rootID := newSessionFixtures(t)
	session, err := StartSessionSandbox(ctx, cfg, OpenContainerdWorkspaceSandbox, repo, nil)
	if err != nil {
		t.Fatalf("StartSessionSandbox: %v", err)
	}
	t.Cleanup(func() {
		dctx, dcancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer dcancel()
		if derr := session.Destroy(dctx); derr != nil {
			t.Errorf("session destroy: %v", derr)
		}
	})
	if err := session.Workspace().WriteFile(ctx, "session-seed.txt", []byte("only in the session container\n"), 0o644); err != nil {
		t.Fatalf("seed session workspace: %v", err)
	}

	run := func(ctx context.Context, _ SubAgentRun, _ string, params SubAgentParams) (SubAgentResult, error) {
		ws := DispatchWorkspace(ctx)
		if ws == nil || ws.Local() {
			return SubAgentResult{}, errors.New("a sibling dispatch must run in a container workspace")
		}
		data, err := ws.ReadFile(ctx, "session-seed.txt")
		if err != nil {
			return SubAgentResult{}, err
		}
		return SubAgentResult{Text: string(data)}, nil
	}
	rt := RetainedRuntime{
		Runner:          run,
		RepoPath:        repo,
		ScopeManager:    fx.mgr,
		RootScopeID:     rootID,
		WorktreeRoot:    t.TempDir(),
		Proposals:       NewProposalRegistry(),
		World:           "auto",
		ContainerWorlds: true,
		Containment:     "auto",
		Network:         "allow_all",
		DispatchWorlds: &DispatchWorlds{
			Config:         cfg,
			Opener:         OpenContainerdWorkspaceSandbox,
			SessionSandbox: session,
		},
	}

	got, err := StartRetainedRun(ctx, rt, "read the session seed", SubAgentParams{Role: "reviewer"}, timeout, true)
	if err != nil {
		t.Fatalf("StartRetainedRun: %v", err)
	}
	if got != "only in the session container\n" {
		t.Fatalf("sibling report = %q, want the session container's state", got)
	}
	if len(rt.Proposals.all()) != 0 {
		t.Fatal("a report dispatch must not register a proposal")
	}
}

// TestLive_ContainerSessionProposal settles a retained proposal into the
// session container: the sibling runs a developer body, the manifest is
// session-target, select changes the session workspace, and the host repo is
// untouched.
func TestLive_ContainerSessionProposal(t *testing.T) {
	addr := strings.TrimSpace(os.Getenv(liveAddrEnv))
	image := strings.TrimSpace(os.Getenv(liveImageEnv))
	if addr == "" || image == "" {
		t.Skipf("set %s and %s to run the container-session proposal verification", liveAddrEnv, liveImageEnv)
	}
	timeout, err := time.ParseDuration(liveActivationEnv(liveTimeoutEnv, "10m"))
	if err != nil || timeout <= 0 {
		timeout = 10 * time.Minute
	}
	cfg := config.WorkspaceConfig{
		Backend: config.BackendContainerd,
		Root:    liveActivationEnv(liveRootEnv, "/workspace"),
		Containerd: config.ContainerdWorkspaceConfig{
			Address:     addr,
			Namespace:   liveActivationEnv(liveNamespaceEnv, "yaah-live"),
			Image:       image,
			Snapshotter: liveActivationEnv(liveSnapshotterEnv, ""),
			FIFODir:     filepath.Join(t.TempDir(), "fifo"),
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	fx, repo, rootID := newSessionFixtures(t)
	session, err := StartSessionSandbox(ctx, cfg, OpenContainerdWorkspaceSandbox, repo, nil)
	if err != nil {
		t.Fatalf("StartSessionSandbox: %v", err)
	}
	t.Cleanup(func() {
		dctx, dcancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer dcancel()
		if derr := session.Destroy(dctx); derr != nil {
			t.Errorf("session destroy: %v", derr)
		}
	})

	run := func(ctx context.Context, _ SubAgentRun, _ string, params SubAgentParams) (SubAgentResult, error) {
		ws := DispatchWorkspace(ctx)
		if ws == nil || ws.Local() {
			return SubAgentResult{}, errors.New("a sibling proposal must run in a container workspace")
		}
		if err := ws.WriteFile(ctx, "out.txt", []byte("settled in the session\n"), 0o644); err != nil {
			return SubAgentResult{}, err
		}
		return SubAgentResult{Text: "wrote out.txt"}, nil
	}
	rt := RetainedRuntime{
		Runner:          run,
		RepoPath:        repo,
		ScopeManager:    fx.mgr,
		RootScopeID:     rootID,
		WorktreeRoot:    t.TempDir(),
		Proposals:       NewProposalRegistry(),
		World:           "container",
		ContainerWorlds: true,
		Containment:     "auto",
		Network:         "allow_all",
		DispatchWorlds: &DispatchWorlds{
			Config:         cfg,
			Opener:         OpenContainerdWorkspaceSandbox,
			SessionSandbox: session,
		},
	}
	envelope, err := StartRetainedRun(ctx, rt, "write out.txt", SubAgentParams{Role: "developer"}, timeout, false)
	if err != nil {
		t.Fatalf("StartRetainedRun: %v", err)
	}
	if !strings.Contains(envelope, `"target":"session"`) {
		t.Fatalf("envelope target: %s", envelope)
	}
	ps := rt.Proposals.all()
	if len(ps) != 1 {
		t.Fatalf("proposals = %d, want 1", len(ps))
	}
	if _, err := os.Stat(filepath.Join(repo, "out.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the host tree changed before settlement: %v", err)
	}
	if _, err := rt.Proposals.settleRetainedProposal(ctx, ps[0].id, "select"); err != nil {
		t.Fatalf("select into session: %v", err)
	}
	got, err := session.Workspace().ReadFile(ctx, "out.txt")
	if err != nil || string(got) != "settled in the session\n" {
		t.Fatalf("session out.txt = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "out.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the host tree must stay untouched, stat err = %v", err)
	}
}

// TestLive_DispatchContainerShapedGrant verifies the grant-shaped container
// world against a real daemon: the body can write inside the granted subtree,
// an outside write is refused, and the sealed manifest contains only the
// granted change. The shaped path uses an unshaped staging container for the
// host copy-in, then applies that state to the shaped sandbox.
func TestLive_DispatchContainerShapedGrant(t *testing.T) {
	addr := strings.TrimSpace(os.Getenv(liveAddrEnv))
	image := strings.TrimSpace(os.Getenv(liveImageEnv))
	if addr == "" || image == "" {
		t.Skipf("set %s and %s to run the shaped authority live verification", liveAddrEnv, liveImageEnv)
	}

	timeout, err := time.ParseDuration(liveActivationEnv(liveTimeoutEnv, "10m"))
	if err != nil || timeout <= 0 {
		timeout = 10 * time.Minute
	}
	cfg := config.WorkspaceConfig{
		Backend: config.BackendLocal,
		Root:    liveActivationEnv(liveRootEnv, "/workspace"),
		Containerd: config.ContainerdWorkspaceConfig{
			Address:     addr,
			Namespace:   liveActivationEnv(liveNamespaceEnv, "yaah-live"),
			Image:       image,
			Snapshotter: liveActivationEnv(liveSnapshotterEnv, ""),
			FIFODir:     filepath.Join(t.TempDir(), "fifo"),
		},
	}
	fx, repo, rootID := newSessionFixtures(t)
	run := func(ctx context.Context, _ SubAgentRun, _ string, _ SubAgentParams) (SubAgentResult, error) {
		ws := DispatchWorkspace(ctx)
		if ws == nil {
			return SubAgentResult{}, errors.New("dispatch workspace missing from context")
		}
		if err := ws.WriteFile(ctx, "outside.txt", []byte("must not land\n"), 0o644); err == nil {
			return SubAgentResult{}, errors.New("an outside write succeeded under a shaped workspace")
		}
		if err := ws.WriteFile(ctx, "src/inside.txt", []byte("granted\n"), 0o644); err != nil {
			return SubAgentResult{}, err
		}
		return SubAgentResult{Text: "wrote only inside the grant"}, nil
	}
	rt := RetainedRuntime{
		Runner:          run,
		RepoPath:        repo,
		ScopeManager:    fx.mgr,
		RootScopeID:     rootID,
		WorktreeRoot:    t.TempDir(),
		Proposals:       NewProposalRegistry(),
		World:           "container",
		ContainerWorlds: true,
		Containment:     "auto",
		Network:         "deny_all",
		Grants:          []config.GrantConfig{{Path: "src", Access: "readwrite"}},
		DispatchWorlds: &DispatchWorlds{
			Config: cfg,
			Opener: OpenContainerdWorkspaceSandbox,
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	envelope, err := StartRetainedRun(ctx, rt, "write inside the grant", SubAgentParams{Role: "developer"}, timeout, false)
	if err != nil {
		t.Fatalf("StartRetainedRun: %v", err)
	}
	var parsed struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Notes  string `json:"notes"`
	}
	if err := json.Unmarshal([]byte(envelope), &parsed); err != nil {
		t.Fatalf("parse proposal envelope: %v", err)
	}
	if parsed.Status != "proposal" || !strings.Contains(envelope, "src/inside.txt") {
		t.Fatalf("shaped proposal envelope = %s", envelope)
	}
	if parsed.Error != "" {
		t.Fatalf("dispatch reported an error: %s", parsed.Error)
	}
	if parsed.Notes != "" {
		t.Fatalf("dispatch teardown left a caveat (container or scope left behind): %s", parsed.Notes)
	}
	if strings.Contains(envelope, "outside.txt") {
		t.Fatalf("the sealed manifest must not contain the refused outside write: %s", envelope)
	}
}
