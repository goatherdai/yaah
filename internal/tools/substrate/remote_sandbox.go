package substrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sync"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yate/client"
	yateproto "github.com/goatherdai/yate/proto"
)

// remoteBackendName identifies yate-backed sandboxes to SessionSandbox and
// worldinfo. It is distinct from "containerd" so diagnostics never claim a
// local daemon or a paddock.
const remoteBackendName = "remote"

// remoteSandbox implements goatherdsandbox.Sandbox over a yate client session.
// Because it satisfies the runtime Sandbox interface, yaah's existing
// StartSessionSandbox, ProbeImageContract, SessionSandbox and SandboxWorkspace
// — and therefore the host-side apply_out accept seam with Harness guards and
// user approvals — work unchanged for a remote world.
//
// It is platform-neutral (no build tags): the remote client is legal on macOS
// and Windows where the raw containerd adapter refuses to register.
type remoteSandbox struct {
	cfg     config.WorkspaceConfig
	target  string
	dialOpt client.DialOption

	mu        sync.Mutex
	cli       *client.Client
	destroyed bool
}

var _ goatherdsandbox.Sandbox = (*remoteSandbox)(nil)

// OpenRemoteWorkspaceSandbox constructs an unprovisioned remote sandbox
// backed by a yate endpoint. Create remains the caller's explicit lifecycle
// step, matching the Sandbox contract and StartSessionSandbox's probe flow.
func OpenRemoteWorkspaceSandbox(w config.WorkspaceConfig) (goatherdsandbox.Sandbox, error) {
	if err := validateContainerAuthority(w); err != nil {
		return nil, fmt.Errorf("workspace: %w", err)
	}
	if w.Root == "" || path.Clean(w.Root) == "/" {
		return nil, errors.New("workspace: remote workspace.root must be a dedicated absolute directory (default: /workspace)")
	}
	if w.Yate.ImageDigest == "" {
		return nil, errors.New("workspace: workspace.yate.image_digest is required for a remote workspace")
	}
	var target string
	switch {
	case w.Yate.UnixSocket != "" && w.Yate.Address != "":
		return nil, errors.New("workspace: set either workspace.yate.address or workspace.yate.unix_socket, not both")
	case w.Yate.UnixSocket != "":
		target = "unix://" + w.Yate.UnixSocket
	case w.Yate.Address != "":
		target = w.Yate.Address
	default:
		return nil, errors.New("workspace: workspace.yate.address (or unix_socket) is required for backend remote")
	}

	var dialOpt client.DialOption
	if w.Yate.CACert != "" || w.Yate.Cert != "" || w.Yate.Key != "" {
		if w.Yate.CACert == "" || w.Yate.Cert == "" || w.Yate.Key == "" {
			return nil, errors.New("workspace: ca_cert, cert and key must all be set together for yate mTLS")
		}
		opt, err := client.WithMTLS(w.Yate.CACert, w.Yate.Cert, w.Yate.Key, w.Yate.ServerName)
		if err != nil {
			return nil, fmt.Errorf("workspace: load yate mTLS credentials: %w", err)
		}
		dialOpt = opt
	} else {
		// Unix sockets authenticate via SO_PEERCRED; plaintext TCP is reachable
		// only when the caller configured insecure_loopback (validated in config).
		dialOpt = client.WithInsecure()
	}
	return &remoteSandbox{cfg: w, target: target, dialOpt: dialOpt}, nil
}

func (r *remoteSandbox) Backend() string { return remoteBackendName }

func (r *remoteSandbox) Capabilities() goatherdsandbox.SandboxCapabilities {
	return goatherdsandbox.SandboxCapabilities{
		Lifecycle:   true,
		Exec:        true,
		FileIO:      true,
		Diff:        true,
		Isolated:    true,
		Containment: kerneltrace.ContainContained,
	}
}

func (r *remoteSandbox) Create(ctx context.Context, spec goatherdsandbox.SandboxSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.destroyed {
		return errors.New("remote sandbox was already destroyed")
	}
	if r.cli != nil {
		return nil
	}
	cli, err := client.Dial(ctx, r.target, r.dialOpt)
	if err != nil {
		return fmt.Errorf("remote workspace dial: %w", err)
	}
	ver, err := cli.Version(ctx)
	if err != nil {
		_ = cli.Close()
		return fmt.Errorf("remote workspace Version: %w", err)
	}
	if ver.ProtocolVersion != yateproto.ProtocolVersion {
		_ = cli.Close()
		return fmt.Errorf("remote workspace protocol version %q (client expects %q)", ver.ProtocolVersion, yateproto.ProtocolVersion)
	}
	probe, err := cli.Probe(ctx, r.cfg.Yate.ImageDigest)
	if err != nil {
		_ = cli.Close()
		return fmt.Errorf("remote workspace attestation Probe: %w", err)
	}
	if probe.EnforcementEvidence != yateproto.EnforcementEvidence {
		_ = cli.Close()
		return fmt.Errorf("remote workspace enforcement evidence %q (want %q)", probe.EnforcementEvidence, yateproto.EnforcementEvidence)
	}
	grant, err := compileSessionGrant(r.cfg)
	if err != nil {
		_ = cli.Close()
		return err
	}
	if err := cli.Open(ctx, grant); err != nil {
		_ = cli.Close()
		return fmt.Errorf("remote workspace session Open: %w", err)
	}
	if err := cli.Create(ctx); err != nil {
		_ = cli.Destroy(context.WithoutCancel(ctx))
		_ = cli.Close()
		return fmt.Errorf("remote workspace Create: %w", err)
	}
	r.cli = cli
	return nil
}

func (r *remoteSandbox) Destroy(ctx context.Context) error {
	r.mu.Lock()
	cli := r.cli
	r.cli = nil
	r.destroyed = true
	r.mu.Unlock()
	if cli == nil {
		return nil
	}
	// Revocation must outlive a cancelled session context: Destroy revokes the
	// server capability token and destroys the remote container.
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	err := cli.Destroy(dctx)
	cerr := cli.Close()
	return errors.Join(err, cerr)
}

func (r *remoteSandbox) Capture(ctx context.Context) (kerneltrace.WorkspaceState, error) {
	cli, err := r.client()
	if err != nil {
		return kerneltrace.WorkspaceState{}, err
	}
	tok, err := cli.Capture(ctx)
	if err != nil {
		return kerneltrace.WorkspaceState{}, err
	}
	return kerneltrace.WorkspaceState{
		Backend:  "yate-remote",
		Revision: tok.Id,
		Data: map[string]any{
			"token_id":     tok.Id,
			"digest":       tok.Digest,
			"base_digest":  tok.BaseDigest,
			"created_unix": tok.CreatedAtUnix,
		},
	}, nil
}

func (r *remoteSandbox) Apply(ctx context.Context, ws kerneltrace.WorkspaceState) error {
	// Retained-world Apply / WorldLane resume is Phase 4 work; session accept
	// uses apply_out onto the host tree rather than container Apply.
	return fmt.Errorf("%w: remote world Apply awaits the WorldLane retained-world phase", goatherdsandbox.ErrUnsupported)
}

func (r *remoteSandbox) Diff(ctx context.Context, ws kerneltrace.WorkspaceState, maxLines int) (string, []string, error) {
	cli, err := r.client()
	if err != nil {
		return "", nil, err
	}
	tok := &yateproto.StateToken{Id: ws.Revision}
	if d := ws.Data; d != nil {
		if s, ok := d["token_id"].(string); ok {
			tok.Id = s
		}
		if s, ok := d["digest"].(string); ok {
			tok.Digest = s
		}
		if s, ok := d["base_digest"].(string); ok {
			tok.BaseDigest = s
		}
		if n, ok := d["created_unix"].(int64); ok {
			tok.CreatedAtUnix = n
		}
	}
	res, err := cli.DiffSinceBaseline(ctx, tok, int32(maxLines))
	if err != nil {
		return "", nil, err
	}
	return res.Diff, res.Files, nil
}

func (r *remoteSandbox) Exec(ctx context.Context, req goatherdsandbox.ExecRequest) (goatherdsandbox.ExecResult, error) {
	cli, err := r.client()
	if err != nil {
		return goatherdsandbox.ExecResult{ExitCode: -1}, err
	}
	cwd := req.Cwd
	if cwd == "" {
		cwd = r.cfg.Root
	} else if !path.IsAbs(cwd) {
		cwd = path.Join(r.cfg.Root, cwd)
	}

	// yate's protocol fixes Shell() to (sh, -c). Sandbox callers occasionally
	// invoke a binary directly; wrap non-shell commands via positional "$@"
	// so argv is never re-parsed through shell string quoting.
	cmd, args := req.Command, req.Args
	if cmd != "sh" {
		args = append([]string{"-c", `exec "$@"`, "yate-exec", cmd}, args...)
		cmd = "sh"
	}
	res, execErr := cli.Exec(ctx, client.ExecRequest{
		Command:         cmd,
		Args:            args,
		Cwd:             cwd,
		Stdin:           req.Stdin,
		SeparateStreams: true, // SandboxWorkspace combines streams itself when wanted
	})
	if res.ExitCode >= 0 {
		// Non-zero exit is a completed command for the kernel Sandbox contract.
		return goatherdsandbox.ExecResult{
			ExitCode: res.ExitCode,
			Stdout:   res.Stdout,
			Stderr:   res.Stderr,
			Duration: 0,
		}, nil
	}
	if execErr == nil {
		execErr = errors.New("remote exec failed to start")
	}
	return goatherdsandbox.ExecResult{ExitCode: -1}, execErr
}

func (r *remoteSandbox) ReadFile(ctx context.Context, p string) ([]byte, error) {
	cli, err := r.client()
	if err != nil {
		return nil, err
	}
	if !path.IsAbs(p) {
		p = path.Join(r.cfg.Root, p)
	}
	return cli.ReadFile(ctx, p)
}

func (r *remoteSandbox) WriteFile(ctx context.Context, p string, data []byte, perm fs.FileMode) error {
	cli, err := r.client()
	if err != nil {
		return err
	}
	if !path.IsAbs(p) {
		p = path.Join(r.cfg.Root, p)
	}
	return cli.WriteFile(ctx, p, data, perm)
}

func (r *remoteSandbox) client() (*client.Client, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cli == nil || r.destroyed {
		return nil, errors.New("remote workspace sandbox is not created")
	}
	return r.cli, nil
}
