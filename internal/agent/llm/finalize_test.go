package llm

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/types"
)

func TestFinalizeMessage(t *testing.T) {
	cases := []struct {
		name     string
		msg      types.Message
		finish   string
		path     string
		defs     []types.ToolDef
		wantErr  string // "" expects success
		isEmpty  bool   // errors.Is(err, ErrEmptyResponse)
		wantCall int
	}{
		{
			name:   "valid reply passes through",
			msg:    types.Message{Role: "assistant", Content: "hello"},
			finish: "stop",
			path:   "non-streaming",
		},
		{
			name:   "content filter with content passes",
			msg:    types.Message{Role: "assistant", Content: "partial"},
			finish: "content_filter",
			path:   "streamed",
		},
		{
			name:    "content filter with empty content rejected",
			msg:     types.Message{Role: "assistant"},
			finish:  "content_filter",
			path:    "streamed",
			wantErr: "streamed response blocked by content filter",
		},
		{
			name:    "length with tool calls discarded",
			msg:     types.Message{Role: "assistant", ToolCalls: []types.ToolCall{{ID: "t1"}}},
			finish:  "length",
			path:    "non-streaming",
			wantErr: "non-streaming response truncated (finish_reason=length), discarding 1 tool calls",
		},
		{
			name:    "empty with length reports budget exhaustion",
			msg:     types.Message{Role: "assistant"},
			finish:  "length",
			path:    "non-streaming",
			wantErr: "non-streaming response produced no content (finish_reason=length): output token budget exhausted",
			isEmpty: true,
		},
		{
			name:    "empty with other finish reason",
			msg:     types.Message{Role: "assistant"},
			finish:  "stop",
			path:    "streamed",
			wantErr: "streamed response produced no content (finish_reason=stop)",
			isEmpty: true,
		},
		{
			name:     "recovered markup becomes structured tool calls",
			msg:      types.Message{Role: "assistant", Content: issue314Fixture},
			finish:   "stop",
			path:     "streamed",
			wantCall: 1,
		},
		{
			name:    "rejected markup fragments fail the turn",
			msg:     types.Message{Role: "assistant", Content: truncatedWriteFixture},
			finish:  "stop",
			path:    "streamed",
			defs:    attrToolDefs(),
			wantErr: "streamed tool-call markup could not be safely recovered",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := finalizeMessage(tc.msg, tc.finish, new(int), tc.defs, tc.path)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(msg.ToolCalls) != tc.wantCall {
					t.Errorf("tool calls = %d, want %d", len(msg.ToolCalls), tc.wantCall)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tc.wantErr)
			}
			if got := errors.Is(err, ErrEmptyResponse); got != tc.isEmpty {
				t.Errorf("errors.Is(err, ErrEmptyResponse) = %v, want %v", got, tc.isEmpty)
			}
		})
	}
}

func TestIsDegenerateStream(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil error", nil, false},
		{"unrelated error", errors.New("boom"), false},
		{"plain text lookalike", errors.New("streamed response produced no content"), false},
		{"empty with finish stop", &EmptyResponseError{Path: "streamed", Finish: "stop"}, true},
		{"empty without finish reason", &EmptyResponseError{Path: "non-streaming"}, true},
		{"budget exhaustion finish length", &EmptyResponseError{Path: "non-streaming", Finish: "length"}, false},
		{"wrapped empty response", fmt.Errorf("call: %w", &EmptyResponseError{Path: "streamed", Finish: "stop"}), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isDegenerateStream(tc.err); got != tc.want {
				t.Errorf("isDegenerateStream(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
