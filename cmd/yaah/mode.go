// Session axis vocabulary: the persona is the agent axis and readOnly is
// the mode axis (decouple-persona-mode-approval): two orthogonal session
// axes. The tool gate each session enforces and the system-prompt directive
// that tells the model which regime it is in are generated from the same
// derivation, so a directive can never promise a regime the loop does not
// actually enforce. The plan/build words survive only in the ACP spec
// surface: session/set_mode and the config-option selector map onto the
// mode axis.
package yaah

import (
	"fmt"

	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/prompts"
)

// IsReadOnly reports the session's mode axis: whether this session may
// mutate the workspace. Guarded by mu like every other mutable session
// field.
func (s *agentSession) IsReadOnly() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readOnly
}

// PersonaTools returns the session persona's current tools list under
// the session lock — the live counterpart of IsReadOnly, for the
// toolbelt's mount-time admission (yaah-6mi9.5): a mid-session role
// switch must change what a later mount is allowed to register, not
// only what the per-loop seam advertises. Empty means no narrowing.
func (s *agentSession) PersonaTools() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.persona.Tools
}

// SetReadOnly switches the session's mode axis mid-session (ACP
// session/set_mode and the mode config option). Effective at the NEXT loop
// build, like every other axis switch: an in-flight run keeps the mode it
// started with.
func (s *agentSession) SetReadOnly(readOnly bool) {
	s.mu.Lock()
	s.readOnly = readOnly
	s.mu.Unlock()
}

// ApprovalMode reports the session's approval axis: the posture
// ("allow"/"ask"/"deny") dangerous calls meet. Guarded by mu.
func (s *agentSession) ApprovalMode() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.approvalMode == "" {
		return "ask"
	}
	return s.approvalMode
}

// SetApprovalMode switches the session's approval axis mid-session (the
// approval config option). Effective at the NEXT loop build. An invalid
// value is rejected, not clamped: callers validate against the advertised
// options first.
func (s *agentSession) SetApprovalMode(mode string) error {
	switch mode {
	case "allow", "ask", "deny":
	default:
		return fmt.Errorf("invalid approval mode %q (must be allow, ask, or deny)", mode)
	}
	s.mu.Lock()
	s.approvalMode = mode
	s.mu.Unlock()
	return nil
}

// SetClientSystemPrompt records the client-supplied system prompt
// fragment (ACP session/new/load/resume systemPrompt, append mode).
// Effective at the NEXT loop build, like every other axis switch: an
// in-flight run keeps the prompt it started with. Empty clears it.
func (s *agentSession) SetClientSystemPrompt(text string) {
	s.mu.Lock()
	s.clientSystemPrompt = text
	s.mu.Unlock()
}

// Mode reports the ACP mode vocabulary value the session's mode axis maps
// to: a read-only session is "plan", everything else "build". Wire
// vocabulary only — the session stores and switches readOnly; this is the
// derivation the session/set_mode and config-option surfaces speak, and it
// no longer depends on which persona the session runs as.
func (s *agentSession) Mode() string {
	if s.IsReadOnly() {
		return engine.ModePlan
	}
	return engine.ModeBuild
}

// modeDirective returns the system prompt for the session's persona and
// mode: mainPrompt with one directive injected after the identity block.
// Every session carries a directive so the model can tell which regime it
// is in, who switches it, and that a switch is announced in-band.
func (s *agentSession) modeDirective(persona subagent.Persona) string {
	// Sample the prompt inputs under the session lock: SetPersona swaps
	// mainPrompt/identityEnd/persona and SetReadOnly flips the mode
	// atomically, and the directive must never pair a stale prompt with a
	// new axis value (or vice versa). Approval rides the same snapshot:
	// SetApprovalMode switches it mid-session, and pairing the new
	// posture with a stale sentence (or the reverse) would make the
	// directive promise a gate the loop no longer enforces.
	s.mu.RLock()
	main, end, readOnly := s.mainPrompt, s.identityEnd, s.readOnly
	persona, switched, approval := s.persona, s.switched, s.approvalMode
	clientPrompt := s.clientSystemPrompt
	s.mu.RUnlock()
	if approval == "" {
		approval = "ask"
	}
	// Level from the same derivation the loop's gate uses, so the directive
	// cannot describe a regime this session does not enforce.
	level := engine.ToolsLevel(readOnly)
	lines := []string{
		engine.PersonaLabel(persona.Name) + " persona is active: " + engine.RegimeSentence(level, approval),
		"Only the user switches agents: /agent <name> in the TUI and REPL, the web palette, or ACP session/set_agent. You may ask for a switch with the question tool or in your reply.",
		"An agent-change notice appears in-band in the conversation when the persona switches.",
	}
	if switched {
		// Only after a real switch: earlier persona turns exist in the
		// conversation, and the model must drop that character. A fresh
		// session's first build has no earlier persona — a supersession
		// line there would assert false history.
		lines = append(lines,
			"This persona supersedes any persona named earlier in this conversation: earlier turns may show a different agent persona; ignore that persona's character, voice and style — behave as the persona named above from your next word on.")
	}
	directive := prompts.InjectAfterIdentityAt(main, end, lines)
	if clientPrompt == "" {
		return directive
	}
	// The client-supplied fragment rides behind the directive as its own
	// labeled section, appended at the end of the prompt: the client's
	// instructions rank as session-local user configuration, after the
	// harness identity, mode, and environment blocks.
	return directive + "\n\n" + "Client-provided instructions (from the connected client, via ACP):\n" + clientPrompt
}
