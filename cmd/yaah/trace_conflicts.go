package yaah

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/spf13/cobra"
)

// trace_conflicts.go implements the conflict-evidence report used to decide
// whether preventive dispatch path claims are justified. It is read-only: the
// report never changes a proposal or a trace.

type conflictPathCount struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

type conflictAggregate struct {
	Window                      string              `json:"window"`
	Sessions                    int                 `json:"sessions"`
	Dispatches                  map[string]int      `json:"dispatches"`
	SealedProposals             int                 `json:"sealed_proposals"`
	Conflicts                   int                 `json:"conflicts"`
	ConflictSessions            int                 `json:"conflict_sessions"`
	ConflictProposals           int                 `json:"conflict_proposals"`
	FanoutSessions              int                 `json:"fanout_sessions"`
	FanoutSessionsWithConflicts int                 `json:"fanout_sessions_with_conflicts"`
	Kinds                       map[string]int      `json:"kinds"`
	RepeatedPaths               []conflictPathCount `json:"repeated_paths"`
	UnresolvedDispatches        int                 `json:"unresolved_dispatches"`
	UnresolvedFacts             int                 `json:"unresolved_facts"`
	Warnings                    []string            `json:"warnings,omitempty"`
}

func newGoatherdTraceConflictsCmd() *cobra.Command {
	var asJSON bool
	var session string

	cmd := &cobra.Command{
		Use:   "conflicts",
		Short: "Aggregate conflict evidence for the prevention decision",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openGoatherdTraceStore()
			if err != nil {
				return err
			}
			defer store.Close(cmd.Context())

			// Usage facts live under per-dispatch owners and conflict facts
			// under the session root, so the session filter is applied after
			// reading all owner paths rather than as an owner prefix.
			slice, err := store.ReadOwnerPrefix(
				cmd.Context(),
				kerneltrace.TrustedReadContext,
				"", 99999, kerneltrace.ModeBoth,
			)
			if err != nil {
				return fmt.Errorf("read conflict evidence: %w", err)
			}
			legacyParents, legacyErr := loadLegacyParents(slice)
			report := aggregateConflicts(slice, session, legacyParents)
			if legacyErr != nil {
				report.Warnings = append(report.Warnings, "legacy trace-owner mapping unavailable: "+legacyErr.Error())
			}

			if asJSON {
				raw, err := json.MarshalIndent(report, "", "  ")
				if err != nil {
					return err
				}
				raw = append(raw, '\n')
				_, err = cmd.OutOrStdout().Write(raw)
				return err
			}
			writeConflictAggregate(cmd.OutOrStdout(), report)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the aggregate as JSON")
	cmd.Flags().StringVar(&session, "session", "", "limit the report to one trace owner/session")
	return cmd
}

// loadLegacyParents resolves pre-parent_session trace owners through the
// durable subTraceID -> parent session mapping in state.db. New usage facts
// carry parent_session directly; this keeps existing stores usable.
func loadLegacyParents(slice kerneltrace.Slice) (map[string]string, error) {
	owners := make([]string, 0)
	for owner := range slice.OwnerPaths {
		if strings.HasPrefix(owner, "sub-") {
			owners = append(owners, owner)
		}
	}
	if len(owners) == 0 {
		return nil, nil
	}
	path, err := memory.DefaultPath()
	if err != nil {
		return nil, err
	}
	return memory.TraceOwnerParentsReadOnly(path, owners)
}

func aggregateConflicts(slice kerneltrace.Slice, session string, legacyParents map[string]string) conflictAggregate {
	window := "all retained trace facts"
	if session != "" {
		window = "session " + session
	}
	report := conflictAggregate{
		Window:        window,
		Dispatches:    make(map[string]int),
		Kinds:         make(map[string]int),
		RepeatedPaths: make([]conflictPathCount, 0),
	}
	paths := make(map[string]int)
	conflictProposals := make(map[string]bool)
	sessionDispatches := make(map[string]int)
	sessionConflicts := make(map[string]bool)
	sessionsSeen := make(map[string]bool)
	parentByOwner := make(map[string]string, len(legacyParents))
	for owner, parent := range legacyParents {
		parentByOwner[owner] = parent
	}

	// Pass 1: usage facts are the only place that connects a per-dispatch
	// owner (`sub-*`) to the session root. Build that mapping before resolving
	// worktree merge-proposal facts, which live on the child owner path.
	// Usage facts are per GENERATION now (a redirect successor appends its
	// own under the same owner — PR #400 review finding 4): counting per
	// fact would report one redirected dispatch as several, so each owner
	// counts once. The facts of one dispatch share owner, parent, and lane.
	for owner, factIDs := range slice.OwnerPaths {
		var parent, lane string
		haveUsage := false
		for _, factID := range factIDs {
			fact := slice.FactsByID[factID]
			rec, ok := fact.(kerneltrace.Record)
			if !ok || rec.Envelope.SchemaRef != "yaah.subagent.usage.v1" {
				continue
			}
			haveUsage = true
			if parent == "" {
				parent, _ = rec.Body.Payload["parent_session"].(string)
			}
			if lane == "" {
				lane, _ = rec.Body.Payload["lane"].(string)
			}
		}
		if !haveUsage {
			continue
		}
		if parent == "" {
			parent = legacyParents[owner]
		}
		if parent == "" && strings.HasPrefix(owner, "sub-") {
			if session == "" {
				report.UnresolvedDispatches++
			}
			continue
		}
		if parent == "" {
			parent = owner
		}
		parentByOwner[owner] = parent
		if session != "" && parent != session {
			continue
		}
		if lane == "" {
			lane = "unknown"
		}
		// The lane totals belong to the report's window: a session-filtered
		// run must not count other sessions' dispatches (qodo review
		// follow-up on PR #400).
		report.Dispatches[lane]++
		sessionsSeen[parent] = true
		sessionDispatches[parent]++
	}
	sessionFor := func(owner string) (string, bool) {
		if parent := parentByOwner[owner]; parent != "" {
			return parent, true
		}
		if strings.HasPrefix(owner, "sub-") {
			return "", false
		}
		return owner, true
	}

	// Pass 2: sealed and conflict facts live on either a session root or a
	// child owner, depending on the lane. Resolve them through the usage map.
	for owner, factIDs := range slice.OwnerPaths {
		for _, factID := range factIDs {
			fact := slice.FactsByID[factID]
			rec, ok := fact.(kerneltrace.Record)
			if !ok || rec.Envelope.SchemaRef == "yaah.subagent.usage.v1" {
				continue
			}
			resolved, ok := sessionFor(owner)
			if !ok {
				report.UnresolvedFacts++
				continue
			}
			if session != "" && resolved != session {
				continue
			}
			switch rec.Envelope.SchemaRef {
			case dispatch.SchemaProposalSealed, "goatherd.merge.proposed.v1":
				sessionsSeen[resolved] = true
				report.SealedProposals++
			case dispatch.SchemaProposalConflict:
				sessionsSeen[resolved] = true
				report.Conflicts++
				sessionConflicts[resolved] = true
				kind, _ := rec.Body.Payload["kind"].(string)
				if kind == "" {
					kind = "unknown"
				}
				report.Kinds[kind]++
				for _, path := range payloadStrings(rec.Body.Payload["paths"]) {
					if path != "" {
						paths[path]++
					}
				}
				for _, id := range payloadStrings(rec.Body.Payload["proposals"]) {
					if id != "" {
						conflictProposals[id] = true
					}
				}
			}
		}
	}

	report.Sessions = len(sessionsSeen)
	report.ConflictSessions = len(sessionConflicts)
	report.ConflictProposals = len(conflictProposals)
	for owner, dispatches := range sessionDispatches {
		if dispatches <= 1 {
			continue
		}
		report.FanoutSessions++
		if sessionConflicts[owner] {
			report.FanoutSessionsWithConflicts++
		}
	}
	for path, count := range paths {
		if count > 1 {
			report.RepeatedPaths = append(report.RepeatedPaths, conflictPathCount{Path: path, Count: count})
		}
	}
	sort.Slice(report.RepeatedPaths, func(i, j int) bool {
		if report.RepeatedPaths[i].Count != report.RepeatedPaths[j].Count {
			return report.RepeatedPaths[i].Count > report.RepeatedPaths[j].Count
		}
		return report.RepeatedPaths[i].Path < report.RepeatedPaths[j].Path
	})
	return report
}

func writeConflictAggregate(out io.Writer, report conflictAggregate) {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "Conflict evidence: %s\n\n", report.Window)
	fmt.Fprintf(w, "sessions\t%d\n", report.Sessions)
	total := 0
	for _, n := range report.Dispatches {
		total += n
	}
	fmt.Fprintf(w, "dispatches\t%d\n", total)
	for _, lane := range sortedLaneNames(report.Dispatches) {
		fmt.Fprintf(w, "  %s\t%d\n", lane, report.Dispatches[lane])
	}
	fmt.Fprintf(w, "retained proposals sealed\t%d\n", report.SealedProposals)
	fmt.Fprintf(w, "proposal conflicts\t%d\n", report.Conflicts)
	fmt.Fprintf(w, "conflict sessions\t%d\n", report.ConflictSessions)
	fmt.Fprintf(w, "conflict proposals\t%d\n", report.ConflictProposals)
	fmt.Fprintf(w, "sessions with >1 dispatch\t%d\n", report.FanoutSessions)
	fmt.Fprintf(w, "  ...with conflicts\t%d\n", report.FanoutSessionsWithConflicts)
	if report.UnresolvedDispatches > 0 {
		fmt.Fprintf(w, "unresolved dispatches\t%d (no parent_session or trace_owners mapping)\n", report.UnresolvedDispatches)
	}
	if report.UnresolvedFacts > 0 {
		fmt.Fprintf(w, "unresolved facts\t%d (excluded from session grouping)\n", report.UnresolvedFacts)
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(w, "warning\t%s\n", warning)
	}
	if len(report.Kinds) > 0 {
		fmt.Fprintln(w, "\nkinds")
		for _, kind := range sortedLaneNames(report.Kinds) {
			fmt.Fprintf(w, "  %s\t%d\n", kind, report.Kinds[kind])
		}
	}
	if len(report.RepeatedPaths) > 0 {
		fmt.Fprintln(w, "\nrepeated paths")
		for _, p := range report.RepeatedPaths {
			fmt.Fprintf(w, "  %s\t%d\n", p.Path, p.Count)
		}
	}
	w.Flush()
	fmt.Fprintln(out, "\nnote: fan-out is session-level here; turn ids are not recorded in trace facts.")
}

func sortedLaneNames(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func payloadStrings(v any) []string {
	switch value := v.(type) {
	case []string:
		return value
	case []any:
		out := make([]string, 0, len(value))
		for _, item := range value {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		if value == "" {
			return nil
		}
		return []string{value}
	default:
		return nil
	}
}
