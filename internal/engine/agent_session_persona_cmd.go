package engine

// persona_cmd.go implements the persona-selection UX shared by the
// interactive surfaces (yaah-21uk.10/.12): the REPL /agents and /agent
// commands and the TUI palette handler validate the
// name and SWITCH the current session — the decision reversal recorded
// on yaah-21uk.2 supersedes the fixed-at-construction rule
// (yaah-21uk.11). A switch is effective at the next loop build: the
// persona body rebinds into the prompt, the budget re-resolves, and the
// tool narrowing and read-only gate re-derive (SetPersona). ACP
// session/set_agent switches its addressed session through the same
// path. Durable selection remains agents.default.agent in the config
// file, which new sessions resolve.

import (
	"fmt"
	"os"
	"strings"

	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/control"
)

// personaListLines renders the /agents listing: one line per
// primary-capable persona (name + description), the current session's
// persona marked.
func (s *AgentSession) personaListLines() []string {
	current := s.PersonaName()
	lines := []string{"agent personas — /agent <name> switches this session (next run):"}
	for _, p := range subagent.Personas() {
		line := fmt.Sprintf("  %s — %s", p.Name, p.Description)
		if p.Name == current {
			line += "  (this session)"
		}
		lines = append(lines, line)
	}
	return lines
}

// personaStatusLine renders /agent with no argument: the current
// session's persona.
func (s *AgentSession) personaStatusLine() string {
	return "session persona: " + s.PersonaName()
}

// SwitchPersona validates name as a primary-capable persona and switches
// the CURRENT session to it (yaah-21uk.12): SetPersona lands the body,
// budget, tool narrowing and read-only gate at the next loop build. The
// returned string is the reply every surface shows: on ok=false it is
// the refusal (invalid name wording), on ok=true the confirmation naming
// when the switch takes effect. An empty name reports status instead of
// switching. Unlike the Start announcement, a switch TO build is
// announced — the event is the change.
func (s *AgentSession) SwitchPersona(name string) (string, bool) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return s.personaStatusLine(), true
	}
	if err := s.SetPersona(trimmed); err != nil {
		return err.Error(), false
	}
	return fmt.Sprintf("session persona switched: %s — the new prompt, budgets and tools take effect on the next run", trimmed), true
}

// personaMsg builds the status sink the persona commands report
// through: the session control channel when one is wired, stderr
// otherwise — the same path reloadRoles uses.
func (s *AgentSession) personaMsg() func(string) {
	s.mu.RLock()
	ch := s.ctrlCh
	s.mu.RUnlock()
	return func(text string) {
		if ch != nil {
			select {
			case ch <- &control.Status{Text: text}:
			default:
			}
		} else {
			fmt.Fprintf(os.Stderr, "  %s\n", dimErr(text))
		}
	}
}

// ShowAgents handles REPL /agents: the persona listing, one status line
// per entry.
func (s *AgentSession) ShowAgents() {
	msg := s.personaMsg()
	for _, line := range s.personaListLines() {
		msg(line)
	}
}

// AgentCommand handles REPL /agent: no argument reports the current
// persona; a name validates and SWITCHES the current session
// (yaah-21uk.12). Refusals and confirmations both go through the same
// status sink.
func (s *AgentSession) AgentCommand(arg string) {
	msg := s.personaMsg()
	reply, ok := s.SwitchPersona(arg)
	if !ok {
		msg("agent: " + reply)
		return
	}
	msg(reply)
}
