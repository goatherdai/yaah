package yaah

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/instructions"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/prompts"
)

// The Memory Guidelines bullets, split by which tools they name. A session
// that holds only the readers must not be shown the writer bullets, or the
// prompt advertises tools absent from the request.
var (
	memoryRecallBullets = []string{
		`- Use memory_search to find relevant memories before answering personal/project questions. It uses semantic vector search when an embedding model is configured (understands paraphrases and meaning, not just keywords) and falls back to keyword full-text matching when semantic recall is unavailable, fails, or returns no candidates — each result names the path that ran. A tag filters by category but selects keyword-only matching and withdraws semantic recall, so omit the tag when searching by paraphrase; an empty query lists the most recent entries instead of searching. Results default to cross-session facts; pass scope "session" (or "all") to also reach atoms distilled from earlier conversations.`,
		`- When the user asks about past conversations or session history, use memory_search_sessions with an empty query to list recent transcripts.`,
	}
	memoryWriteBullets = []string{
		`- Use memory_add to save important facts. Always include a tags array (e.g., ["user_info"], ["preferences"], ["project:yaah"], ["decision"]).`,
		`- Use memory_update to correct stale facts (requires the memory ID). Use memory_delete to remove incorrect memories.`,
		`- To correct a fact whose *claim* changed rather than its wording, prefer memory_add with supersedes set to the old atom's ID: the old atom is kept for audit, marked superseded, and drops out of recall.`,
		`- Use memory_promote to move a session atom into the global tier once it proves to outlive the conversation it came from.`,
		`- At the end of a conversation or when the user says goodbye, use memory_add to save a 2-3 line summary of key discussion points with tag ["session_summary"].`,
	}
	// Names no tool and claims no reason. Writers can be absent because the
	// session is one-shot, or because an agents.default.tools allowlist
	// refused one at registration — the bullet has to be true in both, so it
	// states the boundary without asserting which caused it.
	memoryRecallOnlyBullet = `- This session can recall memories but cannot save any: no memory write tools are registered. Do not attempt to persist findings.`
)

// memoryGuidanceBlock renders the Memory Guidelines section for what the
// session actually registered. Empty when it registered nothing, or when the
// session is a resume (the guidelines were already in the original prompt).
func memoryGuidanceBlock(g prompts.MemoryGuidance, resumeSessionID string) string {
	if resumeSessionID != "" || (!g.Recall && !g.Writers) {
		return ""
	}
	var bullets []string
	if g.Recall {
		bullets = append(bullets, memoryRecallBullets...)
	}
	switch {
	case g.Writers:
		bullets = append(bullets, memoryWriteBullets...)
	case g.Recall:
		bullets = append(bullets, memoryRecallOnlyBullet)
	}
	return "\n## Memory Guidelines\n" + strings.Join(bullets, "\n")
}

// storeHasRecall reports whether db holds anything a read-only memory tool
// could return: a live memory entry, or a past session message
// (memory_search_sessions searches the messages table, not the memory one).
//
// An empty store makes the readers dead weight, and that is exactly the state
// a fresh YAAH_HOME is in — CI, benchmarks, a throwaway container. Gating on
// it keeps the full schema saving there while preserving recall for a one-shot
// run against a populated store (yaah-zx18).
//
// Messages are counted, not session rows. Wiring creates this session's own
// row later on, with no one-shot guard, so counting rows would make the probe
// permanently true for any YAAH_HOME that had ever been used — and a row
// written by a run that produced no messages recalls nothing, because
// memory_search_sessions skips message-less sessions. Counting messages also
// keeps this safe to call before the session's own row exists.
func storeHasRecall(db *memory.DB) bool {
	if db == nil {
		return false
	}
	if n, err := db.CountMemories(memory.ScopeAll); err == nil && n > 0 {
		return true
	}
	n, err := db.CountMessages()
	return err == nil && n > 0
}

// buildSystemPrompt assembles the main-session base system prompt from
// config, environment, instructions, and memory. When db is non-nil,
// stored memories are loaded into the prompt layers. Memory guidelines
// are appended for fresh sessions (resumeSessionID == "") only, and only
// for the tools mem says are actually registered — the caller derives it
// from the registry, so the prompt can never advertise a tool that is not
// in the request. persona is the resolved orchestrator persona: layer-mode
// bodies render after the embedded identity; a `system: replace` persona
// binds its body as the identity layer instead (see buildMarkedPrompt).
// The default build persona's empty body leaves the prompt byte-identical.
//
// The returned systemPrompt is the main-session base prompt (clean of
// top-level directives). The caller derives mainPrompt by injecting
// directives. Sub-agents get their own lean base from
// buildSubAgentBasePrompt instead of this one.
func buildSystemPrompt(cfg *config.Config, cwd string, db *memory.DB, resumeSessionID string, mem prompts.MemoryGuidance, persona subagent.Persona) string {
	base, _ := buildSystemPromptMarked(cfg, cwd, db, resumeSessionID, mem, persona)
	return base
}

// buildSystemPromptMarked is buildSystemPrompt plus the identity anchor
// BuildMarked returns: the byte offset just past the identity block, the
// point every after-identity injection anchors on. The prompt bytes are
// identical to buildSystemPrompt's — the anchor travels beside them, never
// inside them.
//
// persona is the resolved orchestrator persona (yaah-21uk.6, threaded
// from lc.persona): under the default layering its body renders as its
// own layer immediately after the identity, before the environment —
// and after the identity anchor, so directives injected at the anchor
// keep landing between the identity and the persona. The default build
// persona carries an empty body, which omits the layer entirely and
// leaves the prompt byte-identical to the pre-persona assembly.
func buildSystemPromptMarked(cfg *config.Config, cwd string, db *memory.DB, resumeSessionID string, mem prompts.MemoryGuidance, persona subagent.Persona) (string, int) {
	return buildMarkedPrompt(orchestratorPromptLayers(cfg, cwd, db), resumeSessionID, mem, persona)
}

// orchestratorPromptLayers assembles the persona-independent prompt
// layers the main-session system prompt renders from (yaah-21uk.12): the
// identity, environment, dispatch line, user/project context, and the
// memory snapshot. The wiring retains the struct on the session, so a
// mid-session persona switch rebinds only the Persona field and
// re-renders: the memory snapshot and the environment stay byte-frozen
// across switches, which is the desired semantics — a switch moves the
// identity the orchestrator runs as, not what it knows.
func orchestratorPromptLayers(cfg *config.Config, cwd string, db *memory.DB) prompts.Layers {
	return prompts.Layers{
		Identity:               prompts.IdentityPrompt,
		Environment:            prompts.DetectEnvironment(cwd),
		SubAgentDispatch:       subAgentDispatchLine(cfg),
		UserContext:            prompts.LoadUserContext(config.HomeDir()),
		Project:                instructions.FormatForSystem(instructions.Load(cwd, instructions.WorktreeRoot(cwd))),
		MaxSubAgentConcurrency: cfg.Agent.SubAgent.MaxConcurrency,
		Memory:                 memoryLayer(db),
	}
}

// buildMarkedPrompt renders the layered prompt with the session persona
// bound in, plus the identity anchor BuildMarked returns. The default
// layering binds the body into the persona layer. Under `system: replace`
// (parity W2) the persona body IS the identity layer instead: it replaces
// the embedded identity, every other layer —
// environment, dispatch line, user/project context, memory, skills —
// renders as before, and the anchor moves to the end of the replaced
// identity so directive injection at the anchor lands after it. A
// replace persona with an empty body keeps the embedded identity: there
// is nothing to replace it with, and an empty system prompt would break
// every downstream layer's framing. The memory-guidance block (fresh
// sessions only) is appended outside the layers, exactly as
// buildSystemPromptMarked has always done.
func buildMarkedPrompt(layers prompts.Layers, resumeSessionID string, mem prompts.MemoryGuidance, persona subagent.Persona) (string, int) {
	if persona.SystemReplace {
		if body := strings.TrimSpace(persona.Body); body != "" {
			layers.Identity = body
			layers.Persona = ""
		}
	} else {
		layers.Persona = persona.Body
	}
	base, identityEnd := prompts.BuildMarked(layers)
	return base + memoryGuidanceBlock(mem, resumeSessionID), identityEnd
}

// subAgentDispatchLine describes the resolved sub-agent dispatch defaults
// in the orchestrator's environment block. Without it, any sub-agent
// provider failure sends the orchestrator to stale memory or endpoint
// probing to discover which provider actually served the dispatch.
func subAgentDispatchLine(cfg *config.Config) string {
	sc := cfg.Agent.SubAgent
	provider := sc.Provider
	// A configured-but-unknown or unusable name is ignored at dispatch
	// (engine.ResolveSubAgent returns nil and sub-agents inherit the planner),
	// so report what will actually run rather than the dangling name.
	modelOverrideHonored := true
	if provider == "" {
		provider = engine.ResolveProviderName(cfg)
	} else if !providerUsable(cfg, provider) {
		provider = engine.ResolveProviderName(cfg)
		modelOverrideHonored = false
	}
	model := sc.Model
	if model == "" || !modelOverrideHonored {
		model = engine.ResolveModel(cfg)
	}
	if model == "" {
		model = "(unset)"
	}
	line := fmt.Sprintf("Sub-agent dispatch: provider=%s model=%s", provider, model)
	if sc.MaxConcurrency > 0 {
		line += fmt.Sprintf(" max_concurrency=%d", sc.MaxConcurrency)
	}
	if sc.DefaultTimeout > 0 {
		line += fmt.Sprintf(" default_timeout=%ds", sc.DefaultTimeout)
	}
	if p, ok := cfg.Providers[provider]; ok && p.MaxTokens > 0 {
		line += fmt.Sprintf(" max_tokens=%d", p.MaxTokens)
	}
	return line + ". Per-role overrides may change provider or model."
}

// providerUsable mirrors engine.MakeProvider's cheap gate: a provider entry can
// actually be constructed when it has OAuth, a real API key, or a keyless
// local endpoint. This keeps the dispatch line from advertising a dangling
// entry, and shares the credential predicate with engine.MakeProvider and doctor
// (config.Provider.HasCredential) so the three cannot drift.
func providerUsable(cfg *config.Config, name string) bool {
	p, ok := cfg.Providers[name]
	if !ok {
		return false
	}
	r := config.Resolve(p)
	return r.Auth == "oauth" || p.HasCredential()
}

// buildMainPrompt derives the top-level agent prompt from the system prompt
// by injecting session directives after the identity block. The systemPrompt
// stays clean so child sub-agent prompts never inherit top-level directives.
// identityEnd is the anchor buildSystemPromptMarked returned for
// systemPrompt; it keeps the block anchored when the identity is not the
// embedded default.
//
// The old tool quick-reference card is gone (yaah-w8x): it re-rendered every
// registered tool's name, signature, and description that the request's
// tools array already carries — ~3.4K tokens of pure duplication per call.
// The schemas are the single source of tool truth on the wire.
func buildMainPrompt(cfg *config.Config, opts SessionOptions, systemPrompt string, identityEnd int) string {
	return prompts.InjectAfterIdentityAt(systemPrompt, identityEnd, resolveDirectives(cfg, opts))
}

// identityAnchorFor locates the identity block's end inside an already
// assembled prompt without assuming the assembly of the day: the embedded
// identity when the prompt carries it (substring-anchored), else — under
// `system: replace` — the persona body when the prompt still leads with
// today's body bytes. It exists for resume: the session's stored prompt can
// represent a replaced identity whose role file has since changed, and
// reusing an anchor derived from TODAY's fresh assembly would point inside
// the stored identity. -1 is honest, not a failure: InjectAfterIdentityAt
// falls back to appending at the prompt end, which is visible and
// directionless rather than a directive injected mid-identity-block.
func identityAnchorFor(prompt string, persona subagent.Persona) int {
	if identity := strings.TrimSpace(prompts.IdentityPrompt); identity != "" {
		if i := strings.Index(prompt, identity); i >= 0 {
			return i + len(identity)
		}
	}
	// Under `system: replace` the identity is the persona body: the check
	// is gated on the flag so a plain prompt that merely starts with the
	// same text is not mistaken for a replaced identity.
	if persona.SystemReplace {
		if body := strings.TrimSpace(persona.Body); body != "" && strings.HasPrefix(prompt, body) {
			return len(body)
		}
	}
	return -1
}

// buildSubAgentBasePrompt assembles the lean base prompt handed to every
// dispatched sub-agent: the sub-agent identity, user context, project
// instructions, and stored memories. It deliberately omits the main
// identity (sub-agent orchestration guidance the sub-agent cannot act
// on), the sub-agent concurrency limit, and memory tool guidelines
// (sub-agent roles carry no memory tools). The runner prepends the
// environment header and appends role guidance, contract, and escalation
// rules on top of this base.
func buildSubAgentBasePrompt(cwd string, db *memory.DB) string {
	layers := prompts.Layers{
		Identity:    prompts.SubAgentIdentityPrompt,
		UserContext: prompts.LoadUserContext(config.HomeDir()),
		Project:     instructions.FormatForSystem(instructions.Load(cwd, instructions.WorktreeRoot(cwd))),
		Memory:      memoryLayer(db),
	}
	return prompts.Build(layers)
}

// memoryLayer loads stored memories (excluding user_info entries) from db
// into a prompt layer. Returns "" when db is nil or nothing is loadable.
func memoryLayer(db *memory.DB) string {
	if db == nil {
		return ""
	}
	entries, err := db.ListMemory(50)
	if err != nil || len(entries) == 0 {
		return ""
	}
	var memLines []string
	for _, entry := range entries {
		if strings.Contains(entry.Tags, `"user_info"`) {
			continue
		}
		memLines = append(memLines, "- "+entry.Text)
	}
	if len(memLines) == 0 {
		return ""
	}
	return "You have the following stored information about the user and project:\n" + strings.Join(memLines, "\n")
}
