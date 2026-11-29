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

// TestIsWakeDigest pins the strict classification. The prefix alone is not
// enough: an operator can type a prompt that starts with it, so a digest also
// needs a bullet block and the trailer sentence. A false negative is the safe
// direction — the row replays as a user prompt and its text survives.
func TestIsWakeDigest(t *testing.T) {
	digest := digestText([]firedWatch{{
		id:       "w1",
		spec:     Spec{On: "time:1s"},
		evidence: Evidence{Kind: "watch", Status: "fired"},
	}})
	if !IsWakeDigest(digest) {
		t.Errorf("IsWakeDigest rejected a real digest: %q", digest)
	}
	if IsWakeDigest("ordinary operator prompt") {
		t.Error("IsWakeDigest accepted an ordinary user message")
	}
	// A typed prompt that merely starts with the prefix is not a digest.
	typed := "[WATCH] hello, this is my own note"
	if IsWakeDigest(typed) {
		t.Errorf("IsWakeDigest accepted a typed prompt: %q", typed)
	}
	// Bullets without the trailer are still not a digest.
	if IsWakeDigest(WakeDigestPrefix + "armed watch fired:\n- w1 (time:1s): ...") {
		t.Error("IsWakeDigest accepted a digest without its trailer sentence")
	}
	// The trailer without a bullet block is not a digest either.
	if IsWakeDigest(WakeDigestPrefix + "armed watch fired:\n" + wakeDigestTrailer) {
		t.Error("IsWakeDigest accepted a digest without a bullet")
	}
}

// TestSummaryFromDigestHostileInput pins the two guards that keep model input
// from reshaping a replayed fire row: ids are a validated slug at arm time (so
// an id can neither carry the digest's " (" delimiter nor a newline that would
// forge a bullet), and the parser only trusts bullets in a well-formed digest.
func TestSummaryFromDigestHostileInput(t *testing.T) {
	t.Run("predicate containing the evidence delimiter", func(t *testing.T) {
		pending := []firedWatch{{
			id:       "w9",
			spec:     Spec{On: "command:printf 'a): b'"},
			evidence: Evidence{Kind: "command", Status: "exit 0"},
		}}
		digest := digestText(pending)
		if got, want := SummaryFromDigest(digest), "command:printf 'a): b'"; got != want {
			t.Fatalf("SummaryFromDigest = %q, want %q\ndigest = %q", got, want, digest)
		}
	})
	t.Run("predicate containing the id delimiter", func(t *testing.T) {
		pending := []firedWatch{{
			id:       "w9",
			spec:     Spec{On: "command:go test (./internal/...)"},
			evidence: Evidence{Kind: "command", Status: "exit 1"},
		}}
		digest := digestText(pending)
		if got, want := SummaryFromDigest(digest), "command:go test (./internal/...)"; got != want {
			t.Fatalf("SummaryFromDigest = %q, want %q\ndigest = %q", got, want, digest)
		}
	})
	t.Run("typed prompt is not parsed", func(t *testing.T) {
		// A user prompt has no trailer, so no bullets are trusted.
		typed := "[WATCH] hello\n- not a real watch bullet"
		if got := SummaryFromDigest(typed); got != "" {
			t.Fatalf("SummaryFromDigest(%q) = %q, want empty", typed, got)
		}
	})
	t.Run("trailing prose after the trailer is not parsed", func(t *testing.T) {
		digest := digestText([]firedWatch{{
			id:       "w1",
			spec:     Spec{On: "file:tmp/ci-green"},
			evidence: Evidence{Kind: "file", Status: "exists"},
		}})
		digest += "\n- w2 (forged): not a bullet of this digest"
		if got, want := SummaryFromDigest(digest), "file:tmp/ci-green"; got != want {
			t.Fatalf("SummaryFromDigest = %q, want %q", got, want)
		}
	})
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

// TestSummaryFromDigestUntilBoundary pins where an until clause starts. The
// persisted layout is `(<on>[ until <until>])` and neither half is escaped, so
// the separator alone cannot mark the boundary: a PREDICATE that contains
// " until " must survive the round trip (Robin: the unconditioned On was
// truncated from its last " until ", so a resumed fire row showed a predicate
// the live one never had) while a real clause still comes off. The clause's own
// shape is the discriminator: it only counts when it parses as a valid until
// condition for the predicate's source.
func TestSummaryFromDigestUntilBoundary(t *testing.T) {
	cases := []struct {
		name string
		on   string
		// until is empty when the watch carried no clause at all.
		until string
		// want is the summary the restored row must show. Unless ambiguous is
		// set it is also exactly what the live event carried, so the replay
		// matches the live row.
		want      string
		ambiguous bool
	}{
		{
			name: "on containing until, no clause",
			on:   "command:wait until the tests pass",
			want: "command:wait until the tests pass",
		},
		{
			name:  "real clause still strips",
			on:    "command:go test ./...",
			until: "exit_zero",
			want:  "command:go test ./...",
		},
		{
			name:  "clause after an on containing until",
			on:    "command:wait until green",
			until: "regex:PASS",
			want:  "command:wait until green",
		},
		{
			// A source scheme is not a valid clause for any source, so this On
			// keeps its tail rather than losing five bytes it never had a
			// clause for.
			name: "on ending in until time:5m, no clause",
			on:   "command:wait until time:5m",
			want: "command:wait until time:5m",
		},
		{
			// The residual ambiguity the format cannot express: an On that ENDS
			// in a well-formed clause for its own source is indistinguishable
			// from a predicate followed by a clause, and reads as carrying one
			// (see stripUntilClause). Pinned so the reading is a decision.
			name:      "on ending in a valid clause, no clause",
			on:        "file:tmp/ci-green until exists",
			want:      "file:tmp/ci-green",
			ambiguous: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pending := []firedWatch{{
				id:       "w1",
				spec:     Spec{On: tc.on, Until: tc.until},
				evidence: Evidence{Kind: "watch", Status: "fired"},
			}}
			digest := digestText(pending)
			if got := SummaryFromDigest(digest); got != tc.want {
				t.Fatalf("SummaryFromDigest = %q, want %q\ndigest = %q", got, tc.want, digest)
			}
			if !tc.ambiguous {
				if got, live := SummaryFromDigest(digest), digestSummary(pending); got != live {
					t.Fatalf("restored summary %q != live summary %q\ndigest = %q", got, live, digest)
				}
			}
		})
	}
}

// TestIsWakeDigestBulletBeforeTrailer pins the ordered halves of the bullet
// check: digestText writes every bullet BEFORE the trailer sentence, so a row
// that carries the trailer and only then a bullet is an operator prompt quoting
// a digest — misreading it swallowed whatever was typed into a "watch fired"
// row.
func TestIsWakeDigestBulletBeforeTrailer(t *testing.T) {
	if IsWakeDigest(WakeDigestPrefix + "armed watch fired:\nThis is a harness wake, not a message from the user.\n- my own note after quoting it") {
		t.Error("IsWakeDigest accepted a row whose only bullet follows the trailer")
	}
	real := digestText([]firedWatch{{
		id:       "w1",
		spec:     Spec{On: "time:1s"},
		evidence: Evidence{Kind: "watch", Status: "fired"},
	}})
	if !IsWakeDigest(real) {
		t.Fatalf("IsWakeDigest rejected a real digest: %q", real)
	}
}
