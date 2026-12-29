package config

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/agent/budget"
)

func TestValidateDefaultConfig(t *testing.T) {
	cfg := defaultConfig()
	if err := Validate(cfg); err != nil {
		t.Fatalf("default config should be valid: %v", err)
	}
}

func TestValidateNilConfig(t *testing.T) {
	if err := Validate(nil); err == nil {
		t.Fatal("nil config should fail validation")
	}
}

func TestValidateSubAgentWorld(t *testing.T) {
	for _, want := range []string{"", "auto", "worktree", "container", "AUTO"} {
		cfg := defaultConfig()
		cfg.Agent.SubAgent.World = want
		if err := Validate(cfg); err != nil {
			t.Errorf("world %q should be valid: %v", want, err)
		}
	}

	cfg := defaultConfig()
	cfg.Agent.SubAgent.World = "podman"
	err := Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "agents.subagent.world") {
		t.Fatalf("unknown world should be rejected with the key named, got %v", err)
	}

	cfg = defaultConfig()
	cfg.Agent.SubAgent.Roles = map[string]RoleConfig{"developer": {World: "podman"}}
	err = Validate(cfg)
	if err == nil || !strings.Contains(err.Error(), "roles.developer.world") {
		t.Fatalf("unknown per-role world should be rejected with the key named, got %v", err)
	}
}

func TestValidateInvalidApproval(t *testing.T) {
	cfg := defaultConfig()
	cfg.Agent.Default.Approval = "banana"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("invalid approval mode should fail")
	}
	if !strings.Contains(err.Error(), "approval") {
		t.Errorf("expected approval error, got %v", err)
	}
}

func TestValidateReviewPassesPerRound(t *testing.T) {
	for _, n := range []int{0, 3, 5} {
		cfg := defaultConfig()
		cfg.Review.PassesPerRound = n
		if err := Validate(cfg); err != nil {
			t.Errorf("passes_per_round %d should be valid: %v", n, err)
		}
	}
	for _, n := range []int{-1, 1, 2, 4, 6, 10} {
		cfg := defaultConfig()
		cfg.Review.PassesPerRound = n
		err := Validate(cfg)
		if err == nil || !strings.Contains(err.Error(), "review.passes_per_round") {
			t.Errorf("passes_per_round %d should be rejected with the key named, got %v", n, err)
		}
	}
}

func TestValidateCompactionThresholdRange(t *testing.T) {
	cfg := defaultConfig()
	cfg.Agent.Default.CompactionThreshold = 1.5
	err := Validate(cfg)
	if err == nil {
		t.Fatal("compaction threshold > 1 should fail")
	}
	if !strings.Contains(err.Error(), "compaction_threshold") {
		t.Errorf("expected compaction_threshold error, got %v", err)
	}
}

func TestValidateNegativeContextWindow(t *testing.T) {
	cfg := defaultConfig()
	cfg.Agent.Default.ContextWindow = -1
	err := Validate(cfg)
	if err == nil {
		t.Fatal("negative context window should fail")
	}
	if !strings.Contains(err.Error(), "context_window") {
		t.Errorf("expected context_window error, got %v", err)
	}
}

// TestValidateMalformedDenyPattern pins that invalid workspace deny
// globs are rejected at startup: a malformed pattern fails open at
// match time and would silently disable the protection it configured.
func TestValidateMalformedDenyPattern(t *testing.T) {
	cfg := defaultConfig()
	cfg.Agent.Default.WorkspaceDenyPatterns = []string{"*.pem", "["}
	err := Validate(cfg)
	if err == nil {
		t.Fatal("malformed deny pattern should fail validation")
	}
	if !strings.Contains(err.Error(), "workspace_deny_patterns") {
		t.Errorf("expected workspace_deny_patterns error, got %v", err)
	}
}

func TestValidateFallbackProviderMissing(t *testing.T) {
	cfg := defaultConfig()
	cfg.Agent.Fallback.Provider = "nonexistent"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("fallback provider not in providers map should fail")
	}
	if !strings.Contains(err.Error(), "fallback") {
		t.Errorf("expected fallback error, got %v", err)
	}
}

func TestValidateSubAgentProviderMissing(t *testing.T) {
	cfg := defaultConfig()
	cfg.Agent.SubAgent.Provider = "ghost"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("subagent provider not in providers map should fail")
	}
	if !strings.Contains(err.Error(), "subagent") {
		t.Errorf("expected subagent error, got %v", err)
	}
}

// Budget floor validation (subagent-turn-budget-floors §4.6): config
// floors are hard-validated at startup because a silently unsatisfiable
// floor would reproduce the starvation it exists to prevent.
func TestValidateSubAgentBudgetFloors(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantSub string
	}{
		{
			name:    "negative role min_turns",
			mutate:  func(c *Config) { c.Agent.SubAgent.Roles = map[string]RoleConfig{"r": {MinToolTurns: -2}} },
			wantSub: "min_turns must not be negative",
		},
		{
			name:    "negative role min_iterations",
			mutate:  func(c *Config) { c.Agent.SubAgent.Roles = map[string]RoleConfig{"r": {MinLoopCycles: -1}} },
			wantSub: "min_iterations must not be negative",
		},
		{
			name: "role min_turns above max_turns",
			mutate: func(c *Config) {
				c.Agent.SubAgent.Roles = map[string]RoleConfig{"r": {MinToolTurns: 10, MaxToolTurns: 4}}
			},
			wantSub: "min_turns 10 exceeds max_turns 4",
		},
		{
			name: "role min_iterations above max_iterations",
			mutate: func(c *Config) {
				c.Agent.SubAgent.Roles = map[string]RoleConfig{"r": {MinLoopCycles: 30, MaxLoopCycles: 12}}
			},
			wantSub: "min_iterations 30 exceeds max_iterations 12",
		},
		{
			name:    "role min_turns unsatisfiable within hard ceiling",
			mutate:  func(c *Config) { c.Agent.SubAgent.Roles = map[string]RoleConfig{"r": {MinToolTurns: 100}} },
			wantSub: "unsatisfiable",
		},
		{
			name:    "negative global default_min_turns",
			mutate:  func(c *Config) { c.Agent.SubAgent.DefaultMinToolTurns = -3 },
			wantSub: "default_min_turns must not be negative",
		},
		{
			name:    "global default_min_turns unsatisfiable",
			mutate:  func(c *Config) { c.Agent.SubAgent.DefaultMinToolTurns = 100 },
			wantSub: "unsatisfiable",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := defaultConfig()
			tc.mutate(cfg)
			err := Validate(cfg)
			if err == nil {
				t.Fatal("invalid budget floor should fail validation")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %v, want substring %q", err, tc.wantSub)
			}
		})
	}

	t.Run("sane floors pass", func(t *testing.T) {
		cfg := defaultConfig()
		cfg.Agent.SubAgent.DefaultMinToolTurns = 4
		cfg.Agent.SubAgent.Roles = map[string]RoleConfig{
			"r": {MinToolTurns: 4, MaxToolTurns: 10, MinLoopCycles: 8, MaxLoopCycles: 30},
		}
		if err := Validate(cfg); err != nil {
			t.Fatalf("sane floors should validate: %v", err)
		}
	})
}

// TestSchemaMaxIterationsMatchesBudget pins config's copy of the sub-agent
// iteration ceiling to the one the delegate tool schema enforces. Config is
// a leaf and must not import the agent namespace to learn the number, so the
// value is duplicated; this test is what keeps the two equal. A test file may
// import budget: only non-test files are held to the leaf rule. If either
// side changes without the other, validation would accept a floor the schema
// rejects, or reject one it accepts (yaah-jft9).
func TestSchemaMaxIterationsMatchesBudget(t *testing.T) {
	if schemaMaxIterations != budget.SchemaMaxIterations {
		t.Fatalf("config schemaMaxIterations = %d, but agent/budget.SchemaMaxIterations = %d; the two must change together",
			schemaMaxIterations, budget.SchemaMaxIterations)
	}
}

func TestValidateMCPServerNoCommandOrURL(t *testing.T) {
	cfg := defaultConfig()
	cfg.MCPServers = map[string]MCPServerConfig{
		"broken": {},
	}
	// Missing command/url is NOT a hard error — it's a no-op at load time.
	if err := Validate(cfg); err != nil {
		t.Fatalf("degenerate MCP entry should not fail validation: %v", err)
	}
}

func TestValidateMCPServerInvalidTransport(t *testing.T) {
	cfg := defaultConfig()
	cfg.MCPServers = map[string]MCPServerConfig{
		"bad": {Command: "echo", Transport: "carrier-pigeon"},
	}
	err := Validate(cfg)
	if err == nil {
		t.Fatal("MCP server with invalid transport should fail")
	}
	if !strings.Contains(err.Error(), "transport") {
		t.Errorf("expected transport error, got %v", err)
	}
}

func TestValidateMultipleErrors(t *testing.T) {
	cfg := defaultConfig()
	cfg.Agent.Default.Approval = "banana"
	cfg.Agent.Default.ContextWindow = -1
	cfg.Agent.Fallback.Provider = "ghost"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("multiple errors should fail")
	}
	ve, ok := err.(ValidationError)
	if !ok {
		t.Fatalf("expected ValidationError, got %T", err)
	}
	if len(ve.Errors) < 3 {
		t.Fatalf("expected at least 3 errors, got %d: %v", len(ve.Errors), ve.Errors)
	}
}

func TestValidateSubAgentGrants(t *testing.T) {
	valid := []GrantConfig{
		{Path: "src", Access: "readwrite"},
		{Path: "docs", Access: "readonly"},
	}
	cfg := defaultConfig()
	cfg.Agent.SubAgent.Grants = valid
	if err := Validate(cfg); err != nil {
		t.Fatalf("disjoint grants should be valid: %v", err)
	}

	bad := map[string][]GrantConfig{
		"absolute":    {{Path: "/etc", Access: "readwrite"}},
		"root":        {{Path: ".", Access: "readwrite"}},
		"escape":      {{Path: "../outside", Access: "readwrite"}},
		"access":      {{Path: "src", Access: "write"}},
		"overlap":     {{Path: "src", Access: "readwrite"}, {Path: "src/internal", Access: "readonly"}},
		"same":        {{Path: "src", Access: "readwrite"}, {Path: "src", Access: "readonly"}},
		"trailing":    {{Path: "src/", Access: "readwrite"}},
		"empty route": {{Path: "", Access: "readwrite"}},
	}
	for name, grants := range bad {
		t.Run(name, func(t *testing.T) {
			cfg := defaultConfig()
			cfg.Agent.SubAgent.Grants = grants
			if err := Validate(cfg); err == nil {
				t.Fatalf("grants %+v should be rejected", grants)
			}
		})
	}

	cfg = defaultConfig()
	cfg.Agent.SubAgent.Roles = map[string]RoleConfig{
		"developer": {Grants: []GrantConfig{{Path: "src", Access: "readwrite"}, {Path: "src/x", Access: "readonly"}}},
	}
	if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "roles.developer.grants") {
		t.Fatalf("per-role overlap must be rejected with the key named, got %v", err)
	}
}

// TestValidatePrunePressureFractionRange pins the accepted domain of
// `prune_pressure_fraction` (yaah-waxn.3): 0 means "use the default" and a
// negative value is the explicit "gate off" sentinel, so neither is an error.
// A fraction above 1 names a payload larger than the window, which no request
// can reach. Above (or equal to) the compaction threshold is also refused:
// compaction runs first, so the pruner would never fire — a dead knob is
// rejected at startup rather than documented and forgotten. That bound is
// relative to the configured threshold, not a fixed 0.5.
func TestValidatePrunePressureFractionRange(t *testing.T) {
	cases := []struct {
		name      string
		fraction  float64
		threshold float64 // 0 = leave the compaction default (0.5)
		wantErr   bool
	}{
		{"zero-is-default", 0, 0, false},
		{"below-compaction", 0.35, 0, false},
		{"at-compaction-threshold", 0.5, 0, true},
		{"whole-window", 1, 0, true},
		{"negative-disables-gate", -1, 0, false},
		{"above-window", 1.5, 0, true},
		{"above-raised-threshold-is-fine", 0.6, 0.7, false},
		{"below-lowered-threshold-is-refused", 0.45, 0.4, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := defaultConfig()
			cfg.Agent.Default.PrunePressureFraction = tc.fraction
			if tc.threshold > 0 {
				cfg.Agent.Default.CompactionThreshold = tc.threshold
			}
			err := Validate(cfg)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("fraction %v should be valid: %v", tc.fraction, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("fraction %v should be rejected", tc.fraction)
			}
			if !strings.Contains(err.Error(), "prune_pressure_fraction") {
				t.Errorf("expected prune_pressure_fraction error, got %v", err)
			}
		})
	}
}
