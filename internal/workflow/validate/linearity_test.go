package validate

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLinearitySmoke is the compile-and-behaves check the rest of the family's
// tests are built on: a leaked proposal, a settled one, and the run-exit
// residue WF025 reports alongside the leak.
func TestLinearitySmoke(t *testing.T) {
	leaky := `  steps:
    - id: build
      kind: delegate
      role: developer
      lane: proposal
      output: proposal
      prompt: do it
    - id: check
      kind: delegate
      role: tester
      lane: report
      prompt: check it
`
	g, diags := Validate(documentWith(leaky))
	if g == nil {
		t.Fatalf("document did not resolve:%s", render(diags))
	}
	t.Logf("leaky:%s", render(diags))
	if !hasCode(diags, CodeWF021) {
		t.Errorf("want a WF021 leak for the unsettled proposal, got:%s", render(diags))
	}
	if !hasCode(diags, CodeWF025) {
		t.Errorf("want WF025 exit residue alongside the leak, got:%s", render(diags))
	}

	// The same leak, with the declaration WF025 asks for: the residue
	// finding discharges while the leak itself (WF021's subject) remains.
	declared := `  on_abort: halt
` + leaky
	g, diags = Validate(documentWith(declared))
	if g == nil {
		t.Fatalf("document did not resolve:%s", render(diags))
	}
	if !hasCode(diags, CodeWF021) {
		t.Errorf("want the WF021 leak to remain under a declared on_abort, got:%s", render(diags))
	}
	if hasCode(diags, CodeWF025) {
		t.Errorf("want no WF025 residue under a declared on_abort, got:%s", render(diags))
	}
	if g.OnAbort != "halt" {
		t.Errorf("resolved graph on_abort = %q, want halt", g.OnAbort)
	}

	clean := `  steps:
    - id: build
      kind: delegate
      role: developer
      lane: proposal
      output: proposal
      prompt: do it
    - id: land
      kind: settle
      needs: [build]
      proposals: { from: steps.build.output }
      action: apply
      on_empty: fail
`
	g, diags = Validate(documentWith(clean))
	if g == nil {
		t.Fatalf("document did not resolve:%s", render(diags))
	}
	if len(diags) != 0 {
		t.Errorf("want zero findings, got:%s", render(diags))
	}
	proof := Prove(g)
	if proof == nil || len(proof.Proposals) != 1 {
		t.Fatalf("proof = %+v, want one proposal", proof)
	}
	p := proof.Proposals[0]
	if p.Proposal != "steps.build" || !p.SettledOnEveryPath || !p.OnceOnEveryPath {
		t.Errorf("proof record = %+v, want steps.build settled once", p)
	}
	if len(p.Dispositions) != 1 || p.Dispositions[0] != "steps.land" {
		t.Errorf("dispositions = %v, want [steps.land]", p.Dispositions)
	}
	if len(proof.OpenAtExit) != 0 {
		t.Errorf("OpenAtExit = %v, want none", proof.OpenAtExit)
	}
}

// TestValidFixturesValidateClean walks the accepted-document corpus the way
// TestAdversarialFixtures walks the malformed one: every document under
// testdata/valid must come back with zero findings and a settlement proof in
// which no proposal is open at the run end, settled twice, or stranded. The
// corpus is enumerated rather than listed so a new fixture cannot land
// without being asserted on.
func TestValidFixturesValidateClean(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "valid", "*.yaml"))
	if err != nil {
		t.Fatalf("glob valid fixtures: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no documents matched testdata/valid/*.yaml")
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			g, diags := Validate(readFixtureFile(t, file))
			if g == nil {
				t.Fatalf("%s did not resolve:%s", file, render(diags))
			}
			if len(diags) != 0 {
				t.Errorf("%s: want zero findings, got:%s", file, render(diags))
			}
			proof := Prove(g)
			if len(proof.OpenAtExit) != 0 {
				t.Errorf("%s: accepted document has proposals open at the run end:%v", file, proof.OpenAtExit)
			}
			for _, rec := range proof.Proposals {
				if !rec.SettledOnEveryPath || !rec.OnceOnEveryPath || rec.Stranded {
					t.Errorf("%s: proof record = %q, want settled once on every path", file, rec.String())
				}
			}
		})
	}
}

// TestSeededRepairArmSettlesOnEveryArm pins yaah-m2b6. seed_from is a pinning
// read at the host door — the source must be OPEN at seed time and stays
// open for its own settlement (internal/workflow/host/seed.go) — so a seeded
// repair arm owes its source a release after the seeded delegate, beside an
// arm that applies it. The arms are exclusive alternatives, so each arm
// disposing of the source is disposal on every reachable path, and WF021 must
// accept the shape; what it must still report is an arm that leaves the
// source open.
//
// The negative rows are the fixture with step blocks swapped out, so each
// differs from the accepted shape in exactly the step under test, and a
// fixture edit that moves a block fails the swap instead of quietly testing
// the accepted document again.
func TestSeededRepairArmSettlesOnEveryArm(t *testing.T) {
	const (
		landA = `    - id: land_a
      kind: settle
      needs: [gate]
      proposals: { from: steps.work.output, as_list: true }
      action: apply
      policy: path_disjoint
      on_conflict: stop
      on_empty: fail
`
		skipA = `    - id: skip_a
      kind: emit
      needs: [gate]
      value: the verdict was pass
`
		defaultA    = "      default: land_a\n"
		defaultSkip = "      default: skip_a\n"
		releaseA    = `    - id: release_a
      kind: settle
      needs: [repair]
      proposals: { from: steps.work.output, as_list: true }
      action: release
      on_empty: pass
`
		landB = `    - id: land_b
      kind: settle
      needs: [release_a]
`
		landBAfterRepair = `    - id: land_b
      kind: settle
      needs: [repair]
`
		landBRepair = `      proposals: { from: steps.repair.output, as_list: true }
`
		landBSource = `      proposals: { from: steps.work.output, as_list: true }
`
	)
	// noPassArm turns the apply arm into a no-op, so the source is disposed
	// of on the repair arm only.
	noPassArm := func(t *testing.T, doc string) string {
		doc = swapBlock(t, doc, landA, skipA)
		return swapBlock(t, doc, defaultA, defaultSkip)
	}
	cases := []struct {
		name   string
		mutate func(t *testing.T, doc string) string
		// leaks are the paths WF021 must anchor to — the producer for a leak,
		// the second disposer's handle for a double settle — and the only
		// finding the pipeline may emit; nil means the document is accepted.
		// sub, when set, is wording that finding must carry. seq, when set, is
		// the whole emission sequence in place of WF021 alone: a double apply
		// is WF022's and WF023's subject too.
		leaks []string
		sub   string
		seq   string
		// anchors are further WF021 paths the row must report, pinned by
		// location alone: a second leak beside the one leaks words.
		anchors []string
	}{
		{
			name:   "each arm disposes of the source",
			mutate: func(_ *testing.T, doc string) string { return doc },
		},
		{
			name: "repair arm never releases the source",
			mutate: func(t *testing.T, doc string) string {
				doc = swapBlock(t, doc, releaseA, "")
				return swapBlock(t, doc, landB, landBAfterRepair)
			},
			leaks: []string{"steps.work"},
		},
		{
			name:   "pass arm is a no-op",
			mutate: noPassArm,
			leaks:  []string{"steps.work"},
		},
		{
			// The repair arm releases the source and then lands it again; the
			// release is the one predecessor that survives the filter, so the
			// double settle is read against the released state. The repair itself
			// is left unsettled, and the second apply is WF022's and WF023's
			// subject as well.
			name: "repair arm settles the source twice",
			mutate: func(t *testing.T, doc string) string {
				return swapBlock(t, doc, landBRepair, landBSource)
			},
			leaks: []string{"steps.land_b.proposals"},
			sub:   "already disposed of on the paths reaching it",
			seq:   strings.Join([]string{CodeWF021, CodeWF021, CodeWF022, CodeWF023}, " "),
			// The repair itself is left unsettled: the second WF021.
			anchors: []string{"steps.repair"},
		},
		{
			name: "nothing disposes of the source",
			mutate: func(t *testing.T, doc string) string {
				doc = noPassArm(t, doc)
				doc = swapBlock(t, doc, releaseA, "")
				return swapBlock(t, doc, landB, landBAfterRepair)
			},
			leaks: []string{"steps.work"},
		},
	}
	fixture := string(readFixtureFile(t, filepath.Join("testdata", "valid", "seeded_repair_arm.yaml")))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, diags := Validate([]byte(tc.mutate(t, fixture)))
			if g == nil {
				t.Fatalf("document did not resolve:%s", render(diags))
			}
			if len(tc.leaks) == 0 {
				if len(diags) != 0 {
					t.Fatalf("want zero findings, got:%s", render(diags))
				}
				assertSeededArmProof(t, Prove(g))
				return
			}
			// The leak is the whole report: the fixture's on_abort discharges
			// WF025 and no other rule has anything to say about the shape,
			// unless the row names what a double apply earns from WF022 and WF023.
			want := CodeWF021
			if tc.seq != "" {
				want = tc.seq
			}
			if got := codeList(diags); got != want {
				t.Fatalf("emission sequence = %q, want exactly %s;%s", got, want, render(diags))
			}
			for _, p := range tc.leaks {
				d := findingAt(t, diags, CodeWF021, p)
				if tc.sub != "" && !strings.Contains(d.Message, tc.sub) {
					t.Errorf("WF021 message = %q, want it to contain %q", d.Message, tc.sub)
				}
			}
			for _, p := range tc.anchors {
				findingAt(t, diags, CodeWF021, p)
			}
		})
	}
}

// assertSeededArmProof reads the proof the accepted shape must carry: the
// seed source disposed once on each arm by two different steps, the repair
// disposed once after the release, and nothing open at the run end. Two
// dispositions is not a double settle — one run takes exactly one arm.
func assertSeededArmProof(t *testing.T, proof *SettlementProof) {
	t.Helper()
	if proof == nil || len(proof.Proposals) != 2 {
		t.Fatalf("proof = %+v, want two proposals", proof)
	}
	want := map[string]struct {
		actions      string
		dispositions string
	}{
		"steps.work":   {"apply/release", "steps.land_a steps.release_a"},
		"steps.repair": {"apply", "steps.land_b"},
	}
	for _, rec := range proof.Proposals {
		w, ok := want[rec.Proposal]
		if !ok {
			t.Errorf("proof names %s, want only steps.work and steps.repair", rec.Proposal)
			continue
		}
		if rec.Actions != w.actions || strings.Join(rec.Dispositions, " ") != w.dispositions {
			t.Errorf("%s: %s by %v, want %s by %s", rec.Proposal, rec.Actions, rec.Dispositions, w.actions, w.dispositions)
		}
		if !rec.SettledOnEveryPath || !rec.OnceOnEveryPath || rec.Stranded {
			t.Errorf("%s: proof record = %q, want settled once on every path", rec.Proposal, rec.String())
		}
	}
	if len(proof.OpenAtExit) != 0 {
		t.Errorf("OpenAtExit = %v, want none", proof.OpenAtExit)
	}
}

// TestWhenGuardedSettleKeepsItsSkipAlternative pins the half of the guarded
// join yaah-m2b6 must leave alone. A settle behind a plain `when:` can be
// skipped, and the entry state it would have disposed of flows past it: branch
// arms are alternatives the scheduler chooses between, while a `when:` is a
// skip the same path can take. So a proposal whose only settle is guarded is
// still a leak, and a later settle that catches it is still a double settle on
// the paths that did run the guard.
func TestWhenGuardedSettleKeepsItsSkipAlternative(t *testing.T) {
	build := `  on_abort: halt
  params:
    task: { type: string }
  steps:
    - id: build
      kind: delegate
      role: developer
      lane: proposal
      prompt: build it
`
	steps := build + `    - id: land
      kind: settle
      needs: [build]
      when: { from: params.task, equals: land }
      proposals: { from: steps.build.output }
      action: apply
      on_empty: fail
`
	catch := `    - id: cleanup
      kind: settle
      needs: [land]
      proposals: { from: steps.build.output }
      action: discard
      on_empty: fail
`
	// subsumer is an unguarded consumer of the guarded settle whose join drops
	// the skip alternative, a branch downstream of it, and a node behind the
	// branch's arm that needs the settle, the consumer and the arm. The arm
	// makes that node a guarded union, and the settle is strictly upstream of
	// the consumer and the arm alike, so the filter used to drop the one edge
	// still carrying the skipped settle's open token, and the leak at the
	// union went unreported.
	subsumer := `    - { id: verify, kind: delegate, role: reviewer, lane: report, needs: [land], prompt: verify }
    - id: pick
      kind: branch
      needs: [verify]
      on: params.task
      cases:
        - { value: land, then: arm }
      default: done
    - { id: arm, kind: emit, value: ok }
    - { id: done, kind: emit, value: ok }
    - { id: n, kind: emit, needs: [arm, land, verify], value: ok }
`
	// looped moves the guarded settle to the end of a loop body. compute takes
	// a container's exit from its body's last exit, so the loop hands on the
	// skip alternative while carrying no guard of its own, and the filter used
	// to read it as plain and drop its edge at the union the way it once
	// dropped the settle's.
	looped := build + `    - id: loop
      kind: loop
      needs: [build]
      max_iterations: 1
      body:
        - id: land
          kind: settle
          proposals: { from: steps.build.output }
          action: apply
          on_empty: fail
          when: { from: params.task, equals: land }
    - { id: r, kind: emit, needs: [loop], value: ok }
    - id: pick
      kind: branch
      needs: [r]
      on: params.task
      cases:
        - { value: land, then: arm }
      default: done
    - { id: arm, kind: emit, value: ok }
    - { id: done, kind: emit, value: ok }
    - { id: n, kind: emit, needs: [loop, arm], value: ok }
`
	cases := []struct {
		name string
		doc  string
		// at is the path WF021 anchors to: the producer for the leak, the
		// second disposer's handle for the double settle.
		at  string
		sub string
	}{
		{
			name: "only settle is guarded",
			doc:  steps,
			at:   "steps.build",
			sub:  "never settled on every reachable path",
		},
		{
			name: "a later settle catches the skip",
			doc:  steps + catch,
			at:   "steps.cleanup.proposals",
			sub:  "already disposed of on the paths reaching it (apply by steps.land)",
		},
		{
			name: "a subsumed predecessor still carries the skip at a guarded union",
			doc:  steps + subsumer,
			at:   "steps.build",
			sub:  "never settled on every reachable path",
		},
		{
			name: "a guarded settle ending a loop body keeps its skip alternative",
			doc:  looped,
			at:   "steps.build",
			sub:  "never settled on every reachable path",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := findingsOf(t, tc.doc)
			if got := codeList(diags); got != CodeWF021 {
				t.Fatalf("emission sequence = %q, want exactly %s;%s", got, CodeWF021, render(diags))
			}
			d := findingAt(t, diags, CodeWF021, tc.at)
			if !strings.Contains(d.Message, tc.sub) {
				t.Errorf("WF021 message = %q, want it to contain %q", d.Message, tc.sub)
			}
		})
	}
}

// swapBlock replaces one exact block of a fixture and fails when the block is
// not there, so a fixture edit cannot turn a negative row into the accepted
// document unnoticed.
func swapBlock(t *testing.T, doc, old, new string) string {
	t.Helper()
	if !strings.Contains(doc, old) {
		t.Fatalf("fixture no longer holds the block to swap:\n%s", old)
	}
	return strings.Replace(doc, old, new, 1)
}

// TestLinearityDenseForwardNeedsIsBounded pins the cost of the predecessor
// filter on the densest graph the spec accepts: N emit steps where step i
// needs every earlier one. Each node's fan-in is its index, and subsumed asks
// a pairwise question per predecessor pair, so a filter answered by a
// reachability walk per pair is cubic in N over a walk that is itself linear
// in the graph — minutes on a document that is legal and dispatches nothing.
// The closure answers the question once per graph instead. The bound is
// generous so a slow CI runner does not flake, and far below what the
// walk-per-pair version takes.
func TestLinearityDenseForwardNeedsIsBounded(t *testing.T) {
	const steps = 200 // under spec.MaxNodes, which counts every node
	var doc strings.Builder
	doc.WriteString("apiVersion: yaah.workflow/v1\nkind: Workflow\nmetadata: {name: dense-forward-needs}\nspec:\n  steps:\n")
	for i := 0; i < steps; i++ {
		fmt.Fprintf(&doc, "    - { id: s%d, kind: emit", i)
		if i > 0 {
			doc.WriteString(", needs: [")
			for j := 0; j < i; j++ {
				if j > 0 {
					doc.WriteString(", ")
				}
				fmt.Fprintf(&doc, "s%d", j)
			}
			doc.WriteString("]")
		}
		doc.WriteString(", value: ok }\n")
	}
	start := time.Now()
	g, diags := Validate([]byte(doc.String()))
	if g == nil {
		t.Fatalf("document did not resolve:%s", render(diags))
	}
	if len(diags) != 0 {
		t.Fatalf("want zero findings for a legal document, got:%s", render(diags))
	}
	Prove(g)
	elapsed := time.Since(start)
	t.Logf("%d densely needing steps validated and proved in %s", steps, elapsed)
	if elapsed > 5*time.Second {
		t.Errorf("validating and proving %d densely needing steps took %s; want under 5s", steps, elapsed)
	}
}
