package tools

// delegate_continue_schema_test.go is the schema/doc half of D-lite (yaah-szyp):
// the continue_from parameter must be advertised by BOTH schema builders (the
// dynamic one and the inline literal that serves an unconfigured surface), and
// both constants' docs must name the parameter and the envelope fields the
// timeout path returns.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/prompts"
)

// schemaProperty pulls one property's description out of a delegate schema.
func schemaProperty(t *testing.T, raw json.RawMessage, name string) (string, bool) {
	t.Helper()
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	prop, ok := schema.Properties[name]
	return prop.Description, ok
}

// TestDelegateSchema_BothBuildersCarryContinueFrom pins the one-const,
// two-consumers rule: adding the parameter to only one builder is the
// environment-dependent divergence baseRefParamDescription exists to prevent.
func TestDelegateSchema_BothBuildersCarryContinueFrom(t *testing.T) {
	builders := map[string]json.RawMessage{
		"dynamic": BuildDelegateSchema([]string{"analyst"}, map[string]string{"analyst": "reads and reports"}),
		"static":  (&DelegateTool{}).Schema(),
	}
	for name, raw := range builders {
		t.Run(name, func(t *testing.T) {
			desc, ok := schemaProperty(t, raw, "continue_from")
			if !ok {
				t.Fatalf("%s builder does not advertise continue_from", name)
			}
			for _, want := range []string{"transcript", "report"} {
				if !strings.Contains(strings.ToLower(desc), want) {
					t.Errorf("%s builder's continue_from description should mention %q, got %q", name, want, desc)
				}
			}
		})
	}
}

// TestDelegateDocs_NameContinueFromAndTranscripts pins the doc side: the model
// only learns the continuation route from these two files, and the envelope/doc
// parity gate requires the envelope's new JSON fields to be named in proposal.md.
func TestDelegateDocs_NameContinueFromAndTranscripts(t *testing.T) {
	delegate := prompts.ToolDescription("delegate")
	proposal := prompts.ToolDescription("proposal")

	tests := []struct {
		doc  string
		body string
		want []string
	}{
		{doc: "delegate.md", body: delegate, want: []string{"continue_from", "transcript_id"}},
		{doc: "proposal.md", body: proposal, want: []string{"transcript_id", "transcript_omitted", "continue_from"}},
	}
	for _, tc := range tests {
		t.Run(tc.doc, func(t *testing.T) {
			for _, want := range tc.want {
				if !strings.Contains(tc.body, want) {
					t.Errorf("%s must name %q", tc.doc, want)
				}
			}
		})
	}
}
