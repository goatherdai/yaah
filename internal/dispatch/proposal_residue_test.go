package dispatch

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/reportpage"
)

// yaah-8esy PR-B: the `residue` action is a READ-ONLY window on dispatch
// residue. It reports what `yaah janitor run` would reclaim today (the scan
// core reconciles every verdict against the age-aware target set) and it must
// never offer a reclaim verb of its own.

func TestProposalToolResidueIsReadOnly(t *testing.T) {
	repo := t.TempDir()
	reg := NewProposalRegistry()
	var gotRepo string
	var gotOffset, gotLimit int
	// Marshal the fixture rather than concatenating repo into a JSON string
	// literal: on Windows t.TempDir() contains backslashes (C:\Users\...),
	// which are invalid JSON escapes when spliced in raw.
	fixture, err := json.Marshal(map[string]any{
		"status": "residue", "repo": repo, "read_only": true,
		"findings": "[]", "findings_total_bytes": 2, "findings_offset": 10,
		"findings_limit": 20, "finding_count": 0, "total_bytes": 0,
		"reclaimable_bytes": 0,
	})
	if err != nil {
		t.Fatalf("marshal fixture payload: %v", err)
	}
	payload := json.RawMessage(fixture)
	tool := &ProposalTool{
		Proposals: reg,
		Runtime:   &RetainedRuntime{RepoPath: repo, Proposals: reg},
		ResidueScan: func(_ context.Context, repoPath string, offset, limit int) (json.RawMessage, error) {
			gotRepo, gotOffset, gotLimit = repoPath, offset, limit
			return payload, nil
		},
	}

	out, err := tool.Execute(context.Background(), `{"action":"residue","residue_offset":10,"residue_limit":20}`)
	if err != nil {
		t.Fatalf("Execute(residue): %v", err)
	}
	if gotRepo != repo || gotOffset != 10 || gotLimit != 20 {
		t.Errorf("scan called with (%q, %d, %d), want (%q, 10, 20)", gotRepo, gotOffset, gotLimit, repo)
	}
	if out != string(payload) {
		t.Errorf("payload = %s, want it passed through unchanged", out)
	}

	// Read-only: the action is not dangerous, and the payload advertises no
	// reclaim verb (reclamation stays `yaah janitor run`).
	if tool.IsDangerous(`{"action":"residue"}`) {
		t.Error("IsDangerous(residue) = true, want false — the action only reads")
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if _, ok := decoded["next"]; ok {
		t.Errorf("payload carries next verbs %v; the residue action advertises none", decoded["next"])
	}
	for key := range decoded {
		if strings.Contains(strings.ToLower(key), "reclaim") && key != "reclaimable_bytes" {
			t.Errorf("payload carries a reclaim-shaped key %q", key)
		}
	}

	// The schema offers residue as an action and no reclaim verb.
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(tool.Schema(), &schema); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	actions := schema.Properties["action"].Enum
	var hasResidue, hasReclaim bool
	for _, a := range actions {
		switch a {
		case "residue":
			hasResidue = true
		case "reclaim", "clean", "purge":
			hasReclaim = true
		}
	}
	if !hasResidue {
		t.Errorf("action enum = %v, want residue", actions)
	}
	if hasReclaim {
		t.Errorf("action enum = %v, want no reclaim verb", actions)
	}
}

// TestProposalToolResidueRefusesWithoutWiring pins the honest refusal: with no
// scan wired the action errors instead of reporting an empty repository as if
// there were no residue.
func TestProposalToolResidueRefusesWithoutWiring(t *testing.T) {
	reg := NewProposalRegistry()
	tool := &ProposalTool{Proposals: reg, Runtime: &RetainedRuntime{RepoPath: "/repo", Proposals: reg}}
	if _, err := tool.Execute(context.Background(), `{"action":"residue"}`); err == nil {
		t.Fatal("Execute(residue) with no scan wired returned no error")
	}

	// residue_offset/residue_limit belong to residue alone.
	tool.ResidueScan = func(context.Context, string, int, int) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}
	if _, err := tool.Execute(context.Background(), `{"action":"list","residue_offset":1}`); err == nil {
		t.Fatal("residue_offset outside residue was accepted")
	}
}

// TestProposalToolResiduePagingRange pins that the residue paging parameters
// are validated against the schema bounds, mirroring the extra_turns guard.
// StrictToolArgs only enforces the schema's key NAMES, not its numeric ranges,
// so without this guard a negative residue_offset or an over-max residue_limit
// would reach the scanner — where reportpage would silently clamp it — instead
// of being refused. 0 means the field was omitted and the schema default
// applies; the declared maximum is reportpage.MaxBytes.
func TestProposalToolResiduePagingRange(t *testing.T) {
	reg := NewProposalRegistry()
	scanCalled := false
	tool := &ProposalTool{
		Proposals: reg,
		Runtime:   &RetainedRuntime{RepoPath: "/repo", Proposals: reg},
		ResidueScan: func(context.Context, string, int, int) (json.RawMessage, error) {
			scanCalled = true
			return json.RawMessage(`{"status":"residue","read_only":true,"findings":"[]"}`), nil
		},
	}

	cases := []struct {
		name string
		args string
		want bool // true: refused
	}{
		{"negative offset", `{"action":"residue","residue_offset":-1}`, true},
		{"negative limit", `{"action":"residue","residue_limit":-5}`, true},
		{"over-max limit", `{"action":"residue","residue_limit":` + strconv.Itoa(reportpage.MaxBytes+1) + `}`, true},
		{"offset zero", `{"action":"residue","residue_offset":0}`, false},
		{"limit at the max", `{"action":"residue","residue_limit":` + strconv.Itoa(reportpage.MaxBytes) + `}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scanCalled = false
			_, err := tool.Execute(context.Background(), tc.args)
			if tc.want {
				if err == nil {
					t.Fatalf("Execute(%s) accepted an out-of-range value; want a refusal", tc.args)
				}
				if scanCalled {
					t.Errorf("Execute(%s) called the scan despite an out-of-range value", tc.args)
				}
				return
			}
			if err != nil {
				t.Fatalf("Execute(%s) = %v, want success", tc.args, err)
			}
			if !scanCalled {
				t.Errorf("Execute(%s) did not call the scan", tc.args)
			}
		})
	}
}
