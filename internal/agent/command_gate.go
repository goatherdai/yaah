package agent

import "github.com/goatherdai/yaah/internal/toolcontract"

// commandAssessment resolves the optional shell-command assessment through the
// same registry entry dispatch will execute. Wrappers must forward
// CommandAssessor just as they forward DangerClassifier, preserving whether the
// inner tool actually has a command surface; otherwise authorization would
// classify a different surface from the one that runs.
func (l *Loop) commandAssessment(name, args string) (toolcontract.CommandAssessment, bool) {
	if registryNil(l.Registry) {
		return toolcontract.CommandAssessment{}, false
	}
	tool := l.Registry.Get(name)
	if tool == nil {
		return toolcontract.CommandAssessment{}, false
	}
	if provider, ok := tool.(toolcontract.CommandAssessmentProvider); ok {
		return provider.CommandAssessment(args)
	}
	assessor, ok := tool.(toolcontract.CommandAssessor)
	if !ok {
		return toolcontract.CommandAssessment{}, false
	}
	return assessor.AssessCommand(args), true
}
