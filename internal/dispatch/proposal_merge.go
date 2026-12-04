package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/agent/subagent"
)

// proposal_merge.go implements the explicit worktree-only three-way apply
// strategy. It is never the default: the caller must ask for it, and a textual
// conflict leaves the parent and the proposal untouched. Container proposals do
// not have a merge primitive, so they keep whole-path path-disjoint apply.

const proposalMergeMaxBytes = 4 << 20

type proposalMergeWrite struct {
	path    string
	data    []byte
	del     bool
	mode    fs.FileMode
	modeSet bool
}

// proposalSettlementJournalDir is where a worktree three-way apply records the
// parent writes it is about to make. It is a sibling of the container lane's
// .yaah/proposals rather than inside it: those directories are rehydrated as
// container manifests, and a journal is not a proposal.
const proposalSettlementJournalDir = ".yaah/settlements"

// proposalSettlementJournalPath is the journal one proposal's settlement owns.
// The id is sanitized because it can carry colons (proposal:<nanos>:<seq>).
func proposalSettlementJournalPath(repoPath, id string) string {
	return filepath.Join(repoPath, filepath.FromSlash(proposalSettlementJournalDir), sanitizeRetainedID(id)+".applying.json")
}

// proposalSettlementJournalRecord is the durable record written before a
// three-way apply touches the parent tree, and rewritten as each path lands.
//
// THREE sets answer the three questions a reader of a half-merged tree has:
// what was this settlement, what was it measured against (Basis), and which
// paths changed. Planned and Landed are the difference: Landed is what is
// already on the parent, InFlight is the one path whose write was in progress,
// and Planned minus both is what had not been attempted. At most one path is in
// flight at a time, so a crash leaves exactly one path ambiguous rather than an
// unknown number of them.
type proposalSettlementJournalRecord struct {
	ProposalID string               `json:"proposal_id"`
	Action     string               `json:"action"`
	Strategy   string               `json:"strategy"`
	World      string               `json:"world"`
	RepoPath   string               `json:"repo_path"`
	Basis      *proposalBasisRecord `json:"basis,omitempty"`
	Planned    []string             `json:"planned"`
	Landed     []string             `json:"landed"`
	InFlight   string               `json:"in_flight,omitempty"`
	StartedAt  string               `json:"started_at"`
}

// settlementJournal writes one proposal's merge journal. Every write replaces
// the whole record atomically and fsyncs it, so a reader never sees a torn
// record and a crash cannot lose the last transition to the page cache.
type settlementJournal struct {
	path string
	rec  proposalSettlementJournalRecord
}

// newSettlementJournal records the plan and returns the handle the write loop
// updates. It fails closed: a settlement that cannot record what it is about to
// do must not start writing, because the write is the part that cannot be
// undone.
func newSettlementJournal(path string, rec proposalSettlementJournalRecord) (*settlementJournal, error) {
	j := &settlementJournal{path: path, rec: rec}
	if err := j.flush(); err != nil {
		return nil, err
	}
	return j, nil
}

// Path names where the record lives, for error text and for an operator looking
// for it after a crash.
func (j *settlementJournal) Path() string {
	if j == nil {
		return ""
	}
	return j.path
}

// beginWrite marks path as in flight. It runs BEFORE the parent path is
// touched, so the record never claims a path was untouched when it may not be.
func (j *settlementJournal) beginWrite(path string) error {
	if j == nil {
		return nil
	}
	j.rec.InFlight = path
	return j.flush()
}

// wrotePath moves path from in flight to landed.
func (j *settlementJournal) wrotePath(path string) error {
	if j == nil {
		return nil
	}
	j.rec.InFlight = ""
	j.rec.Landed = append(j.rec.Landed, path)
	return j.flush()
}

func (j *settlementJournal) flush() error {
	data, err := json.MarshalIndent(j.rec, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWriteFile(j.path, data, 0o600); err != nil {
		return err
	}
	if err := syncFile(j.path); err != nil {
		return err
	}
	// The rename that created/replaced the journal added a directory entry;
	// fsync the directory so the entry itself is durable — a crash must not
	// lose the journal while the parent tree is already half-merged
	// (Robin #653 r2). No-op on Windows: NTFS journals its metadata.
	return syncDir(filepath.Dir(j.path))
}

// clearSettlementJournal removes a merge journal. A missing journal is success:
// the caller is asserting "no settlement of mine is mid-flight", which a
// journal-less proposal already satisfies.
func clearSettlementJournal(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

// proposalMergeWritePaths lists the planned writes in order, for the journal.
func proposalMergeWritePaths(writes []proposalMergeWrite) []string {
	paths := make([]string, 0, len(writes))
	for _, w := range writes {
		paths = append(paths, w.path)
	}
	return paths
}

// applyProposalMergeWrites writes the planned post-images onto the parent tree
// in order, recording each path in journal so a crash mid-loop leaves a
// detectable record of what landed (yaah-km2s). It returns the paths that
// definitely landed, so the caller can name them instead of reporting a bare
// error over a half-merged tree.
func applyProposalMergeWrites(ctx context.Context, ws Workspace, writes []proposalMergeWrite, journal *settlementJournal) ([]string, error) {
	landed := make([]string, 0, len(writes))
	for _, write := range writes {
		if err := journal.beginWrite(write.path); err != nil {
			return landed, fmt.Errorf("record %s in the merge journal at %s: %w", write.path, journal.Path(), err)
		}
		if err := applyProposalMergeWrite(ctx, ws, write); err != nil {
			return landed, err
		}
		landed = append(landed, write.path)
		if err := journal.wrotePath(write.path); err != nil {
			return landed, fmt.Errorf("record the landed path %s in the merge journal at %s: %w", write.path, journal.Path(), err)
		}
	}
	return landed, nil
}

// applyProposalMergeWrite applies one planned write to the parent tree.
func applyProposalMergeWrite(ctx context.Context, ws Workspace, write proposalMergeWrite) error {
	abs, err := ws.ResolvePath(filepath.FromSlash(write.path))
	if err != nil {
		return fmt.Errorf("resolve %s: %w", write.path, err)
	}
	if write.del {
		if err := ws.Remove(ctx, abs); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("delete %s: %w", write.path, err)
		}
		return nil
	}
	mode := fs.FileMode(0o644)
	if write.modeSet {
		mode = write.mode
	}
	if info, err := ws.Stat(ctx, abs); err == nil {
		mode = info.Mode().Perm()
	}
	if err := ws.WriteFile(ctx, abs, write.data, mode); err != nil {
		return fmt.Errorf("write %s: %w", write.path, err)
	}
	return nil
}

func (r *ProposalRegistry) settleWorktreeThreeWay(ctx context.Context, p *retainedProposal) (Settlement, error) {
	if p.output == nil {
		return Settlement{}, fmt.Errorf("proposal %s: three_way has no sealed worktree output", p.id)
	}
	if p.repoPath == "" {
		return Settlement{}, fmt.Errorf("proposal %s: three_way has no repository path", p.id)
	}
	if state := p.output.State(); state != goatherd.OutputUnconsumed {
		return Settlement{}, fmt.Errorf("proposal %s: three_way: sealed output is %s, not unconsumed", p.id, state)
	}
	changes, err := p.proposalChanges(ctx)
	if err != nil {
		return Settlement{}, fmt.Errorf("proposal %s: three_way: %w", p.id, err)
	}
	drift, err := p.parentDrift(ctx)
	if err != nil {
		return Settlement{}, fmt.Errorf("proposal %s: three_way: cannot inspect parent drift: %w", p.id, err)
	}
	driftSet := make(map[string]bool, len(drift))
	for _, path := range drift {
		driftSet[PathKey(normalizeProposalPath(path))] = true
	}
	// One EOL policy for the settle: core.autocrlf is read once here, and the
	// per-path .gitattributes probe only runs for a path whose bytes differ
	// while its folded content matches (PR #824 review, finding 3). The probe
	// is asked lazily from the comparison itself, so a byte-identical path
	// spawns nothing (round 3, finding 2).
	eol := newEOLNormalization(ctx, p.repoPath)

	var writes []proposalMergeWrite
	var conflicted []string
	var unbasisable []string
	for _, change := range changes {
		current, currentExists, err := p.parentContentFull(ctx, change.Path)
		if err != nil {
			return Settlement{}, fmt.Errorf("proposal %s: three_way: read current %s: %w", p.id, change.Path, err)
		}
		proposed, proposedExists, err := p.proposedContentFull(ctx, change.Path)
		if err != nil {
			return Settlement{}, fmt.Errorf("proposal %s: three_way: read proposed %s: %w", p.id, change.Path, err)
		}
		base, baseExists, err := p.baseContentFull(ctx, change.Path)
		if err != nil {
			// A base that cannot be read — a blob over the merge cap, a
			// non-git basis backend, a failing git plumbing call — leaves this
			// path unprovable, and none of the three strategies may run on a
			// guess. Aborting the whole settle strands every other path of the
			// proposal behind one unreadable blob; the no-drift fast path would
			// overwrite the parent whole-path with no basis to prove it
			// unmoved, which is the fail-open the content check exists to
			// prevent; and a three-way merge has no base input at all. So the
			// path is a conflict: it surfaces to the human, who can resolve or
			// discard, and the rest of the proposal is not hostage to it.
			conflicted = append(conflicted, change.Path)
			unbasisable = append(unbasisable, fmt.Sprintf("%s: %v", change.Path, err))
			continue
		}
		if !baseExists {
			base = nil
		}

		if !proposalPathDrifted(driftSet[PathKey(normalizeProposalPath(change.Path))], change.Path, eol, base, baseExists, current, currentExists) {
			if proposedExists {
				mode, modeSet := proposalModeFromString(change.Mode)
				writes = append(writes, proposalMergeWrite{
					path:    change.Path,
					data:    proposed,
					mode:    mode,
					modeSet: modeSet,
				})
			} else {
				writes = append(writes, proposalMergeWrite{path: change.Path, del: true})
			}
			continue
		}

		if !currentExists && !proposedExists {
			continue
		}
		if !currentExists || !proposedExists {
			conflicted = append(conflicted, change.Path)
			continue
		}
		if bytes.Equal(current, proposed) {
			continue
		}
		if len(base) > proposalMergeMaxBytes || len(current) > proposalMergeMaxBytes || len(proposed) > proposalMergeMaxBytes ||
			isBinaryContent(base) || isBinaryContent(current) || isBinaryContent(proposed) {
			conflicted = append(conflicted, change.Path)
			continue
		}
		merged, ok, err := gitMergeFile(ctx, base, current, proposed)
		if err != nil {
			return Settlement{}, fmt.Errorf("proposal %s: three_way: merge %s: %w", p.id, change.Path, err)
		}
		if !ok {
			conflicted = append(conflicted, change.Path)
			continue
		}
		if !bytes.Equal(merged, current) {
			writes = append(writes, proposalMergeWrite{path: change.Path, data: merged})
		}
	}

	if len(conflicted) > 0 {
		message := "three-way apply found a textual conflict; resolve the path or use discard/release"
		if len(unbasisable) > 0 {
			message = fmt.Sprintf("%s; no merge basis for %s", message, strings.Join(unbasisable, "; "))
		}
		return Settlement{}, &proposalApplyConflict{
			ProposalID: p.id,
			Paths:      conflicted,
			Strategy:   proposalApplyThreeWay,
			Changes:    proposalChangesForPaths(ctx, p, conflicted),
			Message:    message,
			Cause:      goatherd.ErrApplyConflict,
		}
	}

	ws := newLocalWorkspace(mustRepoValidator(p.repoPath))
	// The basis this merge was decided against, read BEFORE the sealed output is
	// consumed below. The settle fact, every envelope this path returns, and the
	// journal all read this one snapshot rather than re-reading a consumed output
	// (yaah-witj A).
	basisRec := p.dispatchBasisRecord()
	notes := ""

	// Journal before the first write (yaah-km2s). Up to here nothing in the
	// parent has changed, so a failure is an ordinary retryable refusal. From
	// the first write on, the parent is a half-merged tree with no other record
	// of which paths landed — the settle fact below is written after the loop,
	// so a crash mid-loop used to leave nothing anywhere. The journal is that
	// record: it names the plan before the first write, and each path moves from
	// in-flight to landed as it is written.
	journalPath := proposalSettlementJournalPath(p.repoPath, p.id)
	// A journal already on disk means a previous apply of this proposal was
	// interrupted mid-write — a crash, or a partial failure that deliberately
	// left it. The parent may carry writes this settlement knows nothing about,
	// so refuse until an operator inspects the tree and removes the journal;
	// release/discard stay available and dismiss it (yaah-km2s).
	if _, err := os.Stat(journalPath); err == nil {
		return Settlement{}, fmt.Errorf("proposal %s: three_way: an interrupted apply left a merge journal at %s — the parent tree may already carry some of this proposal's writes; inspect the parent tree, then remove the journal to retry (or release/discard the proposal, which dismisses it)", p.id, journalPath)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Settlement{}, fmt.Errorf("proposal %s: three_way: cannot check the merge journal at %s: %w", p.id, journalPath, err)
	}
	// Keep the journal out of the target repo's git status for the same reason
	// the container lane excludes its artifact directory: the git backend's
	// capture stages untracked files, so a visible journal would move the basis a
	// later settlement is measured against. Best effort — an exclude that cannot
	// be written is a caveat on an otherwise sound settlement.
	if err := appendGitInfoExclude(ctx, p.repoPath, proposalSettlementJournalDir); err != nil {
		notes = appendSettleNote(notes, "merge journal exclusion: "+err.Error())
	}
	journal, err := newSettlementJournal(journalPath, proposalSettlementJournalRecord{
		ProposalID: p.id,
		Action:     "apply",
		Strategy:   proposalApplyThreeWay,
		World:      string(subagent.WorldWorktree),
		RepoPath:   p.repoPath,
		Basis:      basisRec,
		Planned:    proposalMergeWritePaths(writes),
		StartedAt:  time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return Settlement{}, fmt.Errorf("proposal %s: three_way: cannot record the merge journal at %s, so no parent path was written: %w", p.id, journalPath, err)
	}
	landed, writeErr := applyProposalMergeWrites(ctx, ws, writes, journal)
	if writeErr != nil {
		if len(landed) == 0 {
			// The failure came before any path changed, so the parent is
			// untouched and the proposal is retryable: drop the journal rather
			// than leave an interruption marker on an unchanged tree (the
			// container lane clears its applying marker for the same reason).
			_ = clearSettlementJournal(journalPath)
			return Settlement{}, fmt.Errorf("proposal %s: three_way: %w; no parent path was written, so the proposal is unchanged and can be retried", p.id, writeErr)
		}
		// A partial merge is not rolled back: the writes are post-images with no
		// undo log, and reverting them could itself destroy parent content. What
		// the caller needs is to know exactly what landed, so the error names the
		// paths and points at the journal that records them.
		return Settlement{}, fmt.Errorf("proposal %s: three_way: %w; %d of %d parent paths had ALREADY been written (%s) and were not rolled back — the merge journal at %s records what landed — inspect the parent tree and remove the journal before retrying; releasing or discarding dismisses it", p.id, writeErr, len(landed), len(writes), strings.Join(landed, ", "), journalPath)
	}

	files := p.changedFiles()
	if p.mgr != nil && p.parentID != "" {
		if scope, ok := p.mgr.Get(p.parentID); ok {
			payload := map[string]any{
				"proposal_id":  p.id,
				"action":       "apply",
				"strategy":     proposalApplyThreeWay,
				"world":        "worktree",
				"work_unit_id": p.workUnitID,
				"repo_path":    p.repoPath,
				// The declaration this settlement is the commit-time monitor for:
				// the digest the worktree seal cited, so a reader can tell whether
				// the world that produced the merge and the settlement that landed
				// it enforced one declaration. Recorded here rather than re-derived
				// for the same reason the container lane persists it: config can
				// move between dispatch and settlement.
				"authority_plan_digest": p.authorityPlanDigest,
				"files":                 files,
			}
			// The basis stays legible after the sealed output is consumed
			// (yaah-witj increment A) — from the pre-consume snapshot.
			for k, v := range basisRec.factFields() {
				payload[k] = v
			}
			if _, err := scope.AppendFact(ctx, SchemaProposalSettled, "proposal", payload); err != nil {
				notes = appendSettleNote(notes, "trace: settle fact: "+err.Error())
			}
		}
	}
	if err := p.recordReviewDecision(ctx, goatherd.SettleApply, nil); err != nil {
		notes = appendSettleNote(notes, "review decision: "+err.Error())
	}

	settleErr := p.output.Settle(ctx, goatherd.SettleDiscard)
	if settleErr != nil {
		// The parent already carries the merge. Do not leave the proposal
		// registered for a retry that would re-apply it; report the landed
		// effect and try to tear the stranded child down.
		if cleanupErr := teardownReleasedProposal(p); cleanupErr != nil {
			notes = appendSettleNote(notes, fmt.Sprintf("worktree teardown failed: %v; worktree stranded at %s", cleanupErr, p.workdir))
		}
		// The outcome is definitive and reported either way, so the journal has
		// served its purpose; leaving it would read as an interrupted merge.
		if jerr := clearSettlementJournal(journalPath); jerr != nil {
			notes = appendSettleNote(notes, "merge journal: "+jerr.Error())
		}
		r.remove(p.id)
		message := "merge landed but sealed output could not be consumed: " + settleErr.Error()
		if errors.Is(settleErr, goatherd.ErrOutputConsumed) {
			message = fmt.Sprintf("merge landed but sealed output was already consumed by %s; inspect the parent tree", p.output.Action())
		}
		env := proposalEnvelope{
			Status:     "settled",
			ProposalID: p.id,
			Action:     "apply",
			Strategy:   proposalApplyThreeWay,
			Files:      files,
			Error:      message,
			Notes:      notes,
		}
		env.setBasis(basisRec)
		outcome := settleOutcome(goatherd.SettleApply, p, env)
		env.Outcome = outcome.String()
		return newSettlement(env, outcome), nil
	}
	r.remove(p.id)

	// The sealed output is consumed: the settlement is complete, so the journal
	// goes away (a journal present on a settled proposal would read as a
	// half-merged tree). Failure to remove it is a caveat, not a failed settle.
	if jerr := clearSettlementJournal(journalPath); jerr != nil {
		notes = appendSettleNote(notes, "merge journal: "+jerr.Error())
	}

	env := proposalEnvelope{
		Status:     "settled",
		ProposalID: p.id,
		Action:     "apply",
		Strategy:   proposalApplyThreeWay,
		Files:      files,
		Notes:      notes,
	}
	env.setBasis(basisRec)
	outcome := settleOutcome(goatherd.SettleApply, p, env)
	env.Outcome = outcome.String()
	return newSettlement(env, outcome), nil
}

// proposalPathDrifted reports whether the parent moved off the dispatch basis
// for one path, which is what decides "the parent's edit wins outright" versus
// "merge three ways".
//
// The sealed-output drift list (parentDrift) is a hint, not the authority. The
// parent git backend derives it by capturing the host tree, and that capture has
// been observed to miss a rewrite outright: a same-size edit written moments
// after the dispatch basis is intermittently absent from the drift list even
// though `git diff <basis-tree>` names it at the same instant (yaah-610z). A
// three-way apply that trusted the hint would then take the no-drift path and
// overwrite the parent's own edit whole-path, reporting "settled" with no
// conflict — a fail-open. So content decides: the path is drifted when the
// parent's current content differs from the basis, or when the path exists on
// only one side of that comparison (created or deleted in the parent). The hint
// can only add paths to the merge set, never remove them; merging a path the
// parent did not actually move is harmless (git resolves it to the proposal's
// post-image).
//
// The content comparison folds CRLF to LF because the two sides come from
// different places: base is a raw tree blob, current is the working-tree file.
// Under core.autocrlf or an eol smudge filter the same unchanged file is LF in
// the blob and CRLF on disk, so a byte-for-byte comparison would call every
// such path drifted and force a three-way merge on a path the parent never
// touched. The fold is not unconditional, though: in a repo that does not
// normalize, an EOL-only difference is a real parent edit and folding it away
// would let the no-drift fast path overwrite that edit whole-path. So the fold
// is consulted from eol (the repo's own policy) and applies only to text — see
// proposalContentEqual. The fold never reaches the merge inputs.
func proposalPathDrifted(hinted bool, path string, eol *eolNormalization, base []byte, baseExists bool, current []byte, currentExists bool) bool {
	if hinted || baseExists != currentExists {
		return true
	}
	return baseExists && !proposalContentEqual(path, eol, base, current)
}

// proposalContentEqual reports whether a basis blob and the parent's current
// file hold the same content for the drift question. Binary content is compared
// byte for byte: EOL translation does not apply to it, so a difference there is
// always a real edit. Text is compared after folding CRLF to LF, which can only
// ever drop a CR that directly precedes an LF — and only when the repo's policy
// says git normalization is what put those CRs there. Without that, an EOL-only
// difference is a parent edit.
//
// The policy is asked for last, and only once the raw bytes differ while the
// folded comparison has already come out equal: that is the single case where
// the answer can change the verdict. Byte-identical paths and paths whose edit
// is more than line endings therefore never spawn the per-path
// `git check-attr` probe (PR #824 review round 3, finding 2).
func proposalContentEqual(path string, eol *eolNormalization, base, current []byte) bool {
	if bytes.Equal(base, current) {
		return true
	}
	if isBinaryContent(base) || isBinaryContent(current) {
		return false
	}
	if !bytes.Equal(foldCRLF(base), foldCRLF(current)) {
		return false
	}
	return eol.expected(path)
}

// foldCRLF returns b with the CR of every CRLF pair removed, leaving lone CRs
// (old-Mac line endings, or content that means them) intact.
func foldCRLF(b []byte) []byte {
	if !bytes.Contains(b, []byte("\r\n")) {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] == '\r' && i+1 < len(b) && b[i+1] == '\n' {
			continue
		}
		out = append(out, b[i])
	}
	return out
}

// proposalModeFromString parses a FileMode.String value, including the
// leading u/g/t special-bit letters. The bool distinguishes a recorded 0000
// mode from a missing mode so callers do not widen an intentionally closed
// file.
func proposalModeFromString(mode string) (fs.FileMode, bool) {
	if len(mode) < 10 {
		return 0, false
	}
	perm := mode[len(mode)-9:]
	prefix := mode[:len(mode)-9]
	bits := []fs.FileMode{0o400, 0o200, 0o100, 0o040, 0o020, 0o010, 0o004, 0o002, 0o001}
	var out fs.FileMode
	for i, bit := range bits {
		if perm[i] != '-' {
			out |= bit
		}
	}
	if strings.Contains(prefix, "u") {
		out |= fs.ModeSetuid
	}
	if strings.Contains(prefix, "g") {
		out |= fs.ModeSetgid
	}
	if strings.Contains(prefix, "t") {
		out |= fs.ModeSticky
	}
	return out, true
}

func mustRepoValidator(repoPath string) *PathValidator {
	pv := NewPathValidator(repoPath, false, nil)
	pv.WorkDir = pv.WorkspaceRoot
	return pv
}

func (p *retainedProposal) baseContentFull(ctx context.Context, rel string) ([]byte, bool, error) {
	if p.repoPath == "" {
		return nil, false, fmt.Errorf("no repository path")
	}
	// The base the merge is measured against is the SAME basis the envelope
	// reports: dispatchBasis is the one statement of that ladder, so a record
	// and a measurement cannot disagree (yaah-witj increment A).
	state, _ := p.dispatchBasis()
	if state.Backend != "git" {
		return nil, false, fmt.Errorf("basis backend is %q, not git", state.Backend)
	}
	tree, _ := state.Data[workspaceStateTreeKey].(string)
	if tree == "" {
		tree = state.Revision
	}
	if tree == "" {
		return nil, false, fmt.Errorf("basis has no tree revision")
	}
	size, ok, err := gitTreePathSize(ctx, p.repoPath, tree, rel)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	if size > proposalMergeMaxBytes {
		return nil, true, fmt.Errorf("file exceeds the %d-byte merge cap", proposalMergeMaxBytes)
	}
	cmd := exec.CommandContext(ctx, "git", "-C", p.repoPath, "show", tree+":"+filepath.ToSlash(rel))
	data, err := cmd.Output()
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// gitTreePathSize distinguishes a missing path (not present in the tree) from
// an invalid/unreadable tree or object, so a broken base never becomes an empty
// merge input.
func gitTreePathSize(ctx context.Context, repoPath, tree, rel string) (int64, bool, error) {
	listed, err := exec.CommandContext(ctx, "git", "-C", repoPath, "ls-tree", "-z", tree, "--", filepath.ToSlash(rel)).Output()
	if err != nil {
		return 0, false, err
	}
	if len(bytes.TrimSpace(listed)) == 0 {
		return 0, false, nil
	}
	out, err := exec.CommandContext(ctx, "git", "-C", repoPath, "cat-file", "-s", tree+":"+filepath.ToSlash(rel)).Output()
	if err != nil {
		return 0, false, err
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0, false, err
	}
	return size, true, nil
}

func (p *retainedProposal) parentContentFull(ctx context.Context, rel string) ([]byte, bool, error) {
	if p.repoPath == "" {
		return nil, false, fmt.Errorf("no repository path")
	}
	return readFullWorkspaceFile(ctx, newLocalWorkspace(mustRepoValidator(p.repoPath)), rel)
}

func (p *retainedProposal) proposedContentFull(ctx context.Context, rel string) ([]byte, bool, error) {
	if p.workdir == "" {
		return nil, false, fmt.Errorf("no worktree")
	}
	return readFullWorkspaceFile(ctx, newLocalWorkspace(mustRepoValidator(p.workdir)), rel)
}

func readFullWorkspaceFile(ctx context.Context, ws Workspace, rel string) ([]byte, bool, error) {
	abs, err := ws.ResolvePath(filepath.FromSlash(rel))
	if err != nil {
		return nil, false, err
	}
	info, err := ws.Lstat(ctx, abs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, true, fmt.Errorf("path is not a regular file")
	}
	if info.Size() > proposalMergeMaxBytes {
		return nil, true, fmt.Errorf("file exceeds the %d-byte merge cap", proposalMergeMaxBytes)
	}
	data, err := ws.ReadFile(ctx, abs)
	if err != nil {
		return nil, true, err
	}
	return data, true, nil
}

func gitMergeFile(ctx context.Context, base, current, proposed []byte) ([]byte, bool, error) {
	dir, err := os.MkdirTemp("", "yaah-merge-")
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(dir)

	basePath := filepath.Join(dir, "base")
	currentPath := filepath.Join(dir, "current")
	proposedPath := filepath.Join(dir, "proposed")
	for path, data := range map[string][]byte{
		basePath:     base,
		currentPath:  current,
		proposedPath: proposed,
	} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return nil, false, err
		}
	}

	cmd := exec.CommandContext(ctx, "git", "merge-file", "-p", currentPath, basePath, proposedPath)
	merged, err := cmd.Output()
	if err == nil {
		return merged, true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() > 0 && exitErr.ExitCode() <= 127 {
		return nil, false, nil
	}
	return nil, false, err
}
