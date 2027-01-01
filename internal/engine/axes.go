package engine

import (
	"strings"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/subagent"
)

const (
	ModeBuild = "build"
	ModePlan  = "plan"
)

// ToolsLevel is the tool gate a session enforces on its next loop
// build, derived from the session's mode axis: a read-only session gets
// the inspection set, everything else the full toolset. The persona has
// no say — read-only-ness is session state, not a persona property
// (decouple plan Phases 1–2).
func ToolsLevel(readOnly bool) agent.ToolsLevel {
	if readOnly {
		return agent.ReadOnlyTools
	}
	return agent.FullTools
}

// RegimeSentence states what the tool gate actually enforces at level under
// the session's approval posture. It is generated from the axes, never
// written per persona, so the directive cannot describe a regime the loop
// does not implement. The wording is the mode axis's ("read-only" vs
// "full"), decoupled from any persona name, and the approval clause is
// derived from the APPROVAL axis the gate actually applies to dangerous
// calls (yaah-12s2): "allow" omits the approval language — the gate passes
// those calls unasked, and telling the model to wait for an approval that
// cannot arrive is a prompt/gate divergence that dead-ends one-shot
// sessions; "ask" keeps the ask-first clause; "deny" says the calls are
// refused.
func RegimeSentence(level agent.ToolsLevel, approval string) string {
	if level == agent.ReadOnlyTools {
		return "read-only mode — inspect and report, do not modify; only the inspection set is available."
	}
	switch approval {
	case "allow":
		return "full access — the full toolset is available."
	case "deny":
		return "full access — the full toolset is available, but the session's approval posture is deny: mutating calls are refused, so inspect and report instead."
	default: // "ask" and any unresolved value
		return "full access — the full toolset is available, but do not mutate the workspace or delegate mutating work without approval."
	}
}

// PersonaLabel renders a persona name as the directive's opening word.
func PersonaLabel(name string) string {
	if name == "" {
		name = subagent.BuildPersonaName
	}
	return strings.ToUpper(name[:1]) + name[1:]
}
