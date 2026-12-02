// Package validate holds the workflow DSL validators. Rules are plain
// functions over the resolved ir.Graph returning []Diagnostic: no
// framework, no registry, no reflection. A rule never mutates the graph and
// never assumes the graph was built honestly, and an aggregate runs every
// rule in its family so a caller reports all findings at once instead of
// only the first.
//
// Rule codes are the stable contract with authors and with the trace
// surface. This family owns the structural rules:
//
//	WF001  the document does not describe a graph: strict decoding or
//	       resolution failed (unknown fields, unknown enum values,
//	       missing required fields, parse limits, unbound references)
//	WF002  node ids are unique in their scope and every step reference
//	       (needs, branch arms, gate dispositions) names a step that exists,
//	       and a call names a subworkflow the registry resolves: a legal
//	       name under --workflow-root loadable as a document, or a shape
//	       that cannot be one (path shapes are refused as names)
//	WF003  needs is acyclic, a call node's declared depth is bounded, and
//	       the call graph the registry resolves is acyclic across documents
//	       within the depth ceiling — the direct self-call stays the one
//	       legal recursion, bounded by its declared max_depth
//	WF004  every node is reachable from the entry set
//	WF005  output bindings have non-empty unique names in their scope, and a
//	       declared schema is a schema name or a well-formed JSON Schema
//	       object
//
// The value and template family owns what a structurally sound graph can
// still get wrong about the values it moves. Rules read the IR's compiled
// templates and selectors, never the source strings, and stay silent about
// any value whose type or shape nobody declared — "shallow but explicit":
// a finding always names a declaration the graph really carries.
//
//	WF010  every compiled reference resolves in scope: a declared param, a
//	       step the node can see, output or collect, an item binding or
//	       index inside the body that declares it
//	WF011  a consumer reads the kind of value it acts on — fanout.over,
//	       settle.proposals, and settle.where need a list, branch.on and the
//	       seed/continue/fork bindings must not read one, json_merge needs
//	       objects, and a declared output type cannot contradict its own
//	       schema
//	WF012  a field a reference reads exists in the shape the producer
//	       declares, whether it is read through an access path or through a
//	       selector's field:
//	WF013  no recursion and no calls: a node cannot read its own output or
//	       the collect of the fan-out that contains it, a compiled name is a
//	       plain identifier rather than an invocation, and a template's
//	       segments and references agree
//	WF014  a payload field belongs to its node kind: cases on a branch,
//	       on_pass on a gate, until on a loop, over on a fan-out, role on a
//	       delegate — a field the resolver drops is a constraint the author
//	       believes is set
//
// The proposal linearity family closes the catalog. It is a dataflow analysis
// over the resolved graph rather than a runtime check written twice, and its
// subject is a document's settlement plan: which steps retain a proposal, and
// what happens to each one.
//
//	WF020  settle.proposals refers to a proposal-lane collection
//	WF021  every proposal is settled exactly once on every reachable path
//	WF022  a select or apply target was not released or discarded earlier
//	WF023  parallel applies name disjoint paths or are ordered by needs
//	WF024  on_conflict: skip has a later settle that catches what it skipped
//	WF025  a run that can end with proposals open says so
//	WF026  a settle over a possibly-empty set declares on_empty
//	WF027  continue_from and fork_from name one proposal from the same role
//	       and lane, and a fork leaves its source settled elsewhere
//	WF028  select candidates are inhabited and a judge policy declares its
//	       judge
//	WF029  a fan-out over a run-time list stays inside the concurrency the
//	       workflow budgets
//	WF038  a settle's `where` reads the same source its `proposals` does, so a
//	       filter selects from the set it filters instead of correlating two
//	       steps' sets — a join the scheduler does not perform, which used to
//	       surface only as a run-time abort after every dispatch had run
//	       (yaah-xhbs)
//
// The analysis carries, for each proposal token — a producing node, keyed by
// its path — the set of paths along which it is still open, already settled
// once, or settled twice, and it joins those sets the way the scheduler joins
// steps: needs and data dependencies are completions, so the later state
// wins; branch arms and gate dispositions are alternatives, so they union,
// which is what turns a proposal settled in one arm only into a leak on the
// other. A predecessor that another predecessor already waited for is
// dropped before exit states are combined (`incoming` in proposal_flow.go,
// yaah-m2b6), so a step that needs a release and also reads the delegate
// that release waited for takes only the state after the release — which is
// what lets a seeded repair arm (source released after the seeded delegate,
// as the alternative to an arm that applies it) settle its source on every
// arm; a settle behind a plain `when:` keeps its skip alternative — and
// `incoming` never subsumes a `when:`-guarded predecessor, whose edge may be
// the only one still carrying it — so a leak or a double settle there is
// still reported at the settle's own exit and wherever that state is unioned:
// every guarded join, and every run end it reaches directly.
// A body's proposals leave it through its container's collect and nowhere
// else, and an empty SettlePolicy is read as the runtime default
// path_disjoint because resolve does not materialize it. Repetition is
// collapsed: one token stands for a proposal produced per item or per
// iteration, since a settlement expression is written over the set, and a
// filtered or conflict-skipped settle counts as naming its set rather than as
// disposing of every element of it — partial coverage is WF024's and WF026's
// subject, not WF021's. WF025 reads the document-level `on_abort` (yaah-0u0v.24):
// any of its three values discharges the finding, because the rule's subject is
// that the author said what becomes of the residue, not which thing they said.
// Prove publishes the resulting disposition map as a
// SettlementProof for `yaah workflow explain`.
//
// Linearity is the last family the plan calls for, so the table above is the
// whole contract between this package and the documents it checks: adding a
// rule still means a new constant and a row here, but there is no reserved
// range left to grow into.
//
// WF014 is an extension of the plan catalog, which listed this family as
// WF010–WF013. It is appended to the family rather than folded into WF011
// because "the value is the wrong shape" and "the value was written where no
// shape can hold it" are different fixes, and the codes are the contract
// authors and the trace surface depend on.
//
// Values is the aggregate for that family and Validate runs it after
// Structural. It takes the authoring document alongside the graph for one
// reason: ir.compileSelector does not carry Selector.Field into the IR
// (bead yaah-0u0v.32), so the only place a `where: {field: verdict}` still
// exists is the document. A nil document runs every other check and keeps
// that one silent.
//
// Scope discipline is shared by WF005 and this family, and is stated once
// here because both files enforce halves of it. A name a node binds is
// unique in the scope a reader resolves it in: step ids at the top level,
// earlier siblings inside a body, and nothing visible across that boundary
// in either direction. Output names follow the same rule — a container's
// body is its own namespace, and a body-local name may not shadow a
// top-level one — because a fan-out body rebinds per item and cannot own a
// graph-wide handle.
//
// The authority and cost family treats the workflow file as a permission
// plan: what a run may touch, and how much it may spend. Authority and Cost
// both take an Env of plain host data — role registry, declared worlds,
// network ceiling, configured caps — because the validator must not import
// the runtime; the CLI (bead yaah-0u0v.9) resolves Env from the live
// registry and configuration. A zero field means "not configured", and the
// rule declines that axis rather than inventing a ceiling. Authority judges
// every node, reachable or not — a stranded escalation is still a defect in
// the plan, and WF004 has already said why it will not run — while the
// Explain summary counts only reachable nodes, because a run cannot touch
// what the scheduler cannot enter.
//
//	WF030  every dispatch names a role the host registry knows and may
//	       delegate to; a primary-only persona is refused by name
//	WF031  filesystem grants are world-relative, disjoint within one
//	       dispatch, and inside a world the host declares; an emit
//	       artifact path may not climb out of its world either
//	WF032  a network mode may narrow the host ceiling but never widen
//	       it, and a broker with no configured hosts admits nothing
//	WF033  the worst-case dispatch count — fan-out bound × enclosing
//	       loop bound × call expansion over reachable nodes — fits the
//	       declared budget, and the declared budget fits the host
//	       ceiling; a bound the document does not supply makes the
//	       estimate a floor, flagged as such, rather than a guess
//	WF034  every loop declares max_iterations and every fan-out declares
//	       max_parallel: repetition is bounded in the document, not at
//	       run time
//	WF035  prompts and cost limits stay within the configured caps that
//	       sit above the decode-level floor
//	WF036  no credential is written into the document itself — a marker
//	       tripwire until the vocabulary grows a `secrets:` reference
//	WF037  a gate has exactly one runnable condition: one of assert/judge, an
//	       assert name the fixed registry holds, arguments that check reads, and
//	       a non-empty judge prompt
//
// Explain is the family's summary artifact for the CLI: the authority union
// (every reachable grant at its widest access, every broker host, every
// artifact path, sorted and deduplicated so two runs over one graph agree
// byte for byte) and the worst-case cost.
package validate
