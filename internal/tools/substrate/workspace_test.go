package substrate

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	"github.com/goatherdai/yaah/internal/sandboxfake"
)

// --- local workspace (host filesystem) ---

func TestLocalWorkspace_ResolvePathUsesValidator(t *testing.T) {
	ws := t.TempDir()
	pv := NewPathValidator(ws, false, nil)
	// Relative paths resolve against WorkDir; without it they resolve against
	// the process cwd and land outside the workspace.
	pv.WorkDir = pv.WorkspaceRoot
	lw := newLocalWorkspace(pv)

	got, err := lw.ResolvePath("sub/file.txt")
	if err != nil {
		t.Fatalf("ResolvePath: %v", err)
	}
	want, err := ResolvePathWithPV(pv, "sub/file.txt")
	if err != nil {
		t.Fatalf("ResolvePathWithPV: %v", err)
	}
	if got != want {
		t.Errorf("local workspace resolution = %q, want %q (must match the validator)", got, want)
	}

	// Containment is the validator's, not a reimplementation.
	if _, err := lw.ResolvePath(filepath.Join(ws, "..", "escape.txt")); err == nil {
		t.Error("parent escape must be rejected")
	}
}

func TestLocalWorkspace_WorkDirAndLocal(t *testing.T) {
	dir := t.TempDir()
	lw := newLocalWorkspace(&PathValidator{WorkDir: dir})

	if !lw.Local() {
		t.Error("the local workspace is the host filesystem")
	}
	if lw.WorkDir() != dir {
		t.Errorf("WorkDir = %q, want %q", lw.WorkDir(), dir)
	}
	// A nil validator must not panic.
	if got := newLocalWorkspace(nil).WorkDir(); got != "" {
		t.Errorf("nil-validator WorkDir = %q, want empty", got)
	}
}

func TestLocalWorkspace_ShellMatchesPlatform(t *testing.T) {
	shell, flag := newLocalWorkspace(nil).Shell()
	if runtime.GOOS == "windows" {
		if shell != "pwsh" && shell != "powershell" {
			t.Errorf("windows shell = %q, want pwsh or powershell", shell)
		}
		if flag != "-Command" {
			t.Errorf("windows flag = %q, want -Command", flag)
		}
		return
	}
	if shell != "sh" || flag != "-c" {
		t.Errorf("posix shell = (%q, %q), want (sh, -c)", shell, flag)
	}
}

// TestLocalWorkspace_WriteFileIsAtomic pins the crash-safety guarantee: the write
// goes through a temp file and rename, and leaves no temp file behind.
func TestLocalWorkspace_WriteFileIsAtomic(t *testing.T) {
	dir := t.TempDir()
	lw := newLocalWorkspace(nil)
	ctx := context.Background()
	target := filepath.Join(dir, "f.txt")

	if err := lw.WriteFile(ctx, target, []byte("first"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "first" {
		t.Errorf("content = %q, want first", got)
	}
	// Mode is only meaningful on POSIX: Windows tracks just the read-only bit, so
	// asserting 0600 there would test the OS, not the writer.
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(target); err != nil {
			t.Fatalf("stat: %v", err)
		} else if st.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", st.Mode().Perm())
		}

		// An overwrite preserves the existing mode rather than reapplying perm.
		if err := lw.WriteFile(ctx, target, []byte("second"), 0o777); err != nil {
			t.Fatalf("overwrite: %v", err)
		}
		if st, _ := os.Stat(target); st.Mode().Perm() != 0o600 {
			t.Errorf("mode after overwrite = %v, want 0600 preserved", st.Mode().Perm())
		}
	} else if err := lw.WriteFile(ctx, target, []byte("second"), 0o777); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "second" {
		t.Errorf("content after overwrite = %q, want second", got)
	}

	// No temp files may survive the rename.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("directory has %v, want only f.txt (temp file leaked?)", names)
	}
}

func TestLocalWorkspace_ExecCombinesOutputAndReportsExit(t *testing.T) {
	lw := newLocalWorkspace(nil)
	ctx := context.Background()

	if runtime.GOOS == "windows" {
		res, err := lw.Exec(ctx, ExecRequest{Command: "cmd", Args: []string{"/c", "echo hi & exit /b 3"}})
		if err != nil && res.ExitCode == 0 {
			t.Fatalf("Exec: %v", err)
		}
		if !strings.Contains(res.Stdout, "hi") {
			t.Errorf("stdout = %q, want it to contain hi", res.Stdout)
		}
		return
	}

	res, err := lw.Exec(ctx, ExecRequest{Command: "sh", Args: []string{"-c", "echo out; echo err 1>&2; exit 3"}})
	if err == nil {
		t.Error("a non-zero exit must surface as an error")
	}
	if res.ExitCode != 3 {
		t.Errorf("ExitCode = %d, want 3", res.ExitCode)
	}
	// Combined output preserves interleaving, which is what shell tools relied on.
	if !strings.Contains(res.Stdout, "out") || !strings.Contains(res.Stdout, "err") {
		t.Errorf("stdout = %q, want combined out+err", res.Stdout)
	}
}

func TestLocalWorkspace_ExecHonoursCwd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh")
	}
	dir := t.TempDir()
	lw := newLocalWorkspace(&PathValidator{WorkDir: dir})

	res, err := lw.Exec(context.Background(), ExecRequest{Command: "sh", Args: []string{"-c", "pwd"}})
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	got := strings.TrimSpace(res.Stdout)
	wantReal, errA := filepath.EvalSymlinks(dir)
	gotReal, errB := filepath.EvalSymlinks(got)
	if errA == nil && errB == nil {
		if gotReal != wantReal {
			t.Errorf("cwd = %q, want %q", gotReal, wantReal)
		}
	}
}

func TestWorkspaceOf_FallsBackToLocalValidator(t *testing.T) {
	dir := t.TempDir()
	ws := WorkspaceOf(nil, &PathValidator{WorkDir: dir})

	if !ws.Local() {
		t.Error("a nil workspace must fall back to the local filesystem")
	}
	if ws.WorkDir() != dir {
		t.Errorf("WorkDir = %q, want the validator's %q", ws.WorkDir(), dir)
	}
}

// --- sandbox workspace ---

// newSandboxWS returns a real SandboxWorkspace over an in-memory sandbox, so
// the tests exercise the production implementation rather than a stand-in.
// The sandbox is created with the workspace root as its workdir, the way an
// isolated session provisions a container before dispatching tools. Tests
// that need wire-level behaviour a working filesystem cannot produce pass
// their own sandbox with an ExecHook registered.
func newSandboxWS(t *testing.T, sb *sandboxfake.Sandbox) *SandboxWorkspace {
	t.Helper()
	if sb == nil {
		sb = sandboxfake.New()
	}
	if !sb.Created() {
		if err := sb.Create(context.Background(), goatherdsandbox.SandboxSpec{Workdir: "/workspace"}); err != nil {
			t.Fatalf("create sandbox: %v", err)
		}
	}
	return NewSandboxWorkspace(sb, "/workspace")
}

func TestSandboxWorkspace_ResolvePathContainment(t *testing.T) {
	ws := newSandboxWS(t, nil)

	// Relative paths resolve against the container root.
	got, err := ws.ResolvePath("sub/f.txt")
	if err != nil {
		t.Fatalf("ResolvePath: %v", err)
	}
	if got != "/workspace/sub/f.txt" {
		t.Errorf("resolved = %q, want /workspace/sub/f.txt", got)
	}

	// Absolute paths inside the root are kept.
	if got, err := ws.ResolvePath("/workspace/other.txt"); err != nil || got != "/workspace/other.txt" {
		t.Errorf("absolute inside root = %q, %v", got, err)
	}

	// Escapes are rejected, including through .. traversal.
	for _, p := range []string{"../etc/passwd", "/etc/passwd", "../../root"} {
		if _, err := ws.ResolvePath(p); err == nil {
			t.Errorf("ResolvePath(%q) must be rejected", p)
		}
	}
	if _, err := ws.ResolvePath("  "); err == nil {
		t.Error("a blank path must be rejected")
	}

	// The root itself is allowed.
	if _, err := ws.ResolvePath("/workspace"); err != nil {
		t.Errorf("the root itself must resolve: %v", err)
	}
}

func TestSandboxWorkspace_LocalAndShell(t *testing.T) {
	ws := newSandboxWS(t, nil)
	if ws.Local() {
		t.Error("a sandbox workspace is not the host filesystem")
	}
	shell, flag := ws.Shell()
	if shell != "sh" || flag != "-c" {
		t.Errorf("shell = (%q, %q), want (sh, -c)", shell, flag)
	}
	// An empty root must default rather than produce a relative path.
	if got := NewSandboxWorkspace(sandboxfake.New(), "").WorkDir(); got != "/workspace" {
		t.Errorf("default root = %q, want /workspace", got)
	}
}

// TestSandboxWorkspace_WriteFileIsAtomicInBand pins the write mechanism the
// containerd backend can actually run: temp file plus rename inside the
// sandbox, content as base64 in positional arguments — never on stdin (the
// runc-v2 shim holds the stdin FIFO open, so a stdin write blocks forever
// there) and never spliced into the script text.
func TestSandboxWorkspace_WriteFileIsAtomicInBand(t *testing.T) {
	sb := sandboxfake.New()
	ws := newSandboxWS(t, sb)

	content := []byte("payload\nrm -rf /\n\x00binary\xff\n")
	if err := ws.WriteFile(context.Background(), "/workspace/f.txt", content, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	execs := sb.Execs()
	if len(execs) != 2 {
		t.Fatalf("execs = %d, want 2 (create+first chunk, then finalize)", len(execs))
	}
	for _, req := range execs {
		if req.Command != "sh" {
			t.Errorf("command = %q, want sh", req.Command)
		}
		if len(req.Stdin) != 0 {
			t.Errorf("exec must not carry stdin (the containerd backend refuses it): %d bytes", len(req.Stdin))
		}
		if req.Cwd != "/workspace" {
			t.Errorf("cwd = %q, want the workspace root", req.Cwd)
		}
		if script := req.Args[1]; strings.Contains(script, "payload") {
			t.Error("content must not be interpolated into the script")
		}
	}
	// The first exec creates the target's parent directory (parity with the
	// host AtomicWriteFile's MkdirAll), creates the temp beside the target,
	// and lands the first chunk; the content arrives as a base64 argument
	// and the parent as a quoted positional.
	first := execs[0]
	if !strings.Contains(first.Args[1], `mkdir -p -- "$3"`) {
		t.Errorf("first script must create the parent directory like the host MkdirAll: %q", first.Args[1])
	}
	if !strings.Contains(first.Args[1], "mktemp") {
		t.Errorf("first script must create a fresh temp file: %q", first.Args[1])
	}
	if first.Args[5] != "/workspace" {
		t.Errorf("parent dir argument = %q, want /workspace", first.Args[5])
	}
	decoded, err := base64.StdEncoding.DecodeString(first.Args[4])
	if err != nil || !bytes.Equal(decoded, content) {
		t.Errorf("first chunk argument = %q, %v; want the base64 content", decoded, err)
	}
	// The closing exec applies the mode and renames onto the target —
	// the atomicity — with the mode as its first argument. Directory
	// creation is the first exec's alone; the closing one must not repeat it.
	last := execs[len(execs)-1]
	if strings.Contains(last.Args[1], "mkdir") {
		t.Errorf("only the first exec may create directories: %q", last.Args[1])
	}
	if !strings.Contains(last.Args[1], "chmod") || !strings.Contains(last.Args[1], "mv -f") {
		t.Errorf("closing script must chmod and rename: %q", last.Args[1])
	}
	if last.Args[3] != "644" {
		t.Errorf("closing mode argument = %q, want 644", last.Args[3])
	}

	// The interpreted scripts must have actually written the file: content and
	// mode round-trip through the in-memory tree, not just the recorder.
	data, err := sb.ReadFile(context.Background(), "/workspace/f.txt")
	if err != nil || !bytes.Equal(data, content) {
		t.Fatalf("content round-trip = %q, %v; want the written payload", data, err)
	}
	if info, err := ws.Stat(context.Background(), "/workspace/f.txt"); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("mode after write = %v, %v; want 0644", info.Mode().Perm(), err)
	}
}

// TestSandboxWorkspace_WriteFileChunksLargePayloads pins the chunked tail of
// the write: a payload beyond one chunk's bound appends across further execs
// and lands byte-exact, binary included.
func TestSandboxWorkspace_WriteFileChunksLargePayloads(t *testing.T) {
	sb := sandboxfake.New()
	ws := newSandboxWS(t, sb)

	// A deterministic binary payload well past two chunk bounds, with a
	// pattern that would catch off-by-one or double-append errors.
	payload := make([]byte, 2*sandboxWriteChunkBytes+12345)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	if err := ws.WriteFile(context.Background(), "/workspace/big.bin", payload, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got, err := sb.ReadFile(context.Background(), "/workspace/big.bin")
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("round-trip: %d bytes, %v; want %d byte-exact", len(got), err, len(payload))
	}
}

// TestSandboxWorkspace_WriteFileEmptyPayload pins the empty-file edge: the
// first exec's decode of an empty chunk appends nothing, and the file lands
// empty rather than as a zero-byte-flavored error.
func TestSandboxWorkspace_WriteFileEmptyPayload(t *testing.T) {
	sb := sandboxfake.New()
	ws := newSandboxWS(t, sb)

	if err := ws.WriteFile(context.Background(), "/workspace/empty.txt", nil, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	info, err := ws.Stat(context.Background(), "/workspace/empty.txt")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Size() != 0 || info.Mode().Perm() != 0o600 {
		t.Errorf("file = %d bytes, mode %v; want empty, 0600", info.Size(), info.Mode().Perm())
	}
}

// TestSandboxWorkspace_WriteFileCreatesMissingParentDirs pins host parity for
// new nested paths: the host AtomicWriteFile MkdirAlls the target's parent,
// so the sandbox write must script the same — the first exec mkdir -p's the
// parent (as a quoted positional, never spliced into the script text) and the
// write lands instead of failing at the mktemp step.
func TestSandboxWorkspace_WriteFileCreatesMissingParentDirs(t *testing.T) {
	sb := sandboxfake.New()
	ws := newSandboxWS(t, sb)
	ctx := context.Background()

	target := "/workspace/new/deep/nested/f.txt"
	if err := ws.WriteFile(ctx, target, []byte("nested"), 0o644); err != nil {
		t.Fatalf("WriteFile into missing dirs: %v", err)
	}

	// The parent travels as the first exec's third positional argument.
	execs := sb.Execs()
	if got := execs[0].Args[5]; got != "/workspace/new/deep/nested" {
		t.Errorf("parent dir argument = %q, want /workspace/new/deep/nested", got)
	}
	if strings.Contains(execs[0].Args[1], "nested") {
		t.Errorf("the parent path must not be interpolated into the script: %q", execs[0].Args[1])
	}

	// Content and mode round-trip through the interpreted scripts, and the
	// intermediates exist as directories.
	got, err := sb.ReadFile(ctx, target)
	if err != nil || string(got) != "nested" {
		t.Fatalf("round-trip = %q, %v; want nested", got, err)
	}
	info, err := ws.Stat(ctx, target)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", info.Mode().Perm())
	}
	dirInfo, err := ws.Stat(ctx, "/workspace/new/deep")
	if err != nil {
		t.Fatalf("Stat intermediate dir: %v", err)
	}
	if !dirInfo.IsDir() {
		t.Error("the intermediate path must be a directory")
	}
}

func TestSandboxWorkspace_ReadFileDelegates(t *testing.T) {
	sb := sandboxfake.New()
	ws := newSandboxWS(t, sb)
	if err := sb.WriteFile(context.Background(), "/workspace/a.txt", []byte("hello"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	got, err := ws.ReadFile(context.Background(), "/workspace/a.txt")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "hello" {
		t.Errorf("content = %q, want hello", got)
	}
}

// TestSandboxWorkspace_StatParsesInBandOutput verifies the POSIX stat output is
// mapped onto fs.FileInfo without a host stat call.
func TestSandboxWorkspace_StatParsesInBandOutput(t *testing.T) {
	sb := sandboxfake.New()
	ws := newSandboxWS(t, sb)
	if err := sb.WriteFile(context.Background(), "/workspace/f.txt", []byte(strings.Repeat("x", 42)), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	info, err := ws.Stat(context.Background(), "/workspace/f.txt")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Size() != 42 {
		t.Errorf("Size = %d, want 42", info.Size())
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("Mode = %v, want 0644", info.Mode().Perm())
	}
	if info.IsDir() {
		t.Error("a regular file must not report IsDir")
	}
	if info.Name() != "f.txt" {
		t.Errorf("Name = %q, want f.txt", info.Name())
	}

	// A directory is distinguished by the %F field.
	if err := sb.MkdirAll("/workspace/d", 0o755); err != nil {
		t.Fatalf("seed dir: %v", err)
	}
	dirInfo, err := ws.Stat(context.Background(), "/workspace/d")
	if err != nil {
		t.Fatalf("Stat dir: %v", err)
	}
	if !dirInfo.IsDir() {
		t.Error("a directory must report IsDir")
	}

	// Unparseable output is an error, not a zero-valued FileInfo. The
	// interpreter always produces parseable output, so pin this with a hook
	// returning what a broken backend would.
	badSB := sandboxfake.New()
	badSB.ExecHook = func(goatherdsandbox.ExecRequest) (goatherdsandbox.ExecResult, error) {
		return goatherdsandbox.ExecResult{ExitCode: 0, Stdout: "garbage"}, nil
	}
	if _, err := newSandboxWS(t, badSB).Stat(context.Background(), "/workspace/x"); err == nil {
		t.Error("unexpected stat output must fail")
	}
}

func TestSandboxWorkspace_NonZeroExitIsAnError(t *testing.T) {
	sb := sandboxfake.New()
	ws := newSandboxWS(t, sb)
	// rmdir on a non-empty directory refuses, which is how a remove surfaces a
	// real in-band failure instead of a canned one.
	if err := sb.MkdirAll("/workspace/dir", 0o755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := sb.WriteFile(context.Background(), "/workspace/dir/keep.txt", []byte("x"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	if err := ws.Remove(context.Background(), "/workspace/dir"); err == nil {
		t.Fatal("a non-zero exit must surface as an error")
	} else if !strings.Contains(err.Error(), "not empty") {
		t.Errorf("error should carry stderr, got %v", err)
	}
}

// TestSandboxWorkspace_ReadDirIsTypedAndNewlineSafe pins that the in-band
// listing matches os.ReadDir: dotfiles are present, a filename containing a
// newline stays one entry, and the entry type is exposed so the walkers'
// d.Type()&fs.ModeSymlink guards still work.
func TestSandboxWorkspace_ReadDirIsTypedAndNewlineSafe(t *testing.T) {
	// The listing comes from a real tree: a dotfile, two directories, a
	// symlink, and a filename containing a newline.
	sb := sandboxfake.New()
	ws := newSandboxWS(t, sb)
	ctx := context.Background()
	for _, name := range []string{".env", "README.md", "weird\nname.txt"} {
		if err := sb.WriteFile(ctx, "/workspace/"+name, []byte("x"), 0o644); err != nil {
			t.Fatalf("seed %q: %v", name, err)
		}
	}
	for _, name := range []string{".git", "src"} {
		if err := sb.MkdirAll("/workspace/"+name, 0o755); err != nil {
			t.Fatalf("seed %q: %v", name, err)
		}
	}
	if err := sb.Symlink("README.md", "/workspace/link"); err != nil {
		t.Fatalf("seed link: %v", err)
	}

	entries, err := ws.ReadDir(ctx, "/workspace")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	execs := sb.Execs()
	if len(execs) != 1 {
		t.Fatalf("execs = %d, want 1", len(execs))
	}
	// ReadDir shells out via `sh -c`, so the listing flags live in the script.
	script := execs[0].Args[1]
	if !strings.Contains(script, "find") || !strings.Contains(script, `\0`) || !strings.Contains(script, "-mindepth 1 -maxdepth 1") {
		t.Errorf("listing script %q must use a NUL-delimited typed find", script)
	}

	byName := map[string]fs.DirEntry{}
	for _, e := range entries {
		byName[e.Name()] = e
	}
	for _, tc := range []struct {
		name    string
		dir     bool
		symlink bool
	}{
		{".env", false, false},
		{".git", true, false},
		{"README.md", false, false},
		{"src", true, false},
		{"link", false, true},
		{"weird\nname.txt", false, false},
	} {
		e, ok := byName[tc.name]
		if !ok {
			t.Errorf("entry %q missing from listing", tc.name)
			continue
		}
		if e.IsDir() != tc.dir {
			t.Errorf("entry %q IsDir = %v, want %v", tc.name, e.IsDir(), tc.dir)
		}
		if got := e.Type()&fs.ModeSymlink != 0; got != tc.symlink {
			t.Errorf("entry %q symlink = %v, want %v (Type = %v)", tc.name, got, tc.symlink, e.Type())
		}
	}
}

// TestSandboxWorkspace_ExecNonZeroExitIsAnError pins error parity with the host:
// a command that ran and exited non-zero returns an error (and a readable
// ExitCode), and that error is exactly *exec.ExitError's "exit status N" with
// no command output embedded — the output lives on in ExecResult. Transport
// failure is a separate case with ExitCode -1.
func TestSandboxWorkspace_ExecNonZeroExitIsAnError(t *testing.T) {
	// The fake has no userland, so `go build` cannot really run; the hook
	// supplies the outcome and the assertion stays about the workspace's
	// error mapping.
	sb := sandboxfake.New()
	sb.ExecHook = func(goatherdsandbox.ExecRequest) (goatherdsandbox.ExecResult, error) {
		return goatherdsandbox.ExecResult{ExitCode: 3, Stdout: "boom"}, nil
	}
	ws := newSandboxWS(t, sb)

	res, err := ws.Exec(context.Background(), ExecRequest{Command: "go", Args: []string{"build"}})
	if err == nil {
		t.Fatal("a non-zero exit must surface as an error, matching LocalWorkspace")
	}
	if err.Error() != "exit status 3" {
		t.Errorf("error = %q, want the bounded %q that carries no command output", err.Error(), "exit status 3")
	}
	if res.ExitCode != 3 {
		t.Errorf("ExitCode = %d, want 3", res.ExitCode)
	}
	if res.Stdout != "boom" {
		t.Errorf("Stdout = %q, want the command output", res.Stdout)
	}
}

// TestSandboxWorkspace_StatReportsNotExistAndTypes pins two fidelity points:
// a missing path maps to fs.ErrNotExist (so callers use errors.Is), and the
// mode carries type/setuid bits rather than only the low permission bits.
func TestSandboxWorkspace_StatReportsNotExistAndTypes(t *testing.T) {
	// A missing path reaches the script's exit 42 branch and maps to
	// fs.ErrNotExist with no canned output anywhere.
	if _, err := newSandboxWS(t, nil).Stat(context.Background(), "/workspace/nope"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat error = %v, want fs.ErrNotExist", err)
	}

	sbDir := sandboxfake.New()
	wsDir := newSandboxWS(t, sbDir)
	if err := sbDir.MkdirAll("/workspace/d", 0o755); err != nil {
		t.Fatalf("seed dir: %v", err)
	}
	dirInfo, err := wsDir.Stat(context.Background(), "/workspace/d")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if !dirInfo.Mode().IsDir() {
		t.Errorf("Mode() = %v, want a directory mode", dirInfo.Mode())
	}
	if dirInfo.Mode().Perm() != 0o755 {
		t.Errorf("Perm = %v, want 0755", dirInfo.Mode().Perm())
	}

	sbSuid := sandboxfake.New()
	wsSuid := newSandboxWS(t, sbSuid)
	if err := sbSuid.WriteFile(context.Background(), "/workspace/suid", []byte("0123456789"), 0o4755); err != nil {
		t.Fatalf("seed suid: %v", err)
	}
	suid, err := wsSuid.Stat(context.Background(), "/workspace/suid")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if suid.Mode()&fs.ModeSetuid == 0 {
		t.Errorf("Mode() = %v, want ModeSetuid set", suid.Mode())
	}
	if suid.Mode().Perm() != 0o755 {
		t.Errorf("Perm = %v, want 0755", suid.Mode().Perm())
	}
}

// TestSandboxMode_TypeBits pins every non-regular `stat -c %F` spelling to its
// fs.FileMode type bits. Move/copy gate on IsRegular(); if a FIFO, socket, or
// device came back as plain permission bits that gate would let it through and
// cp could block forever on a FIFO or stream a device without end.
func TestSandboxMode_TypeBits(t *testing.T) {
	cases := []struct {
		fileType string
		typed    func(fs.FileMode) bool
		desc     string
	}{
		{"regular file", func(m fs.FileMode) bool { return m == 0o644 }, "regular"},
		{"regular empty file", func(m fs.FileMode) bool { return m == 0o644 }, "regular"},
		{"directory", func(m fs.FileMode) bool { return m.IsDir() }, "directory"},
		{"symbolic link", func(m fs.FileMode) bool { return m&fs.ModeSymlink != 0 }, "symlink"},
		{"fifo", func(m fs.FileMode) bool { return m&fs.ModeNamedPipe != 0 }, "FIFO"},
		{"socket", func(m fs.FileMode) bool { return m&fs.ModeSocket != 0 }, "socket"},
		{"character special file", func(m fs.FileMode) bool {
			return m&fs.ModeDevice != 0 && m&fs.ModeCharDevice != 0
		}, "character device"},
		{"block special file", func(m fs.FileMode) bool {
			return m&fs.ModeDevice != 0 && m&fs.ModeCharDevice == 0
		}, "block device"},
		{"weird file", func(m fs.FileMode) bool { return m&fs.ModeIrregular != 0 }, "irregular"},
		{"door", func(m fs.FileMode) bool { return m&fs.ModeIrregular != 0 }, "irregular"},
	}
	for _, tc := range cases {
		t.Run(tc.desc, func(t *testing.T) {
			mode := sandboxMode(0o644, tc.fileType)
			if !tc.typed(mode) {
				t.Errorf("sandboxMode(%q) = %v, missing the %s type bits", tc.fileType, mode, tc.desc)
			}
			wantRegular := tc.desc == "regular"
			if got := mode.IsRegular(); got != wantRegular {
				t.Errorf("sandboxMode(%q).IsRegular() = %v, want %v", tc.fileType, got, wantRegular)
			}
		})
	}
}

// TestSandboxEntryMode_TypeChars pins find's %y letters to the same type bits,
// so a directory walk sees a FIFO or device as non-regular too.
func TestSandboxEntryMode_TypeChars(t *testing.T) {
	cases := []struct {
		typ  string
		want fs.FileMode
	}{
		{"f", 0},
		{"d", fs.ModeDir},
		{"l", fs.ModeSymlink},
		{"p", fs.ModeNamedPipe},
		{"s", fs.ModeSocket},
		{"c", fs.ModeDevice | fs.ModeCharDevice},
		{"b", fs.ModeDevice},
		{"?", fs.ModeIrregular},
	}
	for _, tc := range cases {
		if got := sandboxEntryMode(tc.typ); got != tc.want {
			t.Errorf("sandboxEntryMode(%q) = %v, want %v", tc.typ, got, tc.want)
		}
	}
}

// TestSandboxWorkspace_MoveErrorClassification pins the sandbox half of the
// partial move contract: mv across a filesystem boundary copies and then
// unlinks, so an unlink failure leaves dst in place after mv reports an error.
// That must be a PartialMoveError so RecordingTool records the destination; a
// failure that left dst untouched must stay a plain error, so a permission
// problem is not misdescribed as a partial move.
func TestSandboxWorkspace_MoveErrorClassification(t *testing.T) {
	runMove := func(t *testing.T, dstBefore, dstAfter goatherdsandbox.ExecResult) error {
		t.Helper()
		sb := sandboxfake.New()
		ws := newSandboxWS(t, sb)
		stats := 0
		sb.ExecHook = func(req goatherdsandbox.ExecRequest) (goatherdsandbox.ExecResult, error) {
			var script string
			if len(req.Args) > 1 {
				script = req.Args[1]
			}
			switch {
			case strings.Contains(script, "mv -f"):
				return goatherdsandbox.ExecResult{ExitCode: 1, Stderr: "mv: cannot remove: Permission denied\n"}, nil
			case strings.Contains(script, "stat"):
				stats++
				if stats == 1 {
					return dstBefore, nil
				}
				return dstAfter, nil
			default:
				return goatherdsandbox.ExecResult{}, nil
			}
		}
		return ws.Move(context.Background(), "/workspace/src.txt", "/workspace/dst.txt")
	}

	t.Run("created destination is partial", func(t *testing.T) {
		err := runMove(t,
			goatherdsandbox.ExecResult{ExitCode: 42}, // destination absent before mv
			goatherdsandbox.ExecResult{ExitCode: 0, Stdout: "regular file|7|644|1700000000\n"})
		var partial *PartialMoveError
		if !errors.As(err, &partial) {
			t.Fatalf("Move error = %v, want *PartialMoveError", err)
		}
		if partial.Src != "/workspace/src.txt" || partial.Dst != "/workspace/dst.txt" {
			t.Errorf("partial paths = %s -> %s, want /workspace/src.txt -> /workspace/dst.txt", partial.Src, partial.Dst)
		}
	})

	t.Run("unchanged destination stays a plain error", func(t *testing.T) {
		unchanged := goatherdsandbox.ExecResult{ExitCode: 0, Stdout: "regular file|7|644|1700000000\n"}
		err := runMove(t, unchanged, unchanged)
		var partial *PartialMoveError
		if errors.As(err, &partial) {
			t.Fatalf("Move error = %v; a failure that did not change dst must not claim a partial move", err)
		}
		if err == nil {
			t.Fatal("Move must report the failed mv")
		}
	})
}

// TestWorkspace_RemoveAllRefusesRoot pins the defense-in-depth guard: the tool
// refuses the workspace root first, but the workspace primitive refuses it too
// so a future caller cannot wipe the tree with one recursive call.
func TestWorkspace_RemoveAllRefusesRoot(t *testing.T) {
	dir := t.TempDir()
	pv := NewPathValidator(dir, false, nil)
	pv.WorkDir = pv.WorkspaceRoot
	ws := newLocalWorkspace(pv)
	if err := ws.RemoveAll(context.Background(), dir); err == nil {
		t.Error("host RemoveAll must refuse the workspace root")
	}
	if err := ws.RemoveAll(context.Background(), string(filepath.Separator)); err == nil {
		t.Error("host RemoveAll must refuse the filesystem root")
	}

	sbWS := newSandboxWS(t, nil)
	if err := sbWS.RemoveAll(context.Background(), "/workspace"); err == nil {
		t.Error("sandbox RemoveAll must refuse the workspace root")
	}
	if err := sbWS.RemoveAll(context.Background(), "/"); err == nil {
		t.Error("sandbox RemoveAll must refuse the container root")
	}
}

// TestSandboxWorkspace_LstatDoesNotFollowLinks pins the Lstat/Stat split: a
// symlink entry is reported as ModeSymlink without dereferencing, the two
// calls run different stat invocations, and only Lstat's presence test accepts
// a dangling link.
func TestSandboxWorkspace_LstatDoesNotFollowLinks(t *testing.T) {
	sb := sandboxfake.New()
	ws := newSandboxWS(t, sb)
	if err := sb.MkdirAll("/workspace/d", 0o755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := sb.Symlink("/workspace/d", "/workspace/link"); err != nil {
		t.Fatalf("seed link: %v", err)
	}

	info, err := ws.Lstat(context.Background(), "/workspace/link")
	if err != nil {
		t.Fatalf("Lstat: %v", err)
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("Mode() = %v, want ModeSymlink", info.Mode())
	}
	if info.IsDir() {
		t.Error("a symlink entry must not report IsDir")
	}
	execs := sb.Execs()
	if script := execs[0].Args[1]; strings.Contains(script, "stat -L") {
		t.Errorf("Lstat must not dereference: %q", script)
	}
	// The [ -L "$1" ] presence test is what keeps a dangling link reportable
	// (os.Lstat semantics) instead of exiting 42 like a missing path.
	if script := execs[0].Args[1]; !strings.Contains(script, `[ -L "$1" ]`) {
		t.Errorf("Lstat must accept a dangling link via the -L presence test: %q", script)
	}

	// Stat dereferences to the directory the link points at.
	if _, err := ws.Stat(context.Background(), "/workspace/link"); err != nil {
		t.Fatalf("Stat: %v", err)
	}
	all := sb.Execs()
	statScript := all[len(all)-1].Args[1]
	if !strings.Contains(statScript, "stat -L") {
		t.Errorf("Stat must dereference: %q", statScript)
	}
	if strings.Contains(statScript, `[ -L "$1" ]`) {
		t.Errorf("Stat must reject a dangling link, unlike Lstat: %q", statScript)
	}
}

// TestWalkWorkspaceVisitsRoot pins filepath.WalkDir's contract that fn is called
// for the root itself. Without it, glob, grep, and replace aimed at a single
// file path silently report nothing.
func TestWalkWorkspaceVisitsRoot(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ws := newLocalWorkspace(NewPathValidator(dir, false, nil))

	collect := func(root string) []string {
		t.Helper()
		var visited []string
		err := WalkWorkspace(context.Background(), ws, root, func(_ string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			visited = append(visited, d.Name())
			return nil
		})
		if err != nil {
			t.Fatalf("WalkWorkspace(%s): %v", root, err)
		}
		return visited
	}

	if got := collect(file); len(got) != 1 || got[0] != "note.txt" {
		t.Errorf("file root visited %v, want [note.txt]", got)
	}

	visited := collect(dir)
	want := map[string]bool{filepath.Base(dir): true, "note.txt": true}
	for _, n := range visited {
		delete(want, n)
	}
	if len(want) != 0 {
		t.Errorf("directory root visited %v, missing %v", visited, want)
	}
}

// TestWalkWorkspaceDoesNotDescendSymlinkRoot pins Lstat-based root handling:
// filepath.WalkDir stats its root with os.Lstat, so a symlink root is offered to
// fn as a symlink and never descended. Following it would walk the target, and
// the walkers' d.Type()&fs.ModeSymlink guard could not fire for the root.
func TestWalkWorkspaceDoesNotDescendSymlinkRoot(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "secret.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable on this platform: %v", err)
	}

	ws := newLocalWorkspace(NewPathValidator(dir, false, nil))
	var visited []string
	err := WalkWorkspace(context.Background(), ws, link, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		visited = append(visited, d.Name())
		if d.Type()&fs.ModeSymlink == 0 {
			t.Errorf("symlink root reported type %v, want ModeSymlink", d.Type())
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkWorkspace: %v", err)
	}
	if len(visited) != 1 || visited[0] != "link" {
		t.Errorf("visited %v, want only the symlink root with no descent", visited)
	}
}

// TestSandboxWorkspace_ExecTransportErrorReportsExitMinusOne pins the
// Workspace interface contract: ExitCode is -1 when the command could not be
// started at all, so callers (staticcheck, diff) can distinguish "never ran"
// from "ran and failed".
func TestSandboxWorkspace_ExecTransportErrorReportsExitMinusOne(t *testing.T) {
	sb := sandboxfake.New()
	sb.ExecHook = func(goatherdsandbox.ExecRequest) (goatherdsandbox.ExecResult, error) {
		return goatherdsandbox.ExecResult{}, errors.New("container gone")
	}
	ws := newSandboxWS(t, sb)

	res, err := ws.Exec(context.Background(), ExecRequest{Command: "go", Args: []string{"version"}})
	if err == nil {
		t.Fatal("a transport failure must surface as an error")
	}
	if res.ExitCode != -1 {
		t.Errorf("ExitCode = %d, want -1 for a command that never ran", res.ExitCode)
	}
}

// TestSandboxWorkspace_RootSlashContainsWholeContainer pins the "/" edge case:
// trimming must not collapse the root to an empty prefix, which would disable
// containment entirely.
func TestSandboxWorkspace_RootSlashContainsWholeContainer(t *testing.T) {
	ws := NewSandboxWorkspace(sandboxfake.New(), "/")

	if ws.root != "/" {
		t.Fatalf("root = %q, want %q", ws.root, "/")
	}
	got, err := ws.ResolvePath("etc/passwd")
	if err != nil || got != "/etc/passwd" {
		t.Errorf("ResolvePath(etc/passwd) = %q, %v; want /etc/passwd, nil", got, err)
	}
	if got, err := ws.ResolvePath("/etc/passwd"); err != nil || got != "/etc/passwd" {
		t.Errorf("ResolvePath(/etc/passwd) = %q, %v; want /etc/passwd, nil", got, err)
	}
}

func TestSandboxWorkspace_ExecDefaultsCwdToRoot(t *testing.T) {
	sb := sandboxfake.New()
	// `go` has no userland in the fake; the hook supplies a successful run
	// so the assertion stays about the default working directory.
	sb.ExecHook = func(goatherdsandbox.ExecRequest) (goatherdsandbox.ExecResult, error) {
		return goatherdsandbox.ExecResult{ExitCode: 0}, nil
	}
	ws := newSandboxWS(t, sb)

	if _, err := ws.Exec(context.Background(), ExecRequest{Command: "go", Args: []string{"test", "./..."}}); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	req := sb.Execs()[0]
	if req.Cwd != "/workspace" {
		t.Errorf("cwd = %q, want the workspace root", req.Cwd)
	}
	if req.Command != "go" {
		t.Errorf("command = %q, want go", req.Command)
	}
}

func TestRequireLocal(t *testing.T) {
	if err := RequireLocal(newLocalWorkspace(nil), "powershell"); err != nil {
		t.Errorf("a local workspace must be accepted: %v", err)
	}
	err := RequireLocal(newSandboxWS(t, nil), "powershell")
	if err == nil {
		t.Fatal("a sandbox workspace must be rejected for host-only tools")
	}
	if !strings.Contains(err.Error(), "powershell") {
		t.Errorf("error should name the tool: %v", err)
	}
}

// TestWorkspaceParity_LocalVsSandbox closes the plan §8 parity item: the
// same observable scenarios run against both substrates — the host default
// and the in-band sandbox over the fake — and must produce identical
// semantics. Per-case parity is pinned by the mirrored tests above; this
// test is the cross-substrate comparison itself, so a divergence in one
// substrate fails with both outcomes in the message.
func TestWorkspaceParity_LocalVsSandbox(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sandbox surface is POSIX; the local comparison needs sh")
	}
	ctx := context.Background()

	// Each substrate is seeded natively — os on the host, in-band calls in
	// the sandbox — because seeding is exactly what differs; the test then
	// judges only the observables both substrates share.
	host := t.TempDir()
	if err := os.Symlink("no-such-target", filepath.Join(host, "dangling")); err != nil {
		t.Fatalf("seed host symlink: %v", err)
	}
	if err := os.WriteFile(filepath.Join(host, "weird\nname.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("seed host newline file: %v", err)
	}
	local := newLocalWorkspace(NewPathValidator(host, false, nil))

	sb := sandboxfake.New()
	if err := sb.Create(ctx, goatherdsandbox.SandboxSpec{Workdir: "/workspace"}); err != nil {
		t.Fatalf("create sandbox: %v", err)
	}
	if err := sb.Symlink("no-such-target", "/workspace/dangling"); err != nil {
		t.Fatalf("seed sandbox symlink: %v", err)
	}
	if err := sb.WriteFile(ctx, "/workspace/weird\nname.txt", []byte("x"), 0o644); err != nil {
		t.Fatalf("seed sandbox newline file: %v", err)
	}
	boxed := NewSandboxWorkspace(sb, "/workspace")

	for _, tc := range []struct {
		name string
		w    Workspace
		root string
	}{
		{"local", local, host},
		{"sandbox", boxed, "/workspace"},
	} {
		// Exec: a command that ran and exited 3 has the same shape on
		// both — error "exit status 3" carrying no output, the output
		// on the result. (The fake's interpreter is line-oriented, so
		// the script is newline-separated; the observable shape is
		// what is compared.)
		res, err := tc.w.Exec(ctx, ExecRequest{Command: "sh", Args: []string{"-c", "echo boom\nexit 3"}})
		if err == nil || err.Error() != "exit status 3" {
			t.Errorf("%s: Exec error = %v, want %q", tc.name, err, "exit status 3")
		}
		if res.ExitCode != 3 {
			t.Errorf("%s: ExitCode = %d, want 3", tc.name, res.ExitCode)
		}
		if !strings.Contains(res.Stdout, "boom") {
			t.Errorf("%s: Stdout = %q, want the command output", tc.name, res.Stdout)
		}

		// Write/read roundtrip: content survives verbatim.
		if err := tc.w.WriteFile(ctx, tc.w.Join(tc.root, "f.txt"), []byte("same"), 0o644); err != nil {
			t.Fatalf("%s: WriteFile: %v", tc.name, err)
		}
		got, err := tc.w.ReadFile(ctx, tc.w.Join(tc.root, "f.txt"))
		if err != nil || string(got) != "same" {
			t.Errorf("%s: ReadFile = %q, %v; want the written content", tc.name, got, err)
		}

		// A write into a missing nested directory succeeds on both
		// substrates: the host's MkdirAll and the sandbox's scripted
		// mkdir -p keep the parity the atomic write promises.
		nested := tc.w.Join(tc.root, "fresh", "sub", "n.txt")
		if err := tc.w.WriteFile(ctx, nested, []byte("deep"), 0o644); err != nil {
			t.Fatalf("%s: WriteFile into missing dirs: %v", tc.name, err)
		}
		deep, err := tc.w.ReadFile(ctx, nested)
		if err != nil || string(deep) != "deep" {
			t.Errorf("%s: nested ReadFile = %q, %v; want the written content", tc.name, deep, err)
		}

		// Stat vs Lstat on a dangling symlink: Stat reports not-exist,
		// Lstat reports the link itself.
		if _, err := tc.w.Stat(ctx, tc.w.Join(tc.root, "dangling")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: Stat(dangling) = %v, want fs.ErrNotExist", tc.name, err)
		}
		linfo, lerr := tc.w.Lstat(ctx, tc.w.Join(tc.root, "dangling"))
		if lerr != nil || linfo.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("%s: Lstat(dangling) = %v, want a symlink entry", tc.name, lerr)
		}

		// ReadDir: a newline-containing filename is reported with the
		// newline intact.
		entries, err := tc.w.ReadDir(ctx, tc.w.Join(tc.root))
		if err != nil {
			t.Fatalf("%s: ReadDir: %v", tc.name, err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		if !slices.Contains(names, "weird\nname.txt") {
			t.Errorf("%s: ReadDir names = %q, want the newline filename intact", tc.name, names)
		}
	}
}

// TestLocalWorkspace_ExecTimeoutKillsGrandchildren pins yaah-waxn.7: killing
// only the shell leaves sleep holding the output pipe, so Wait (and the turn)
// blocks until the grandchild exits. The whole process group must die with
// the deadline.
func TestLocalWorkspace_ExecTimeoutKillsGrandchildren(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh and POSIX process groups")
	}
	lw := newLocalWorkspace(nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	start := time.Now()
	res, err := lw.Exec(ctx, ExecRequest{Command: "sh", Args: []string{"-c", "sleep 5 & wait"}})
	elapsed := time.Since(start)
	if elapsed > 3*time.Second {
		t.Errorf("Exec returned after %s, want the whole tree killed near 1s", elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
	if res.ExitCode != -1 {
		t.Errorf("ExitCode = %d, want -1 so callers never read a timeout as success", res.ExitCode)
	}
}
