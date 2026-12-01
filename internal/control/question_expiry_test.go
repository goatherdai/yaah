package control

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/tools"
)

// question_expiry_test.go — yaah-i8a8: the asker closes Done on every exit
// path so the surface can dismiss the prompt, and a defaulted answer is
// marked as a default so the model cannot mistake it for a user decision.

type expirySurface struct {
	mu  sync.Mutex
	msg Msg
	ok  bool
}

func (s *expirySurface) Send(m Msg) (<-chan struct{}, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msg = m
	return nil, s.ok
}

func (s *expirySurface) last() Msg {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.msg
}

func waitDoneClosed(t *testing.T, done <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s: Done was never closed", label)
	}
}

func TestAskSurfaceClosesDoneOnAnswer(t *testing.T) {
	s := &expirySurface{ok: true}
	e := tools.QuestionEntry{Header: "h", Question: "q", Options: []tools.QuestionOption{{Label: "A"}}}
	type result struct {
		answer string
		ok     bool
	}
	got := make(chan result, 1)
	go func() {
		a, ok := askSurfaceWithin(context.Background(), s, e, 2*time.Second)
		got <- result{a, ok}
	}()

	deadline := time.Now().Add(2 * time.Second)
	for s.last() == nil {
		if time.Now().After(deadline) {
			t.Fatal("question never sent to the surface")
		}
		time.Sleep(time.Millisecond)
	}
	q := s.last().(*Question)
	q.AnswerCh <- "A"

	select {
	case r := <-got:
		if !r.ok || r.answer != "A" {
			t.Fatalf("askSurfaceWithin = (%q, %v), want (A, true)", r.answer, r.ok)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("askSurfaceWithin never returned")
	}
	waitDoneClosed(t, q.Done, "answered")
}

func TestAskSurfaceClosesDoneOnTimeout(t *testing.T) {
	s := &expirySurface{ok: true}
	e := tools.QuestionEntry{Header: "h", Question: "q", Options: []tools.QuestionOption{{Label: "A"}}}
	answer, ok := askSurfaceWithin(context.Background(), s, e, 10*time.Millisecond)
	if ok || answer != "" {
		t.Fatalf("timeout = (%q, %v), want (\"\", false)", answer, ok)
	}
	waitDoneClosed(t, s.last().(*Question).Done, "timeout")
}

func TestAskSurfaceClosesDoneWhenUndeliverable(t *testing.T) {
	s := &expirySurface{ok: false}
	e := tools.QuestionEntry{Header: "h", Question: "q"}
	answer, ok := askSurfaceWithin(context.Background(), s, e, time.Second)
	if ok || answer != "" {
		t.Fatalf("undeliverable = (%q, %v), want (\"\", false)", answer, ok)
	}
	waitDoneClosed(t, s.last().(*Question).Done, "undeliverable")
}

func TestApproveWithinClosesDoneOnTimeout(t *testing.T) {
	s := &expirySurface{ok: true}
	if ApproveWithin(context.Background(), s, 10*time.Millisecond, "call-1", "bash", "{}") {
		t.Fatal("a decision that never arrived must deny")
	}
	waitDoneClosed(t, s.last().(*Approval).Done, "approval timeout")
}

func TestApproveWithinClosesDoneWhenUndeliverable(t *testing.T) {
	s := &expirySurface{ok: false}
	if ApproveWithin(context.Background(), s, time.Second, "", "bash", "{}") {
		t.Fatal("an undeliverable approval must deny")
	}
	waitDoneClosed(t, s.last().(*Approval).Done, "approval undeliverable")
}

// TestFirstOptionAnswerMarksTheDefault pins the honest-fallback half of
// yaah-i8a8: the model must be able to tell a defaulted answer from a real
// user decision.
func TestFirstOptionAnswerMarksTheDefault(t *testing.T) {
	e := tools.QuestionEntry{Header: "policy", Options: []tools.QuestionOption{{Label: "A"}, {Label: "B"}}}
	got := FirstOptionAnswer(e)
	if !strings.Contains(got, "policy: A") {
		t.Fatalf("fallback lost the first option: %q", got)
	}
	if !strings.Contains(got, UnansweredNote) {
		t.Fatalf("fallback is not marked as a default: %q", got)
	}
	empty := FirstOptionAnswer(tools.QuestionEntry{Header: "policy"})
	if !strings.Contains(empty, "no user answer") {
		t.Fatalf("option-less fallback is not marked: %q", empty)
	}
}
