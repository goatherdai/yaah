package engine

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/subagent"
)

// PersonaName reports the persona the session currently runs as
// (yaah-21uk.12: a mid-session switch — REPL /agent, the TUI palette —
// re-resolves it under the session lock; role reloads still only refresh
// the registry for new sessions). Guarded by mu like every other mutable
// session field. The ACP server reports it on session/new and
// session/load so a client can show which persona the session actually
// is.
func (s *AgentSession) PersonaName() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.persona.Name
}

// RoleRegistry returns this session's own role registry (yaah-1000). It may
// be nil on hand-built test sessions, whose readers resolve the zero profile
// / the built-in personas. The pointer is construction-frozen — a reload
// rebuilds the registry IN PLACE — so returning it is race-free.
func (s *AgentSession) RoleRegistry() *subagent.RoleRegistry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.roleRegistry
}

// announcePersona publishes the session-start persona notice when the
// session runs as anything other than the built-in build default
// (yaah-21uk.10): views show "session persona: plan" in-band instead of
// the session's identity being invisible. Build is the silent majority
// — announcing it would add a line to every plain session — and a zero
// persona (hand-built sessions) is no persona at all. DispatchEvent
// buffers for views that cannot take writes between runs (REPL, ACP),
// so the notice there rides the first run's drain.
func (s *AgentSession) announcePersona() {
	s.mu.RLock()
	name, readOnly := s.persona.Name, s.readOnly
	s.mu.RUnlock()
	if name == "" || name == subagent.BuildPersonaName {
		return
	}
	s.DispatchEvent(&agent.AgentChangedEvent{Persona: name, ReadOnly: readOnly})
}

// SetPersona switches the session's orchestrator persona mid-session
// (yaah-21uk.12, the decision reversal recorded on yaah-21uk.2 — it
// supersedes the fixed-at-construction rule of yaah-21uk.11). The
// switch is effective at the NEXT loop build: the persona body rebinds
// into the system prompt (from the layers retained at construction)
// and the loop budget re-resolves. The mode axis is NOT touched: the
// persona is the agent axis, and read-only-ness is session state set
// independently (decouple plan Phase 1).
//
// Validation comes first (missing or delegate-only names keep the pick
// surfaces' refusal wording), a switch to the persona the session
// already runs is a no-op, prompts are rebuilt and mutated under the
// session lock, persistence is best-effort ON THE SWITCH (a crash, a
// harness timeout or a kill never reaches close), and the announcement
// is published in-band after the lock is released. Unlike the
// session-start announcement — build is the silent majority there — a
// switch TO build is announced: the event itself is the change.
func (s *AgentSession) SetPersona(name string) error {
	trimmed := strings.TrimSpace(name)
	persona, ok := s.roleRegistry.ResolvePersona(trimmed)
	if !ok {
		return fmt.Errorf("%q is not a primary-capable persona (%s) — available: %s",
			trimmed, s.roleRegistry.PersonaMissReason(trimmed), strings.Join(s.PersonaNames(), ", "))
	}
	s.mu.Lock()
	// A switch to the persona the session already runs is not a switch:
	// it must not announce, persist, or rebuild one.
	if s.persona.Name == persona.Name {
		s.mu.Unlock()
		return nil
	}
	system, main, end, promptChanged := s.rebuildPromptsLocked(persona)
	s.persona = persona
	s.systemPrompt = system
	s.mainPrompt = main
	if promptChanged {
		// The replaced identity rebinds the anchor with the persona: a
		// replace-mode persona changes the identity block's bytes, so the
		// construction-time anchor no longer points past it. Non-replace
		// rebuilds return the same anchor as construction.
		s.identityEnd = end
	}
	// The switch happened: gate the directive's supersession clause on
	// it — earlier persona turns exist in the conversation only after a
	// real switch.
	s.switched = true
	// Routing follows the persona (parity W1, yaah-21uk.15): the file's
	// provider/model replace the session's pick; a persona without
	// routing falls back to the config default.
	s.applyPersonaRouting(persona)
	db, sessionID := s.db, s.sessionID
	mcpNames := s.mcpToolNames
	s.mu.Unlock()
	// Persist the switch so the selection and its prompt survive the
	// process: resume re-resolves the persona column and reads the
	// stored SystemPrompt verbatim. Best-effort, like the session's
	// other bookkeeping (usage flush, title): the switch has
	// already taken effect in this process and the notice below
	// announces it, so a store failure must not be reported as a refused
	// switch — the warning names the real consequence instead (the next
	// resume falls back to the creation-time persona and prompt).
	if db != nil && sessionID != "" {
		// Persist the switch's three side effects atomically (yaah-21uk.17):
		// the persona column, the rebuilt system prompt (when it changed),
		// and the resolved routing pick. The routing pick persists so a
		// resume applies persona routing AND the stored pick together — a
		// stale pre-switch pick must never outlive the switch that
		// superseded it. An empty prompt/pick skips the corresponding
		// write inside SetSessionPersonaState.
		providerName, modelName := s.Model()
		sysPrompt := ""
		if promptChanged {
			sysPrompt = system
		}
		if err := db.SetSessionPersonaState(sessionID, persona.Name, sysPrompt, providerName, modelName); err != nil {
			slog.Warn("session: persisting persona switch failed", "persona", persona.Name, "err", err)
		}
	}
	// The new persona's tools list applies at the next loop build; if it
	// drops MCP tools, say so now rather than letting the model discover
	// the absence the next time it tries to call one.
	WarnPersonaMCPOmissions(persona.Name, persona.Tools, mcpNames)
	// Announce the switch in-band, after the lock is released. The notice
	// carries the regime sentence the next run's directive enforces, so the
	// switch is observable from inside the conversation rather than only
	// from the next prompt's directive. The mode axis is untouched by an
	// agent switch: ReadOnly reports the session's current mode, not the
	// persona's. DispatchEvent buffers it for views that cannot take
	// writes between runs (REPL, ACP).
	readOnly := s.IsReadOnly()
	s.DispatchEvent(&agent.AgentChangedEvent{
		Persona:  persona.Name,
		ReadOnly: readOnly,
		Detail:   RegimeSentence(ToolsLevel(readOnly), s.ApprovalMode()),
	})
	return nil
}

// rebindBeltNote re-seats the persona belt note in a main prompt the switch
// could not rebuild (the bail-outs in rebuildPromptsLocked and
// spliceIdentityLocked). The belt itself still lands at the per-run seam, so
// the note has to travel even when the identity cannot be spliced: leaving
// the previous persona's note in place would describe a tool set the session
// no longer runs, and a switch INTO a narrowed persona would advertise no
// narrowing at all. Construction and the rebuilt path both render main as
// base + PersonaBeltNote + the retained guidance suffix, so the rewrite cuts
// the guidance, cuts the note now seated before it, and re-seats the
// addressed persona's note (yaah-21uk.17).
func (s *AgentSession) rebindBeltNote(main string, p subagent.Persona) string {
	base := main
	if trimmed, ok := strings.CutSuffix(base, s.promptGuidance); ok {
		base = trimmed
	}
	if prev := PersonaBeltNote(s.persona); prev != "" {
		base = strings.TrimSuffix(base, prev)
	}
	return base + PersonaBeltNote(p) + s.promptGuidance
}

// rebuildPromptsLocked re-renders the system and main prompts with the
// given persona bound in (under `system: replace`, the persona body
// rebinds as the identity layer — see BuildMarkedPrompt), from the
// layers captured at construction. Returns the rebuilt prompts, the
// identity anchor for the rebuilt bytes, and whether the caller should
// adopt them. Caller holds s.mu.
//
// The rebuild is only adopted when the layers still derive the session's
// CURRENT systemPrompt — the fresh-construction state, where they differ
// by exactly the persona block. On a resume the persisted SystemPrompt
// won at construction (restoreSession), so these re-derived layers
// describe a DIFFERENT prompt than the one the session actually runs;
// rebuilding from them would rewrite environment, project instructions
// and memory alongside the persona. The recorded prompt stands in that
// case, and the switch lands everywhere else (budget, tools, gate).
//
// promptChanged reports whether the caller should adopt the new bytes
// and anchor; a session that never captured layers (hand-built tests)
// cannot rebuild at all.
func (s *AgentSession) rebuildPromptsLocked(p subagent.Persona) (system, main string, end int, promptChanged bool) {
	if s.promptLayers.Identity == "" {
		return s.systemPrompt, s.rebindBeltNote(s.mainPrompt, p), s.identityEnd, false
	}
	// Verify the retained layers still derive the session's CURRENT
	// prompt — rebuild with the CURRENT persona must reproduce
	// s.systemPrompt byte-for-byte, under replace semantics too: the
	// current persona's own replace flag binds its body, so a replace
	// session reproduces its replaced identity. On a resume the
	// persisted prompt won at construction (restoreSession), so the
	// layers describe a different prompt than the session runs;
	// rebuilding from them would rewrite environment, project
	// instructions and memory alongside the persona. The recorded
	// prompt stands in that case, and the switch lands everywhere else
	// (budget, tools, gate).
	if cur, _ := BuildMarkedPrompt(s.promptLayers, s.opts.ResumeSessionID, s.promptMemory, s.persona); cur != s.systemPrompt {
		// A resumed session cannot re-derive its prompt from the retained
		// layers (its memory snapshot/env/machine describe today, not the
		// session's own bytes). But a switch to a replace persona must not
		// silently no-op on its headline effect: splice the identity slice
		// in place when it can be located in the stored prompt.
		return s.spliceIdentityLocked(p)
	}
	// The anchor travels with the rebuild: under replace the persona
	// body IS the identity, so the construction-time identityEnd does
	// not necessarily point past the rebuilt identity. BuildMarkedPrompt
	// returns the exact anchor for the rebuilt bytes — the caller adopts
	// it so directive injection stays after the identity whatever the
	// switch did to it (a non-replace rebuild returns the same anchor as
	// construction).
	system, end = BuildMarkedPrompt(s.promptLayers, s.opts.ResumeSessionID, s.promptMemory, p)
	// Re-apply the construction-time tool-guidance suffix: the fresh
	// base is bare BuildMainPrompt output, but the session's live prompt
	// carries the guidance blocks appendToolGuidance added — without
	// this, a switch would silently drop the delegate/retained/belt/
	// isolated/one-shot guidance from every subsequent loop.
	main = BuildMainPrompt(s.cfg, s.opts, system, end) + PersonaBeltNote(p) + s.promptGuidance
	return system, main, end, true
}

// spliceIdentityLocked rewrites the stored prompt's identity slice without
// touching the rest of the stored bytes — the resume-safe counterpart of
// the from-layers rebuild. The old identity is located in the session's own
// prompt (embedded substring, or the stored replace body's prefix when the
// previous persona replaced it); a previous LAYER persona's body — which
// rendered as the first layer after the anchor — is removed, keeping the
// separator before the rest. The new persona then contributes the identity
// slot (its body under `system: replace`, the embedded identity otherwise)
// and — when it layers — a body layer after the anchor. Everything after
// (environment, memory, directives, guidance suffix) stays byte-for-byte
// the session's own: a switch moves the identity, not what it knows.
//
// Un-locatable state stays put and reports no change: a stored replace body
// the current role file no longer matches (or an empty new identity) cannot
// be spliced without guessing at an offset, and a wrong guess corrupts the
// identity mid-block. The caller then lands budget, tools, gate, and
// routing as usual while the identity remains the stored one.
// Caller holds s.mu.
func (s *AgentSession) spliceIdentityLocked(p subagent.Persona) (system, main string, end int, promptChanged bool) {
	sep := "\n\n"
	newIdentity, newBodyLayer := "", ""
	if p.SystemReplace {
		newIdentity = strings.TrimSpace(p.Body)
	} else {
		newIdentity = strings.TrimSpace(prompts.IdentityPrompt)
		newBodyLayer = strings.TrimSpace(p.Body)
	}
	if newIdentity == "" {
		return s.systemPrompt, s.rebindBeltNote(s.mainPrompt, p), s.identityEnd, false
	}
	// BuildMarked renders the identity as parts[0], so the identity leads
	// the prompt by construction; anything else is not spliceable.
	oldStart := 0
	if !s.persona.SystemReplace {
		oldStart = strings.Index(s.systemPrompt, strings.TrimSpace(prompts.IdentityPrompt))
	}
	old := IdentityAnchorFor(s.systemPrompt, s.persona)
	if old < 0 || oldStart != 0 {
		return s.systemPrompt, s.rebindBeltNote(s.mainPrompt, p), s.identityEnd, false
	}
	tail := s.systemPrompt[old:]
	if !s.persona.SystemReplace {
		// Layer mode renders the persona body as its own delimited layer
		// directly after the anchor; the splice must not leave that body
		// (or its delimiters) behind. A row persisted by a build older than
		// PersonaGuidanceBlock stores that layer BARE, so the undelimited
		// form is the fallback: matching only the framed form would leave the
		// old body in tail and the switch would carry — and persist — both
		// bodies at once (yaah-21uk.17).
		if body := strings.TrimSpace(s.persona.Body); body != "" {
			if framed := sep + prompts.PersonaGuidanceBlock(body); strings.HasPrefix(tail, framed) {
				tail = strings.TrimPrefix(tail, framed)
			} else {
				tail = strings.TrimPrefix(tail, sep+body)
			}
		}
	}
	if newBodyLayer != "" {
		system = newIdentity + sep + prompts.PersonaGuidanceBlock(newBodyLayer) + tail
	} else {
		system = newIdentity + tail
	}
	end = len(newIdentity)
	main = BuildMainPrompt(s.cfg, s.opts, system, end) + PersonaBeltNote(p) + s.promptGuidance
	return system, main, end, true
}
