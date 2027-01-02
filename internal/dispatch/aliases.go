package dispatch

import (
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/tools/substrate"
)

// Seam aliases: the workspace port lives in internal/tools/substrate and the
// sub-agent I/O contract in internal/jobs; these keep the dispatch lane's call
// sites readable without re-qualifying every use.
type (
	// Workspace is the substrate workspace port.
	Workspace = substrate.Workspace
	// PathValidator is the substrate path validator.
	PathValidator = substrate.PathValidator
	// SandboxOpener opens a sandbox for a session world.
	SandboxOpener = substrate.SandboxOpener
	// SubAgentWorld is the jobs I/O contract descriptor.
	SubAgentWorld = jobs.SubAgentWorld
	// TaskRunner is the sub-agent run function signature.
	TaskRunner = jobs.TaskRunner
	// SubAgentParams is the sub-agent dispatch parameter set.
	SubAgentParams = jobs.SubAgentParams
	// SubAgentRun is the explicit contract between a sub-agent caller and the
	// runner.
	SubAgentRun = jobs.SubAgentRun
	// SubAgentResult is the typed outcome of one run.
	SubAgentResult = jobs.SubAgentResult
)

var (
	drivePath          = substrate.DrivePath
	ErrStuckChild      = jobs.ErrStuckChild
	ErrDispatchStartup = jobs.ErrDispatchStartup
	deniedBy           = substrate.DeniedBy
	NewPathValidator   = substrate.NewPathValidator
	atomicWriteFile    = substrate.AtomicWriteFile
	withinRoot         = substrate.WithinRoot
	keepTail           = substrate.KeepTail
	// truncationMarker is the dispatch lane's single "bytes dropped" marker.
	// Every cap in this package discards the remainder (an envelope caveat, a
	// diff bounded for the envelope, a folded error body) with no spool behind
	// it, so the honest family here is DroppedMarker — the plain
	// TruncationMarker means "bounded view, full text still on disk" and would
	// promise a read that cannot be served (yaah-vw1v).
	truncationMarker               = substrate.DroppedMarker
	ScrubConfinementScratch        = substrate.ScrubConfinementScratch
	DispatchWorkspace              = substrate.DispatchWorkspace
	OpenContainerdWorkspaceSandbox = substrate.OpenContainerdWorkspaceSandbox
	StartSessionSandbox            = substrate.StartSessionSandbox
	WithDispatchWorkspace          = substrate.WithDispatchWorkspace
)

func newLocalWorkspace(pv *PathValidator) Workspace {
	return substrate.NewLocalWorkspace(pv)
}

// ProposalContentDigest is the exported face the tools layer calls through
// its dispatch_aliases seam.
func ProposalContentDigest(data []byte) string { return proposalContentDigest(data) }
