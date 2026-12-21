package toolcontract

import "github.com/goatherdai/yaah/internal/commandgate"

// CommandAssessment is the shared shell-command verdict produced by a tool
// and consumed by both execution and authorization. The alias keeps the
// implementation in the leaf commandgate package without making the engine
// import the built-in tool surface.
type CommandAssessment = commandgate.Assessment

// Command verdict names used at the contract boundary.
const (
	CommandAllow = commandgate.Allow
	CommandAsk   = commandgate.Ask
	CommandDeny  = commandgate.Deny
)

// CommandAssessor is the optional per-tool interface for tools that execute a
// shell command. AssessCommand classifies the command the call would actually
// run; background_process restart therefore resolves the stored command rather
// than classifying only its id argument.
type CommandAssessor interface {
	AssessCommand(argsJSON string) CommandAssessment
}

// CommandAssessmentProvider preserves the distinction between "this tool has
// no command surface" and "this command assessed Allow". Wrappers implement it
// when their static type must forward CommandAssessor even for inner tools that
// do not have one; the boolean prevents a zero-value Allow becoming a positive
// assessment for an unrelated wrapped tool.
type CommandAssessmentProvider interface {
	CommandAssessment(argsJSON string) (CommandAssessment, bool)
}
