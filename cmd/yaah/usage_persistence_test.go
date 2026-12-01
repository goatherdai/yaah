package yaah

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/memory"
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

// TestRunPromptACPShapePersistsUsageAndMessages pins yaah-1062: a session
// driven the way the ACP server drives it — RunPrompt on a session with no
// interactive driver, no view, and no control channel — must persist the
// turn's usage and messages, so a session row never shows 0 tokens or 0
// messages for real LLM activity. The 2026-10 incidents (sess-1793070391,
// sess-1793116553) were invisible in state.db for exactly this reason.
func TestRunPromptACPShapePersistsUsageAndMessages(t *testing.T) {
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

	// Hand-built like newACPAgentSession builds it: same session type, same
	// RunPrompt entry point, no driver-installed view or ctrl channel. The
	// zero persona and nil tool registry keep the loop tool-free; the usage
	// hooks live on the builder, not on the driver, which is the fix under
	// test.
	s := &agentSession{
		cfg:       &config.Config{},
		provider:  &fakeUsageProvider{},
		modelName: "fake-model",
		db:        db,
		sessionID: sessID,
	}
	s.Start()

	if _, _, err := s.RunPrompt(context.Background(), "hello"); err != nil {
		t.Fatalf("RunPrompt() error: %v", err)
	}

	row, err := db.GetSession(sessID)
	if err != nil {
		t.Fatalf("GetSession() error: %v", err)
	}
	if row.TokensIn == 0 {
		t.Errorf("TokensIn = 0, want nonzero: a session with real activity must record prompt tokens")
	}
	if row.TokensOut == 0 {
		t.Errorf("TokensOut = 0, want nonzero: a session with real activity must record completion tokens")
	}

	msgs, err := db.GetMessages(sessID)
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
}
