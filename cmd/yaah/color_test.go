package yaah

import (
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/memory"
)

// TestSessionsListPipedOutputHasNoANSI pins yaah-14qn: CLI colour must follow
// the output stream, not just NO_COLOR. In tests stdout is a pipe, so a
// scripted `yaah sessions list` must never emit escape bytes even when a
// session row is rendered through Bold/Dim.
func TestSessionsListPipedOutputHasNoANSI(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())
	t.Setenv("NO_COLOR", "")
	t.Setenv("FORCE_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "")

	db, err := memory.OpenDefault()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CreateSession(memory.Session{ID: "ses-ansi", Title: "ansi test", StartedAt: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	cmd, buf := scratchCmd(t)
	cmd.Flags().Int("limit", 20, "")
	cmd.Flags().String("cwd", "", "")
	if err := sessionsListCmd.RunE(cmd, nil); err != nil {
		t.Fatalf("sessions list: %v", err)
	}
	if !strings.Contains(buf.String(), "ansi test") {
		t.Fatalf("session row missing from output: %q", buf.String())
	}
	if strings.ContainsRune(buf.String(), 0x1b) {
		t.Errorf("piped sessions list emitted ANSI escapes: %q", buf.String())
	}
}
