// tool_belt_warnings.go holds the startup unknown-name warnings for the
// configured tool belt and the session persona's tools list (yaah-21uk.7).
// It is pure policy over the final belt/registry accounting, so it lives in
// the engine beside the belt seam; the composition root's wiring supplies
// the stage's belt, registry and persona fields.

package engine

import (
	"fmt"
	"slices"

	"github.com/goatherdai/yaah/internal/tools"
)

// UnknownToolWarnings returns the startup warnings for allowlist names
// that matched no tool the session knows about. It runs from
// appendToolGuidance, after every registration and gate, when the
// belt's know/refuse accounting is final. The configured belt's names
// keep their existing warning verbatim. Persona names are checked
// against the registry rather than the belt: since narrowing moved to
// the per-run seam (yaah-21uk.12) the belt is config-only, so a persona
// name is a typo exactly when the registry holds no tool under it and
// the belt never met the name. A persona name the belt KNOWS but the
// registry does not hold is not a typo either — it is a real tool this
// session cannot call: withheld by the curated default (copy, tail),
// or registered behind a gate that is closed here (memory tools in a
// fresh one-shot store, question in one-shot, go_test outside a Go
// module). Before the curated default (yaah-6mi9.1) that class was
// empty for a belt-less config — every registered tool was held — so
// no warning was warranted; now the narrowing drops it silently
// without one.
//
// A nil belt yields no warnings: an unwired or belt-less session has no
// accounting to report against. A nil registry degrades only the persona
// check (names are treated as unheld rather than panicking); the
// configured-belt warnings above do not consult the registry and still apply.
func UnknownToolWarnings(belt *tools.Belt, reg *tools.Registry, personaName string, personaTools []string) []string {
	if belt == nil {
		return nil
	}
	var out []string
	warned := make(map[string]bool)
	refused := belt.Refused()
	for _, name := range belt.Unknown() {
		warned[name] = true
		out = append(out, fmt.Sprintf("warning: config `agents.default.tools` names unknown tool %q; ignored", name))
	}
	for _, name := range personaTools {
		if warned[name] || reg != nil && reg.Get(name) != nil {
			continue
		}
		if !belt.Knows(name) {
			warned[name] = true
			out = append(out, fmt.Sprintf("warning: persona %q names unknown tool %q; ignored", personaName, name))
			continue
		}
		// The tool exists but this session does not hold it: a real
		// name, unavailable here. The narrowing drops it either way —
		// the warning is so a role file does not lose a tool it names
		// in silence. The belt distinguishes the two reasons: a name
		// it refused is a belt withholding the fix is config for (the
		// curated default or an explicit list), while a name it merely
		// knows is a lane whose registration gate — store, Go module,
		// session shape — is closed in this session, and no belt entry
		// would change that.
		warned[name] = true
		if slices.Contains(refused, name) {
			out = append(out, fmt.Sprintf("warning: persona %q names tool %q withheld by the session's tool belt (name it in agents.default.tools to get it back); narrowed away", personaName, name))
			continue
		}
		out = append(out, fmt.Sprintf("warning: persona %q names tool %q that is registered only when its feature gate opens (closed in this session); narrowed away", personaName, name))
	}
	return out
}
