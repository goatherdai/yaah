package joinwait

import (
	"strings"
	"testing"
	"time"
)

func TestJoinBounded(t *testing.T) {
	cases := []struct {
		name    string
		cancel  func()
		done    <-chan struct{}
		timeout time.Duration
		want    bool
	}{
		{
			name:    "done already closed",
			done:    closedChan(),
			timeout: time.Minute,
			want:    true,
		},
		{
			name:    "done closing later within the bound",
			done:    chanClosingAfter(50 * time.Millisecond),
			timeout: time.Minute,
			want:    true,
		},
		{
			name:    "done never closed",
			done:    make(chan struct{}),
			timeout: 50 * time.Millisecond,
			want:    false,
		},
		{
			name:    "nil cancel still joins",
			cancel:  nil,
			done:    closedChan(),
			timeout: time.Minute,
			want:    true,
		},
		{
			name:    "nil cancel still waits for a pending done",
			cancel:  nil,
			done:    make(chan struct{}), // never closed
			timeout: 50 * time.Millisecond,
			want:    false,
		},
		{
			name:    "nil done reports joined immediately",
			done:    nil,
			timeout: time.Minute,
			want:    true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			got := JoinBounded(tc.cancel, tc.done, tc.timeout, nil)
			if got != tc.want {
				t.Errorf("JoinBounded = %v, want %v", got, tc.want)
			}
			if elapsed := time.Since(start); elapsed >= time.Minute {
				t.Errorf("JoinBounded took %s; the bound must hold", elapsed)
			}
		})
	}
}

func TestJoinBounded_CancelsTarget(t *testing.T) {
	cancelled := false
	done := chanClosingAfter(10 * time.Millisecond)
	if got := JoinBounded(func() { cancelled = true }, done, time.Minute, nil); !got {
		t.Fatal("JoinBounded = false, want true")
	}
	if !cancelled {
		t.Error("JoinBounded did not invoke cancel before joining")
	}
}

func TestJoinBounded_CancelsEvenWithNilDone(t *testing.T) {
	cancelled := false
	if got := JoinBounded(func() { cancelled = true }, nil, time.Minute, nil); !got {
		t.Fatal("JoinBounded = false for nil done, want true")
	}
	if !cancelled {
		t.Error("JoinBounded skipped cancel when done was nil")
	}
}

func TestJoinBounded_SinkLogsExpiry(t *testing.T) {
	var got string
	JoinBounded(nil, make(chan struct{}), 10*time.Millisecond, func(format string, args ...any) {
		got = format
	})
	if !strings.Contains(got, "did not unwind within %s") || !strings.Contains(got, "proceeding with teardown") {
		t.Errorf("sink format = %q, want the shared unwind warning", got)
	}
}

func TestJoinBounded_ExpiredBoundIsDeterministic(t *testing.T) {
	called := false
	sink := func(string, ...any) { called = true }
	if got := JoinBounded(nil, closedChan(), 0, sink); !got {
		t.Error("JoinBounded = false for an already-closed done with an expired bound, want true")
	}
	if called {
		t.Error("sink invoked for an already-closed done with an expired bound")
	}
	if got := JoinBounded(nil, make(chan struct{}), 0, sink); got {
		t.Error("JoinBounded = true for a pending done with an expired bound, want false")
	}
	if !called {
		t.Error("sink not invoked for a pending done with an expired bound")
	}
}

func TestJoinBounded_SinkSilentOnSuccess(t *testing.T) {
	called := false
	sink := func(string, ...any) { called = true }
	if got := JoinBounded(nil, chanClosingAfter(10*time.Millisecond), time.Minute, sink); !got {
		t.Fatal("JoinBounded = false for done closing in time, want true")
	}
	if called {
		t.Error("sink invoked on the success path; expiry logging must be silent when done closes within the bound")
	}
}

func TestJoinBounded_MultipleTargetsWithOneWedgedStaysBounded(t *testing.T) {
	const bound = 150 * time.Millisecond
	wedged := make(chan struct{}) // never closed
	finished := closedChan()

	start := time.Now()
	deadline := start.Add(bound)
	joinedAll := true
	for _, target := range []<-chan struct{}{finished, wedged, finished} {
		if !JoinBounded(nil, target, time.Until(deadline), nil) {
			joinedAll = false
		}
	}
	if joinedAll {
		t.Error("wedged target reported joined")
	}
	if elapsed := time.Since(start); elapsed > bound+100*time.Millisecond {
		t.Errorf("total join wait = %s; one wedged target must not extend the bound", elapsed)
	}
}

func closedChan() <-chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

func chanClosingAfter(d time.Duration) <-chan struct{} {
	c := make(chan struct{})
	time.AfterFunc(d, func() { close(c) })
	return c
}
