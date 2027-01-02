package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// noModelProviderStub is a minimal Provider whose only purpose is to let the
// constructor-validation tests build a Loop without touching the network.
type noModelProviderStub struct{}

func (noModelProviderStub) Send(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
	return &types.ChatResponse{}, nil
}

// TestLoopRequiresModelNoVendorDefault pins yaah-82w6 item 3: the engine no
// longer silently selects the vendor default "deepseek-v4-pro" for an empty
// Config.Model. Constructing without a model leaves Model empty, Validate
// reports the missing model, and Run refuses the invalid assembly.
func TestLoopRequiresModelNoVendorDefault(t *testing.T) {
	loop := NewLoop(noModelProviderStub{}, tools.NewEmptyRegistry())
	if loop.Config.Model != "" {
		t.Fatalf("Config.Model = %q, want empty (no vendor model default may be selected)", loop.Config.Model)
	}
	if err := loop.Validate(); err == nil || !strings.Contains(err.Error(), "model") {
		t.Fatalf("Validate() = %v, want an error naming the missing model", err)
	}
	if _, err := loop.Run(context.Background(), "hi"); err == nil || !strings.Contains(err.Error(), "model") {
		t.Fatalf("Run on a model-less loop = %v, want a validation error naming the model", err)
	}
}

// TestSubAgentLoopRequiresModelNoVendorDefault pins the same invariant for the
// sub-agent construction path.
func TestSubAgentLoopRequiresModelNoVendorDefault(t *testing.T) {
	loop := NewSubAgentLoop(noModelProviderStub{}, tools.NewEmptyRegistry(), "", "sys", SubAgentConfig{})
	if loop.Config.Model != "" {
		t.Fatalf("Config.Model = %q, want empty (no vendor model default may be selected)", loop.Config.Model)
	}
	if _, err := loop.Run(context.Background(), "hi"); err == nil || !strings.Contains(err.Error(), "model") {
		t.Fatalf("Run on a model-less sub-agent loop = %v, want a validation error naming the model", err)
	}
}
