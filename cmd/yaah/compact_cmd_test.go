package yaah

// compact_cmd_test.go — producer-side pins for the manual :compact busy
// signal (yaah-uite, Robin round 2): compactContext must emit
// CompactionActivity{Active:true} before the provider path is reached and
// {Active:false} on every exit path the defer covers (trim fallback,
// skipped pass), and must emit nothing on the small-context early return.
// The consumer-side gauge behavior is pinned in internal/tui
// (TestCompaction_ManualActivityGauge).

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/types"
)

// compactRecorder collects the control messages compactContext delivers.
// The stub provider drains the channel on entry, so the recorded sequence
// doubles as the ordering witness: everything before providerAt was
// delivered before the provider path ran.
type compactRecorder struct {
	mu         sync.Mutex
	seq        []control.Msg
	providerAt int // index of the first provider call; -1 until reached
	ch         chan control.Msg
}

func (r *compactRecorder) drain() {
	for {
		select {
		case m := <-r.ch:
			r.mu.Lock()
			r.seq = append(r.seq, m)
			r.mu.Unlock()
		default:
			return
		}
	}
}

func (r *compactRecorder) markProvider() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.providerAt < 0 {
		r.providerAt = len(r.seq)
	}
}

// compactStubProvider fails every summarization call so ForceCompact takes
// the deterministic trim fallback (no network, no flake).
type compactStubProvider struct{ rec *compactRecorder }

func (p *compactStubProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	p.rec.drain()
	p.rec.markProvider()
	return nil, errors.New("summarizer unavailable (test stub)")
}

func compactTestMsgs(n, chars int) []types.Message {
	msgs := []types.Message{types.SystemMsg("system prompt")}
	for i := 0; i < n; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs = append(msgs, types.Message{Role: role, Content: strings.Repeat("x", chars)})
	}
	return msgs
}

func newCompactTestSession(window int, msgs []types.Message) (*agentSession, *compactRecorder) {
	cfg := &config.Config{}
	cfg.Agent.Default.ContextWindow = window
	ch := make(chan control.Msg, 64)
	rec := &compactRecorder{providerAt: -1, ch: ch}
	s := &agentSession{
		cfg:       cfg,
		ctrlCh:    ch,
		provider:  &compactStubProvider{rec: rec},
		modelName: "test-model",
		messages:  msgs,
	}
	return s, rec
}

// activitySeq extracts the CompactionActivity values in delivery order.
func activitySeq(seq []control.Msg) []bool {
	var out []bool
	for _, m := range seq {
		if a, ok := m.(*control.CompactionActivity); ok {
			out = append(out, a.Active)
		}
	}
	return out
}

func TestCompactContext_ActivityPairOnTrimFallback(t *testing.T) {
	// 12×800-char messages ≈ 2400 tokens against a 2000-token window:
	// the preserve tail (25% = 500) cannot cover the conversation, the
	// stub summarizer fails, and the pass falls back to trim.
	s, rec := newCompactTestSession(2000, compactTestMsgs(12, 800))
	s.compactContext()
	rec.drain()

	rec.mu.Lock()
	defer rec.mu.Unlock()
	if rec.providerAt < 0 {
		t.Fatal("provider path never reached — the trim scenario did not run")
	}
	acts := activitySeq(rec.seq)
	if len(acts) != 2 || !acts[0] || acts[1] {
		t.Fatalf("activity sequence = %v, want [true false]", acts)
	}
	// The start must precede the provider path.
	startIdx := -1
	for i, m := range rec.seq {
		if a, ok := m.(*control.CompactionActivity); ok && a.Active {
			startIdx = i
			break
		}
	}
	if startIdx < 0 || startIdx >= rec.providerAt {
		t.Fatalf("start delivered at %d, provider entered at %d — start must come first", startIdx, rec.providerAt)
	}
	// The finish is the last control message (defer runs after the card).
	if last, ok := rec.seq[len(rec.seq)-1].(*control.CompactionActivity); !ok || last.Active {
		t.Fatalf("last control message = %T, want CompactionActivity{Active:false}", rec.seq[len(rec.seq)-1])
	}
	var card *control.CompactionSummary
	for _, m := range rec.seq {
		if c, ok := m.(*control.CompactionSummary); ok {
			card = c
		}
	}
	if card == nil || card.Method != "trim" {
		t.Fatalf("expected a trim-fallback card, got %+v", card)
	}
}

func TestCompactContext_ActivityPairOnSkippedPass(t *testing.T) {
	// Tiny conversation against the default window: the preserve tail
	// covers everything, so the pass books "skipped" without summarizing.
	// The activity pair must still close — the defer owns every exit.
	s, rec := newCompactTestSession(0, compactTestMsgs(12, 40))
	s.compactContext()
	rec.drain()

	rec.mu.Lock()
	defer rec.mu.Unlock()
	acts := activitySeq(rec.seq)
	if len(acts) != 2 || !acts[0] || acts[1] {
		t.Fatalf("activity sequence = %v, want [true false]", acts)
	}
	if rec.providerAt >= 0 {
		t.Fatal("skipped pass reached the provider — the skip scenario did not run")
	}
	sawNotice := false
	for _, m := range rec.seq {
		if st, ok := m.(*control.Status); ok && strings.Contains(st.Text, "nothing to compact") {
			sawNotice = true
		}
	}
	if !sawNotice {
		t.Fatal("skipped-pass notice missing")
	}
}

func TestCompactContext_SmallContextEmitsNoActivity(t *testing.T) {
	// The ≤4-message early return happens before the activity send: no
	// gauge may be raised for a context that was never compacted.
	s, rec := newCompactTestSession(0, compactTestMsgs(2, 40))
	s.compactContext()
	rec.drain()

	rec.mu.Lock()
	defer rec.mu.Unlock()
	if acts := activitySeq(rec.seq); len(acts) != 0 {
		t.Fatalf("small-context return emitted activity %v, want none", acts)
	}
	if rec.providerAt >= 0 {
		t.Fatal("small-context return reached the provider")
	}
}
