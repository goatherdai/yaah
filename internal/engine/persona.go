package engine

import (
	"database/sql"
	"errors"
	"log/slog"
	"strings"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/subagent"
)

// SessionPersona is the small holder a session build carries the
// resolved orchestrator persona in (yaah-21uk D4). It rides the
// session-config path (sessionConfig.persona); prompt binding
// (yaah-21uk.6) feeds Persona.Body into the orchestrator system prompt
// as its own layer after the identity. The resolved name is persisted
// on the session row at creation (yaah-21uk.9) and re-resolved from
// the stored name on resume.
type SessionPersona struct {
	// Persona is the resolved view: a synthetic built-in ("build",
	// "plan") or a registry persona with mode "primary" or "all".
	Persona subagent.Persona
	// Configured is the trimmed agents.default.agent value; "" when
	// the key is unset.
	Configured string
	// Fallback reports that a configured name did not resolve — the
	// role is missing or delegate-only — and the session downgraded to
	// the built-in "build" persona (OpenCode semantics: warn and fall
	// back, never fail the session).
	Fallback bool
}

// ResolveSessionPersona applies the D4 selection chain to the persona
// name a session resolves against, using reg — the session's own role
// registry (nil resolves the built-ins only): unset falls through to the
// built-in "build" persona; a name that resolves through the persona view
// wins; anything else warns and falls back to "build". source names where
// the name came from — "agents.default.agent" on a fresh session, the
// session's stored persona on resume — so the fallback warning is
// truthful about the origin. Must run after the session's role registry
// is built, and resolves against that registry.
func ResolveSessionPersona(source, configured string, reg *subagent.RoleRegistry) SessionPersona {
	name := strings.TrimSpace(configured)
	if name == "" {
		p, _ := reg.ResolvePersona(subagent.BuildPersonaName)
		return SessionPersona{Persona: p}
	}
	if p, ok := reg.ResolvePersona(name); ok {
		return SessionPersona{Persona: p, Configured: name}
	}
	slog.Warn(source+": not a primary-capable persona; falling back to the default build persona",
		"configured", name, "reason", reg.PersonaMissReason(name))
	p, _ := reg.ResolvePersona(subagent.BuildPersonaName)
	return SessionPersona{Persona: p, Configured: name, Fallback: true}
}

// ResolveSessionPersonaFor picks the persona name a session resolves
// against and runs the D4 chain on it (yaah-21uk.9). A fresh session
// resolves agents.default.agent — the D4 default selection. A resumed
// session resolves its OWN stored sessions.persona name instead: the
// persona is selection state captured at creation, so a later change to
// the config default — or a role file that has since appeared or vanished
// — never rewrites an existing session. What the restored name drives is
// the persona's budget (resolveOrchestratorBudget) and belt
// (buildToolRegistry) effects, the same seams a fresh session feeds; the
// prompt is NOT rebuilt from it — a resumed session's persisted
// SystemPrompt wins byte-for-byte (restoreSession), so the persona body
// the session actually ran with stays in the prompt it recorded.
//
// A store that cannot serve the read (nil, closed, failing) falls back
// to the configured default with a warning — the resolution today's
// binary would have made — rather than failing the session: persona
// restore is a fidelity feature, not a gate. A stored name that no
// longer resolves lands on build through ResolveSessionPersona's
// warn+fallback, exactly as a bad config default would.
func ResolveSessionPersonaFor(db *memory.DB, resumeSessionID string, cfg *config.Config, reg *subagent.RoleRegistry) SessionPersona {
	name := cfg.Agent.Default.Agent
	source := "agents.default.agent"
	if resumeSessionID != "" {
		name = StoredPersonaName(db, resumeSessionID, name)
		source = "the session's stored persona"
	}
	return ResolveSessionPersona(source, name, reg)
}

// StoredPersonaName reads a resumed session's persisted persona name.
// Nothing stored — a row from before the persona column existed — reads
// as build: pre-persona sessions all ran the plain build orchestrator,
// so build is what there is to restore, and the config default stays
// out of it (reading "" as the config default would let a later config
// change rewrite old sessions). A missing row is not warned about: the
// resume fails moments later with restoreSession's precise "cannot
// resume session" error, and a persona warning ahead of it would only
// be noise. Any other read failure warns and hands back the configured
// default, the resolution a store-less build would make.
func StoredPersonaName(db *memory.DB, sessionID, fallback string) string {
	if db == nil {
		return fallback
	}
	stored, err := db.SessionPersona(sessionID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Warn("resume: reading the stored persona failed; falling back to the configured default",
				"session", sessionID, "err", err)
		}
		return fallback
	}
	return stored
}

// PersonaBeltNote renders a one-line prompt annotation when the persona
// declares a tool allowlist. The tool guidance names only the configured
// belt's removals, while the persona's own narrowing is applied at the
// per-run seam, so construction and every switch must carry the note forward
// or the prompt would keep advertising a tool set the persona just stripped
// (yaah-21uk.17).
func PersonaBeltNote(p subagent.Persona) string {
	if len(p.Tools) == 0 {
		return ""
	}
	return "\n\nYour tool set is narrowed to this persona's declared allowlist; tools outside it are withheld this loop."
}

// IdentityAnchorFor locates the identity block's end inside an already
// assembled prompt without assuming the assembly of the day: the embedded
// identity when the prompt carries it (substring-anchored), else — under
// `system: replace` — the persona body when the prompt still leads with
// today's body bytes. It exists for resume: the session's stored prompt can
// represent a replaced identity whose role file has since changed, and
// reusing an anchor derived from TODAY's fresh assembly would point inside
// the stored identity. -1 is honest, not a failure: InjectAfterIdentityAt
// falls back to appending at the prompt end, which is visible and
// directionless rather than a directive injected mid-identity-block.
func IdentityAnchorFor(prompt string, persona subagent.Persona) int {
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
