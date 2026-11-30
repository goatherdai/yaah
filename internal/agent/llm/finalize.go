package llm

import (
	"errors"
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/types"
)

// ErrEmptyResponse is the sentinel behind every "response produced no
// content" rejection, so callers can test with errors.Is instead of
// matching message text.
var ErrEmptyResponse = errors.New("produced no content")

// EmptyResponseError is the typed form of ErrEmptyResponse. It carries the
// response path and the provider finish_reason so replay policy
// (isDegenerateStream) keeps its semantics without string matching.
type EmptyResponseError struct {
	Path   string // "streamed" or "non-streaming"
	Finish string // provider finish_reason, "" if omitted
}

func (e *EmptyResponseError) Error() string {
	if e.Finish == "length" {
		return fmt.Sprintf("%s response produced no content (finish_reason=length): output token budget exhausted before any content — the model may have spent max_tokens on reasoning; raise max_tokens for this request (provider default or caller cap)", e.Path)
	}
	if e.Finish == "" {
		return fmt.Sprintf("%s response produced no content", e.Path)
	}
	return fmt.Sprintf("%s response produced no content (finish_reason=%s)", e.Path, e.Finish)
}

func (e *EmptyResponseError) Is(target error) bool { return target == ErrEmptyResponse }

// finalizeMessage applies the one response-finalization policy shared by the
// streamed and non-streaming paths: tool-call markup that leaked into content
// is recovered into structured calls (or the turn fails explicitly), and
// content-filtered replies with no content or tool calls, truncated
// tool-call replies, and empty replies are rejected. A content_filter finish
// that still carries complete structured tool calls passes — the calls
// arrived whole from the provider, and discarding finished work because the
// text portion was filtered would drop a turn the model spent its budget on.
// path supplies the "streamed"/"non-streaming" qualifier for the errors.
func finalizeMessage(msg types.Message, finish string, dialectSeq *int, toolDefs []types.ToolDef, path string) (types.Message, error) {
	if msg.Content != "" {
		if cleaned, recovered, rejected, ok := recoverDialectToolCalls(msg.Content, dialectSeq, toolDefs); ok {
			if len(rejected) > 0 {
				// Part of the model's tool-call markup could
				// not be safely synthesized (cut mid-parameter
				// or missing a required argument). Executing
				// the remainder or accepting the content as
				// the answer would both be a silent partial
				// success — fail the turn explicitly.
				return types.Message{}, fmt.Errorf("%s tool-call markup could not be safely recovered: %s", path, strings.Join(rejected, "; "))
			}
			msg.Content = cleaned
			msg.ToolCalls = append(msg.ToolCalls, recovered...)
		}
	}

	if finish == "content_filter" && msg.Content == "" && len(msg.ToolCalls) == 0 {
		return types.Message{}, fmt.Errorf("%s response blocked by content filter", path)
	}
	if finish == "length" && len(msg.ToolCalls) > 0 {
		return types.Message{}, fmt.Errorf("%s response truncated (finish_reason=length), discarding %d tool calls", path, len(msg.ToolCalls))
	}
	if msg.Content == "" && len(msg.ToolCalls) == 0 {
		return types.Message{}, &EmptyResponseError{Path: path, Finish: finish}
	}
	return msg, nil
}
