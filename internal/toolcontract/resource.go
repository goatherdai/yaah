package toolcontract

// ResourceExtractor declares a non-empty permission-rule resource for a tool
// call. Returning false means the call has no specific resource and retains
// name-only matching. Tools whose resource is not a conventional
// filePath/path/url argument — for example a command nested in a predicate —
// can declare it without making the leaf permissions package import the tool
// or its engine. An empty resource is never returned with true.
type ResourceExtractor interface {
	PermissionResource(argsJSON string) (resource string, ok bool)
}

// ResourceExtractorProvider lets a wrapper forward ResourceExtractor without
// making every wrapped tool appear to implement it. The boolean reports
// whether the inner tool has an extractor; resource/ok have the same meaning
// as PermissionResource when it does.
type ResourceExtractorProvider interface {
	ResourceExtractor(argsJSON string) (resource string, ok bool, hasExtractor bool)
}
