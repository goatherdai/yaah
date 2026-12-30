package yaah

import (
	"io"
	"os"
	"testing"
)

// approveWithStdinFallback is the composition root's terminal prompt
// (yaah-jft9): the loop itself denies with no approval surface and never
// reads stdin, so a one-shot `yaah "<prompt>"` run from a terminal is
// asked here. A real y/N round-trip is not portable under go test, so the
// tests pin the two no-prompt paths instead: the attached handler wins
// without consulting stdin, and a non-interactive stdin denies silently.
func TestApproveWithStdinFallback_HandlerWinsWithoutStdin(t *testing.T) {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// Dead stdin: if the fallback ever consulted it, the answer would be a
	// denial, not the handler's approval.
	if err := stdinW.Close(); err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = stdinR
	t.Cleanup(func() {
		os.Stdin = oldStdin
		stdinR.Close()
	})

	s := &agentSession{}
	calls := 0
	approve := s.approveWithStdinFallback(func(name, args string) bool {
		calls++
		if name != "bash" {
			t.Errorf("handler got tool %q, want bash", name)
		}
		return true
	})

	if !approve("bash", `{"command":"ls"}`) {
		t.Error("the attached handler's approval must be returned")
	}
	if calls != 1 {
		t.Errorf("handler called %d times, want 1", calls)
	}
}

func TestApproveWithStdinFallback_NonInteractiveStdinDenies(t *testing.T) {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := stdinW.Close(); err != nil {
		t.Fatal(err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	oldStdin, oldStderr := os.Stdin, os.Stderr
	os.Stdin, os.Stderr = stdinR, stderrW
	t.Cleanup(func() {
		os.Stdin, os.Stderr = oldStdin, oldStderr
		stdinR.Close()
		stderrR.Close()
	})

	s := &agentSession{}
	if s.approveWithStdinFallback(nil)("bash", `{"command":"ls"}`) {
		t.Error("a non-interactive stdin must deny without prompting")
	}

	// The denial must be silent: with no surface there is nobody to tell,
	// and a headless driver may own stderr as a protocol stream too.
	if err := stderrW.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(stderrR)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Errorf("denial wrote to stderr: %q", out)
	}
}
