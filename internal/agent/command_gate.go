package agent

import (
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/toolcontract"
)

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

// resourceFor asks the registered tool for its permission resource before
// falling back to the conventional argument names. The provider form keeps a
// wrapper's static forwarding from manufacturing a resource surface for an
// inner tool that has none.
func (l *Loop) resourceFor(name, args string) string {
	if !registryNil(l.Registry) {
		tool := l.Registry.Get(name)
		if tool != nil {
			if provider, ok := tool.(toolcontract.ResourceExtractorProvider); ok {
				resource, matched, hasExtractor := provider.ResourceExtractor(args)
				if hasExtractor {
					if matched {
						return resource
					}
					return ""
				}
			} else if extractor, ok := tool.(toolcontract.ResourceExtractor); ok {
				if resource, matched := extractor.PermissionResource(args); matched {
					return resource
				}
				return ""
			}
			// A statically forwarded provider can report that its inner tool
			// has no extractor. Preserve the legacy argument-derived resource
			// in that case rather than erasing existing rules.
			return permissions.ResourceFor(name, args)
		}
	}
	return permissions.ResourceFor(name, args)
}
