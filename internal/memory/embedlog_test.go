package memory

import (
	"bytes"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is a goroutine-safe bytes.Buffer so async embed failures
// can log into it while the test asserts under -race.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureWarnLogs redirects the slog default logger into a buffer at
// warn level for the duration of the test and returns the buffer.
func captureWarnLogs(t *testing.T) *syncBuffer {
	t.Helper()
	buf := &syncBuffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return buf
}

func TestEmbedWarnLimiter_FirstWarningEmitted(t *testing.T) {
	logs := captureWarnLogs(t)
	var l embedWarnLimiter

	if !l.warn("embed_memory", errors.New("embed server down")) {
		t.Fatal("first warning must be emitted")
	}
	out := logs.String()
	if !strings.Contains(out, "embedding failed") {
		t.Errorf("log missing message: %q", out)
	}
	if !strings.Contains(out, "embed_memory") {
		t.Errorf("log missing op name: %q", out)
	}
	if !strings.Contains(out, "embed server down") {
		t.Errorf("log missing error: %q", out)
	}
}

func TestEmbedWarnLimiter_SuppressesWithinInterval(t *testing.T) {
	logs := captureWarnLogs(t)
	now := time.Unix(1_700_000_000, 0)
	l := embedWarnLimiter{interval: 30 * time.Second, nowFn: func() time.Time { return now }}
	err := errors.New("boom")

	if !l.warn("search_memory_vector", err) {
		t.Fatal("first warning must be emitted")
	}
	first := logs.String()

	now = now.Add(29 * time.Second)
	if l.warn("search_memory_vector", err) {
		t.Error("warning within the quiet window must be suppressed")
	}
	if l.warn("search_memory_vector", err) {
		t.Error("warning within the quiet window must be suppressed")
	}
	if logs.String() != first {
		t.Error("suppressed warnings must not write to the log")
	}

	now = now.Add(2 * time.Second) // 31s after the first warning
	if !l.warn("search_memory_vector", err) {
		t.Fatal("warning after the quiet window must be emitted")
	}
	out := logs.String()
	if !strings.Contains(out, "suppressed=2") {
		t.Errorf("emitted warning must carry the suppressed count: %q", out)
	}
}

func TestEmbedWarnLimiter_ZeroValueUsable(t *testing.T) {
	logs := captureWarnLogs(t)
	var l embedWarnLimiter

	if !l.warn("embed_message", errors.New("x")) {
		t.Error("zero value must emit the first warning")
	}
	if l.warn("embed_message", errors.New("x")) {
		t.Error("zero value must rate-limit at the default interval")
	}
	if logs.String() == "" {
		t.Error("zero value produced no log output")
	}
}

func TestEmbedWarnLimiter_Concurrent(t *testing.T) {
	captureWarnLogs(t)
	var l embedWarnLimiter
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.warn("reconcile_embeddings", errors.New("x"))
		}()
	}
	wg.Wait()

	l.mu.Lock()
	defer l.mu.Unlock()
	// Exactly one warning passes the limiter; the rest are counted.
	if got := 1 + l.suppressed; got != 50 {
		t.Errorf("emitted+suppressed = %d, want 50", got)
	}
}

func TestDB_RecordEmbedFailure_NoMetricsNoPanic(t *testing.T) {
	logs := captureWarnLogs(t)
	db := openTestDB(t)

	// No recorder is wired in unit tests — the port must be nil-safe and the
	// warning must still surface.
	db.recordEmbedFailure("embed_memory", errors.New("server down"))

	out := logs.String()
	if !strings.Contains(out, "embedding failed") || !strings.Contains(out, "embed_memory") {
		t.Errorf("warning not surfaced: %q", out)
	}
}

// countingEmbedFailures is a fake EmbedFailureRecorder: it holds the ops the
// store reported so a test can assert the port without telemetry, which
// internal/memory must not import.
type countingEmbedFailures struct {
	mu  sync.Mutex
	ops []string
}

func (c *countingEmbedFailures) RecordEmbedFailure(op string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ops = append(c.ops, op)
}

func (c *countingEmbedFailures) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.ops...)
}

// TestDB_RecordEmbedFailure_RecorderPort pins the consumer-side port: a wired
// recorder sees every failure with its op name, and the warning is still
// emitted alongside — the counter counts unconditionally, the log is
// rate-limited.
func TestDB_RecordEmbedFailure_RecorderPort(t *testing.T) {
	logs := captureWarnLogs(t)
	db := openTestDB(t)

	rec := &countingEmbedFailures{}
	db.SetEmbedFailureRecorder(rec)
	db.recordEmbedFailure("search_memory_vector", errors.New("server down"))
	db.recordEmbedFailure("embed_message", errors.New("server down"))

	if got, want := rec.snapshot(), []string{"search_memory_vector", "embed_message"}; !reflect.DeepEqual(got, want) {
		t.Errorf("recorded ops = %v, want %v", got, want)
	}
	if !strings.Contains(logs.String(), "embedding failed") {
		t.Errorf("warning not surfaced alongside the count: %q", logs.String())
	}
}

// TestDimWarnLimiter_BoundedWidths pins PR #824 review finding 2: stored widths
// come from blob lengths, so a corrupted or foreign store can invent as many as
// it likes. The per-width map must not grow with it, and the capped widths must
// still be named rather than silenced.
func TestDimWarnLimiter_BoundedWidths(t *testing.T) {
	t.Run("many distinct widths leave a bounded map", func(t *testing.T) {
		captureWarnLogs(t)

		var l dimWarnLimiter
		emitted := 0
		for width := 300; width < 320; width++ {
			if ok, _ := l.allow(width); ok {
				emitted++
			}
		}

		l.mu.Lock()
		tracked, overflowed := len(l.byWidth), l.overflow != nil
		l.mu.Unlock()

		if tracked > dimWarnLimiterMaxWidths {
			t.Errorf("tracked %d widths, want at most %d", tracked, dimWarnLimiterMaxWidths)
		}
		if tracked != dimWarnLimiterMaxWidths {
			t.Errorf("tracked %d widths, want the cap %d", tracked, dimWarnLimiterMaxWidths)
		}
		if !overflowed {
			t.Error("widths past the cap must share the overflow limiter")
		}
		// One warning per tracked width plus one for the shared overflow
		// window: the capped widths are named, not dropped.
		if want := dimWarnLimiterMaxWidths + 1; emitted != want {
			t.Errorf("emitted %d warnings, want %d", emitted, want)
		}
	})

	t.Run("an overflowed width warns once its window elapses", func(t *testing.T) {
		captureWarnLogs(t)

		var l dimWarnLimiter
		for width := 0; width < dimWarnLimiterMaxWidths; width++ {
			l.allow(width)
		}
		// Prime the overflow window without emitting, then drive its clock so
		// the test does not wait out the real interval.
		overflow := l.limiter(1000)
		now := time.Unix(1_700_000_000, 0)
		overflow.mu.Lock()
		overflow.nowFn = func() time.Time { return now }
		overflow.mu.Unlock()

		if ok, _ := l.allow(1000); !ok {
			t.Error("the first overflowed width must warn")
		}
		if ok, _ := l.allow(1001); ok {
			t.Error("a second overflowed width must share the quiet window")
		}
		now = now.Add(embedWarnInterval + time.Second)
		if ok, _ := l.allow(1002); !ok {
			t.Error("an overflowed width must warn again after the window elapses")
		}

		l.mu.Lock()
		tracked := len(l.byWidth)
		l.mu.Unlock()
		if tracked != dimWarnLimiterMaxWidths {
			t.Errorf("tracked %d widths after overflow use, want the cap %d", tracked, dimWarnLimiterMaxWidths)
		}
	})
}
