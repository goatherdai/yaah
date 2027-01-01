package yaah

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// TestRestoreMessage_carriesReasoningSignature pins that resume does not drop
// the thinking signature. A thinking block is only re-emitted when both its
// content and its signature are present, so losing the signature here makes
// replay silently stop working after `yaah resume` even though the column
// was loaded from the DB.
func TestRestoreMessage_carriesReasoningSignature(t *testing.T) {
	got := engine.RestoreMessage(memory.Message{
		Role:               "assistant",
		Content:            "answer",
		ReasoningContent:   "because",
		ReasoningSignature: "sig-1",
		ToolName:           "bash",
		ToolCallID:         "call-1",
	})

	if got.ReasoningContent != "because" {
		t.Errorf("ReasoningContent = %q", got.ReasoningContent)
	}
	if got.ReasoningSignature != "sig-1" {
		t.Errorf("ReasoningSignature = %q, want %q", got.ReasoningSignature, "sig-1")
	}
	if got.Name != "bash" || got.ToolCallID != "call-1" {
		t.Errorf("tool identity lost: name=%q id=%q", got.Name, got.ToolCallID)
	}
}

// A persisted multimodal user row carries its real payloads in the parts
// column; Content holds only the [image: …] placeholders. Restore must
// decode the parts or a resumed session would replay the placeholders to
// the provider instead of the media (review round 1).
func TestRestoreMessage_decodesParts(t *testing.T) {
	got := engine.RestoreMessage(memory.Message{
		Role:    "user",
		Content: "look [image: image/png]",
		Parts:   `[{"type":"text","text":"look"},{"type":"image","mimeType":"image/png","data":"aGk="}]`,
	})
	if len(got.Parts) != 2 {
		t.Fatalf("Parts = %+v, want 2 members", got.Parts)
	}
	if got.Parts[1].Type != "image" || got.Parts[1].Data != "aGk=" || got.Parts[1].MimeType != "image/png" {
		t.Errorf("image part = %+v", got.Parts[1])
	}

	// A row with empty parts (text-only, or pre-column) restores without
	// them, and undecodable parts degrade to the text-only row rather
	// than failing the resume.
	plain := engine.RestoreMessage(memory.Message{Role: "user", Content: "text only"})
	if len(plain.Parts) != 0 {
		t.Errorf("plain row Parts = %+v, want none", plain.Parts)
	}
	broken := engine.RestoreMessage(memory.Message{Role: "user", Content: "text", Parts: "[not json"})
	if len(broken.Parts) != 0 {
		t.Errorf("undecodable parts leaked: %+v", broken.Parts)
	}
}

// A tool-call-only assistant row is stored with a synthetic "[tool:name]
// {args}" content. Restore must hand the model the original shape — empty
// content plus structured tool calls — or a resumed session teaches the model
// to emit tool calls as text, which leaves ACP with no tool call to render.
func TestRestoreMessage_dropsSyntheticToolCarrier(t *testing.T) {
	got := engine.RestoreMessage(memory.Message{
		Role:      "assistant",
		Content:   `[tool:bash] {"command":"git status"}`,
		ToolCalls: `[{"id":"call-1","type":"function","function":{"name":"bash","arguments":"{\"command\":\"git status\"}"}}]`,
	})

	if got.Content != "" {
		t.Errorf("synthetic carrier leaked into restored content: %q", got.Content)
	}
	if len(got.ToolCalls) != 1 || got.ToolCalls[0].ID != "call-1" {
		t.Fatalf("tool calls lost while dropping the carrier: %+v", got.ToolCalls)
	}
	if name := got.ToolCalls[0].Function.Name; name != "bash" {
		t.Errorf("tool name = %q, want bash", name)
	}
}

// Assistant text that merely starts with "[tool:" is a real reply. It has no
// tool calls, so restore must keep it verbatim.
func TestRestoreMessage_keepsRealToolPrefixedText(t *testing.T) {
	const text = "[tool:question] asked"
	got := engine.RestoreMessage(memory.Message{Role: "assistant", Content: text})
	if got.Content != text {
		t.Errorf("content = %q, want %q", got.Content, text)
	}
}

// A genuine reply can begin with "[tool:" and still carry a tool call. The
// prefix alone cannot identify the persistence placeholder, so restore must
// compare against the exact rendered carrier and keep this text.
func TestRestoreMessage_keepsRealTextAlongsideToolCalls(t *testing.T) {
	const text = `[tool:bash] I will check the state, then decide.`
	got := engine.RestoreMessage(memory.Message{
		Role:      "assistant",
		Content:   text,
		ToolCalls: `[{"id":"call-1","type":"function","function":{"name":"bash","arguments":"{\"command\":\"git status\"}"}}]`,
	})

	if got.Content != text {
		t.Errorf("genuine text dropped: content = %q, want %q", got.Content, text)
	}
	if len(got.ToolCalls) != 1 {
		t.Fatalf("tool calls lost: %+v", got.ToolCalls)
	}
}

// newResumeFixture persists a session with one message, so restore's
// "no messages" guard does not fire.
func newResumeFixture(t *testing.T, id string) *memory.DB {
	t.Helper()
	db, err := memory.Open(filepath.Join(t.TempDir(), "resume.db"))
	if err != nil {
		t.Fatalf("memory.Open() error: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Now().Unix()
	if err := db.CreateSession(memory.Session{ID: id, StartedAt: now}); err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	if err := db.AddMessage(memory.Message{
		ID: "msg-1", SessionID: id, Idx: 0, Role: "user", Content: "plan this work", Timestamp: now,
	}); err != nil {
		t.Fatalf("AddMessage() error: %v", err)
	}
	return db
}

// A resumed session keeps its transcript and system-prompt restore semantics;
// the legacy mode column is no longer read here (the persona restore path in
// engine.ResolveSessionPersonaFor/engine.StoredPersonaName owns the migration — see
// TestStoredPersonaName_MigratesLegacyPlanMode in mode_test.go).
func TestRestoreSession_RecoversTranscript(t *testing.T) {
	const id = "sess-plan"
	db := newResumeFixture(t, id)

	got, err := restoreSession(db, id, "BASE PROMPT")
	if err != nil {
		t.Fatalf("restoreSession() error: %v", err)
	}
	if got.SessionID != id {
		t.Fatalf("restored SessionID = %q; want %q", got.SessionID, id)
	}
	if len(got.Messages) != 1 {
		t.Fatalf("restored %d message(s); want 1", len(got.Messages))
	}
}

// A fresh session (no id) restores the caller's prompt untouched.
func TestRestoreSession_FreshSessionKeepsCallerPrompt(t *testing.T) {
	got, err := restoreSession(nil, "", "BASE PROMPT")
	if err != nil {
		t.Fatalf("restoreSession() error: %v", err)
	}
	if got.SystemPrompt != "BASE PROMPT" {
		t.Fatalf("SystemPrompt = %q; want the caller's prompt", got.SystemPrompt)
	}
	if got.PreviousSummary != "" {
		t.Fatalf("PreviousSummary = %q; a fresh session has no anchored summary", got.PreviousSummary)
	}
}

// newSummaryResumeFixture persists a session row (with its anchored-summary
// column) and the given transcript rows — the shapes resume must tell apart.
func newSummaryResumeFixture(t *testing.T, id, systemPrompt, summary string, transcript []memory.Message) *memory.DB {
	t.Helper()
	db, err := memory.Open(filepath.Join(t.TempDir(), "resume.db"))
	if err != nil {
		t.Fatalf("memory.Open() error: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Now().Unix()
	if err := db.CreateSession(memory.Session{ID: id, StartedAt: now, SystemPrompt: systemPrompt}); err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	for i := range transcript {
		transcript[i].SessionID = id
		transcript[i].Idx = i
		transcript[i].ID = fmt.Sprintf("%s-%d", id, i)
		if transcript[i].Timestamp == 0 {
			transcript[i].Timestamp = now
		}
		if err := db.AddMessage(transcript[i]); err != nil {
			t.Fatalf("AddMessage(%d) error: %v", i, err)
		}
	}
	if summary != "" {
		if err := db.UpdateSessionSummary(id, summary); err != nil {
			t.Fatalf("UpdateSessionSummary() error: %v", err)
		}
	}
	return db
}

// countSummaryCopies counts the resumed messages whose content carries the
// summary — the duplication guard for every shape below.
func countSummaryCopies(msgs []types.Message, summary string) int {
	n := 0
	for _, m := range msgs {
		if strings.Contains(m.Content, summary) {
			n++
		}
	}
	return n
}

// TestRestoreSession_HydratesPreviousSummary pins the core of yaah-an55: the
// persisted anchored summary feeds the next compaction's prompt, the live
// transcript keeps exactly one copy (the rebased notice), and the head of
// the conversation stays the identity prompt — a summary at the head is
// what the next compaction "preserves" as its system message.
func TestRestoreSession_HydratesPreviousSummary(t *testing.T) {
	const (
		summary = "## Goal\n- land the resume hydration\n\n## Progress\n- wired the builder option"
		prompt  = "SYSTEM PROMPT"
	)
	db := newSummaryResumeFixture(t, "sess-hydrate", prompt, summary, []memory.Message{
		{Role: "system", Content: prompt},
		{Role: "system", Content: agentctx.ContinuationNotice(summary)},
		{Role: "user", Content: "carry on"},
	})

	restored, err := restoreSession(db, "sess-hydrate", "base")
	if err != nil {
		t.Fatalf("restoreSession() error: %v", err)
	}
	if restored.PreviousSummary != summary {
		t.Fatalf("PreviousSummary = %q, want the persisted anchored summary", restored.PreviousSummary)
	}
	if len(restored.Messages) == 0 || restored.Messages[0].Role != "system" || restored.Messages[0].Content != prompt {
		t.Fatalf("head = %+v, want the identity prompt", restored.Messages[0])
	}
	if got := countSummaryCopies(restored.Messages, summary); got != 1 {
		t.Fatalf("the summary appears %d time(s) in the resumed transcript, want 1", got)
	}
}

// TestRestoreSession_InjectsFallbackMarkerNotice pins the trim-marker shape:
// the rollover row carries a marker rather than an anchored summary, trim
// rebased persistence without installing a notice, so resume must install
// one — after the system prompt — while keeping the marker out of the
// compaction prompt's anchored-summary slot.
func TestRestoreSession_InjectsFallbackMarkerNotice(t *testing.T) {
	const prompt = "SYSTEM PROMPT"
	marker := agentctx.FallbackMarker("summary rejected: no substantive content (every section is a placeholder)")
	db := newSummaryResumeFixture(t, "sess-marker", prompt, marker, []memory.Message{
		{Role: "system", Content: prompt},
		{Role: "user", Content: "carry on"},
	})

	restored, err := restoreSession(db, "sess-marker", "base")
	if err != nil {
		t.Fatalf("restoreSession() error: %v", err)
	}
	if restored.PreviousSummary != "" {
		t.Fatalf("PreviousSummary = %q; a fallback marker is not an anchored summary to update", restored.PreviousSummary)
	}
	if len(restored.Messages) < 2 || restored.Messages[0].Content != prompt {
		t.Fatalf("head = %+v, want the identity prompt", restored.Messages[0])
	}
	if got := restored.Messages[1]; got.Role != "system" || !strings.Contains(got.Content, marker) {
		t.Fatalf("second message = %+v, want the continuation notice carrying the marker", got)
	}
	if n := countSummaryCopies(restored.Messages, marker); n != 1 {
		t.Fatalf("the marker appears %d time(s) in the resumed transcript, want 1", n)
	}
}

// TestRestoreSession_PreRebaseSessionGetsNotice pins the legacy shape: a
// session compacted before persistence rebased to the notice baseline has
// the summary row but no carrying message — resume must still surface it,
// once, after the system prompt.
func TestRestoreSession_PreRebaseSessionGetsNotice(t *testing.T) {
	const (
		summary = "## Goal\n- survived a pre-rebase compaction"
		prompt  = "SYSTEM PROMPT"
	)
	db := newSummaryResumeFixture(t, "sess-legacy", prompt, summary, []memory.Message{
		{Role: "system", Content: prompt},
		{Role: "user", Content: "carry on"},
	})

	restored, err := restoreSession(db, "sess-legacy", "base")
	if err != nil {
		t.Fatalf("restoreSession() error: %v", err)
	}
	if restored.PreviousSummary != summary {
		t.Fatalf("PreviousSummary = %q, want the persisted summary", restored.PreviousSummary)
	}
	if got := restored.Messages[1]; got.Role != "system" || !strings.Contains(got.Content, summary) {
		t.Fatalf("second message = %+v, want the continuation notice", got)
	}
	if n := countSummaryCopies(restored.Messages, summary); n != 1 {
		t.Fatalf("the summary appears %d time(s) in the resumed transcript, want 1", n)
	}
}

func TestRestoreSession_CarriesPersistedUsage(t *testing.T) {
	db := newResumeFixture(t, "resume-me")
	if err := db.UpdateSessionUsage("resume-me", 700, 300, 120, 40, 50, 20, 700, 50, 20); err != nil {
		t.Fatalf("update session usage: %v", err)
	}

	restored, err := restoreSession(db, "resume-me", "base")
	if err != nil {
		t.Fatalf("restoreSession: %v", err)
	}

	want := restoredUsage{TokensIn: 700, TokensOut: 300, TokensCached: 120, TokensReasoning: 40, SubTokensIn: 50, SubTokensOut: 20, TokensInInclusive: 700, SubTokensInInclusive: 50, SubTokensCached: 20}
	if restored.Usage != want {
		t.Errorf("Usage = %+v, want %+v", restored.Usage, want)
	}
}

func TestRestoreSession_FreshSessionHasNoUsage(t *testing.T) {
	restored, err := restoreSession(nil, "", "base")
	if err != nil {
		t.Fatalf("restoreSession: %v", err)
	}
	if restored.Usage != (restoredUsage{}) {
		t.Errorf("Usage = %+v, want zero", restored.Usage)
	}
}

func TestSeedRestoredUsage_RestoresCountersAndFlushBaselines(t *testing.T) {
	s := &agentSession{}
	u := restoredUsage{TokensIn: 700, TokensOut: 300, TokensCached: 120, TokensReasoning: 40, SubTokensIn: 50, SubTokensOut: 20, TokensInInclusive: 700, SubTokensInInclusive: 50, SubTokensCached: 20}

	s.seedRestoredUsage(u)

	if s.totalUsage.PromptTokens != 700 || s.totalUsage.CompletionTokens != 300 ||
		s.totalUsage.CachedPromptTokens != 120 || s.totalUsage.TotalTokens != 1000 {
		t.Errorf("totalUsage = %+v, want prompt 700 completion 300 cached 120 total 1000", s.totalUsage)
	}
	if got := s.totalUsage.ReasoningTokens(); got != 40 {
		t.Errorf("totalUsage reasoning = %d, want 40", got)
	}
	if s.subUsage.PromptTokens != 50 || s.subUsage.CompletionTokens != 20 || s.subUsage.TotalTokens != 70 ||
		s.subUsage.CachedPromptTokens != 20 {
		t.Errorf("subUsage = %+v, want prompt 50 completion 20 total 70 cached 20", s.subUsage)
	}
	if s.flushIn != 700 || s.flushOut != 300 || s.flushCached != 120 || s.flushReasoning != 40 ||
		s.flushSubIn != 50 || s.flushSubOut != 20 || s.flushInInclusive != 700 ||
		s.flushSubInInclusive != 50 || s.flushSubCached != 20 {
		t.Errorf("flush baselines did not restore persisted usage: %+v", s)
	}
}

func TestSeedRestoredUsage_LegacyZeroCacheRecoversInclusive(t *testing.T) {
	s := &agentSession{}
	s.seedRestoredUsage(restoredUsage{TokensIn: 700, TokensOut: 300, TokensCached: 0, TokensInInclusive: types.UnknownPromptTokensInclusive, SubTokensIn: 50, SubTokensOut: 20, SubTokensCached: 0, SubTokensInInclusive: types.UnknownPromptTokensInclusive})

	if s.totalUsage.CacheInclusivePromptTokens != 700 {
		t.Errorf("totalUsage inclusive = %d, want 700 (no cache reads: prompt tokens are the whole total)",
			s.totalUsage.CacheInclusivePromptTokens)
	}
	if s.subUsage.CacheInclusivePromptTokens != 50 {
		t.Errorf("subUsage inclusive = %d, want 50", s.subUsage.CacheInclusivePromptTokens)
	}
	if s.flushInInclusive != 700 || s.flushSubInInclusive != 50 {
		t.Errorf("flush inclusive baselines = %d/%d, want 700/50", s.flushInInclusive, s.flushSubInInclusive)
	}
	if got := s.totalUsage.InclusivePromptTokens(); got != 700 {
		t.Errorf("totalUsage.InclusivePromptTokens() = %d, want 700", got)
	}
}

func TestSeedRestoredUsage_LegacyCachedStaysUnknown(t *testing.T) {
	s := &agentSession{}
	s.seedRestoredUsage(restoredUsage{TokensIn: 110, TokensOut: 30, TokensCached: 90, TokensInInclusive: types.UnknownPromptTokensInclusive, SubTokensIn: 50, SubTokensOut: 20, SubTokensCached: 20, SubTokensInInclusive: types.UnknownPromptTokensInclusive})

	if s.totalUsage.CacheInclusivePromptTokens != types.UnknownPromptTokensInclusive {
		t.Errorf("totalUsage inclusive = %d, want %d (cached legacy shape is not guessed)",
			s.totalUsage.CacheInclusivePromptTokens, types.UnknownPromptTokensInclusive)
	}
	if s.subUsage.CacheInclusivePromptTokens != types.UnknownPromptTokensInclusive {
		t.Errorf("subUsage inclusive = %d, want %d",
			s.subUsage.CacheInclusivePromptTokens, types.UnknownPromptTokensInclusive)
	}
	if s.flushInInclusive != types.UnknownPromptTokensInclusive || s.flushSubInInclusive != types.UnknownPromptTokensInclusive {
		t.Errorf("flush inclusive baselines = %d/%d, want %d",
			s.flushInInclusive, s.flushSubInInclusive, types.UnknownPromptTokensInclusive)
	}
}

func TestFlushUsageValues_AfterResumeDoesNotShrinkRow(t *testing.T) {
	db := newResumeFixture(t, "resume-me")
	if err := db.UpdateSessionUsage("resume-me", 700, 300, 120, 40, 50, 20, 700, 50, 20); err != nil {
		t.Fatalf("update session usage: %v", err)
	}
	session, err := db.GetSession("resume-me")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}

	s := &agentSession{db: db, sessionID: "resume-me"}
	s.seedRestoredUsage(restoredUsage{
		TokensIn: session.TokensIn, TokensOut: session.TokensOut,
		TokensCached: session.TokensCached, TokensReasoning: session.TokensReasoning,
		SubTokensIn: session.SubTokensIn, SubTokensOut: session.SubTokensOut,
		TokensInInclusive: session.TokensInInclusive, SubTokensInInclusive: session.SubTokensInInclusive,
		SubTokensCached: session.SubTokensCached,
	})

	// A flush below the restored totals must not shrink the persisted row:
	// without seeded flush baselines the guard would let this through and
	// overwrite the larger already-flushed totals.
	s.flushUsageValues(600, 250, 100, 30, 40, 10, 600, 40, 10)
	after, err := db.GetSession("resume-me")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if after.TokensIn != 700 || after.TokensOut != 300 || after.TokensCached != 120 ||
		after.TokensReasoning != 40 || after.SubTokensIn != 50 || after.SubTokensOut != 20 {
		t.Errorf("row shrank after resume: got in %d out %d cached %d reasoning %d sub %d/%d, want 700/300/120/40/50/20",
			after.TokensIn, after.TokensOut, after.TokensCached, after.TokensReasoning, after.SubTokensIn, after.SubTokensOut)
	}

	// A real increase continues from the restored totals.
	s.flushUsageValues(750, 320, 130, 45, 60, 25, 750, 60, 30)
	after, err = db.GetSession("resume-me")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if after.TokensIn != 750 || after.TokensOut != 320 || after.TokensCached != 130 ||
		after.TokensReasoning != 45 || after.SubTokensIn != 60 || after.SubTokensOut != 25 {
		t.Errorf("row after increase = in %d out %d cached %d reasoning %d sub %d/%d, want 750/320/130/45/60/25",
			after.TokensIn, after.TokensOut, after.TokensCached, after.TokensReasoning, after.SubTokensIn, after.SubTokensOut)
	}
}

// TestSetCtrlCh_PublishesRestoredUsage pins the startup publish: a resumed
// session seeds its usage but, without a run having completed, nothing
// emits a UsageInfo — so the info pane showed zero usage until the first
// run. SetCtrlCh publishes the current split as soon as a control channel
// attaches.
func TestSetCtrlCh_PublishesRestoredUsage(t *testing.T) {
	db := newResumeFixture(t, "resume-me")
	if err := db.UpdateSessionUsage("resume-me", 700, 300, 120, 40, 50, 20, 700, 50, 20); err != nil {
		t.Fatalf("update session usage: %v", err)
	}

	s := &agentSession{db: db, sessionID: "resume-me", toolReg: tools.NewRegistry()}
	s.seedRestoredUsage(restoredUsage{TokensIn: 700, TokensOut: 300, TokensCached: 120, TokensReasoning: 40, SubTokensIn: 50, SubTokensOut: 20, TokensInInclusive: 700, SubTokensInInclusive: 50, SubTokensCached: 20})

	ch := make(chan control.Msg, 8)
	s.SetCtrlCh(ch)

	select {
	case m := <-ch:
		got, ok := m.(*control.UsageInfo)
		if !ok {
			t.Fatalf("first control message = %T, want *control.UsageInfo", m)
		}
		// Orchestrator split is total minus sub-agent spend.
		if got.Agent.PromptTokens != 650 || got.Agent.PromptTokensInclusive != 650 ||
			got.Agent.CompletionTokens != 280 ||
			got.Agent.CachedTokens != 100 || got.Agent.TotalTokens != 930 {
			t.Errorf("agent usage = %+v, want prompt 650 inclusive 650 completion 280 cached 100 total 930", got.Agent)
		}
		if got.Sub.PromptTokens != 50 || got.Sub.PromptTokensInclusive != 50 ||
			got.Sub.CompletionTokens != 20 || got.Sub.TotalTokens != 70 || got.Sub.CachedTokens != 20 {
			t.Errorf("sub usage = %+v, want prompt 50 inclusive 50 completion 20 total 70 cached 20", got.Sub)
		}
	default:
		t.Fatal("SetCtrlCh did not publish usage to the control channel")
	}
}

// TestStoredSessionModel pins the resume-side model-pick restore (parity
// W4): the "provider/model" wire form reapplies only when it names a
// provider this config still defines; a legacy bare model name, an empty
// column, and a vanished provider all fall back to the routing chain with
// a warning instead of crossing to a wrong endpoint.
func TestStoredSessionModel(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{"zai": {}}}

	t.Run("wire form reapplies", func(t *testing.T) {
		db := newResumeFixture(t, "sess-m1")
		if err := db.SetSessionModel("sess-m1", "zai", "GLM-5.3"); err != nil {
			t.Fatalf("SetSessionModel: %v", err)
		}
		provider, model, ok := storedSessionModel(db, "sess-m1", cfg)
		if !ok || provider != "zai" || model != "GLM-5.3" {
			t.Fatalf("got %q/%q ok=%v; want zai/GLM-5.3 ok=true", provider, model, ok)
		}
	})

	t.Run("legacy bare model name is ignored", func(t *testing.T) {
		db := newResumeFixtureFor(t, "sess-m2", "GLM-5.3")
		// Pre-W4 rows carry the bare model name from the CreateSession
		// before W4 switched the column to the wire form.
		if _, _, ok := storedSessionModel(db, "sess-m2", cfg); ok {
			t.Fatal("a bare model name must not reapplies as a pick")
		}
	})

	t.Run("empty column is no pick", func(t *testing.T) {
		db := newResumeFixture(t, "sess-m3")
		if _, _, ok := storedSessionModel(db, "sess-m3", cfg); ok {
			t.Fatal("an empty stored model reads as no pick")
		}
	})

	t.Run("vanished provider falls back", func(t *testing.T) {
		db := newResumeFixture(t, "sess-m4")
		if err := db.SetSessionModel("sess-m4", "gone", "m"); err != nil {
			t.Fatalf("SetSessionModel: %v", err)
		}
		if _, _, ok := storedSessionModel(db, "sess-m4", cfg); ok {
			t.Fatal("a provider the config no longer defines must not reapplies")
		}
	})

	t.Run("no store or no session is no pick", func(t *testing.T) {
		if _, _, ok := storedSessionModel(nil, "sess-x", cfg); ok {
			t.Fatal("nil store must be no pick")
		}
		db := newResumeFixture(t, "sess-have")
		if _, _, ok := storedSessionModel(db, "sess-absent", cfg); ok {
			t.Fatal("an unknown session id must be no pick")
		}
	})
}

// TestWireModelValue pins the column's wire-rendering rule: unset model is
// "", an unset provider keeps the bare model name (pre-W4 shape), both set
// split.
func TestWireModelValue(t *testing.T) {
	for _, tc := range []struct{ provider, model, want string }{
		{"zai", "GLM-5.3", "zai/GLM-5.3"},
		{"", "GLM-5.3", "GLM-5.3"},
		{"zai", "", ""},
		{"", "", ""},
	} {
		if got := wireModelValue(tc.provider, tc.model); got != tc.want {
			t.Errorf("wireModelValue(%q, %q) = %q, want %q", tc.provider, tc.model, got, tc.want)
		}
	}
}

// newResumeFixtureFor is newResumeFixture with a Session.Model value, so a
// test can seed the legacy bare-name shape the pre-W4 CreateSession wrote.
func newResumeFixtureFor(t *testing.T, id, model string) *memory.DB {
	t.Helper()
	db, err := memory.Open(filepath.Join(t.TempDir(), "resume.db"))
	if err != nil {
		t.Fatalf("memory.Open() error: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Now().Unix()
	if err := db.CreateSession(memory.Session{ID: id, StartedAt: now, Model: model}); err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	if err := db.AddMessage(memory.Message{
		ID: "msg-1", SessionID: id, Idx: 0, Role: "user", Content: "plan this work", Timestamp: now,
	}); err != nil {
		t.Fatalf("AddMessage() error: %v", err)
	}
	return db
}

// TestSetModelPersistsPick pins the switch-side half of parity W4: a
// mid-session model switch writes the row the resume restores, so a
// crash or a kill after the switch still comes back routed where the
// session was switched to.
func TestSetModelPersistsPick(t *testing.T) {
	const id = "sess-persist"
	db := newResumeFixture(t, id)

	// A USABLE provider: the refused-unusable case is
	// TestSetModel_UnusableProviderKeepsEverything.
	cfg := &config.Config{Providers: map[string]config.Provider{"zai": {BaseURL: "http://zai.test", APIKey: "k-zai"}}}
	s := &agentSession{cfg: cfg, db: db, sessionID: id}

	s.SetModel("zai", "GLM-5.3", 0)

	got, err := db.SessionModel(id)
	if err != nil || got != "zai/GLM-5.3" {
		t.Fatalf("stored pick = %q, %v; want zai/GLM-5.3", got, err)
	}
	provider, model := s.Model()
	if provider != "zai" || model != "GLM-5.3" {
		t.Fatalf("in-memory pick = %q/%q; want zai/GLM-5.3", provider, model)
	}
}

// TestSetPersonaReplacesPersistedPick pins the review blocker on PR #851:
// a persona switch supersedes the in-process pick (applyPersonaRouting)
// AND the persisted one — a resume re-derives persona routing AND applies
// the stored pick, so a stale pre-switch pick in the row would silently
// override the fresh route.
func TestSetPersonaReplacesPersistedPick(t *testing.T) {
	const id = "sess-route"
	db := newResumeFixture(t, id)

	// Two usable providers, so both the pick and the persona route are
	// constructible at SetModel/SetPersona time.
	cfg := &config.Config{Providers: map[string]config.Provider{
		"zai":   {BaseURL: "http://zai.test", APIKey: "k-zai"},
		"zanth": {BaseURL: "http://zanth.test", APIKey: "k-zanth"},
	}}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "routed.md"),
		[]byte("---\nname: Routed\ndescription: routes itself\ntools: []\nprovider: zanth\nmodel: claude-x\n---\nROUTED BODY\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := subagent.NewRoleRegistry()
	if err := reg.LoadDir(dir); err != nil {
		t.Fatal(err)
	}
	subagent.SetDefaultRoleRegistry(reg)
	t.Cleanup(func() { subagent.SetDefaultRoleRegistry(nil) })

	s := &agentSession{cfg: cfg, db: db, sessionID: id}
	s.SetModel("zai", "GLM-5.3", 0)
	if got, _ := db.SessionModel(id); got != "zai/GLM-5.3" {
		t.Fatalf("precondition: stored pick = %q", got)
	}

	if err := s.SetPersona("routed"); err != nil {
		t.Fatalf("SetPersona(routed): %v", err)
	}

	// The row must now carry the ROUTE (what the session last ran with),
	// not the pre-switch pick.
	if got, _ := db.SessionModel(id); got != "zanth/claude-x" {
		t.Fatalf("stored pick after persona switch = %q; want zanth/claude-x (the stale zai pick must not survive the switch)", got)
	}
	if provider, model := s.Model(); provider != "zanth" || model != "claude-x" {
		t.Fatalf("in-process routing = %q/%q; want zanth/claude-x", provider, model)
	}
}

// TestApplyStoredModelPick pins the resume pick's provider posture (review
// finding 2): an unusable pick provider — defined in config but missing
// key/URL, or dropped — keeps the persona route's names AND instance, the
// same warn-and-keep engine.PersonaRouteFor applies, instead of leaving a nil
// main provider under switched names.
func TestApplyStoredModelPick(t *testing.T) {
	zai := config.Provider{BaseURL: "http://zai.test", APIKey: "k-zai"}
	keyless := config.Provider{} // no key, no URL: engine.MakeProvider must refuse it
	cfgWith := func(extra map[string]config.Provider) *config.Config {
		providers := map[string]config.Provider{"zai": zai}
		for k, v := range extra {
			providers[k] = v
		}
		return &config.Config{Providers: providers}
	}
	pickFixture := func(t *testing.T, id, stored string) *memory.DB {
		return newResumeFixtureFor(t, id, stored)
	}

	t.Run("same provider pins the model on the route's instance", func(t *testing.T) {
		cfg := cfgWith(nil)
		routeProv, _ := engine.MakeProvider("zai", zai)
		lc := &sessionConfig{cfg: cfg, provider: routeProv, providerName: "zai", modelName: "GLM-5"}
		db := pickFixture(t, "sess-p1", "zai/other")
		applyStoredModelPick(lc, engine.PersonaRoute{ProviderName: "zai", ModelName: "GLM-5"}, db, "sess-p1")
		if lc.modelName != "other" {
			t.Errorf("model = %q, want the pick", lc.modelName)
		}
		if lc.providerName != "zai" {
			t.Errorf("provider name moved: %q", lc.providerName)
		}
		if lc.provider != routeProv {
			t.Error("the route's provider instance must stay")
		}
	})

	t.Run("usable provider swap takes the instance", func(t *testing.T) {
		zanth := config.Provider{BaseURL: "http://zanth.test", APIKey: "k-zanth"}
		cfg := cfgWith(map[string]config.Provider{"zanth": zanth})
		routeProv, _ := engine.MakeProvider("zai", zai)
		lc := &sessionConfig{cfg: cfg, provider: routeProv, providerName: "zai", modelName: "GLM-5"}
		db := pickFixture(t, "sess-p2", "zanth/claude-x")
		applyStoredModelPick(lc, engine.PersonaRoute{ProviderName: "zai", ModelName: "GLM-5"}, db, "sess-p2")
		if lc.providerName != "zanth" || lc.modelName != "claude-x" {
			t.Fatalf("names = %q/%q; want zanth/claude-x", lc.providerName, lc.modelName)
		}
		// Instance identity across two engine.MakeProvider calls is not assumed
		// and not guaranteed; the invariant is behavioral: the pick built
		// a LIVE instance and it is not the route's stale one.
		if lc.provider == nil || lc.provider == routeProv {
			t.Error("the pick's live provider instance must replace the route's")
		}
	})

	t.Run("unusable provider keeps the route", func(t *testing.T) {
		// A provider entry that cannot construct (no key, no OAuth) is the
		// review finding's delayed-panic shape: the route must survive.
		cfg := cfgWith(map[string]config.Provider{"keyless": keyless})
		routeProv, _ := engine.MakeProvider("zai", zai)
		lc := &sessionConfig{cfg: cfg, provider: routeProv, providerName: "zai", modelName: "GLM-5"}
		db := pickFixture(t, "sess-p3", "keyless/mystery")
		applyStoredModelPick(lc, engine.PersonaRoute{ProviderName: "zai", ModelName: "GLM-5"}, db, "sess-p3")
		if lc.providerName != "zai" || lc.modelName != "GLM-5" {
			t.Fatalf("names = %q/%q; the route must survive an unusable pick provider", lc.providerName, lc.modelName)
		}
		if lc.provider != routeProv {
			t.Error("the route's provider instance must survive — never a nil main provider under switched names")
		}
	})

	t.Run("dropped provider keeps the route", func(t *testing.T) {
		cfg := cfgWith(nil)
		routeProv, _ := engine.MakeProvider("zai", zai)
		lc := &sessionConfig{cfg: cfg, provider: routeProv, providerName: "zai", modelName: "GLM-5"}
		db := pickFixture(t, "sess-p4", "gone/m")
		applyStoredModelPick(lc, engine.PersonaRoute{ProviderName: "zai", ModelName: "GLM-5"}, db, "sess-p4")
		if lc.providerName != "zai" || lc.modelName != "GLM-5" {
			t.Fatalf("names = %q/%q; a dropped pick provider must keep the route", lc.providerName, lc.modelName)
		}
	})
}

// TestSetModel_UnusableProviderKeepsEverything pins the refuse-and-warn
// posture: a pick whose provider cannot construct (no key, no URL) leaves
// the in-memory names AND instance untouched and writes nothing — new
// names over the old endpoint would be the wrong-endpoint cross the
// resume reader refuses.
func TestSetModel_UnusableProviderKeepsEverything(t *testing.T) {
	const id = "sess-refuse"
	db := newResumeFixtureFor(t, id, "zai/kept") // a pre-existing pick in the row

	cfg := &config.Config{Providers: map[string]config.Provider{
		"zai":     {BaseURL: "http://zai.test", APIKey: "k-zai"},
		"keyless": config.Provider{},
	}}
	routeProv, _ := engine.MakeProvider("zai", cfg.Providers["zai"])
	s := &agentSession{cfg: cfg, db: db, sessionID: id, provider: routeProv, providerName: "zai", modelName: "GLM-5"}

	s.SetModel("keyless", "mystery", 0)

	if provider, model := s.Model(); provider != "zai" || model != "GLM-5" {
		t.Fatalf("names = %q/%q; the switch must be refused", provider, model)
	}
	if s.provider != routeProv {
		t.Error("the session's provider instance must stay")
	}
	if got, _ := db.SessionModel(id); got != "zai/kept" {
		t.Fatalf("stored pick = %q; a refused switch must not write", got)
	}
}
