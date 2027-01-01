package engine

import (
	"os"
	"testing"
	"time"
)

// TestTerminationSignalClosesSessionThenExits pins the funnel's ordering: the
// session is closed BEFORE the process exits, which is the whole fix — a
// process that exits first leaves the row open, which is the reported symptom.
// Driving the extracted body with a channel keeps the test off real signals.
func TestTerminationSignalClosesSessionThenExits(t *testing.T) {
	sigs := make(chan os.Signal, 1)
	var order []string
	code := -1
	done := make(chan struct{})
	go func() {
		defer close(done)
		handleTerminationSignal(sigs,
			func() { order = append(order, "close") },
			func(c int) { order = append(order, "exit"); code = c })
	}()

	sigs <- os.Interrupt
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the funnel did not return after a signal")
	}

	if len(order) != 2 || order[0] != "close" || order[1] != "exit" {
		t.Fatalf("actions = %v; want [close exit] — the row must be written before the process dies", order)
	}
	if code != interruptExitCode {
		t.Errorf("exit code = %d; want %d", code, interruptExitCode)
	}
}

// TestTerminationFunnelStopIsSilent pins the driver's stop: uninstalling the
// funnel closes its channel without a signal, and that must close nothing and
// exit nothing — the normal return path belongs to the caller's own close.
func TestTerminationFunnelStopIsSilent(t *testing.T) {
	sigs := make(chan os.Signal, 1)
	closed, exited := false, false
	done := make(chan struct{})
	go func() {
		defer close(done)
		handleTerminationSignal(sigs,
			func() { closed = true },
			func(int) { exited = true })
	}()
	close(sigs)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the funnel did not return when its channel was closed")
	}
	if closed || exited {
		t.Errorf("closed=%v exited=%v; a stopped funnel must do neither", closed, exited)
	}
}
