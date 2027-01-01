package yaah

import (
	"path/filepath"
	"testing"

	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/memory"
)

// personaTestRegistry installs a registry with one primary-capable
// persona ("planner", mode all) and one delegate-only role ("grunt"),
// restoring the previous registry afterwards.
func personaTestRegistry(t *testing.T) {
	t.Helper()
	reg := subagent.NewRoleRegistry()
	if err := reg.LoadBytes(map[string][]byte{
		"planner.md": []byte("---\nname: Planner\nmode: all\ntools: [read]\ndescription: plans changes\n---\nplan body"),
		"grunt.md":   []byte("---\nname: Grunt\nmode: subagent\ntools: [bash]\ndescription: does work\n---\nwork body"),
	}); err != nil {
		t.Fatalf("LoadBytes: %v", err)
	}
	saved := subagent.DefaultRegistry()
	subagent.SetDefaultRoleRegistry(reg)
	t.Cleanup(func() { subagent.SetDefaultRoleRegistry(saved) })
}

// TestRestoreTranscriptPersistsPersonaAtCreation pins the write half of
// yaah-21uk.9 through the real creation site: a fresh session's row
// carries the resolved persona's name, so a later resume can restore
// budget and belt from the session's own selection.
func TestRestoreTranscriptPersistsPersonaAtCreation(t *testing.T) {
	personaTestRegistry(t)

	tests := []struct {
		name        string
		configured  string
		wantPersona string
	}{
		{"configured persona persists", "planner", "planner"},
		{"unset config persists build", "", subagent.BuildPersonaName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, err := memory.Open(filepath.Join(t.TempDir(), "create.db"))
			if err != nil {
				t.Fatalf("memory.Open() error: %v", err)
			}
			t.Cleanup(func() { db.Close() })

			cfg := &config.Config{Agent: config.AgentConfig{Default: config.Defaults{Agent: tt.configured}}}
			lc := &sessionConfig{
				modelName: "test-model",
				persona:   engine.ResolveSessionPersona("agents.default.agent", cfg.Agent.Default.Agent),
			}
			st := &loopInfraStage{}
			tr := &toolRegistryStage{db: db}
			mcps := &mcpSkillsStage{systemPrompt: "ASSEMBLED PROMPT", identityEnd: 3}

			if err := restoreTranscript(st, cfg, SessionOptions{}, lc, &workspaceStage{cwd: t.TempDir()}, tr, mcps); err != nil {
				t.Fatalf("restoreTranscript() error: %v", err)
			}
			if st.sessionID == "" {
				t.Fatal("restoreTranscript produced no session id")
			}
			row, err := db.GetSession(st.sessionID)
			if err != nil {
				t.Fatalf("GetSession(%q) error: %v", st.sessionID, err)
			}
			if row.Persona != tt.wantPersona {
				t.Fatalf("created row persona = %q; want %q (the resolved persona persisted at creation)", row.Persona, tt.wantPersona)
			}
			if row.SystemPrompt != "ASSEMBLED PROMPT" {
				t.Errorf("created row system prompt = %q; want the assembled prompt", row.SystemPrompt)
			}
		})
	}
}
