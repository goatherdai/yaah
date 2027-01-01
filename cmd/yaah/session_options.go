// session_options.go carries every CLI-flag contribution to agent
// construction as explicit data. The flag package variables in root.go
// are parse targets ONLY — sessionOptionsFromFlags is the single place
// they are read, so agent construction never depends on hidden package
// state (finding B1).
package yaah

import "github.com/goatherdai/yaah/internal/engine"

// workUnitAutoName is the --work-unit NoOptDefVal sentinel: a bare flag
// requests an auto-generated work-unit name rather than an empty string.
const workUnitAutoName = "auto"

// SessionOptions is an alias for engine.SessionOptions: the CLI-flag carrier
// every session-construction seam in this package takes. The type lives in
// engine so the engine-side policy functions (ResolveApproval,
// ResolveDirectives, BuildMainPrompt) take it without importing the
// composition root.
type SessionOptions = engine.SessionOptions

// sessionOptionsFromFlags snapshots the parsed persistent flags into an
// engine.SessionOptions. It is the ONLY reader of the flag package variables.
//
// --session is the value-carrying spelling and wins over --resume, which
// keeps its value-optional shape (bare = picker) for compatibility.
func sessionOptionsFromFlags() engine.SessionOptions {
	resumeID := resumeSessionIDExplicit
	if resumeID == "" {
		resumeID = resumeSessionID
	}
	return engine.SessionOptions{
		ApprovalOverride:   approvalOverride,
		ResumeSessionID:    resumeID,
		DirectiveOverrides: directiveOverrides,
		WorkspaceRoot:      workspaceRoot,
		AllowHomeAccess:    allowHomeAccess,
		WorkspaceAsk:       workspaceAsk,
		WorkUnitName:       workUnitName,
	}
}
