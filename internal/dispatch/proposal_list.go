package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// proposalSummary is one entry of the list envelope: the id to settle, the
// files the proposal changes, and what is already visible about settlement
// friction.
type proposalSummary struct {
	ProposalID string   `json:"proposal_id"`
	Files      []string `json:"files"`
	// Status is "seal_failed" for a recoverable artifact, empty for an open
	// proposal. Next lists the verbs this specific entry accepts.
	Status string   `json:"status,omitempty"`
	Next   []string `json:"next,omitempty"`
	// Selectable reports whether `select` is expected to land for this entry
	// now; SelectableReason explains why not when it is false. It is
	// comparison-metadata and SURVIVES the compact list (like conflict_count),
	// so a caller can see the select decision without reading `changes` or the
	// conflict detail views. A true is advisory; the kernel is authoritative.
	Selectable *bool `json:"selectable,omitempty"`
	// SelectableReason is present only when Selectable is false.
	SelectableReason string `json:"selectable_reason,omitempty"`
	Target           string `json:"target,omitempty"`
	// ParentDrift lists paths the parent changed since this proposal's dispatch
	// basis. Those paths are legal for select only when the whole basis still
	// matches; apply refuses if they intersect the proposal's own Files.
	ParentDrift []string `json:"parent_drift,omitempty"`
	// ParentDriftError is set when the basis could not be inspected; it is not
	// the same fact as an empty ParentDrift.
	ParentDriftError string `json:"parent_drift_error,omitempty"`
	// Conflicts carries the typed conflicts that involve this proposal. In the
	// compact list each entry is trimmed to kind/paths/proposals — its
	// base/current/proposed Details are dropped and DetailsAvailable says so,
	// because those excerpts are the list's largest per-path cost (yaah-9w01).
	Conflicts []proposalConflict `json:"conflicts,omitempty"`
	// Duplicates carries identical-post-image pairs involving this proposal,
	// compacted the same way as Conflicts.
	Duplicates []proposalConflict `json:"duplicates,omitempty"`
	// ConflictCount is how many typed conflicts involve this proposal. It is
	// present on every list response, compact or verbose, so a caller still
	// sees how much friction an entry carries without the bytes.
	ConflictCount int `json:"conflict_count,omitempty"`
	// DetailsAvailable reports that this entry's content was withheld from the
	// compact list — its conflict/duplicate detail views and/or its per-path
	// `changes` — and can be read with `proposal show {"proposal_id": …}` or by
	// passing `verbose: true`. It tracks what was actually dropped, so an entry
	// whose only withheld content is `changes` does not report false
	// (yaah-9w01).
	DetailsAvailable bool `json:"details_available,omitempty"`
	// Changes carries the per-path content, mode, and basis metadata used for
	// conflict classification. Omitted in the compact list; `verbose: true`
	// restores it.
	Changes []proposalChange `json:"changes,omitempty"`
	// ChangesError is set when the post-images could not be inspected.
	ChangesError string `json:"changes_error,omitempty"`
	// BasisHead, BasisTree and BasisBackend are the commit, tree and backend the
	// dispatch's work is measured against, with the same absent-means-none rule
	// the show envelope follows (yaah-witj).
	BasisHead    string `json:"basis_head,omitempty"`
	BasisTree    string `json:"basis_tree,omitempty"`
	BasisBackend string `json:"basis_backend,omitempty"`
	// BaseRef is the caller's spelling of the ref that basis came from, on the
	// same terms as the envelope's field of the same name: a list entry that
	// names a basis without naming the ref it was seeded from leaves the same
	// unexplained-drift reading as a dispatch response would.
	BaseRef string `json:"base_ref,omitempty"`
}

// proposalListEnvelope is the JSON a `list` action answers with: the same
// status/next frame as the other verbs, with one summary per open proposal and
// the complete pairwise overlap set.
type proposalListEnvelope struct {
	Status    string            `json:"status"`
	Proposals []proposalSummary `json:"proposals"`
	// Conflicts is always present (an explicit empty list when nothing
	// conflicts), so a caller can tell "no conflict" from a missing field.
	Conflicts []proposalConflict `json:"conflicts"`
	// Duplicates is always present; identical post-images are not conflicts,
	// but apply is path-disjoint, so only one side can land.
	Duplicates []proposalConflict `json:"duplicates"`
	// ProposalCount is how many proposals this list carries.
	ProposalCount int `json:"proposal_count,omitempty"`
	// ConflictCount is how many typed conflicts this list carries, so a caller
	// can gauge friction without reading each entry's conflicts.
	ConflictCount int `json:"conflict_count,omitempty"`
	// Note states what the compact default withheld and how to retrieve it (the
	// `proposal show` route or `verbose: true`), present only when something was
	// omitted — the list-level analogue of a page marker (yaah-9w01).
	Note string   `json:"note,omitempty"`
	Next []string `json:"next,omitempty"`
}

// summaries renders the open proposals as prose, for a human reader.
func (r *ProposalRegistry) summaries() string {
	ps := r.all()
	if len(ps) == 0 {
		return "No open proposals."
	}

	var b strings.Builder
	b.WriteString("Open proposals:\n")
	for _, p := range ps {
		files := p.changedFiles()
		fmt.Fprintf(&b, "  %s  files=%d", p.id, len(files))
		if p.world != "" {
			fmt.Fprintf(&b, "  world=%s", p.world)
		}
		if p.runErr != "" {
			fmt.Fprintf(&b, "  (run error: %s)", p.runErr)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// listEnvelope is the JSON a `list` action answers with: the same envelope
// shape the other verbs use, so a caller parses one format. An empty registry
// still carries "proposals": [], because "nothing is open" must be a parsed
// fact rather than prose a caller cannot tell from a failed parse (yaah-yox).
//
// The default list is COMPACT (yaah-9w01): each entry omits its per-path
// `changes` and each conflict's base/current/proposed detail views — the list's
// largest unbounded cost — and carries counts plus a list-level note naming the
// `proposal show` route (or `verbose: true`). This is the JSON analogue of a
// report page: bounded, with the totals present and the route to the full text.
// `verbose` restores the dropped content in full.
func (r *ProposalRegistry) listEnvelope(ctx context.Context, verbose bool) string {
	// One registry snapshot serves the entries, the conflict analysis and the
	// list-level verbs below, so a summary cannot be built from one snapshot and
	// judged against another.
	open := r.all()
	analyses := analyzeProposalsFrom(ctx, open)
	conflicts, duplicates := proposalConflicts(analyses)
	if verbose {
		// Only the verbose list emits the detail views, so only the verbose
		// list pays for them: attaching builds a base/current/proposed window
		// per conflicting path, which is a whole-path read plus a base lookup
		// each. The compact default would discard every one of those views
		// below, so attaching there was pure read amplification with no output
		// change (yaah-9w01). The conflict FACTS still record, because
		// conflictFactPayload reads Changes, never Details.
		conflicts = attachProposalConflictDetails(ctx, conflicts, analyses)
	}
	r.recordConflictFacts(ctx, analyses, conflicts)

	omittedChanges := false
	list := make([]proposalSummary, 0, len(analyses))
	for _, analysis := range analyses {
		p := analysis.proposal
		files := p.changedFiles()
		if files == nil {
			files = []string{}
		}
		target := p.target
		if target == "" {
			target = "host"
		}
		selectable, selectableReason := selectEligibleFromDrift(p, analysis.drift, analysis.driftErr)
		summary := proposalSummary{
			ProposalID: p.id,
			Files:      files,
			Status:     p.status,
			Next:       nextVerbsFor(p, selectable),
			Target:     target,
			Conflicts:  conflictsWith(conflicts, p.id),
			Duplicates: conflictsWith(duplicates, p.id),
			Changes:    analysis.changes,
		}
		summary.Selectable = &selectable
		if !selectable {
			summary.SelectableReason = selectableReason
		}
		summary.setBasis(p.dispatchBasisRecord())
		if analysis.driftErr != nil {
			summary.ParentDriftError = analysis.driftErr.Error()
		} else {
			summary.ParentDrift = analysis.drift
		}
		if analysis.changesErr != nil {
			summary.ChangesError = analysis.changesErr.Error()
		}
		summary.ConflictCount = len(summary.Conflicts)
		if !verbose {
			// Drop the compact list's two big surfaces: the per-path changes and
			// each conflict entry's base/current/proposed detail views. The
			// entry keeps kind/paths/proposals so conflicts stay legible, and
			// DetailsAvailable says the full views live behind `proposal show`.
			//
			// It reports ANYTHING withheld for this entry, not only conflict
			// views: a changes-only entry also has content behind the route, so
			// it must not say details_available=false (yaah-9w01).
			if len(summary.Changes) > 0 || len(summary.Conflicts) > 0 || len(summary.Duplicates) > 0 {
				summary.DetailsAvailable = true
			}
			if len(summary.Changes) > 0 {
				omittedChanges = true
			}
			summary.Changes = nil
			summary.Conflicts = compactConflictEntries(summary.Conflicts, false)
			summary.Duplicates = compactConflictEntries(summary.Duplicates, false)
		}
		list = append(list, summary)
	}
	// analyzeProposals excludes failed-seal artifacts (they have no sealed output
	// to compare pairwise), but an artifact is still an OPEN proposal: a
	// seal_failed summary is the only discovery route to the recover/continue/
	// discard verbs, and the tool docs promise the status/next pair on a list
	// summary. Listing them from the same snapshot also keeps a registry whose
	// only entries are artifacts from reading as an empty list below. They carry
	// no conflicts (the pairwise view does not apply) and never select, which
	// selectEligibility answers without inspecting git.
	for _, p := range open {
		if p.failedSeal == nil {
			continue
		}
		files := p.changedFiles()
		if files == nil {
			files = []string{}
		}
		target := p.target
		if target == "" {
			target = "host"
		}
		selectable, selectableReason := p.selectEligibility(ctx)
		summary := proposalSummary{
			ProposalID: p.id,
			Files:      files,
			Status:     p.status,
			Next:       nextVerbsFor(p, selectable),
			Target:     target,
			Selectable: &selectable,
		}
		if !selectable {
			summary.SelectableReason = selectableReason
		}
		summary.setBasis(p.dispatchBasisRecord())
		list = append(list, summary)
	}
	// Id order, like every other listing, so a mixed list stays stable.
	sort.Slice(list, func(i, j int) bool { return list[i].ProposalID < list[j].ProposalID })
	if !verbose {
		// The global conflict/duplicate views keep their comparison metadata
		// (kind/paths/proposals/changes) but drop the base/current/proposed
		// detail views, which is what the note routes to `proposal show`. They
		// are compacted AFTER the per-entry copies are built, so each entry saw
		// the full conflict before trimming its own copy.
		conflicts = compactConflictEntries(conflicts, true)
		duplicates = compactConflictEntries(duplicates, true)
	}
	if conflicts == nil {
		conflicts = []proposalConflict{}
	}
	if duplicates == nil {
		duplicates = []proposalConflict{}
	}
	// Advertise the union of verbs the listed proposals actually accept, so
	// `next` is a real eligibility list: a failed-seal entry contributes
	// recover/continue only when its handle can actually be reseeded, an
	// ordinary worktree contributes continue/fork, and select is advertised only
	// when at least one entry could actually select now — a set of proposals all
	// blocked by parent drift must not offer a select the kernel would refuse.
	next := proposalVerbs()
	anySelectable := false
	for _, analysis := range analyses {
		p := analysis.proposal
		if p == nil {
			continue
		}
		if selectable, _ := selectEligibleFromDrift(p, analysis.drift, analysis.driftErr); selectable {
			anySelectable = true
		}
		if p.delta == nil && len(p.transcript) > 0 {
			for _, verb := range continuableVerbs() {
				if !hasVerb(next, verb) {
					next = append(next, verb)
				}
			}
		}
	}
	// A failed-seal entry is not in analyses, so its verbs come from the registry
	// snapshot. It never selects, so it adds no selectability — but it is an
	// entry, so a list made only of artifacts must still drop select.
	for _, p := range open {
		if p.failedSeal == nil {
			continue
		}
		for _, verb := range sealFailedVerbs(p.failedSeal) {
			if !hasVerb(next, verb) {
				next = append(next, verb)
			}
		}
	}
	// An empty list keeps the generic verb set; a non-empty list that offers no
	// selectable entry drops select, so `next` never advertises a verb every
	// entry would refuse. Membership is the LIST's, not the analysis count's: a
	// registry whose only entries are failed-seal artifacts (which
	// analyzeProposals skips) is not an empty list.
	if len(list) > 0 && !anySelectable {
		next = withoutVerb(next, "select")
	}
	env := proposalListEnvelope{
		Status:        "open",
		Proposals:     list,
		Conflicts:     conflicts,
		Duplicates:    duplicates,
		ProposalCount: len(list),
		ConflictCount: len(conflicts),
		Next:          next,
	}
	if !verbose && (omittedChanges || len(conflicts) > 0 || len(duplicates) > 0) {
		env.Note = `compact list: per-proposal ` + "`changes`" + ` and conflict detail views are omitted; ` +
			`read one proposal with proposal show {"proposal_id":"<id>"} for its changes and details, ` +
			`or pass verbose:true for every entry`
	}
	data, err := json.Marshal(env)
	if err != nil {
		return `{"status":"open","proposals":[],"conflicts":[],"duplicates":[]}`
	}
	return string(data)
}

// compactConflictEntries returns copies of conflicts with their heavy detail
// views stripped for the compact list. When keepChanges is true the comparison
// metadata (per-proposal digests/modes) stays; when false the entry is reduced
// to kind/paths/proposals only. It never mutates the input slice: the compact
// list runs after each summary captured its own copy, so trimming one view must
// not trim another.
func compactConflictEntries(conflicts []proposalConflict, keepChanges bool) []proposalConflict {
	if len(conflicts) == 0 {
		return conflicts
	}
	out := make([]proposalConflict, len(conflicts))
	for i, c := range conflicts {
		c.Details = nil
		if !keepChanges {
			c.Changes = nil
		}
		out[i] = c
	}
	return out
}

// Summaries is the exported face of summaries for the tools layer's tests.
func (r *ProposalRegistry) Summaries() string { return r.summaries() }
