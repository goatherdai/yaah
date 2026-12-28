package config

import (
	"path"
	"path/filepath"
	"strings"
)

// Backend identifiers for WorkspaceConfig.Backend.
const (
	// BackendLocal runs tools on the host filesystem, as yaah always has.
	// It is the default and the byte-for-byte legacy path.
	BackendLocal = "local"
	// BackendContainerd runs tools inside a containerd sandbox, reached
	// through goatherd-runtime's sandbox registry as its "containerd"
	// backend (the sandbox/croft adapter over goatherd-croft): a real
	// Linux filesystem boundary per session. The yaah client must
	// run where the daemon runs — natively on Linux, or inside WSL2 (where
	// GOOS=linux); a Windows/macOS-native yaah cannot select this backend
	// and config validation refuses it at load. That refusal is backed at
	// the seam as well as here: the adapter registers no backend off-Linux,
	// so opening one fails rather than returning something unusable.
	// Pointing a non-Linux client at a remote daemon is not part of this
	// config surface.
	BackendContainerd = "containerd"
	// BackendRemote runs tools inside a remote containerd world reached
	// through a yate service (the capability gate inside a Linux VM such as
	// Colima) rather than a containerd socket. It is allowed on any client OS:
	// the host never holds a containerd socket and never receives one. The
	// container boundary is the enforcement (ContainContained); it is never
	// syscall-deny paddock parity. Config alias "yate" normalizes to "remote".
	BackendRemote = "remote"
)

// WorkspaceConfig selects where tool execution happens. No workspace stanza
// means the local backend and the legacy behaviour; the stanza exists so the
// isolated-workspace plan's config surface (§1.1) has a single home.
type WorkspaceConfig struct {
	// Backend is "local" (default), "containerd", or "remote".
	Backend string `yaml:"backend"`

	// Root is the containment root inside the sandbox — the in-container
	// directory every relative tool path resolves against. It maps to the
	// kernel adapter's Workdir. Default "/workspace". Only meaningful for
	// the containerd backend; validated to be absolute and not "/" when it
	// is in effect (a "/" root would silently scope the whole container).
	Root string `yaml:"root"`

	// Containerd holds the containerd backend's connection and image
	// settings. Only meaningful when Backend is "containerd".
	Containerd ContainerdWorkspaceConfig `yaml:"containerd"`

	// Yate holds the remote yate gate's endpoint, transport-auth and pinned
	// image settings. Only meaningful when Backend is "remote". Address and
	// credential paths support ${ENV_VAR} substitution from host env.
	Yate YateWorkspaceConfig `yaml:"yate"`

	// The fields below are per-dispatch authority overrides, not user
	// config. RetainedRuntime fills them from the dispatch's grants and
	// network posture before a sibling container is opened; yaml:"-" keeps
	// them out of the session config surface.
	//
	// WritableRoots are container-absolute paths under Root; an empty list
	// with MaskWorkspace set means the workspace is read-only.
	WritableRoots []string `yaml:"-"`
	// MaskWorkspace shapes the workspace read-only even when no writable
	// root is granted. It distinguishes an all-read-only grant declaration
	// from the unshaped default.
	MaskWorkspace bool `yaml:"-"`
	// Network is the sandbox network posture after lowering: "host",
	// "none", or "broker". Empty keeps the backend default ("none").
	Network string `yaml:"-"`
	// BrokerHosts is the exact-host allowlist for Network "broker".
	BrokerHosts []string `yaml:"-"`
}

// ContainerdWorkspaceConfig is the containerd backend's settings block.
// The fields map one-to-one onto the sandbox/croft adapter's Config, which
// mirrors goatherd-croft's in turn — the adapter owns that type so this
// config surface never has to import croft.
type ContainerdWorkspaceConfig struct {
	// Address is the containerd socket or endpoint. Empty uses containerd's
	// own default resolution.
	Address string `yaml:"address"`

	// Namespace isolates this backend's containers and snapshots from other
	// containerd users on the same host. Empty defaults to "default".
	Namespace string `yaml:"namespace"`

	// Image is the base image provisioned for the session. Required when
	// the backend is containerd: a sandbox with no base filesystem has
	// nothing to run. The image must satisfy the D5 contract (sh, GNU
	// stat, GNU find, git, rg, base64, and a Go toolchain) —
	// ProbeImageContract verifies it at startup.
	Image string `yaml:"image"`

	// Snapshotter selects the containerd snapshotter plugin. Empty uses the
	// adapter's default ("overlayfs").
	Snapshotter string `yaml:"snapshotter"`

	// FIFODir is where the containerd *client* creates the FIFOs that carry
	// a task's and exec's stdio. containerd's own default (/run/containerd/
	// fifo) is root-owned, so an unprivileged yaah cannot create its FIFOs
	// there; an empty value normalizes to a directory under the yaah home
	// (<HomeDir>/containerd-fifo), which root can also use (the daemon-side
	// shim opens the FIFOs by path and runs as root, so either location
	// serves it). Empty survives load only when the home does not resolve
	// absolutely — validation then refuses the stanza rather than let the
	// root-only default apply silently. Must be absolute when set.
	FIFODir string `yaml:"fifo_dir"`
}

// YateWorkspaceConfig is the settings block for workspace.backend: remote.
// It describes how the host reaches a yate service (typically over a local
// SSH port-forward or a Unix socket), never a containerd daemon address.
type YateWorkspaceConfig struct {
	// Address is the yate TCP endpoint (host:port), normally loopback on the
	// host because an SSH port-forward reaches into the VM.
	Address string `yaml:"address"`
	// UnixSocket is a local Unix domain socket path to a yate service (an
	// alternative to Address for same-host/VM-local access).
	UnixSocket string `yaml:"unix_socket"`
	// CACert is the PEM CA certificate that signs yate's server certificate.
	CACert string `yaml:"ca_cert"`
	// Cert and Key are the client's PEM mTLS certificate and private key.
	Cert string `yaml:"cert"`
	Key  string `yaml:"key"`
	// ServerName overrides the expected server certificate name (SNI).
	ServerName string `yaml:"server_name"`
	// InsecureLoopback explicitly opts into plaintext gRPC on a loopback
	// address (local development only; tokens are not peer-cert bound).
	InsecureLoopback bool `yaml:"insecure_loopback"`
	// Image is a display/diagnostic label for the remote workspace image.
	// The service pins the actual image reference server-side; the grant only
	// carries the pinned digest below, so a client cannot swap images.
	Image string `yaml:"image"`
	// ImageDigest is the pinned sha256 manifest digest sent in the session
	// grant and checked against service attestation. Required.
	ImageDigest string `yaml:"image_digest"`
	// Timeout is the session grant TTL (Go duration, max 24h). Default 10m.
	Timeout string `yaml:"timeout"`
}

// normalizeWorkspace applies the documented defaults so a stanza that only
// sets a backend still yields a fully-formed config. It is idempotent.
func normalizeWorkspace(w *WorkspaceConfig) {
	if w.Backend == "" {
		w.Backend = BackendLocal
	}
	w.Backend = strings.TrimSpace(w.Backend)
	if w.Backend == "yate" {
		w.Backend = BackendRemote
	}
	w.Yate.Address = SubstituteEnv(w.Yate.Address)
	w.Yate.UnixSocket = SubstituteEnv(w.Yate.UnixSocket)
	w.Yate.CACert = SubstituteEnv(w.Yate.CACert)
	w.Yate.Cert = SubstituteEnv(w.Yate.Cert)
	w.Yate.Key = SubstituteEnv(w.Yate.Key)
	w.Yate.ImageDigest = SubstituteEnv(w.Yate.ImageDigest)
	if w.Backend == BackendRemote && strings.TrimSpace(w.Yate.Timeout) == "" {
		w.Yate.Timeout = "10m"
	}
	if w.Containerd.Namespace == "" {
		w.Containerd.Namespace = "default"
	}
	// Root defaults to the containment root the workspace surface assumes.
	// It is only consumed by the containerd backend, but normalizing it for
	// both keeps the field's meaning independent of the backend in effect.
	// Cleaned so the configured, validated, and resolved values agree:
	// "//workspace" and "/workspace" are one root, not two.
	if w.Root == "" {
		w.Root = "/workspace"
	} else {
		w.Root = path.Clean(w.Root)
	}
	// A socket path is the kind of value a deployment keeps in the
	// environment; provider fields get the same treatment.
	w.Containerd.Address = SubstituteEnv(w.Containerd.Address)
	w.Containerd.FIFODir = SubstituteEnv(w.Containerd.FIFODir)
	// The client — not the daemon — creates the task/exec stdio FIFOs, so
	// the directory must be writable by yaah's own uid. containerd's default
	// (/run/containerd/fifo) is root-only, and the obvious alternative — a
	// predictable name under the shared temp dir — can be pre-created by
	// another local user (the client's MkdirAll accepts an existing dir
	// without checking its owner). The yaah home works for both an
	// unprivileged session and a root one: it is single-user territory, and
	// the shim, which reads the FIFOs, is root and bypasses the client's
	// 0700. The configured value passes through as-is, like the socket
	// address.
	//
	// A home that does not resolve absolutely — a relative $YAAH_HOME,
	// since with $HOME unset Load fails earlier at the config path —
	// yields a relative path, which the absolute-path rule rejects. Leave
	// the field empty instead, so validation names the condition rather
	// than the config rejecting a value its own default produced.
	if w.Containerd.FIFODir == "" {
		if dir := filepath.Join(HomeDir(), "containerd-fifo"); filepath.IsAbs(dir) {
			w.Containerd.FIFODir = dir
		}
	}
}
