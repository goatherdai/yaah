package substrate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/goatherdai/goatherd-runtime/sandbox/confinement"
	"github.com/goatherdai/goatherd-runtime/sandbox/containment"

	"github.com/goatherdai/yaah/internal/atomicfile"
	"github.com/goatherdai/yaah/internal/process"
)

// ExecRequest describes a command to run in a workspace.
type ExecRequest struct {
	Command string
	Args    []string
	// Cwd overrides the workspace working directory for this command.
	Cwd string
	// Stdin, when non-nil, is fed to the command.
	Stdin []byte
	// SeparateStreams keeps stdout and stderr apart. Leave false for combined
	// output, which preserves interleaving — what shells and build tools want.
	// Set it when the caller parses one stream, as diff does with stdout.
	SeparateStreams bool
}

// ExecResult is the outcome of a workspace command.
//
// ExitCode is -1 when the command could not be started at all, and >= 0 when it
// ran — including a non-zero exit. Callers that used to distinguish via
// *exec.ExitError must branch on this instead, because a sandbox reports an exit
// code without an error.
//
// Stdout carries *combined* output for a local workspace unless the request asked
// for separate streams, preserving the interleaving tools relied on before
// workspaces existed. A remote workspace keeps the streams apart, so callers that
// parse stdout must set SeparateStreams.
type ExecResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// Workspace is where a tool's files live and where its commands run.
//
// Every filesystem and process operation a tool performs goes through this
// interface. That is what lets one tool implementation operate on the host during
// a normal session and inside an isolated substrate — a git worktree or a
// container — when a supervised run asks for one.
//
// I/O methods receive paths already resolved by ResolvePath, so containment is
// checked once at the boundary rather than re-derived per call.
type Workspace interface {
	// ResolvePath validates a caller-supplied path and returns the absolute path
	// to operate on, enforcing containment.
	ResolvePath(path string) (string, error)

	// ResolveWritePath is ResolvePath plus the harness-configuration guard:
	// a mutating tool must use it so a write to a role file, skill, plan, or
	// yaah config/state is refused or requires approval. Reads use
	// ResolvePath and are never gated.
	ResolveWritePath(path string) (string, error)

	// WorkDir is the directory relative paths and commands resolve against.
	// Empty means the process working directory (the pre-workspace behaviour).
	WorkDir() string

	// Join joins path elements using this workspace's syntax. A sandbox is POSIX
	// regardless of the host OS, so tools must not use filepath.Join for
	// workspace paths.
	Join(elem ...string) string

	// Local reports whether this workspace is the host filesystem. Tools that
	// need host-only facilities (PowerShell, a host toolchain) use it to fail
	// clearly instead of silently operating on the wrong machine.
	Local() bool

	// Shell returns the program and flag for running a shell command string,
	// for example ("sh", "-c").
	Shell() (string, string)

	ReadFile(ctx context.Context, path string) ([]byte, error)

	// WriteFile is atomic: a reader never observes a partially written file, and
	// a crash mid-write cannot truncate the original.
	WriteFile(ctx context.Context, path string, data []byte, perm fs.FileMode) error
	// Append adds data to the end of path, creating the file (and applying
	// perm) when it is missing. The host uses O_APPEND so concurrent writers
	// do not lose data; a substrate must append rather than rewrite.
	Append(ctx context.Context, path string, data []byte, perm fs.FileMode) error
	// ReadRange returns up to length bytes starting at the zero-based byte
	// offset. A short result means EOF. It exists so tail/checksum-style tools
	// can read a bounded window without materializing a large file.
	ReadRange(ctx context.Context, path string, offset, length int64) ([]byte, error)

	Stat(ctx context.Context, path string) (fs.FileInfo, error)
	// Lstat is Stat without following a final symlink, matching os.Lstat. Walks
	// use it for their root so a symlink root is reported as a link and not
	// descended, which is what filepath.WalkDir's Lstat-based root check does.
	Lstat(ctx context.Context, path string) (fs.FileInfo, error)
	// ReadDir lists a directory. Entries are not sorted by the implementation;
	// callers that need a stable order must sort.
	ReadDir(ctx context.Context, path string) ([]fs.DirEntry, error)
	// Remove deletes a file or an empty directory, matching os.Remove. A
	// non-empty directory is an error.
	Remove(ctx context.Context, path string) error
	// RemoveAll deletes path and, when it is a directory, everything under it,
	// matching os.RemoveAll. A missing path is not an error. Implementations
	// must refuse the workspace root.
	RemoveAll(ctx context.Context, path string) error
	MkdirAll(ctx context.Context, path string, perm fs.FileMode) error

	// Move renames src to dst, preserving the file's bytes and permission mode.
	// Both paths arrive already resolved. An implementation MAY replace an
	// existing dst: the no-clobber rule belongs to the move/copy tools, which
	// refuse an existing destination unless force is set, so a substrate must not
	// add a second, divergent one here. Directories are the caller's to refuse.
	Move(ctx context.Context, src, dst string) error
	// Copy duplicates src at dst with src's bytes and permission mode, leaving
	// src in place. Same contract as Move.
	Copy(ctx context.Context, src, dst string) error

	// Exec runs a command. A non-nil error reports that the command could not be
	// started or exited non-zero; callers that need the distinction inspect
	// ExecResult.ExitCode.
	Exec(ctx context.Context, req ExecRequest) (ExecResult, error)
}

// WorkspaceSetter is implemented by tools that operate on a workspace. The
// registry injects the session's workspace automatically, so tools never
// construct one.
type WorkspaceSetter interface {
	SetWorkspace(ws Workspace)
}

// LocalWorkspace is the host filesystem: the default, and what every session
// used before workspaces existed.
//
// When a confiner is set, Exec runs commands under the containment jail
// (Landlock's syscall filtering on Linux, Seatbelt's sandbox profiles on
// macOS, winacl's write-restricted access checks on Windows) with the
// workspace as the sole writable root. The orchestrator's
// workspace never carries one, so its commands keep running unconfined; a
// confiner is attached only on the sub-agent workdir lane (that run's bound
// world).
type LocalWorkspace struct {
	pv *PathValidator

	// confiner, when non-nil, is the syscall-deny backend. nil is the host path:
	// commands run unconfined (the orchestrator's workspace, always).
	confiner containment.Backend
	// placement decides whether a confined run jails or falls back to advisory.
	placement containment.Placement
	// network is the egress axis of the confinement spec.
	network confinement.NetworkPolicy
	// writableRoots narrows the jail's writable set (yaah-ihfh.2) and narrowed
	// records that a set was declared. The two are separate because an
	// all-readonly declaration is legitimately empty — and must mean "nothing
	// writable", not "the legacy whole-world root".
	writableRoots []string
	narrowed      bool
	// confinedEnv, when non-empty, overrides the process environment for
	// confined commands — the redirect that points HOME/TMPDIR/caches into the
	// worktree's scratch.
	confinedEnv []string
	// degrade, when non-nil, records the one-time decision to run this
	// workspace unconfined because the bound backend could not establish the
	// jail it promised. Clones share the pointer, so the record is per
	// workspace rather than per call.
	degrade *confinementDowngrade
}

var _ Workspace = (*LocalWorkspace)(nil)

func newLocalWorkspace(pv *PathValidator) *LocalWorkspace {
	return &LocalWorkspace{pv: pv}
}

// confinementDowngrade is the record of a workspace that could not be jailed
// and runs unconfined instead. One workspace value is cloned per tool call, so
// the record lives behind a pointer and is shared across the clones: the
// fallback is decided once, reported once, and visible to whoever asks later.
type confinementDowngrade struct {
	once   sync.Once
	mu     sync.Mutex
	reason string
}

// record stores the first reason and reports it; later calls return "". The
// first failure is the informative one — the rest are the same condition. A nil
// record (a workspace built without confinement) accepts the call and reports
// nothing, so a caller need not test the pointer first.
func (d *confinementDowngrade) record(reason string) (first string) {
	if d == nil {
		return ""
	}
	d.once.Do(func() {
		d.mu.Lock()
		d.reason = reason
		d.mu.Unlock()
		first = reason
	})
	return first
}

// get reports the recorded reason, if a downgrade happened.
func (d *confinementDowngrade) get() (string, bool) {
	if d == nil {
		return "", false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reason, d.reason != ""
}

// ConfinementDegraded reports whether commands in this workspace run unconfined
// because the backend could not establish its jail, and why.
func (w *LocalWorkspace) ConfinementDegraded() (string, bool) { return w.degrade.get() }

// degradedReporter is implemented by workspaces that can lose their jail at
// run time. Kept separate from Workspace so a remote or container substrate,
// which cannot degrade silently, simply does not implement it.
type degradedReporter interface {
	ConfinementDegraded() (string, bool)
}

// WorkspaceDegraded reports whether ws lost its jail and is running unconfined,
// and why. It reports false for workspaces that never requested confinement.
func WorkspaceDegraded(ws Workspace) (string, bool) {
	d, ok := ws.(degradedReporter)
	if !ok {
		return "", false
	}
	return d.ConfinementDegraded()
}

// NewLocalWorkspace exposes the host workspace for callers that construct a
// tool registry outside the composition root (tests, protocol adapters).
func NewLocalWorkspace(pv *PathValidator) Workspace {
	return newLocalWorkspace(pv)
}

// NewConfinedLocalWorkspace returns a local workspace whose commands run under
// backend's syscall jail, with the workspace's working directory as the sole
// writable root. placement resolves whether the jail is used: PlacementPaddock
// fails closed when the host cannot jail, PlacementAuto falls back to advisory,
// PlacementAdvisory never jails. The orchestrator's workspace is never built
// this way.
func NewConfinedLocalWorkspace(pv *PathValidator, backend containment.Backend, placement containment.Placement, network confinement.NetworkPolicy) *LocalWorkspace {
	return &LocalWorkspace{
		pv:        pv,
		confiner:  backend,
		placement: placement,
		network:   network,
		degrade:   &confinementDowngrade{},
	}
}

// WithWritableRoots narrows the jail to the given roots (yaah-ihfh.2). A nil
// or empty slice is meaningful: the caller declared a grant set with no
// writable root (all-readonly), so writes in the world are denied and only the
// housekeeping scratch stays writable. The legacy single root is the *absence*
// of a call — not an empty call. Roots are absolute and already checked to
// live inside the world (ResolveGrants).
func (w *LocalWorkspace) WithWritableRoots(roots []string) *LocalWorkspace {
	clone := *w
	clone.writableRoots = append([]string(nil), roots...)
	clone.narrowed = true
	return &clone
}

// Confined reports whether this local workspace runs commands under a
// confinement backend, or is configured to fail closed without one. A client
// workspace overlay must not bypass either posture.
//
// A nil receiver is not confined: a test double embedding *LocalWorkspace
// promotes this method, and a double that leaves the embedded pointer nil still
// has to answer the question (the git tool asks it before every write).
func (w *LocalWorkspace) Confined() bool {
	if w == nil {
		return false
	}
	if _, ok := w.degrade.get(); ok {
		// The jail was requested and could not be established, so commands run on
		// the host path: reporting "jailed" here would be a lie.
		return false
	}
	return w.confiner != nil || w.placement == containment.PlacementPaddock
}

// WritableRoots reports the jail's declared writable set and whether a set was
// declared at all. The two facts are separate because an all-readonly
// declaration is legitimately empty and means "nothing writable", not "the
// legacy whole-worktree root" (see WithWritableRoots). Whoever explains the
// boundary needs the distinction: a narrowed workspace has plural roots (or
// none), so a sentence about "its only writable root" would name a boundary it
// does not have (yaah-ihfh.2). A nil receiver declares nothing, matching
// Confined.
func (w *LocalWorkspace) WritableRoots() (roots []string, declared bool) {
	if w == nil {
		return nil, false
	}
	return append([]string(nil), w.writableRoots...), w.narrowed
}

// WithEnv returns a copy of the workspace with extra environment variables
// applied to every confined command (keys here override the process
// environment). It copies rather than mutating the receiver, so a workspace
// handed to more than one registry is never altered under another's feet.
func (w *LocalWorkspace) WithEnv(env []string) *LocalWorkspace {
	clone := *w
	clone.confinedEnv = env
	return &clone
}

func (w *LocalWorkspace) ResolvePath(path string) (string, error) {
	return ResolvePathWithPV(w.pv, path)
}

// ResolveWritePath applies the harness-path guard on top of ResolvePath. The
// workspace write methods enforce the same policy as a backstop, so a tool that
// forgets this still cannot write harness configuration.
func (w *LocalWorkspace) ResolveWritePath(path string) (string, error) {
	return ResolveWritePathWithPV(w.pv, path)
}

// checkWrite applies the harness-path guard to an already-resolved path. It is
// the workspace-level backstop: a tool that forgets ResolveWritePath still
// cannot write a role file, skill, plan, or yaah config/state.
func (w *LocalWorkspace) checkWrite(path string) error {
	if w.pv == nil {
		return nil
	}
	return w.pv.CheckHarnessWrite(path)
}

func (w *LocalWorkspace) WorkDir() string {
	if w.pv == nil {
		return ""
	}
	return w.pv.WorkDir
}

func (w *LocalWorkspace) Local() bool { return true }

func (w *LocalWorkspace) Join(elem ...string) string { return filepath.Join(elem...) }

// WorkspaceConfined reports whether a workspace declares confinement. The
// optional interface keeps sandbox implementations free to omit it.
func WorkspaceConfined(ws Workspace) bool {
	if c, ok := ws.(interface{ Confined() bool }); ok {
		return c.Confined()
	}
	return false
}

func (w *LocalWorkspace) Shell() (string, string) {
	if runtime.GOOS != "windows" {
		return "sh", "-c"
	}
	if _, err := exec.LookPath("pwsh"); err == nil {
		return "pwsh", "-Command"
	}
	return "powershell", "-Command"
}

func (w *LocalWorkspace) ReadFile(_ context.Context, path string) ([]byte, error) {
	return os.ReadFile(path)
}

// Append opens with O_APPEND so two writers cannot overwrite each other's
// records; each Write is placed at the then-current end of file.
func (w *LocalWorkspace) Append(_ context.Context, path string, data []byte, perm fs.FileMode) error {
	if err := w.checkWrite(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ReadRange seeks to offset and reads at most length bytes. A non-positive
// length is an empty read, not an error: callers use it to request nothing.
func (w *LocalWorkspace) ReadRange(_ context.Context, path string, offset, length int64) ([]byte, error) {
	if offset < 0 {
		return nil, fmt.Errorf("read range: offset must be non-negative")
	}
	if length <= 0 {
		return []byte{}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(f, length))
}

// WriteFile delegates to AtomicWriteFile so the crash-safety guarantee
// (temp file plus rename in the same directory) is preserved exactly.
func (w *LocalWorkspace) WriteFile(_ context.Context, path string, data []byte, perm fs.FileMode) error {
	if err := w.checkWrite(path); err != nil {
		return err
	}
	return AtomicWriteFile(path, data, perm)
}

func (w *LocalWorkspace) Stat(_ context.Context, path string) (fs.FileInfo, error) {
	return os.Stat(path)
}

// Lstat mirrors os.Lstat: the link itself, not its target.
func (w *LocalWorkspace) Lstat(_ context.Context, path string) (fs.FileInfo, error) {
	return os.Lstat(path)
}

func (w *LocalWorkspace) ReadDir(_ context.Context, path string) ([]fs.DirEntry, error) {
	return os.ReadDir(path)
}

func (w *LocalWorkspace) Remove(_ context.Context, path string) error {
	// os.Remove already removes a file or an empty directory, which is the
	// Workspace contract rmdir and delete both rely on.
	if err := w.checkWrite(path); err != nil {
		return err
	}
	return os.Remove(path)
}

// RemoveAll deletes a tree, matching os.RemoveAll. It refuses the workspace
// root: recursive removal is the one call where a path bug would be
// unrecoverable, and the tool layer's guard should not be the only one.
func (w *LocalWorkspace) RemoveAll(_ context.Context, path string) error {
	if IsRootPath(path) || (w.pv != nil && w.pv.WorkspaceRoot != "" && SameHostPath(path, w.pv.WorkspaceRoot)) {
		return fmt.Errorf("refusing to remove the workspace root %s", path)
	}
	if err := w.checkWrite(path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

// IsRootPath reports whether p is a filesystem root: "/" on POSIX, or a volume
// root such as "C:\" on Windows.
func IsRootPath(p string) bool {
	return filepath.Clean(p) == filepath.VolumeName(p)+string(filepath.Separator)
}

// SameHostPath compares two host paths after resolving symlinks, so a caller
// that passes /var/... matches the /private/var/... root the validator stores,
// and a Windows short name matches its long form. Case is folded on Windows,
// where the filesystem is case-insensitive.
func SameHostPath(a, b string) bool {
	if resolved, err := filepath.EvalSymlinks(a); err == nil {
		a = resolved
	}
	if resolved, err := filepath.EvalSymlinks(b); err == nil {
		b = resolved
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (w *LocalWorkspace) MkdirAll(_ context.Context, path string, perm fs.FileMode) error {
	// Not harness-guarded: creating an empty directory changes no policy,
	// and guarding it would double-prompt every write that creates its
	// parent (the file itself is guarded at WriteFile/ResolveWritePath).
	return os.MkdirAll(path, perm)
}

// PartialMoveError reports a cross-filesystem move that copied the file but
// could not remove the source. The destination exists, so callers that track
// changes must record it even though Move returned an error; the message says
// so, because a plain retry without force will be refused as a clobber.
type PartialMoveError struct {
	Src string
	Dst string
	Err error
}

func (e *PartialMoveError) Error() string {
	return fmt.Sprintf("destination %s was created, but the source %s could not be removed: %v; remove one of the two files before retrying", e.Dst, e.Src, e.Err)
}

func (e *PartialMoveError) Unwrap() error { return e.Err }

// ErrCrossDevice marks a substrate move that refused because the source and
// destination are on different mounts. A caller may copy+remove only for this
// error; any other move failure may have left partial state.
var ErrCrossDevice = errors.New("cross-device move")

// IsCrossDeviceErr recognises the platform's cross-filesystem rename error.
// Windows reports ERROR_NOT_SAME_DEVICE (17) where Unix reports EXDEV (18).
func IsCrossDeviceErr(err error) bool {
	if errors.Is(err, ErrCrossDevice) || errors.Is(err, syscall.EXDEV) {
		return true
	}
	return runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(17))
}

// Move renames a file on the host. os.Rename moves the directory entry, so the
// content, the mode, and (within one filesystem) ownership survive without the
// bytes ever being read — the cheapest exact move available. Across filesystems
// (EXDEV) it falls back to Copy plus Remove, matching the sandbox mv's
// transparent behavior at the cost of actually reading the bytes.
func (w *LocalWorkspace) Move(ctx context.Context, src, dst string) error {
	// Both ends matter: moving a role file out of the protected tree is a
	// mutation just as much as moving one in.
	if err := w.checkWrite(src); err != nil {
		return err
	}
	if err := w.checkWrite(dst); err != nil {
		return err
	}
	err := os.Rename(src, dst)
	if err == nil || !IsCrossDeviceErr(err) {
		return err
	}
	if cerr := w.Copy(ctx, src, dst); cerr != nil {
		// Preserve the rename error too: callers such as move_tree need to
		// distinguish a cross-device refusal from an arbitrary failure before
		// deciding whether a copy fallback is safe.
		return fmt.Errorf("move: cross-filesystem fallback: %v (rename: %w)", cerr, err)
	}
	if rerr := os.Remove(src); rerr != nil {
		return &PartialMoveError{Src: src, Dst: dst, Err: rerr}
	}
	return nil
}

// Copy streams src into a temp file beside dst and renames it into place, so a
// crash mid-copy leaves the previous dst intact instead of a truncated one —
// the same crash-safety WriteFile has. The content is never buffered whole: a
// large file copies in fixed-size chunks. The source's mode, including
// setuid/setgid/sticky, is applied to the temp before the rename. Ownership and
// extended attributes are not portable across filesystems and are not carried.
func (w *LocalWorkspace) Copy(_ context.Context, src, dst string) error {
	if err := w.checkWrite(dst); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".tmp*")
	if err != nil {
		return fmt.Errorf("copy: create temp: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }

	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		cleanup()
		return fmt.Errorf("copy: %w", err)
	}
	if err := tmp.Chmod(info.Mode()); err != nil {
		tmp.Close()
		cleanup()
		return fmt.Errorf("copy: chmod: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("copy: %w", err)
	}
	if err := atomicfile.Replace(tmpName, dst); err != nil {
		// The temp file survives a failed replace on purpose: the replace
		// error names it, and it is the only artifact of this copy. Every
		// failure above removes it, because nothing has been delivered yet.
		return fmt.Errorf("copy: %w", err)
	}
	return nil
}

// Exec runs a command in the workspace. On the orchestrator's host workspace (no
// confiner) it runs directly; on a confined workspace it runs under the syscall
// jail, rooted at the workspace's working directory.
func (w *LocalWorkspace) Exec(ctx context.Context, req ExecRequest) (ExecResult, error) {
	if w.confiner == nil {
		if w.placement == containment.PlacementPaddock {
			// Fail closed: a paddock placement with no backend refuses rather
			// than running unconfined.
			return ExecResult{ExitCode: -1}, fmt.Errorf(
				"%w: no paddock backend on this host (syscall-deny unavailable)", containment.ErrPaddockNotEstablished)
		}
		return w.advisoryExec(ctx, req)
	}

	// A recorded downgrade is permanent for this workspace: the probe that
	// failed once fails on every call. Re-attempting confinement would pay for
	// the same failing probe per command, so take the advisory path directly
	// rather than re-incurring that cost for every tool in the lane. Per-call
	// clones share the downgrade pointer, so they all short-circuit here.
	if _, ok := w.degrade.get(); ok {
		return w.advisoryExec(ctx, req)
	}

	available := true
	if ok, _ := w.confiner.Available(); !ok {
		available = false
	}
	confine, err := containment.ResolvePlacement(w.placement, available)
	if err != nil {
		return ExecResult{ExitCode: -1}, err
	}
	if !confine {
		return w.advisoryExec(ctx, req)
	}
	res, err := w.confinedExec(ctx, req)
	if err == nil || !errors.Is(err, containment.ErrPaddockNotEstablished) {
		return res, err
	}
	// The backend claims to be available but cannot establish the jail it
	// promised — a probe that fails at confine time, which the availability
	// check cannot see. This is the failure mode where a dispatch lane used to
	// lose every execution tool at once, because containment: auto never got the
	// advisory fallback it documents.
	if blocker := w.degradeBlocker(); blocker != "" {
		return res, fmt.Errorf("%w — the dispatch lane's commands cannot run: "+
			"backend %q could not establish confinement, and the advisory fallback is "+
			"withheld because %s", err, w.confiner.Name(), blocker)
	}
	if first := w.degrade.record(err.Error()); first != "" {
		slog.Warn("containment unavailable: dispatch lane runs unconfined (containment: auto, advisory fallback recorded)",
			"backend", w.confiner.Name(),
			"placement", string(w.placement),
			"reason", first)
	}
	return w.advisoryExec(ctx, req)
}

// degradeBlocker names the reason the advisory fallback is unavailable, with the
// setting that would change it. It returns "" when degrading is admissible.
//
// The distinction matters for the operator: telling someone on the default
// `auto` placement to "set containment: auto" is a no-op, and the real objection
// there is a declared grant set or an egress rule.
func (w *LocalWorkspace) degradeBlocker() string {
	switch {
	case w.placement != containment.PlacementAuto:
		return fmt.Sprintf("placement %q refuses to run unconfined — set "+
			"agents.subagent.containment: auto to allow a recorded advisory fallback, or off "+
			"to run the lane unconfined deliberately", w.placement)
	case w.narrowed:
		return "a declared grants: set cannot be kept on the unconfined host path — drop " +
			"the restrictive grants:, or fix the host's confinement backend so the paddock can be " +
			"established"
	case w.network.Mode != "" && w.network.Mode != confinement.NetAllowAll:
		return fmt.Sprintf("network policy %q cannot be enforced without the paddock — set "+
			"agents.subagent.network: allow_all, or fix the host's confinement backend", w.network.Mode)
	}
	return ""
}

// advisoryExec is the unconfined host path — the behaviour every session had
// before workspaces, and the fallback when no jail is available.
func (w *LocalWorkspace) advisoryExec(ctx context.Context, req ExecRequest) (ExecResult, error) {
	cmd := exec.CommandContext(ctx, req.Command, req.Args...)
	dir := req.Cwd
	if dir == "" {
		dir = w.WorkDir()
	}
	cmd.Dir = dir
	if req.Stdin != nil {
		cmd.Stdin = bytes.NewReader(req.Stdin)
	}
	// CommandContext's default Cancel kills only the direct child. A shell
	// wrapper that spawned a grandchild keeps the output pipe open, so Wait
	// blocks long past the deadline (yaah-waxn.7). Put the command in its own
	// process group and kill the whole tree on cancellation. Reuse the process
	// package's platform split rather than adding a second one here.
	process.SetOwnProcessGroup(cmd)
	// os/exec calls Cancel concurrently with Wait. A negated-pid group kill is
	// only safe while the leader has not been reaped, so guard the group form
	// with the same kind of mutex/reaped discipline Info.signal uses.
	var cancelMu sync.Mutex
	reaped := false
	cmd.Cancel = func() error {
		cancelMu.Lock()
		defer cancelMu.Unlock()
		if reaped || cmd.Process == nil {
			return nil
		}
		return process.KillTree(cmd.Process)
	}

	var res ExecResult
	var stdout, stderr bytes.Buffer
	if req.SeparateStreams {
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
	} else {
		// Same byte stream as CombinedOutput: both writers append to one
		// buffer, preserving the interleaving the tool contract promises.
		cmd.Stdout = &stdout
		cmd.Stderr = &stdout
	}
	err := cmd.Run()
	cancelMu.Lock()
	reaped = true
	cancelMu.Unlock()
	res.Stdout = stdout.String()
	res.Stderr = stderr.String()

	if ctx.Err() != nil {
		// The group kill surfaces as "signal: killed"; callers need the real
		// cause (a deadline) so a timed-out call can never look like success.
		res.ExitCode = -1
		return res, ctx.Err()
	}

	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
	}
	return res, err
}

// confinedExec runs the command under the syscall jail, with the workspace's
// working directory as the sole writable root. Output is combined unless the
// request asked for separate streams, matching the host path. A jail that could
// not be established is reported as a launch failure (ExitCode -1) — the command
// never ran. Retrying unconfined is Exec's decision, not this function's: see
// degradeBlocker for when an advisory fallback is admissible.
func (w *LocalWorkspace) confinedExec(ctx context.Context, req ExecRequest) (ExecResult, error) {
	root := w.WorkDir()
	roots := w.writableRoots
	if !w.narrowed {
		roots = []string{root}
	}
	// Housekeeping writes are redirected into <root>/.yaah-scratch
	// (ConfinementScratchEnv), so a narrowed grant set must still admit it or
	// every shell command that touches HOME/TMPDIR would fail.
	if fi, statErr := os.Stat(filepath.Join(root, ".yaah-scratch")); statErr == nil && fi.IsDir() {
		roots = append(append([]string(nil), roots...), filepath.Join(root, ".yaah-scratch"))
	}
	spec := confinement.ConfinementSpec{
		WritableRoots: roots,
		Network:       w.network,
	}
	lreq := containment.LaunchRequest{
		Command:     append([]string{req.Command}, req.Args...),
		WorkingRoot: root,
		Cwd:         req.Cwd,
		Stdin:       req.Stdin,
		Env:         MergeEnv(os.Environ(), w.confinedEnv),
	}
	if dl, ok := ctx.Deadline(); ok {
		// A passed deadline gives a negative duration; leave Timeout unset
		// rather than passing a nonsensical value to the backend.
		if d := time.Until(dl); d > 0 {
			lreq.Timeout = d
		}
	}
	res, err := containment.LaunchConfined(w.confiner, spec, lreq)
	if err != nil {
		// A jail that could not be established is a launch failure, not a
		// result: return the error so callers see it, never a silent success.
		return ExecResult{ExitCode: -1, Stderr: err.Error()}, err
	}
	out := ExecResult{ExitCode: res.ExitCode}
	if req.SeparateStreams {
		out.Stdout, out.Stderr = res.Stdout, res.Stderr
	} else {
		out.Stdout = res.Stdout + res.Stderr
	}
	// A write the kernel refused looks like any other output to the model
	// ("Permission denied", no clue why), which is the jail's real usability
	// cost. Say what happened and where the boundary is.
	//
	// The hint is keyed on the evidence in the output, NOT on the exit code: a
	// composite command that ends in success (`git add -A; echo rc=$?`, or any
	// `cmd || true`) exits 0 with the refusal sitting in its transcript, and
	// gating on ExitCode dropped the explanation for exactly those callers
	// (bead yaah-pvm8). ConfinementHint's own preconditions are the whole test,
	// so an empty, non-permission, in-root or unattributable output still gets
	// no hint whatever the exit code — and so does a successful command whose
	// output merely mentions snap-confine, since the snap branch requires a
	// failure phrasing of its own on the same line. The exit code is handed over
	// because one snap anchor — the token-free capability abort — is also a line
	// in this repository's tests, so it counts only when the command itself
	// failed.
	//
	// Both raw streams are handed over in either mode: with separate streams the
	// refusal is usually on stderr while a composite's success output is on
	// stdout, and a backend that reports combined output leaves git's stderr in
	// Stdout. A narrowed grant set has plural roots, so the legacy single-root
	// explanation would name the wrong boundary — use the grant list instead
	// whenever one is set.
	output := res.Stdout + res.Stderr
	var hint string
	if w.narrowed {
		hint = grantsHint(w.writableRoots, output)
	} else {
		hint = ConfinementHint(w, output, res.ExitCode)
	}
	if hint != "" {
		if req.SeparateStreams {
			out.Stderr = appendHint(out.Stderr, hint)
		} else {
			out.Stdout = appendHint(out.Stdout, hint)
		}
	}
	if res.ExitCode != 0 {
		// Match the host path's wording (exec's *exec.ExitError) so callers
		// that surface the message read the same either way.
		return out, fmt.Errorf("exit status %d", res.ExitCode)
	}
	return out, nil
}

// appendHint places hint on its own line after existing output, without the
// blank leading line a bare concatenation would leave when there is no output
// to follow (a successful command the jail partially refused prints nothing).
func appendHint(existing, hint string) string {
	existing = strings.TrimRight(existing, "\n")
	if existing == "" {
		return hint
	}
	return existing + "\n" + hint
}

// ConfinementHint explains a failure the jail caused, or "" when the failure
// does not look like one. The jail is the boundary, not a bug, and a sub-agent
// that cannot see why a command failed will retry it (or flail) instead of
// routing around it — so the message names the boundary and, for the git case,
// the rule that makes it deliberate.
//
// The matching keys on what the command printed, not on its exit code: whether
// the jail refused a write is a property of the output, and a composite command
// can end in success with the refusal still in its transcript (bead yaah-pvm8).
// The matching must therefore carry the evidence of a FAILURE: a permission
// phrase attributed to a denied path, or snap-confine's own abort. Matching a
// bare token instead (the snap-confine name with no failure around it) would
// caption a healthy command's output — a grep over this repository's docs
// mentions the token — as a sandbox refusal, which is exactly the false
// explanation this function exists to avoid. The one place an exit code is
// evidence is the token-free snap capability abort, whose wording is also a
// fixture in this repository's own tests: it counts only when the command
// failed (see snapToolchainHint).
//
// Detection of a refused write requires BOTH a permission failure and a denied
// path the message names that lies outside the writable root. The leading
// phrases cover the producers a confined body actually emits — POSIX's
// "Permission denied", Go's Windows PathError ("open C:\path: Access is
// denied."), and .NET's "Access to the path 'C:\path' is denied." — and none of
// them alone is evidence of a boundary refusal: a `chmod 000` file or
// a non-executable script inside the worktree produces the same errno — so a
// failure with no attributable path gets no hint. A missed hint costs nothing
// (the raw error still surfaces); a wrong one sends the model to the wrong
// remedy. The one exception is a snap-packaged toolchain, whose failure names
// its own cause precisely enough to translate.
//
// ws is the workspace the command ran in, and it answers both questions the
// sentence cannot assert on its own: where the boundary is (its working
// directory) and, for a git-metadata refusal, whether this workspace can write
// git at all. The git sentence is built by ConfinedGitWriteRefusal — the same
// constructor the git tool's pre-execution refusal uses — so the exec-time
// surface cannot drift into its own account of the rule (yaah-pvm8 review, R2).
func ConfinementHint(ws Workspace, output string, exitCode int) string {
	if ws == nil || ws.WorkDir() == "" {
		return ""
	}
	root := ws.WorkDir()
	if hint := snapToolchainHint(output, exitCode); hint != "" {
		return hint
	}
	if _, ok := deniedOutsideRoot(output, root); !ok {
		return ""
	}
	// git names the offending path in quotes; a path under the repo but outside
	// this workspace is the retained-lane case (the worktree's index and object
	// store live in the original repository's .git). The shell surface names its
	// own action list: a git write issued through the shell can be any writer git
	// accepts, not only the ones this repository's git tool offers.
	//
	// The constructor returns "" when the workspace can write git's metadata,
	// which is no jail and so nothing to explain. That cannot happen from
	// confinedExec, which runs only under an established jail.
	if strings.Contains(output, ".git/") || strings.Contains(output, ".git\\") {
		return ConfinedGitWriteRefusal(ws, shellGitWriters, false)
	}
	return "[yaah] This write was refused by the sub-agent sandbox: its only writable root is " + root +
		", and writes outside it are denied by the kernel. Housekeeping paths (HOME, TMPDIR, build caches) are redirected inside that root, so work there instead."
}

// GitWorkRule states what happens to the work a confined dispatch cannot commit
// itself. It is the shared tail of the rule so the exec-time hint and the git
// tool's pre-execution refusal say exactly the same thing.
const GitWorkRule = " Your changes are still captured — the orchestrator commits when it accepts your work, so there is nothing for you to commit."

// gitWriteRule is the shared core of the git-write refusal: the one statement
// that a confined workspace's index and object store live in the original
// repository, outside what the jail makes writable. Both surfaces build their
// sentence on it so they cannot drift into two accounts of the same boundary;
// only the opening (who refused) and the action list (what the asking surface
// can actually issue) differ.
//
// outside completes "…outside …" with the noun phrase for the writable roots;
// actions names the git writers the asking surface can issue.
func gitWriteRule(outside, actions string) string {
	return "git's index and object store live in the original repository, outside " + outside +
		", so git write commands (" + actions + ") cannot run here." + GitWorkRule
}

// shellGitWriters names the git writers a shell command can issue inside a
// confined workspace. It is the shell surface's own list — broader than the git
// tool's, which can only run the actions in its table — and is kept equal to the
// list internal/prompts/confinement.md states to the sub-agent.
//
// fetch is in it although it needs no approval and changes no ref: it writes the
// shared object store and FETCH_HEAD, so the kernel refuses it exactly as it
// refuses commit, and it is the writer a sub-agent is most likely to mistake for
// read-only (yaah-pvm8 review, R3).
const shellGitWriters = "add, commit, fetch, stash, checkout, reset, merge, rebase, pull"

// ConfinedGitWriteRefusal is the one statement of the git-write rule for a
// confined workspace, or "" when a git write can land there — an unconfined
// workspace: the orchestrator's own, an advisory fallback, or a container lane
// whose sandbox declares no confinement.
//
// Two surfaces ask, and their difference is evidence a parent settling the
// dispatch reads: with preExec the git tool declined before it spawned git,
// while the exec-time hint reports a write the sandbox actually refused. Only
// the opening says which; the rule itself is single-sourced through gitWriteRule
// so the two can never describe the same boundary differently.
//
// The boundary is named from the workspace's OWN writable set, never from a
// single assumed root: a dispatch with restrictive grants has plural roots (or
// none at all), and "whose only writable root is <worktree>" would then be a
// false statement about the boundary.
//
// actions names the git writers the asking surface can issue, so the model is
// never told that commands it cannot send are blocked while a reachable writer
// is left out.
func ConfinedGitWriteRefusal(ws Workspace, actions string, preExec bool) string {
	if ws == nil || !WorkspaceConfined(ws) {
		return ""
	}
	clause, outside := gitWriteBoundary(ws)
	if preExec {
		// Nothing was refused by the sandbox here: the tool declined before git
		// ran. Saying "refused by the sandbox" would misreport a wasted kernel
		// round trip as an up-front refusal (or the reverse).
		return "[yaah] The git tool refused this before running git: this dispatch works in an isolated worktree " + clause +
			"; " + gitWriteRule(outside, actions)
	}
	return "[yaah] This write was refused by the sub-agent sandbox. This dispatch works in an isolated worktree " + clause +
		"; " + gitWriteRule(outside, actions)
}

// gitWriteBoundary names where ws may write: the clause completing "works in an
// isolated worktree …", and the noun phrase the rule refers back to.
func gitWriteBoundary(ws Workspace) (clause, outside string) {
	roots, declared := workspaceWritableRoots(ws)
	switch {
	case !declared:
		// The legacy lane: one root, the worktree itself.
		return "whose only writable root is " + ws.WorkDir(), "that root"
	case len(roots) == 0:
		// A declared all-readonly grant set: nothing is writable but the
		// housekeeping scratch, and a root list would read as empty.
		return "whose grant set declares no writable root (a read-only dispatch)", "its read-only grant set"
	default:
		return "whose writable roots are " + strings.Join(roots, ", "), "those roots"
	}
}

// workspaceWritableRoots reports the writable set a workspace declares, if it
// declares one. The optional interface keeps sandbox implementations free to
// omit it, matching WorkspaceConfined.
func workspaceWritableRoots(ws Workspace) ([]string, bool) {
	if d, ok := ws.(interface {
		WritableRoots() ([]string, bool)
	}); ok {
		return d.WritableRoots()
	}
	return nil, false
}

// snapToolchainHint translates the one jail failure that is a packaging
// problem, not a confinement problem: a command that resolves to a snap cannot
// start inside the sub-agent sandbox. snap-confine is setuid, and commands run
// with no_new_privs, so it cannot raise the capabilities it needs. The raw
// message names neither the packaging nor the remedy, so the model retries it
// or blames its own code.
//
// Both anchors are narrow on purpose, because the hint attaches to SUCCESSFUL
// commands too (bead yaah-pvm8): a grep over this repository is an ordinary
// sub-agent action, and this repository's own source states both of the wordings
// matched below — the packaging rationale, and a capability-abort fixture in the
// tests. A match over the transcript as a whole would therefore caption healthy
// output as a sandbox refusal (yaah-pvm8 review, R1).
//
//   - The executable's own abort: the snap-confine name with its
//     message-separating colon, plus the phrasing it uses when it did not run —
//     both on the SAME line, so a line that merely names the token cannot borrow
//     a failure phrase printed elsewhere in the transcript.
//   - Its capability abort without the token, which is snap-confine's exact
//     wording but also a line in this repository's tests: it counts only when
//     the command itself failed. A relayed abort is a failure; quoted source
//     text is not.
//
// Requiring real failure evidence keeps the composite case working —
// `snap-app; echo done` exits 0 with the abort still in its transcript.
func snapToolchainHint(output string, exitCode int) string {
	if exitCode != 0 && snapCapabilityAbort(output) {
		return snapConfineHint
	}
	for _, line := range strings.Split(output, "\n") {
		if snapStartFailure(line) {
			return snapConfineHint
		}
	}
	return ""
}

// snapConfineHint is the translated packaging failure handed to the model.
const snapConfineHint = "[yaah] This command resolved to a snap package, which cannot start inside the sub-agent sandbox: " +
	"snap-confine is setuid and needs capabilities the sandbox never grants it (commands run with no_new_privs, so it cannot raise them). " +
	"Install a tarball or distro build of this toolchain and put it ahead of /snap/bin on PATH."

// snapCapabilityAbort reports whether output carries snap-confine's capability
// abort, whose wording is "required permitted capability cap_dac_override not
// found in current capabilities". Both halves must sit on one line: a transcript
// that happens to carry the fragments apart is not an abort.
func snapCapabilityAbort(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, snapCapabilityWanted) &&
			strings.Contains(line, snapCapabilityMissing) {
			return true
		}
	}
	return false
}

// The two halves of snap-confine's capability abort, kept as separate
// constants so no single line of this file states the abort verbatim — a grep
// over this repository would then have one more line that looks like a bug.
const (
	snapCapabilityWanted  = "required permitted capability"
	snapCapabilityMissing = "not found in current capabilities"
)

// snapFailurePhrases are the ways a snap-confined command announces that it did
// not run. They are snap-specific by construction: the generic error words that
// used to be here ("failed to", "Permission denied") and the packaging detail
// ("no_new_privs") appear in ordinary healthy output — this repository's own
// source and docs contain all three — so they cannot be evidence of a snap.
var snapFailurePhrases = []string{
	"cannot start", "can not start",
	"cannot run", "can not run",
	"cannot open",
	"Refusing to continue",
}

// snapStartFailure reports whether ONE output line is snap-confine's own abort:
// the executable's name with its message-separating colon, plus a phrased failure
// on the same line. The colon and the same-line pairing are what keep a grep that
// merely lists the name in this repository's source from reading as a refusal.
func snapStartFailure(line string) bool {
	if !strings.Contains(line, "snap-confine:") {
		return false
	}
	for _, phrase := range snapFailurePhrases {
		if strings.Contains(line, phrase) {
			return true
		}
	}
	return false
}

// deniedOutsideRoot reports whether stderr carries a permission failure on a path
// outside root, returning that path. Only paths the message actually names count:
// an unnamed failure cannot be attributed to the boundary, and guessing would
// caption ordinary in-worktree EACCES failures as refusals.
func deniedOutsideRoot(stderr, root string) (string, bool) {
	cleanRoot := filepath.Clean(root)
	resolvedRoot := cleanRoot
	if r, err := filepath.EvalSymlinks(cleanRoot); err == nil && r != "" {
		resolvedRoot = r
	}
	for _, line := range strings.Split(stderr, "\n") {
		// Windows spellings vary by producer: a Go PathError prints
		// "open C:\path: Access is denied." with the path inline, while
		// .NET/PowerShell writes "Access to the path 'C:\path' is denied."
		// Only lines naming a path can be attributed, so the bare cmd.exe
		// "Access is denied." (no path) yields no hint rather than a
		// misattributed refusal.
		if !strings.Contains(line, "Permission denied") &&
			!strings.Contains(line, "Read-only file system") &&
			!strings.Contains(line, "Access is denied") &&
			!strings.Contains(line, "Access to the path") {
			continue
		}
		for _, cand := range pathCandidates(line) {
			if !absPath(cand) {
				continue
			}
			c := filepath.Clean(cand)
			// Textual comparison against the spelling yaah passed first: the
			// message is produced with that spelling, so a /var-rooted worktree
			// matches here even though the filesystem resolves it to /private/var.
			if WithinRoot(c, cleanRoot) {
				continue
			}
			// Then resolved, for a path whose symlinks do resolve (an escaping
			// link, or a candidate that already exists).
			if r, err := filepath.EvalSymlinks(c); err == nil && r != "" && WithinRoot(r, resolvedRoot) {
				continue
			}
			return cand, true
		}
	}
	return "", false
}

// WithinRoot reports whether p is root or lies beneath it, separator-aware so
// "/work/wt-other" is not "inside" "/work/wt". Host path rules apply because the
// message is produced on this host: the hint is only reachable where a kernel
// jail actually runs (Linux via Landlock, macOS via Seatbelt, Windows via
// winacl), since every other placement either degrades to advisory or refuses
// before the body starts.
//
// Windows-filesystem paths fold case: producers spell them inconsistently (an
// MSYS tool lowercasing the drive letter, shell vs Explorer directory
// capitalization), and NTFS folds them onto the same file — a refusal inside
// the worktree must not be reported as a boundary refusal just because the
// spelling differs. Folding triggers on two shapes: a drive-letter path on
// either side on every host (so the attribution behavior is pinned in tests on
// Linux CI, and an MSYS-spelled candidate folds off-Windows too), and every
// path on a Windows host — which also covers a worktree rooted at a UNC share,
// neither side of which is a drive path. A POSIX root keeps exact comparison,
// because Unix paths are case-sensitive and the message spells what the kernel
// named. An 8.3 short-name spelling stays inexact — it neither matches nor
// misattributes; the hint is simply not offered, per the "guessing is worse
// than none" rule above.
func WithinRoot(p, root string) bool {
	if DrivePath(p) || DrivePath(root) || runtime.GOOS == "windows" {
		pp := strings.ReplaceAll(p, "/", `\`)
		rr := strings.ReplaceAll(root, "/", `\`)
		lowerP, lowerR := strings.ToLower(pp), strings.ToLower(rr)
		return lowerP == lowerR || strings.HasPrefix(lowerP, lowerR+`\`)
	}
	if p == root {
		return true
	}
	return strings.HasPrefix(p, root+string(filepath.Separator))
}

// DrivePath reports whether s carries a Windows drive-letter prefix
// ("C:\…", "C:/…") — separator required after the colon, so "a:b:<c", "1:x",
// and drive-relative "C:foo" spellings never count. The shape case folding and
// host-independent absoluteness are decided on.
func DrivePath(s string) bool {
	return len(s) >= 3 && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

// absPath reports whether p is absolute for its own shape: host filepath rules,
// plus the Windows drive-letter shape, which is absolute regardless of the
// host GOOS — a drive-path candidate must reach the comparison on Linux CI too
// (filepath.IsAbs("C:\x") is false off-Windows, and the hint code is pure
// string matching that both hosts must agree on).
func absPath(p string) bool {
	return filepath.IsAbs(p) || DrivePath(p)
}

// pathCandidates extracts the path-like tokens from one stderr line: quoted
// segments (git quotes the path it could not create) and whitespace-delimited
// tokens containing a separator.
func pathCandidates(line string) []string {
	var out []string
	rest := line
	for {
		open := strings.IndexAny(rest, `'"`)
		if open < 0 {
			break
		}
		q := rest[open]
		end := strings.IndexByte(rest[open+1:], q)
		if end < 0 {
			// No closing quote: skip this one and keep scanning. Abandoning the
			// line would drop real refusals, because an apostrophe in prose
			// ("error: can't open '/etc/foo'") pairs with the quote that opens
			// the path and leaves nothing after it.
			rest = rest[open+1:]
			continue
		}
		out = append(out, rest[open+1:open+1+end])
		rest = rest[open+1+end+1:]
	}
	for _, f := range strings.Fields(line) {
		if strings.ContainsAny(f, `/\`) {
			// Strip the punctuation a message wraps a path in (a leading quote
			// from an apostrophe-paired segment, a trailing colon or comma).
			out = append(out, strings.Trim(f, `:;,.'"`))
		}
	}
	return out
}

// WorkspaceOf returns a tool's injected workspace, falling back to a local
// workspace over its validator. The fallback keeps a tool usable when only a
// PathValidator was set — which unit tests do — and means migrating a tool needs
// no change to existing construction sites.
func WorkspaceOf(ws Workspace, pv *PathValidator) Workspace {
	if ws != nil {
		return ws
	}
	return newLocalWorkspace(pv)
}

// ShellCommand builds an ExecRequest that runs a shell command string using the
// workspace's own shell, so callers never choose a shell themselves.
func ShellCommand(ws Workspace, command string) ExecRequest {
	shell, flag := ws.Shell()
	return ExecRequest{
		Command: shell,
		Args:    []string{flag, command},
	}
}

// RequireLocal reports a clear error when a tool that only works on the host is
// pointed at an isolated workspace. Failing loudly beats silently running the
// command somewhere the caller did not intend.
func RequireLocal(ws Workspace, tool string) error {
	if ws != nil && !ws.Local() {
		return fmt.Errorf("%s: not available in an isolated workspace", tool)
	}
	return nil
}

// WalkWorkspace walks a workspace tree depth-first, mirroring
// filepath.WalkDir's contract: fn is called for the root and every entry;
// returning fs.SkipDir from a directory skips its contents, and returning it
// from a file entry skips the remaining files in that directory. An unreadable
// directory is reported through fn rather than aborting the walk, so callers
// keep the error-handling shape they had with WalkDir.
func WalkWorkspace(
	ctx context.Context,
	ws Workspace,
	root string,
	fn func(path string, d fs.DirEntry, err error) error,
) error {
	// Lstat, not Stat: filepath.WalkDir stats its root with os.Lstat, so a root
	// that is a symlink arrives as a ModeSymlink entry and is not descended.
	// Following it here would defeat the walkers' symlink guard for the root
	// and walk a target (possibly outside a lexically-contained workspace) that
	// the pre-workspace code refused.
	info, err := ws.Lstat(ctx, root)
	if err != nil {
		return fn(root, nil, err)
	}
	// WalkDir invokes fn for the root before descending. Without this, a root
	// that is a file is never offered to fn, and callers that ignore walk
	// errors report "no matches" for a path that plainly matches.
	if err := fn(root, infoDirEntry{info: info}, nil); err != nil {
		if errors.Is(err, fs.SkipDir) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}
	return walkChildren(ctx, ws, root, fn)
}

// walkChildren visits root's entries depth-first. It is separate from
// WalkWorkspace so recursing does not re-stat a directory the caller already
// classified.
func walkChildren(
	ctx context.Context,
	ws Workspace,
	root string,
	fn func(path string, d fs.DirEntry, err error) error,
) error {
	entries, err := ws.ReadDir(ctx, root)
	if err != nil {
		return fn(root, nil, err)
	}
	for _, e := range entries {
		p := ws.Join(root, e.Name())
		if err := fn(p, e, nil); err != nil {
			if !errors.Is(err, fs.SkipDir) {
				return err
			}
			if !e.IsDir() {
				return nil
			}
			continue
		}
		if e.IsDir() {
			if err := walkChildren(ctx, ws, p, fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// infoDirEntry adapts an fs.FileInfo to fs.DirEntry for a walk root, which has
// no directory entry of its own. Every method answers from the stat the walk
// already performed.
type infoDirEntry struct{ info fs.FileInfo }

func (e infoDirEntry) Name() string               { return e.info.Name() }
func (e infoDirEntry) IsDir() bool                { return e.info.IsDir() }
func (e infoDirEntry) Type() fs.FileMode          { return e.info.Mode().Type() }
func (e infoDirEntry) Info() (fs.FileInfo, error) { return e.info, nil }

// grantsHint explains a permission failure under a narrowed grant set: the
// dispatch's writable roots are a list now, not the whole world, and a bare
// "Permission denied" invites a retry. Returns "" for a failure that does not
// look like a refused write.
func grantsHint(roots []string, output string) string {
	for _, phrase := range []string{"Permission denied", "Access is denied", "Access to the path"} {
		if strings.Contains(output, phrase) {
			if len(roots) == 0 {
				return " This dispatch declares no writable root (read-only grants); only its housekeeping scratch is writable."
			}
			return " This dispatch may write only under: " + strings.Join(roots, ", ") + "."
		}
	}
	return ""
}
