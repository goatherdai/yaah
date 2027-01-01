// The seams the pipeline uses to reach a trace sink and a scope source at
// run time: the interface types, their kernel adapters, and the nil
// predicates around them. Creating and closing the session-wide store lives
// in cmd/yaah (goatherd_infra.go) — readers looking for initialisation
// should start there (yaah-jft9).

package pipeline

import (
	"context"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	sandbox "github.com/goatherdai/goatherd-runtime/sandbox"
)

// TraceSink is the write seam onto the session's Goatherd trace store (plan
// 07, H4). The trace middleware, the runner's per-dispatch usage facts and
// the session teardown depend on this interface instead of the kernel's
// concrete store, so the kernel type appears in one place — the adapter
// below — and a caller (a test, a bench) can substitute its own sink.
//
// The three methods are exactly what those consumers use: append a fact
// batch, publish a frontier cut, and close the handle. Adding a method here
// means the kernel store is the only implementation that needs it.
type TraceSink interface {
	Append(ctx context.Context, auth kerneltrace.AppendContext, batch kerneltrace.AppendBatch) (kerneltrace.AppendReceipt, error)
	PublishFrontier(ctx context.Context, auth kerneltrace.AppendContext, spec kerneltrace.FrontierSpec) (kerneltrace.Frontier, error)
	Close(ctx context.Context) error
}

// ScopeSource is the scope-tree seam: the session's registry of scopes, as
// the dispatch path uses it. Sub-agent scopes fork through this interface
// (plan 07, H4) instead of reaching through the kernel's concrete manager,
// so scope creation is testable without a trace store on disk and the
// concrete type stays in the adapter below and the kernel-facing consumers
// (supervision service, reaper, scope_ops tool) that need the full API.
type ScopeSource interface {
	Get(id string) (*goatherd.Scope, bool)
	Create(ownerID string, sb sandbox.Sandbox) (*goatherd.Scope, error)
	Fork(parentID, childOwnerID string, snapshot any, opts ...goatherd.ForkOptions) (*goatherd.Scope, error)
	ForkIsolated(parentID, childOwnerID string, snapshot any, sb sandbox.Sandbox, opts ...goatherd.ForkOptions) (*goatherd.Scope, error)
	ActiveScopes() []*goatherd.Scope
	Discard(childID string) error

	// Checkpoint operations on a scope, used by the dispatch path's turn
	// checkpointer. On the seam because the checkpointer runs against the
	// same registry the scopes live in.
	CreateCheckpoint(ctx context.Context, scopeID string, snapshot []byte) (*goatherd.Checkpoint, error)
	RestoreCheckpoint(ctx context.Context, checkpointID string) ([]byte, error)
	PruneCheckpoints(ctx context.Context, scopeID string)
}

// kernelTraceSink adapts the kernel's SQLite trace store to TraceSink.
type kernelTraceSink struct {
	store *kerneltrace.SQLiteTraceStore
}

func (k kernelTraceSink) Append(ctx context.Context, auth kerneltrace.AppendContext, batch kerneltrace.AppendBatch) (kerneltrace.AppendReceipt, error) {
	return k.store.Append(ctx, auth, batch)
}

func (k kernelTraceSink) PublishFrontier(ctx context.Context, auth kerneltrace.AppendContext, spec kerneltrace.FrontierSpec) (kerneltrace.Frontier, error) {
	return k.store.PublishFrontier(ctx, auth, spec)
}

func (k kernelTraceSink) Close(ctx context.Context) error {
	return k.store.Close(ctx)
}

// kernelScopeSource adapts the kernel's scope manager to ScopeSource.
type kernelScopeSource struct{ mgr *goatherd.ScopeManager }

func (k kernelScopeSource) Get(id string) (*goatherd.Scope, bool) { return k.mgr.Get(id) }

func (k kernelScopeSource) Create(ownerID string, sb sandbox.Sandbox) (*goatherd.Scope, error) {
	return k.mgr.Create(ownerID, sb)
}

func (k kernelScopeSource) Fork(parentID, childOwnerID string, snapshot any, opts ...goatherd.ForkOptions) (*goatherd.Scope, error) {
	return k.mgr.Fork(parentID, childOwnerID, snapshot, opts...)
}

func (k kernelScopeSource) ForkIsolated(parentID, childOwnerID string, snapshot any, sb sandbox.Sandbox, opts ...goatherd.ForkOptions) (*goatherd.Scope, error) {
	return k.mgr.ForkIsolated(parentID, childOwnerID, snapshot, sb, opts...)
}

func (k kernelScopeSource) ActiveScopes() []*goatherd.Scope { return k.mgr.ActiveScopes() }

func (k kernelScopeSource) Discard(childID string) error { return k.mgr.Discard(childID) }

func (k kernelScopeSource) CreateCheckpoint(ctx context.Context, scopeID string, snapshot []byte) (*goatherd.Checkpoint, error) {
	return k.mgr.CreateCheckpoint(ctx, scopeID, snapshot)
}

func (k kernelScopeSource) RestoreCheckpoint(ctx context.Context, checkpointID string) ([]byte, error) {
	return k.mgr.RestoreCheckpoint(ctx, checkpointID)
}

func (k kernelScopeSource) PruneCheckpoints(ctx context.Context, scopeID string) {
	k.mgr.PruneCheckpoints(ctx, scopeID)
}

// TraceSinkOf adapts a kernel trace store to the seam. A nil store yields a
// nil interface: callers test the seam for nil to mean "tracing is off", so a
// typed nil must never be smuggled across in a non-nil interface value.
func TraceSinkOf(store *kerneltrace.SQLiteTraceStore) TraceSink {
	if store == nil {
		return nil
	}
	return kernelTraceSink{store: store}
}

// ScopeSourceOf adapts a kernel scope manager to the seam, nil-safely for the
// same reason TraceSinkOf is.
func ScopeSourceOf(mgr *goatherd.ScopeManager) ScopeSource {
	if mgr == nil {
		return nil
	}
	return kernelScopeSource{mgr: mgr}
}

// SinkIsNil reports whether the seam carries no store at all. It exists
// because the composition root still holds the concrete handle: a tracing-off
// session can hand the seam an interface value whose dynamic type is a nil
// *SQLiteTraceStore — either wrapped by TraceSinkOf's adapter or assigned
// raw. `sink == nil` alone would call that "configured" and build a live
// middleware over a nil handle, which is one way a pure seam swap could
// change behaviour.
func SinkIsNil(sink TraceSink) bool {
	if sink == nil {
		return true
	}
	switch s := sink.(type) {
	case kernelTraceSink:
		return s.store == nil
	case *kerneltrace.SQLiteTraceStore:
		return s == nil
	}
	return false
}
