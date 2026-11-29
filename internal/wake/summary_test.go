package wake

import (
	"strings"
	"testing"
	"time"
)

// TestDigestSummaryJoinsConditions pins the condition-only summary: one fired
// watch reports its predicate verbatim, and a batch joins the fired predicates
// onto one line (no ids, no evidence).
func TestDigestSummaryJoinsConditions(t *testing.T) {
	one := []firedWatch{{id: "w1", spec: Spec{On: "file:tmp/ci-green"}}}
	if got, want := digestSummary(one), "file:tmp/ci-green"; got != want {
		t.Fatalf("single summary = %q, want %q", got, want)
	}

	batch := []firedWatch{
		{id: "w1", spec: Spec{On: "job:bg-1"}},
		{id: "w2", spec: Spec{On: "http:https://example.com/x", Until: "status:2xx"}},
	}
	if got, want := digestSummary(batch), "job:bg-1 · http:https://example.com/x"; got != want {
		t.Fatalf("batch summary = %q, want %q", got, want)
	}
}

// TestDigestTextUnchanged pins the model-facing digest byte-for-byte: the TUI
// fire row may not perturb what the model receives.
func TestDigestTextUnchanged(t *testing.T) {
	pending := []firedWatch{{
		id:       "w1",
		spec:     Spec{On: "file:tmp/ci-green"},
		evidence: Evidence{Kind: "file", Status: "exists"},
	}}
	want := "[WATCH] armed watch fired:\n" +
		"- w1 (file:tmp/ci-green): file exists\n" +
		"This is a harness wake, not a message from the user. Continue the task from where you left off; do not repeat polling that this wake replaces."
	if got := digestText(pending); got != want {
		t.Fatalf("digest text changed:\n got = %q\nwant = %q", got, want)
	}
}

// TestSummaryFromDigestRoundTrips proves the replay reconstruction inverts
// digestText: a persisted digest yields exactly the summary the live event
// carried, so a resumed fire row matches the live one. The replay path has
// only the digest text (the typed summary is not persisted).
func TestSummaryFromDigestRoundTrips(t *testing.T) {
	cases := []struct {
		name    string
		pending []firedWatch
	}{
		{"single", []firedWatch{
			{id: "w1", spec: Spec{On: "file:tmp/ci-green"}},
		}},
		{"with-until", []firedWatch{
			{id: "w2", spec: Spec{On: "command:go test ./...", Until: "exit_zero"}},
		}},
		{"batch", []firedWatch{
			{id: "w1", spec: Spec{On: "job:bg-1"}},
			{id: "w2", spec: Spec{On: "http:https://example.com/x", Until: "status:2xx"}},
		}},
		{"missed", []firedWatch{
			{id: "w3", spec: Spec{On: "time:30s"}, missed: true},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for i := range tc.pending {
				tc.pending[i].evidence = Evidence{Kind: "watch", Status: "fired"}
			}
			digest := digestText(tc.pending)
			if got, want := SummaryFromDigest(digest), digestSummary(tc.pending); got != want {
				t.Fatalf("SummaryFromDigest = %q, want %q\ndigest = %q", got, want, digest)
			}
		})
	}
}

func TestIsWakeDigest(t *testing.T) {
	if !IsWakeDigest("[WATCH] armed watch fired:\n- w1 (time:1s): ...") {
		t.Error("IsWakeDigest rejected a wake digest")
	}
	if IsWakeDigest("ordinary operator prompt") {
		t.Error("IsWakeDigest accepted an ordinary user message")
	}
}

// TestManagerDeliversTypedSummary proves the wake manager hands the UI the
// typed condition summary alongside the model-facing digest, so the TUI never
// has to parse the summary back out of the text on the live path.
func TestManagerDeliversTypedSummary(t *testing.T) {
	type delivery struct{ text, summary string }
	got := make(chan delivery, 1)
	m := NewManager(Options{
		Deps:         Deps{Now: time.Now},
		DigestWindow: 20 * time.Millisecond,
		OnWake:       func(text, summary string) { got <- delivery{text, summary} },
	})
	defer m.Close()

	if _, err := m.Arm(ArmRequest{On: "time:20ms", ExpiresIn: time.Second}); err != nil {
		t.Fatalf("Arm: %v", err)
	}
	select {
	case d := <-got:
		if d.summary != "time:20ms" {
			t.Fatalf("typed summary = %q, want %q", d.summary, "time:20ms")
		}
		if !strings.HasPrefix(d.text, WakeDigestPrefix) || !strings.Contains(d.text, "time:20ms") {
			t.Fatalf("text is not the model-facing digest: %q", d.text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no wake was delivered")
	}
}
