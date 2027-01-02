package yaah

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/engine"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/instructions"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/subagent"
)

func TestSubAgentDispatchLine_UnknownProviderFallsBack(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.Provider{"zai": {}},
		Agent: config.AgentConfig{
			Default: config.Defaults{Provider: "zai", Model: "GLM-5.3"},
			SubAgent: config.SubAgentConfig{
				Provider: "typo",
				Model:    "GLM-5.3-Flash",
			},
		},
	}

	got := engine.SubAgentDispatchLine(cfg)
	if !strings.Contains(got, "provider=zai") {
		t.Errorf("dangling provider should fall back to the planner: %s", got)
	}
	if strings.Contains(got, "typo") {
		t.Errorf("dispatch line must not name an unusable provider: %s", got)
	}
	if !strings.Contains(got, "model=GLM-5.3") || strings.Contains(got, "GLM-5.3-Flash") {
		t.Errorf("dangling provider must also drop the sub-agent model override: %s", got)
	}
}

func TestSubAgentDispatchLine(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.Provider{"zai": {MaxTokens: 16384}},
		Agent: config.AgentConfig{
			Default: config.Defaults{Provider: "zai", Model: "GLM-5.3"},
			SubAgent: config.SubAgentConfig{
				Model:          "GLM-5.3-Flash",
				MaxConcurrency: 5,
				DefaultTimeout: 600,
			},
		},
	}

	got := engine.SubAgentDispatchLine(cfg)
	for _, want := range []string{
		"provider=zai",
		"model=GLM-5.3-Flash",
		"max_concurrency=5",
		"default_timeout=600s",
		"max_tokens=16384",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dispatch line missing %q: %s", want, got)
		}
	}
}

func TestBuildSubAgentBasePrompt_LeanIdentity(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())

	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "AGENTS.md"), []byte("Project rule: prefer table-driven tests."), 0o644); err != nil {
		t.Fatal(err)
	}

	got := engine.BuildSubAgentBasePrompt(cwd, nil)

	if !strings.Contains(got, "You are a yaah sub-agent") {
		t.Errorf("missing sub-agent identity:\n%s", got)
	}
	// These live in the orchestrator identity; the sub-agent base must never
	// embed it, whatever the builder wiring looks like. A tool name would be a
	// weak marker here — the base prompt embeds AGENTS.md and memory facts, so
	// any common English word ("delegate") can appear legitimately. The
	// orchestrator-only guidance sentence is the distinctive thing to ban.
	for _, banned := range []string{
		prompts.IdentityPrompt,
		"most expensive resource",
		"list_subagents",
	} {
		if strings.Contains(got, banned) {
			t.Errorf("sub-agent base must not contain %q:\n%s", banned, got)
		}
	}
	if !strings.Contains(got, "Project rule: prefer table-driven tests.") {
		t.Errorf("sub-agent base must carry project AGENTS.md content:\n%s", got)
	}
}

func TestBuildSubAgentBasePrompt_CarriesUserContext(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "AGENTS.md"), []byte("User rule: no emoji in responses."), 0o644); err != nil {
		t.Fatal(err)
	}

	got := engine.BuildSubAgentBasePrompt(t.TempDir(), nil)

	if !strings.Contains(got, "User rule: no emoji in responses.") {
		t.Errorf("sub-agent base must carry user AGENTS.md content:\n%s", got)
	}
}

func TestBuildSubAgentBasePrompt_MemoryFactsWithoutToolGuidelines(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())

	db, err := memory.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.AddMemory(memory.Entry{
		Text: "the widget config lives in configs/widget.yaml",
		Tags: `["project:probe"]`,
	}); err != nil {
		t.Fatal(err)
	}

	got := engine.BuildSubAgentBasePrompt(t.TempDir(), db)

	if !strings.Contains(got, "the widget config lives in configs/widget.yaml") {
		t.Errorf("sub-agent base must carry stored memory facts:\n%s", got)
	}
	// The main-session builder appends memory-tool guidelines when the
	// session registered the memory tools; the sub-agent base must carry
	// the facts but not the guidelines, since no sub-agent role has memory
	// tools.
	for _, banned := range []string{"Memory Guidelines", "memory_add", "memory_search"} {
		if strings.Contains(got, banned) {
			t.Errorf("sub-agent base must not contain memory-tool guidance %q:\n%s", banned, got)
		}
	}
}

// TestBuildSystemPrompt_MemoryGuidelinesGatedOnTools pins the invariant
// the wiring relies on: the Memory Guidelines block advertises exactly the
// memory tools the session registered. A one-shot session against an empty
// store gets neither half, so the prompt cannot tell the model to call
// memory_add in a run that has no memory tools — and pays no tokens for
// the block.
func TestBuildSystemPrompt_MemoryGuidelinesGatedOnTools(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())

	cfg := &config.Config{
		Providers: map[string]config.Provider{"zai": {}},
		Agent: config.AgentConfig{
			Default: config.Defaults{Provider: "zai", Model: "GLM-5.3"},
		},
	}
	dir := t.TempDir()

	full := prompts.MemoryGuidance{Recall: true, Writers: true}
	withTools := engine.BuildSystemPrompt(cfg, dir, nil, "", full, subagent.Persona{})
	if !strings.Contains(withTools, "## Memory Guidelines") {
		t.Error("a session with memory tools must carry the Memory Guidelines block")
	}
	for _, want := range []string{"memory_search", "memory_add", "memory_promote"} {
		if !strings.Contains(withTools, want) {
			t.Errorf("full guidance must name %q", want)
		}
	}
	if strings.Contains(withTools, "cannot save") {
		t.Error("a session with the writers must not be told it cannot save")
	}

	none := prompts.MemoryGuidance{}
	withoutTools := engine.BuildSystemPrompt(cfg, dir, nil, "", none, subagent.Persona{})
	for _, banned := range []string{"## Memory Guidelines", "memory_add", "memory_search", "memory_promote"} {
		if strings.Contains(withoutTools, banned) {
			t.Errorf("a session without memory tools must not advertise %q", banned)
		}
	}

	// A resumed session never gets the guidelines even with the tools
	// registered — the pre-existing rule, unchanged by the gate.
	resumed := engine.BuildSystemPrompt(cfg, dir, nil, "sess-123", full, subagent.Persona{})
	if strings.Contains(resumed, "## Memory Guidelines") {
		t.Error("a resumed session must not re-append the Memory Guidelines block")
	}
}

// TestBuildSystemPrompt_MemoryGuidelinesRecallOnly pins the yaah-zx18 split:
// a one-shot run against a populated store keeps the readers, so the prompt
// carries the recall bullets and the "cannot save" boundary — and names no
// writer tool, because none is in the request.
func TestBuildSystemPrompt_MemoryGuidelinesRecallOnly(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())

	cfg := &config.Config{
		Providers: map[string]config.Provider{"zai": {}},
		Agent: config.AgentConfig{
			Default: config.Defaults{Provider: "zai", Model: "GLM-5.3"},
		},
	}

	got := engine.BuildSystemPrompt(cfg, t.TempDir(), nil, "", prompts.MemoryGuidance{Recall: true}, subagent.Persona{})

	if !strings.Contains(got, "## Memory Guidelines") {
		t.Fatal("a recall-only session still needs the guidelines heading")
	}
	for _, want := range []string{"memory_search", "memory_search_sessions"} {
		if !strings.Contains(got, want) {
			t.Errorf("recall-only guidance must name %q", want)
		}
	}
	for _, banned := range []string{"memory_add", "memory_update", "memory_delete", "memory_promote"} {
		if strings.Contains(got, banned) {
			t.Errorf("recall-only guidance must not advertise %q", banned)
		}
	}
	// The model is told the boundary rather than left to discover it by
	// calling a writer that is not there.
	if !strings.Contains(got, "cannot save") {
		t.Error("a recall-only session must be told it cannot persist")
	}
}

// TestStoreHasRecall pins the probe that decides whether a one-shot session
// keeps the read-only memory tools. An empty store has nothing to recall, so
// the readers are dead weight there — and that is what preserves the measured
// benchmark floor, since a bench container starts with a fresh YAAH_HOME.
func TestStoreHasRecall(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())

	if engine.StoreHasRecall(nil) {
		t.Error("a nil database has nothing to recall")
	}

	db, err := memory.Open(filepath.Join(t.TempDir(), "empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	if engine.StoreHasRecall(db) {
		t.Error("a fresh store has nothing to recall; this is the case the bench floor depends on")
	}
	if err := db.AddMemory(memory.Entry{Text: "the widget config lives in configs/widget.yaml", Tags: `["project:probe"]`}); err != nil {
		t.Fatal(err)
	}
	if !engine.StoreHasRecall(db) {
		t.Error("a store holding a memory entry has something to recall")
	}
	db.Close()

	// memory_search_sessions searches the messages table, not the memory
	// one. A session ROW is not enough: wiring creates this session's own
	// row before any turn runs, so counting rows would make the probe
	// permanently true for any YAAH_HOME that had ever been used — and a row
	// with no messages recalls nothing, since the tool skips message-less
	// sessions. This is the case the empty-store gate depends on.
	sess, err := memory.Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.CreateSession(memory.Session{ID: "sess-1", StartedAt: 1, CWD: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if engine.StoreHasRecall(sess) {
		t.Error("a session row with no messages recalls nothing; counting rows would leave the gate permanently open after any first run")
	}
	if err := sess.AddMessage(memory.Message{SessionID: "sess-1", Idx: 0, Role: "user", Content: "where does the widget config live?", Timestamp: 1}); err != nil {
		t.Fatal(err)
	}
	if !engine.StoreHasRecall(sess) {
		t.Error("a store holding a past transcript has something to recall")
	}
}

// The anchor threads through buildMainPrompt so a non-default identity (an
// upcoming custom persona) keeps the directives block immediately after the
// identity rather than falling to the end-of-prompt append.
func TestBuildMainPrompt_CustomIdentityAnchor(t *testing.T) {
	custom := "BESPOKE ORCHESTRATOR PERSONA"
	systemPrompt := custom + "\n\n## Environment\nOS: test"
	opts := SessionOptions{DirectiveOverrides: []string{"always run tests"}}

	got := engine.BuildMainPrompt(&config.Config{}, opts, systemPrompt, len(custom))
	want := custom + "\n\n" + prompts.FormatDirectives([]string{"always run tests"}) + "\n\n## Environment\nOS: test"
	if got != want {
		t.Fatalf("buildMainPrompt misplaced the directives block:\n got %q\nwant %q", got, want)
	}
}

// Byte-compatibility gate at the composition root (yaah-21uk, extended for
// yaah-21uk.6): the anchor-threaded derivation must produce byte-for-byte
// what the legacy substring-search derivation produces for the default
// embedded identity — the anchor travels beside the prompt bytes, never
// inside them — and binding the session persona must change nothing for the
// default build persona, whose body is empty: the seam-threaded prompt is
// compared against the pre-persona layer assembly rebuilt right here.
func TestBuildMainPrompt_DefaultIdentityByteCompat(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())

	cfg := &config.Config{
		Providers: map[string]config.Provider{"zai": {}},
		Agent: config.AgentConfig{
			Default: config.Defaults{Provider: "zai", Model: "GLM-5.3", Directives: []string{"always run tests"}},
		},
	}
	dir := t.TempDir()
	mem := prompts.MemoryGuidance{Recall: true, Writers: true}

	// The persona a default session binds, resolved the way wiring does
	// (after buildWorkspace rebuilds the registry). Its body is empty, so
	// the persona layer must be omitted entirely.
	p, ok := subagent.NewRoleRegistry().ResolvePersona(subagent.BuildPersonaName)
	if !ok {
		t.Fatal("the built-in build persona must resolve")
	}
	if p.Body != "" {
		t.Fatalf("the build persona carries a body %q; this gate pins byte-identity for an empty body and must be revisited", p.Body)
	}

	// The pre-yaah-21uk.6 assembly, rebuilt exactly as
	// engine.BuildSystemPromptMarked built it before the persona layer existed.
	// The memory-guidance append is unchanged, so the expected bytes add it
	// the same way.
	legacy := prompts.Layers{
		Identity:               prompts.IdentityPrompt,
		Environment:            prompts.DetectEnvironment(dir),
		SubAgentDispatch:       engine.SubAgentDispatchLine(cfg),
		UserContext:            prompts.LoadUserContext(config.HomeDir()),
		Project:                instructions.FormatForSystem(instructions.Load(dir, instructions.WorktreeRoot(dir))),
		MaxSubAgentConcurrency: cfg.Agent.SubAgent.MaxConcurrency,
		Memory:                 engine.MemoryLayer(nil),
	}
	wantBase, wantEnd := prompts.BuildMarked(legacy)
	want := wantBase + engine.MemoryGuidanceBlock(mem, "")

	sp, end := engine.BuildSystemPromptMarked(cfg, dir, nil, "", mem, p)
	if sp != want || end != wantEnd {
		t.Fatalf("the persona seam changed the default prompt bytes:\n got  %q (anchor %d)\n want %q (anchor %d)", sp, end, want, wantEnd)
	}
	if sp != engine.BuildSystemPrompt(cfg, dir, nil, "", mem, p) {
		t.Fatal("engine.BuildSystemPromptMarked diverged from buildSystemPrompt; the anchor must travel beside the bytes")
	}
	got := engine.BuildMainPrompt(cfg, SessionOptions{}, sp, end)
	wantMain := prompts.InjectAfterIdentity(want, engine.ResolveDirectives(cfg, SessionOptions{}))
	if got != wantMain {
		t.Fatal("anchor-threaded main prompt diverged from the legacy substring-search derivation")
	}
}

// A persona with a body renders as its own layer between the identity and
// the environment, the anchor stays just past the identity, and the
// directives buildMainPrompt injects at the anchor land before the persona
// body (yaah-21uk.6). Ordering assertions, not byte pins: the exact bytes
// are pinned at the prompts level
// (TestInjectAfterIdentityAt_PersonaSitsAfterInjections) and through the
// legacy-vs-anchor byte-compat gate above.
func TestBuildSystemPromptMarked_NonDefaultPersonaLayer(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())

	cfg := &config.Config{
		Providers: map[string]config.Provider{"zai": {}},
		Agent: config.AgentConfig{
			Default: config.Defaults{Provider: "zai", Model: "GLM-5.3"},
		},
	}
	dir := t.TempDir()
	const body = "ORCHESTRATOR PERSONA BODY: plan before acting."

	sp, end := engine.BuildSystemPromptMarked(cfg, dir, nil, "", prompts.MemoryGuidance{}, subagent.Persona{Body: body})

	identity := strings.TrimSpace(prompts.IdentityPrompt)
	if sp[:end] != identity {
		t.Fatalf("prompt[:anchor] = %q; want the identity — the anchor must stay just past the identity block", sp[:end])
	}
	idxPersona := strings.Index(sp, body)
	idxEnv := strings.Index(sp, "## Environment")
	if idxPersona <= end || idxEnv < 0 || idxPersona > idxEnv {
		t.Fatalf("persona must render between the identity and the environment: anchor=%d persona=%d environment=%d", end, idxPersona, idxEnv)
	}
	if between := sp[end:idxPersona]; strings.Contains(between, "## Environment") || strings.Contains(between, "Sub-agent dispatch:") {
		t.Errorf("nothing may sit between the identity and its persona layer: %q", between)
	}

	// The directives injected at the anchor — what buildMainPrompt does at
	// construction and the mode directive repeats per run — must land
	// before the persona body.
	opts := SessionOptions{DirectiveOverrides: []string{"always run tests"}}
	got := engine.BuildMainPrompt(cfg, opts, sp, end)
	block := prompts.FormatDirectives([]string{"always run tests"})
	idxDirs := strings.Index(got, block)
	idxPersonaIn := strings.Index(got, body)
	if idxDirs <= end || idxDirs > idxPersonaIn {
		t.Fatalf("directives must land between the identity and the persona: anchor=%d directives=%d persona=%d", end, idxDirs, idxPersonaIn)
	}
}

// The persona body flows only into the orchestrator prompt
// (engine.BuildSystemPromptMarked): buildSubAgentBasePrompt takes no persona and
// must never carry the orchestrator's persona guidance (yaah-21uk.6).
func TestBuildSubAgentBasePrompt_NeverCarriesOrchestratorPersona(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())
	cwd := t.TempDir()

	const body = "ORCHESTRATOR PERSONA BODY: special orchestrator guidance."
	sp, _ := engine.BuildSystemPromptMarked(&config.Config{}, cwd, nil, "", prompts.MemoryGuidance{}, subagent.Persona{Body: body})
	if !strings.Contains(sp, body) {
		t.Fatalf("orchestrator prompt must carry the persona body:\n%s", sp)
	}

	if got := engine.BuildSubAgentBasePrompt(cwd, nil); strings.Contains(got, body) {
		t.Errorf("sub-agent base must not carry the orchestrator persona body:\n%s", got)
	}
}

// TestBuildMarkedPrompt_ReplacePersonaBindsIdentity pins the `system:
// replace` binding (parity W2): the persona body replaces the embedded
// identity as the prompt's leading layer, the anchor follows the replaced
// identity, the embedded identity text is gone, and directives injected at
// the anchor land after the replaced identity — never at the prompt end.
func TestBuildMarkedPrompt_ReplacePersonaBindsIdentity(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())

	cfg := &config.Config{}
	const body = "REPLACED IDENTITY: the session runs as this text alone."
	layers := prompts.Layers{
		Identity:    prompts.IdentityPrompt,
		Environment: prompts.DetectEnvironment(t.TempDir()),
	}
	persona := subagent.Persona{Name: "replacer", Body: body, SystemReplace: true}

	sp, end := engine.BuildMarkedPrompt(layers, "", prompts.MemoryGuidance{}, persona)

	if !strings.HasPrefix(sp, body) {
		t.Fatalf("a replace persona's body must lead the prompt:\n%q", sp[:min(len(sp), 120)])
	}
	if sp[:end] != body {
		t.Fatalf("the anchor must sit just past the replaced identity: end=%d body=%d", end, len(body))
	}
	if strings.Contains(sp, strings.TrimSpace(prompts.IdentityPrompt)) {
		t.Error("the replaced prompt must not carry the embedded identity text")
	}
	if !strings.Contains(sp, "## Environment") {
		t.Error("environment must still layer after the replaced identity")
	}

	// Directives injected at the anchor — what the main prompt derives —
	// land at the replaced identity's end (header), with the list item
	// after the block preamble and before the next layer.
	got := engine.BuildMainPrompt(cfg, SessionOptions{DirectiveOverrides: []string{"always run tests"}}, sp, end)
	header := prompts.FormatDirectives([]string{"always run tests"})
	idxHead := strings.Index(got, header)
	if idxHead < 0 || idxHead != end+2 {
		t.Fatalf("directives must land directly at the replaced identity's end: header=%d end=%d", idxHead, end)
	}
	idxEnv := strings.Index(got, "## Environment")
	if idxEnv < 0 || idxEnv < idxHead {
		t.Fatalf("directives must sit before the next layer: header=%d environment=%d", idxHead, idxEnv)
	}
}

// TestBuildMarkedPrompt_ReplaceEmptyBodyKeepsEmbeddedIdentity pins the
// guard: a replace persona with an empty body has nothing to swap in, so
// the embedded identity stays and the prompt is byte-identical to a plain
// layer-mode build with the same (empty) body.
func TestBuildMarkedPrompt_ReplaceEmptyBodyKeepsEmbeddedIdentity(t *testing.T) {
	layers := prompts.Layers{Identity: prompts.IdentityPrompt, Environment: "env layer"}

	replace, _ := engine.BuildMarkedPrompt(layers, "", prompts.MemoryGuidance{}, subagent.Persona{SystemReplace: true, Body: "   "})
	layered, _ := engine.BuildMarkedPrompt(layers, "", prompts.MemoryGuidance{}, subagent.Persona{})
	if replace != layered {
		t.Fatalf("an empty replace body must keep the embedded identity:\n got  %q\n want %q", replace, layered)
	}
}
