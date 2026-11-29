package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/reportpage"
)

// readMaxLines bounds one read call. A limit of 0 (or absent) means "no
// limit, read the whole file", so only the upper bound is clamped.
const readMaxLines = 10000

// ReadTool reads a file and returns its contents. Offsets and limits are
// applied to the split lines (zero-based for line-local offset, limit caps
// the returned line count).
type ReadTool struct {
	PV *PathValidator
	WS Workspace
}

var (
	_ PathValidatorSetter = (*ReadTool)(nil)
	_ WorkspaceSetter     = (*ReadTool)(nil)
)

func (t *ReadTool) SetPathValidator(pv *PathValidator) { t.PV = pv }
func (t *ReadTool) SetWorkspace(ws Workspace)          { t.WS = ws }

func (t *ReadTool) Name() string        { return "read" }
func (t *ReadTool) Description() string { return prompts.ToolDescription("read") }

func (t *ReadTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"filePath": {"type": "string", "description": "The absolute path to the file to read"},
			"offset": {"type": "integer", "description": "Line number to start from (1-based)"},
			"limit": {"type": "integer", "minimum": 0, "maximum": 10000, "description": "Maximum number of lines to return (values above 10000 are clamped)"},
			"byte_offset": {"type": "integer", "minimum": 0, "description": "For a single-line spool: 0-based byte position to start from; byte windows concatenate exactly"},
			"byte_limit": {"type": "integer", "minimum": 1, "maximum": 1048576, "description": "For a single-line spool: byte window size (default 4000, maximum 1048576)"}
		},
		"required": ["filePath"]
	}`)
}

func (t *ReadTool) Execute(ctx context.Context, args string) (string, error) {
	var params struct {
		FilePath   string `json:"filePath"`
		Offset     int    `json:"offset"`
		Limit      int    `json:"limit"`
		ByteOffset int    `json:"byte_offset"`
		ByteLimit  int    `json:"byte_limit"`
	}
	if err := StrictToolArgs("read", t.Schema(), args, &params); err != nil {
		return "", err
	}
	// Presence, not value, selects byte mode: byte_offset is documented with
	// a default of 0, and a call that names only that argument must not fall
	// through to line mode and dump a single-line spool whole (yaah-pnv1).
	var present map[string]json.RawMessage
	_ = json.Unmarshal([]byte(args), &present)
	_, byteOffsetSet := present["byte_offset"]
	_, byteLimitSet := present["byte_limit"]
	if params.FilePath == "" {
		return "", fmt.Errorf("read: filePath is required")
	}
	ws := workspaceOf(t.WS, t.PV)
	resolved, err := ws.ResolvePath(params.FilePath)
	if err != nil {
		return "", err
	}
	params.FilePath = resolved

	info, err := ws.Stat(ctx, params.FilePath)
	if err != nil {
		return "", fmt.Errorf("read: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("read: %s is a directory, use the ls tool to list its contents", params.FilePath)
	}

	data, err := ws.ReadFile(ctx, params.FilePath)
	if err != nil {
		return "", fmt.Errorf("read: %w", err)
	}

	// A byte window reads a single-line spool exactly: reportpage snaps
	// edges to rune boundaries and consecutive pages concatenate to the
	// original bytes, which line-based offset/limit cannot do (yaah-pnv1).
	if byteOffsetSet || byteLimitSet {
		params.ByteLimit = clampPositiveInt(params.ByteLimit, reportpage.MaxBytes)
		page := reportpage.At(string(data), params.ByteOffset, params.ByteLimit)
		return page.Text, nil
	}

	// 0 means the whole file; clampPositiveInt preserves non-positive input
	// and only lowers a limit above the maximum.
	params.Limit = clampPositiveInt(params.Limit, readMaxLines)
	if params.Offset > 0 || params.Limit > 0 {
		lines := strings.Split(string(data), "\n")
		// Split produces a phantom empty line for a trailing newline; drop it
		// so line counts and the "is there more?" decision match the file.
		if n := len(lines); n > 0 && lines[n-1] == "" {
			lines = lines[:n-1]
		}
		if params.Offset < 1 {
			params.Offset = 1
		}
		start := params.Offset - 1
		if start >= len(lines) {
			if len(lines) == 0 && params.Offset == 1 {
				return "", nil
			}
			return "", fmt.Errorf("read: offset %d is past end of file (%d lines)", params.Offset, len(lines))
		}

		end := len(lines)
		if params.Limit > 0 && start+params.Limit < end {
			end = start + params.Limit
		}
		result := strings.Join(lines[start:end], "\n")
		if end < len(lines) {
			// The rest of the file is on disk and one offset/limit call away,
			// so this is a view bound, not a loss: no storage claim.
			result += moreAvailableMarker
		}
		return result, nil
	}

	return string(data), nil
}
