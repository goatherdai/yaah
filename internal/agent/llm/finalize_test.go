package llm

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/types"
)

// Every case runs under both response paths: the acceptance criterion is
// that the same input classifies identically for streamed and non-streaming
// replies, differing only in the error message prefix.
func TestFinalizeMessage(t *testing.T) {
	cases := []struct {
		name     string
		msg      types.Message
		finish   string
		defs     []types.ToolDef
		wantErr  string // "{path}" template, "" expects success
		isEmpty  bool   // errors.Is(err, ErrEmptyResponse)
		wantCall int
	}{
		{
			name:   "valid reply passes through",
			msg:    types.Message{Role: "assistant", Content: "hello"},
			finish: "stop",
		},
		{
			name:   "content filter with content passes",
			msg:    types.Message{Role: "assistant", Content: "partial"},
			finish: "content_filter",
		},
		{
			name: "content filter with tool calls passes",
			msg: types.Message{Role: "assistant", ToolCalls: []types.ToolCall{{
				ID: "t1", Type: "function", Function: types.ToolCallFn{Name: "read", Arguments: "{}"},
			}}},
			finish:   "content_filter",
			wantCall: 1,
		},
		{
			name:    "content filter with empty content rejected",
			msg:     types.Message{Role: "assistant"},
			finish:  "content_filter",
			wantErr: "{path} response blocked by content filter",
		},
		{
			name:    "length with tool calls discarded",
			msg:     types.Message{Role: "assistant", ToolCalls: []types.ToolCall{{ID: "t1"}}},
			finish:  "length",
			wantErr: "{path} response truncated (finish_reason=length), discarding 1 tool calls",
		},
		{
			name:    "empty with length reports budget exhaustion",
			msg:     types.Message{Role: "assistant"},
			finish:  "length",
			wantErr: "{path} response produced no content (finish_reason=length): output token budget exhausted",
			isEmpty: true,
		},
		{
			name:    "empty with other finish reason",
			msg:     types.Message{Role: "assistant"},
			finish:  "stop",
			wantErr: "{path} response produced no content (finish_reason=stop)",
			isEmpty: true,
		},
		{
			name:    "empty without finish reason omits the clause",
			msg:     types.Message{Role: "assistant"},
			finish:  "",
			wantErr: "{path} response produced no content",
			isEmpty: true,
		},
		{
			name:     "recovered markup becomes structured tool calls",
			msg:      types.Message{Role: "assistant", Content: issue314Fixture},
			finish:   "stop",
			wantCall: 1,
		},
		{
			name:    "rejected markup fragments fail the turn",
			msg:     types.Message{Role: "assistant", Content: truncatedWriteFixture},
			finish:  "stop",
			defs:    attrToolDefs(),
			wantErr: "{path} tool-call markup could not be safely recovered",
		},
	}

	for _, tc := range cases {
		for _, path := range []string{"streamed", "non-streaming"} {
			t.Run(tc.name+"/"+path, func(t *testing.T) {
				wantErr := strings.ReplaceAll(tc.wantErr, "{path}", path)
				msg, err := finalizeMessage(tc.msg, tc.finish, new(int), tc.defs, path)
				if wantErr == "" {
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
				if !strings.Contains(err.Error(), wantErr) {
					t.Errorf("error = %q, want it to contain %q", err.Error(), wantErr)
				}
				if got := errors.Is(err, ErrEmptyResponse); got != tc.isEmpty {
					t.Errorf("errors.Is(err, ErrEmptyResponse) = %v, want %v", got, tc.isEmpty)
				}
			})
		}
	}
}

func TestEmptyResponseError_Rendering(t *testing.T) {
	if got := (&EmptyResponseError{Path: "streamed"}).Error(); got != "streamed response produced no content" {
		t.Errorf("empty finish renders %q, want the bare message with no finish_reason clause", got)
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
