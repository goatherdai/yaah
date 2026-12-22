package toolcontract

import "context"

// CallGrant is evidence that a human approved one exact tool call. Args is the
// raw provider argument payload, not the abbreviated text shown in a prompt.
type CallGrant struct {
	CallID string
	Name   string
	Args   string
}

type callGrantsKey struct{}

// WithCallGrants attaches the approvals recorded by the post-model pipeline to
// one dispatch batch. The slice is copied so later middleware mutations cannot
// alter a grant while calls are executing.
func WithCallGrants(ctx context.Context, grants []CallGrant) context.Context {
	if len(grants) == 0 {
		return ctx
	}
	return context.WithValue(ctx, callGrantsKey{}, append([]CallGrant(nil), grants...))
}

// CallGrantFor returns the grant matching the raw call identity exactly.
func CallGrantFor(ctx context.Context, callID, name, args string) (CallGrant, bool) {
	grants, _ := ctx.Value(callGrantsKey{}).([]CallGrant)
	for _, grant := range grants {
		if grant.CallID == callID && grant.Name == name && grant.Args == args {
			return grant, true
		}
	}
	return CallGrant{}, false
}

type approvedCallKey struct{}

// WithApprovedCall attaches one normalized grant to a single call's dispatch
// context. Dispatch normalization replaces an empty provider id with the same
// fallback id it attaches for tool execution.
func WithApprovedCall(ctx context.Context, grant CallGrant) context.Context {
	return context.WithValue(ctx, approvedCallKey{}, grant)
}

// ApprovedCallMatches reports whether ctx carries a grant for this exact
// execution identity. An empty id never matches: direct tool execution must
// present the same non-empty call identity dispatch attached.
func ApprovedCallMatches(ctx context.Context, callID, name, args string) bool {
	if callID == "" {
		return false
	}
	grant, ok := ctx.Value(approvedCallKey{}).(CallGrant)
	return ok && grant.CallID == callID && grant.Name == name && grant.Args == args
}

type humanOnlyKey struct{}

// WithHumanOnly marks an approval request that saved allows and automatic
// approval modes must not answer on a human's behalf.
func WithHumanOnly(ctx context.Context, humanOnly bool) context.Context {
	if !humanOnly {
		return ctx
	}
	return context.WithValue(ctx, humanOnlyKey{}, true)
}

// HumanOnlyFromContext reports whether the current approval request is
// human-only.
func HumanOnlyFromContext(ctx context.Context) bool {
	humanOnly, _ := ctx.Value(humanOnlyKey{}).(bool)
	return humanOnly
}
