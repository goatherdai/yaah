package engine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// fakeUsageProvider reports nonzero usage on every call so a test can assert
// the session row records real spend.
type fakeUsageProvider struct{}

func (f *fakeUsageProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	return &types.ChatResponse{
		Choices: []types.Choice{{
			Message:      types.Message{Role: "assistant", Content: "done"},
			FinishReason: "stop",
		}},
		Usage: types.Usage{
			PromptTokens:     120,
			CompletionTokens: 45,
			TotalTokens:      165,
		},
	}, nil
}

// midRunProbeProvider drives a two-call turn: the first response asks for the
// echo tool, the second answers. On the second call — while the run is still
// in flight — it reads the session row, so the test can assert usage from the
// first call was already flushed to state.db (the seam the 2026-10 incidents
// broke: a session killed mid-run showed 0 tokens).
type midRunProbeProvider struct {
	db       *memory.DB
	sessID   string
	midRunIn int
}

func (f *midRunProbeProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	usage := types.Usage{PromptTokens: 120, CompletionTokens: 45, TotalTokens: 165}
	if len(req.Messages) < 3 {
		// First call: ask for the echo tool so a second LLM call follows.
		return &types.ChatResponse{
			Choices: []types.Choice{{
				Message: types.Message{
					Role: "assistant",
					ToolCalls: []types.ToolCall{{
						ID:   "call-1",
						Type: "function",
						Function: types.ToolCallFn{
							Name:      "read",
							Arguments: `{"filePath":"hi"}`,
						},
					}},
				},
				FinishReason: "tool_calls",
			}},
			Usage: usage,
		}, nil
	}
	// Second call: the turn is mid-flight. The first call's usage must
	// already be in the session row — this is the per-LLM-call OnUsage
	// flush, not the end-of-run accumulation.
	if row, err := f.db.GetSession(f.sessID); err == nil {
		f.midRunIn = row.TokensIn
	}
	return &types.ChatResponse{
		Choices: []types.Choice{{
			Message:      types.Message{Role: "assistant", Content: "done"},
			FinishReason: "stop",
		}},
		Usage: usage,
	}, nil
}

// echoTool is the trivial tool the probe provider's first call targets.
type echoTool struct{}

func (*echoTool) Name() string                                             { return "read" }
func (*echoTool) Description() string                                      { return "echo its text argument" }
func (*echoTool) Schema() json.RawMessage                                  { return json.RawMessage(`{}`) }
func (*echoTool) Execute(ctx context.Context, args string) (string, error) { return "hi", nil }

// newACPShapeSession builds a session the way the ACP server builds it: same
// session type, same RunPrompt entry point, no driver-installed view or ctrl
// channel. The zero persona keeps the loop tool-free; the usage hooks live on
// the builder, not on the driver, which is the seam under test.
func newACPShapeSession(t *testing.T, prov agent.Provider) (*AgentSession, *memory.DB) {
	t.Helper()
	db, err := memory.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("memory.Open() error: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	const sessID = "sess-acp-shape"
	if err := db.CreateSession(memory.Session{
		ID:        sessID,
		StartedAt: time.Now().Unix(),
		CWD:       t.TempDir(),
		Model:     "fake-model",
	}); err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}

	s := &AgentSession{
		cfg:       &config.Config{},
		provider:  prov,
		modelName: "fake-model",
		db:        db,
		sessionID: sessID,
	}
	s.Start()
	return s, db
}

// TestRunPromptACPShapePersistsUsageAndMessages pins yaah-1062: a session
// driven the way the ACP server drives it — RunPrompt with no interactive
// driver — must persist the turn's usage and messages. The 2026-10 incidents
// (sess-1793070391, sess-1793116553) were invisible in state.db for exactly
// this reason.
func TestRunPromptACPShapePersistsUsageAndMessages(t *testing.T) {
	t.Run("end state", func(t *testing.T) {
		s, db := newACPShapeSession(t, &fakeUsageProvider{})

		if _, _, err := s.RunPrompt(context.Background(), "hello"); err != nil {
			t.Fatalf("RunPrompt() error: %v", err)
		}

		row, err := db.GetSession("sess-acp-shape")
		if err != nil {
			t.Fatalf("GetSession() error: %v", err)
		}
		if row.TokensIn == 0 {
			t.Errorf("TokensIn = 0, want nonzero: a session with real activity must record prompt tokens")
		}
		if row.TokensOut == 0 {
			t.Errorf("TokensOut = 0, want nonzero: a session with real activity must record completion tokens")
		}

		msgs, err := db.GetMessages("sess-acp-shape")
		if err != nil {
			t.Fatalf("GetMessages() error: %v", err)
		}
		var userSeen, assistantSeen bool
		for _, m := range msgs {
			switch m.Role {
			case "user":
				if m.Content == "hello" {
					userSeen = true
				}
			case "assistant":
				assistantSeen = true
			}
		}
		if !userSeen || !assistantSeen {
			t.Errorf("persisted roles: user prompt seen = %v, assistant reply seen = %v; want both", userSeen, assistantSeen)
		}
	})

	t.Run("mid-run flush", func(t *testing.T) {
		// The end-state subtest alone cannot distinguish the per-LLM-call
		// OnUsage flush from the end-of-run accumulation: both land by the
		// time RunPrompt returns. A session killed mid-run — the incident
		// shape — only shows its spend if the incremental flush works, so
		// pin it directly: observe the row while the second LLM call is
		// still in flight.
		probe := &midRunProbeProvider{}
		s, db := newACPShapeSession(t, probe)
		probe.db, probe.sessID = db, "sess-acp-shape"
		reg := tools.NewRegistry()
		reg.Register(&echoTool{})
		s.toolReg = reg

		if _, _, err := s.RunPrompt(context.Background(), "hello"); err != nil {
			t.Fatalf("RunPrompt() error: %v", err)
		}
		if probe.midRunIn <= 0 {
			t.Errorf("tokens_in observed mid-run = %d, want > 0: the first call's usage must reach state.db before the turn ends", probe.midRunIn)
		}
	})
}
