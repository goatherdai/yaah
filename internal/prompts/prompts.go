// Package prompts provides the embedded system prompt identity and
// assembly functions for constructing the full system prompt from
// multiple layers: embedded identity, user context, project context,
// memory, and skills.
package prompts

import (
	"embed"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/goatherdai/yaah/internal/instructions"
	"github.com/goatherdai/yaah/internal/skills"
)

// IdentityPrompt is the default system identity shipped with the yaah
// binary. It defines what yaah is, its principles, capabilities, and
// behavioral rules.
//
//go:embed identity.md
var IdentityPrompt string

// SubAgentIdentityPrompt is the lean identity shipped to dispatched
// sub-agents. It deliberately omits the main identity's orchestration
// guidance (delegate usage, dispatch waves, trusting sub-agent
// output) — sub-agents cannot act on any of it. The runner prepends the
// environment header on top of this and appends role guidance, the
// response contract, and escalation rules.
//
//go:embed subagent_identity.md
var SubAgentIdentityPrompt string

// subAgentIdentityNoToolsRaw is the zero-tool variant of the sub-agent
// identity: an explicit no-tools directive followed by an identity block
// without the tool-batching cardinal rule or any named-tool guidance.
// InjectNoToolsIdentity swaps it in for roles whose tool set is empty
// (#329) — the standard identity's "work with the tools your role
// provides" framing makes tool-less roles fabricate command output.
//
//go:embed subagent_identity_notools.md
var subAgentIdentityNoToolsRaw string

//go:embed summary_template.md
var summaryTemplate string

//go:embed contract_rules.md
var contractRules string

//go:embed escalation.md
var escalation string

//go:embed chunk_summarizer.md
var chunkSummarizerRaw string

//go:embed steering_message.md
var steeringMessageRaw string

//go:embed wrap_up.md
var wrapUpMessageRaw string

//go:embed open_todos.md
var openTodosMessageRaw string

// OpenTodoMessage returns the notice injected at the start of a run whose
// todo list still holds non-terminal items (yaah-dax8): the model is told
// how many remain open and asked to finish or cancel them. Like the wrap-up
// notice it is transient — it lives in the request only.
func OpenTodoMessage(count int) string {
	s := strings.TrimSpace(openTodosMessageRaw)
	return strings.ReplaceAll(s, "{{COUNT}}", fmt.Sprint(count))
}

//go:embed budget_exhausted.md
var budgetExhaustedMessageRaw string

//go:embed environment_header.md
var environmentHeaderRaw string

//go:embed subagent_tools.md
var subAgentToolsRaw string

//go:embed retained.md
var retainedRaw string

//go:embed confinement.md
var confinementRaw string

//go:embed oneshot.md
var oneShotRaw string

//go:embed tools/*.md
var ToolsFS embed.FS

// SummaryTemplate returns the anchored summary prompt template used during
// context compaction. It instructs the model to produce a structured
// Markdown summary with fixed sections.
func SummaryTemplate() string {
	return summaryTemplate
}

// ContractRules returns the Contract Rules preamble injected into
// sub-agent system prompts. It defines the evidence/interpretation
// field contract that sub-agents must follow.
func ContractRules() string {
	return contractRules
}

// ToolDescription returns the human-readable description of a built-in tool
// from the embedded tools/*.md directory. Returns an empty string if the
// named tool has no description file.
func ToolDescription(name string) string {
	data, err := ToolsFS.ReadFile("tools/" + name + ".md")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// Escalation returns the escalation format block injected into
// sub-agent system prompts. It defines the fenced escalation block
// and severity levels for structured error reporting.
func Escalation() string {
	return escalation
}

// OneShotGuidance returns the non-interactivity notice injected into
// one-shot sessions (`yaah "prompt"`): no human is watching, questions
// dead-end the run, withheld actions awaiting an approval that cannot
// arrive dead-end it just the same, and sensible defaults beat
// unanswerable questions.
func OneShotGuidance() string {
	return strings.TrimSpace(oneShotRaw)
}

// SubAgentToolsGuidance returns the orchestrator guidance block on delegating
// to a sub-agent (and why long-horizon exploration is worth delegating).
// Injected in local mode; the retained-lane specifics are a separate block.
func SubAgentToolsGuidance() string {
	return strings.TrimSpace(subAgentToolsRaw)
}

// RetainedModeGuidance returns the retained-lane guidance block (Plan 7 Phase
// 2): how a sub-agent's work comes back as a sealed proposal, and how to settle
// it with the proposal tool. Injected when agents.subagent.mode is retained.
func RetainedModeGuidance() string {
	return strings.TrimSpace(retainedRaw)
}

// ConfinementSubAgentGuidance is the sub-agent prompt delta for a confined
// dispatch (Plan 7 Phase 3): it states the one writable root, that housekeeping
// writes are redirected into it, and — the part that matters most in practice —
// that git write commands cannot run, because a worktree's index and object
// store live in the original repository. Without it a sub-agent asked to
// "commit the fix" spends turns retrying a write the kernel will always refuse.
func ConfinementSubAgentGuidance(worktree, network string, brokerPort int, omittedHostNetwork []string, enforced bool) string {
	// The jail half follows ENFORCEMENT: a placement that will refuse at Exec has
	// no writable root to describe, and describing one would be a claim about a
	// boundary that does not exist.
	var body string
	if enforced {
		body = strings.TrimSpace(confinementRaw)
		if worktree != "" {
			body += "\n\nThis worktree is `" + worktree + "`."
		}
	}

	// Normalized once: the switch and the omission note must not be able to
	// disagree about whether the posture is restrictive.
	n := strings.ToLower(strings.TrimSpace(network))
	// Say the egress posture before the sub-agent meets it: a fetch that fails
	// with a bare connection error is how a confined agent burns turns guessing.
	// It follows the POSTURE, not enforcement — a dispatch refused a jail still
	// must not reach the network from outside one.
	switch n {
	case "deny_all":
		body += "\n\n**There is no network egress from this sandbox.** Anything that fetches " +
			"(a dependency download, a package install, an HTTP call) will fail; work with what is " +
			"already in the tree, and say so in your report rather than retrying."
	case "broker":
		body += "\n\n**Network egress is limited to an allowlist** through a broker: only the hosts " +
			"the session allows are reachable, and anything else is refused. Do not retry a blocked " +
			"host; report it."
		if brokerPort > 0 {
			body += fmt.Sprintf(" `HTTP_PROXY`/`HTTPS_PROXY` already point at it (`http://127.0.0.1:%d`), "+
				"so tools that honour the usual proxy variables route through it without configuration; "+
				"a client that ignores them, or connects to an address directly, is refused.", brokerPort)
		}
	}
	// Any restrictive posture omits the tools that would make their request from
	// outside the sandbox, so every such posture says so — not just deny_all.
	if n != "" && n != "allow_all" && len(omittedHostNetwork) > 0 {
		body += " The tools `" + strings.Join(omittedHostNetwork, "`, `") + "` are not available to you here: " +
			"they would make the request from outside the sandbox, which is the thing the posture exists to prevent."
	}
	return strings.TrimSpace(body)
}

// hostOnlyReasons explains, per tool, why it is absent from an isolated
// session — the wording the model needs to work around the gap instead of
// retrying a call that cannot succeed. Keep in sync with the hostOnly()
// markers in internal/tools/filesystem_tools.go.
var hostOnlyReasons = map[string]string{
	"role":               "role files are harness configuration the host reads, not workspace content; roles still load — you just cannot manage role files from this session",
	"background_process": "it drives the host's process manager; a container would need its own — run long-lived commands in the background with your shell tool instead",
	"go_refactor":        "it reads the filesystem through the Go toolchain on the host; go_outline, go_test, and go_mod cover the Go tooling need",
}

// IsolatedWorkspaceGuidance is the isolated-mode prompt delta (plan §2.2,
// the condition that makes Option A acceptable): the model is told which
// tools are unavailable and why, and how changes reach the host. Without
// it the model attempts background_process and receives an unexplained
// "tool not found".
//
// omitted are the host-only tool names this session actually skipped (the
// wiring collects them as it curates the registry); mcpOmitted are the
// MCP-served tool names isolated mode leaves out because they execute on
// the host. Skill and plan stay registered but read-only — their
// mutating actions manage host harness configuration, which the isolated
// workspace must not write around apply_out.
//
// beltRemoved are the tools the session's tool belt excluded on top of
// that (yaah-w8x). The guidance must not contradict itself: the
// apply_out, skill/plan, and delegate sentences are only stated for the
// tools that are actually there.
func IsolatedWorkspaceGuidance(omitted, mcpOmitted, beltRemoved []string) string {
	var b strings.Builder
	b.WriteString("## Isolated workspace\n\n")
	b.WriteString("This session runs in an isolated workspace: your file tools and shell commands execute inside a container holding a copy of this repository. ")
	b.WriteString("Every change you make stays in the container — the host's working tree is untouched until the user accepts it.\n")

	if len(omitted) > 0 {
		b.WriteString("\nThe following tools exist in local sessions but are NOT available here; do not attempt them:\n")
		for _, name := range omitted {
			if reason, ok := hostOnlyReasons[name]; ok {
				b.WriteString("\n- `" + name + "`: " + reason + ".")
			} else {
				b.WriteString("\n- `" + name + "`: unavailable in isolated mode.")
			}
		}
	}
	if len(mcpOmitted) > 0 {
		b.WriteString("\n\nMCP-served tools are omitted in isolated mode — they run on the host, which the workspace cannot contain: ")
		b.WriteString("`" + strings.Join(mcpOmitted, "`, `") + "`.")
	}
	// The belt count covers only the tools the omitted list does not
	// already name: a host-only leaf tool the belt also excludes is one
	// absence, not two.
	extra := make([]string, 0, len(beltRemoved))
	for _, name := range beltRemoved {
		if !slices.Contains(omitted, name) {
			extra = append(extra, name)
		}
	}
	if len(extra) > 0 {
		// A count, not a list: the exact set is in the request's schemas.
		b.WriteString("\n\nThis session's tool belt excludes " + strconv.Itoa(len(extra)) + " further tool(s). Do not attempt them.")
	}
	// The read-only note is per tool: one of them may be excluded by the
	// belt while the other is still there.
	var readOnly []string
	for _, name := range []string{"skill", "plan"} {
		if !hasTool(beltRemoved, name) {
			readOnly = append(readOnly, "`"+name+"`")
		}
	}
	switch {
	case len(readOnly) == 2:
		b.WriteString("\n\nThe `skill` and `plan` tools are read-only here: `plan` disables create/approve/edit/delete, `skill` disables create/edit — they manage host harness configuration (.agents/). Their list/show/load/search actions work as usual.\n")
	case len(readOnly) == 1 && readOnly[0] == "`plan`":
		b.WriteString("\n\nThe `plan` tool is read-only here: its create/approve/edit/delete actions are disabled because it manages host harness configuration (.agents/). Its list/show actions work as usual.\n")
	case len(readOnly) == 1 && readOnly[0] == "`skill`":
		b.WriteString("\n\nThe `skill` tool is read-only here: its create/edit actions are disabled because it manages host harness configuration (.agents/). Its load/list/search actions work as usual.\n")
	}

	if hasTool(beltRemoved, "apply_out") {
		b.WriteString("\nThis session's tool belt excludes `apply_out`, so changes cannot leave the container in this session — they stay in the container, and the host's tree is never touched.\n")
	} else {
		b.WriteString("\nChanges leave the container only through `apply_out`, which requires the user's approval:\n")
		b.WriteString("- Call `apply_out` with `dry_run: true` to see the diff that would land; the host is untouched.\n")
		b.WriteString("- When the user accepts the work (\"ship it\", \"apply the changes\", \"looks good\"), call `apply_out` without `dry_run` and let them approve. A dry run must come first — the approval prompt shows only the arguments, so the user approves the diff you showed them, or nothing.\n")
		b.WriteString("- Until it runs, your changes exist only in the container. Never claim they are saved, committed, or in the repository.\n")
	}
	if !hasTool(beltRemoved, "delegate") {
		b.WriteString("\nSub-agents you dispatch with delegate run inside the same container as you (they inherit this session's sandbox, changes and all) — their file work is isolated with yours and reaches the host only through apply_out.\n")
	}
	return b.String()
}

// hasTool reports whether a tool name appears in a list.
func hasTool(names []string, name string) bool {
	return slices.Contains(names, name)
}

// ToolBeltGuidance tells the model that the session runs a reduced tool
// set. It names nothing: the exact set is in the request's schemas, and
// a list would be a per-call cost in either direction (yaah-w8x).
func ToolBeltGuidance(excluded int) string {
	if excluded <= 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Tool belt\n\n")
	b.WriteString("This session runs with a reduced tool set: the tools in your tool list are the only ones available. ")
	b.WriteString("Do not attempt any other tool — if none of them can do the job, say so instead.\n")
	return b.String()
}

// MountableFamily is the prompt-side shape of a mountable tool family
// (yaah-6mi9.5). A local type, not tools.ToolFamily: the tools package
// imports this one for its descriptions, and the family's authority
// (the map the toolbelt mounts from) lives there; the wiring converts
// at the single call site.
type MountableFamily struct {
	Name        string
	Description string
	Tools       []string
}

// MountableToolFamilies renders the lazy toolbelt's stub block: the
// recognition surface for folded tools (yaah-6mi9.5, designed in
// docs/lazy-toolbelt-design.md). One line per family, full membership,
// no ellipses — a hidden member is a tool the model cannot ask for,
// and a line costs ~25–50 tokens against ~780 per schema. This block
// is why the ToolBeltGuidance sentence stays true in a folded
// session: "do not attempt any other tool" — the named families are
// the instructed exception, one mount away.
func MountableToolFamilies(families []MountableFamily) string {
	if len(families) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Mountable tool families\n\n")
	b.WriteString("These tools are not loaded. Mount a family with the `toolbelt` tool (action: mount) to load it for the rest of the session; mounting costs a turn and widens every later call.\n")
	for _, f := range families {
		fmt.Fprintf(&b, "- %s: %s (%s)\n", f.Name, f.Description, strings.Join(f.Tools, ", "))
	}
	return b.String()
}

// SubAgentUnavailableTools names the tools a role asked for that this
// environment cannot offer — a shell the machine does not have, Go
// toolchain machinery in a workspace that is not a Go module (yaah-9n0).
// Without the notice the model calls a tool that is not registered and
// narrates the failure as a result.
func SubAgentUnavailableTools(names []string) string {
	if len(names) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Unavailable tools\n\n")
	b.WriteString("These tools are not available in this environment; do not attempt them:\n")
	for _, name := range names {
		b.WriteString("\n- `" + name + "`")
	}
	b.WriteString("\n")
	return b.String()
}

// IsolatedSubAgentGuidance is the isolated-mode prompt delta for a
// sub-agent (plan §1.3, decision D2): unlike the session-level delta, it
// does not describe the apply_out workflow — the parent session owns the
// apply — it tells the sub-agent that its tools run in the container and
// that its work exists nowhere else. dropped are the host-only tool names
// the role profile asked for that isolated mode omitted, so the sub-agent
// does not retry a call that cannot succeed.
func IsolatedSubAgentGuidance(dropped []string) string {
	var b strings.Builder
	b.WriteString("## Isolated workspace\n\n")
	b.WriteString("You run inside the same isolated container as the agent that dispatched you: your file tools and shell commands operate on the container's copy of the repository, never the host. Your changes stay in the container — never claim they are saved, committed, pushed, or in the repository. The parent session decides when the work leaves the container; you cannot do it yourself.\n")
	if len(dropped) > 0 {
		b.WriteString("\nThe following tools your role normally has are NOT available here; do not attempt them:\n")
		for _, name := range dropped {
			if reason, ok := hostOnlyReasons[name]; ok {
				b.WriteString("\n- `" + name + "`: " + reason + ".")
			} else {
				b.WriteString("\n- `" + name + "`: unavailable in isolated mode.")
			}
		}
	}
	return b.String()
}

// --- Chunk summarizer helpers ---

var (
	chunkSummarizerSections []string
	chunkSectionsErr        error
	chunkSectionsOnce       sync.Once
)

func initChunkSections() {
	chunkSectionsOnce.Do(func() {
		chunkSummarizerSections = strings.Split(strings.TrimSpace(chunkSummarizerRaw), "\n---\n")
		if len(chunkSummarizerSections) != 4 {
			chunkSectionsErr = fmt.Errorf("chunk_summarizer.md: expected 4 sections, got %d", len(chunkSummarizerSections))
			slog.Error("embedded template malformed", "error", chunkSectionsErr)
		}
	})
}

func chunkSection(idx int) string {
	initChunkSections()
	if chunkSectionsErr != nil || idx >= len(chunkSummarizerSections) {
		return ""
	}
	return chunkSummarizerSections[idx]
}

// ChunkPreamble returns the "Summarize chunk X/Y…" prompt with the
// given index and total substituted for {{NUM}} and {{TOTAL}}.
func ChunkPreamble(num, total int) string {
	s := chunkSection(0)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "{{NUM}}", fmt.Sprint(num))
	s = strings.ReplaceAll(s, "{{TOTAL}}", fmt.Sprint(total))
	return s
}

// ChunkSummarizerRole returns the system role for per-chunk
// summarization.
func ChunkSummarizerRole() string {
	return chunkSection(1)
}

// ChunkMergerPreamble returns the preamble for merging partial
// summaries into one coherent summary.
func ChunkMergerPreamble() string {
	return chunkSection(2)
}

// ChunkMergerRole returns the system role for meta-summarization
// (merging partial summaries).
func ChunkMergerRole() string {
	return chunkSection(3)
}

// --- Steering message ---

// SteeringMessage returns the loop-detection steering prompt with
// {{TOOL}} and {{COUNT}} replaced by the given values.
func SteeringMessage(tool string, count int) string {
	s := steeringMessageRaw
	s = strings.ReplaceAll(s, "{{TOOL}}", fmt.Sprintf("%q", tool))
	s = strings.ReplaceAll(s, "{{COUNT}}", fmt.Sprint(count))
	return s
}

// EvidenceSteerMessage is injected when the evidence guard sees repeated
// calls or unchanged re-reads with no new information.
func EvidenceSteerMessage(stale, distinct int) string {
	return fmt.Sprintf(
		"[STEER] No new evidence in the last %d tool calls (%d distinct results). "+
			"You are re-reading files or repeating searches that already answered the question. "+
			"Stop exploring: summarize what you have, or change approach with a concrete new question.",
		stale, distinct)
}

// --- Wrap-up notice ---

// WrapUpMessage returns the iteration-budget warning injected when an
// agent loop nears its turn cap, with {{COUNT}} replaced by the number
// of working turns remaining before the run is force-ended.
func WrapUpMessage(count int) string {
	s := strings.TrimSpace(wrapUpMessageRaw)
	return strings.ReplaceAll(s, "{{COUNT}}", fmt.Sprint(count))
}

// BudgetExhaustedMessage returns the notice injected on the iteration
// after the soft tool-turn cap has stripped tools. It tells the model
// that no tool can execute, so a narration of the next step is a dead
// end — the response must be the final report instead.
func BudgetExhaustedMessage() string {
	return strings.TrimSpace(budgetExhaustedMessageRaw)
}

// --- Environment header ---

// environmentShellSentence is the shell clause of the environment header,
// rendered into {{SHELL_SENTENCE}} only when the caller has a shell to
// advertise. An empty shell omits the whole sentence so a tool-less
// sub-agent never receives the "use it for all shell commands" imperative
// (#329).
const environmentShellSentence = "Default shell: %s — use it for all shell commands. Shell commands already start in the working directory; do not prefix them with `cd`. "

// EnvironmentHeader renders the embedded environment_header.md template
// with {{OS}}, {{ARCH}}, {{SHELL_SENTENCE}}, and {{CWD}} replaced by the
// given values. It is the single source of truth for the environment
// block shared by the main agent and sub-agents. An empty shell drops the
// shell sentence entirely — callers whose tool set carries no shell pass
// "" so the OS and working-directory lines render without a dangling
// separator.
func EnvironmentHeader(os, arch, shell, cwd string) string {
	s := environmentHeaderRaw
	sentence := ""
	if shell != "" {
		sentence = fmt.Sprintf(environmentShellSentence, shell)
	}
	s = strings.ReplaceAll(s, "{{OS}}", os)
	s = strings.ReplaceAll(s, "{{ARCH}}", arch)
	s = strings.ReplaceAll(s, "{{SHELL_SENTENCE}}", sentence)
	s = strings.ReplaceAll(s, "{{CWD}}", cwd)
	return s
}

// BuiltinRolesFS embeds the built-in sub-agent role definitions under
// roles/*.md. Each file is a YAML frontmatter block + markdown body
// that together define a role's tool set, limits, and system guidance.
// Filesystem roles in ~/.agents/roles/ (or ./.agents/roles/) extend
// this set at runtime without recompilation.
//
//go:embed roles/*.md
var BuiltinRolesFS embed.FS

// FormatDirectives renders a directive list as a markdown section
// suitable for embedding in a system prompt. The framing deliberately
// primes the model before the list (mandatory + precedence over
// conflicting guidance) and closes with a consequence line, since
// flatly-worded directives are routinely dropped by flash-tier models.
func FormatDirectives(directives []string) string {
	var b strings.Builder
	b.WriteString("## Session directives\n\n")
	b.WriteString("**MANDATORY — highest priority.** These directives supersede any conflicting instructions elsewhere in this prompt, including role guidance and default tone or style conventions. Apply every directive to every response, without exception.\n\n")
	for _, d := range directives {
		b.WriteString("- " + d + "\n")
	}
	b.WriteString("\nA response that ignores these directives is a failure, regardless of its other quality.")
	return b.String()
}

// InjectAfterIdentity inserts the directives block immediately after the
// embedded identity prompt inside prompt, so directives sit at the top
// of the assembled system prompt rather than buried at the end. If the
// identity block is not present (e.g. a custom system prompt override),
// the block is appended at the end instead. Returns prompt unchanged
// when directives is empty.
//
// This is the anchor-less entry point: prompts assembled by BuildMarked
// should inject through InjectAfterIdentityAt, which keeps the placement
// correct even when the identity text is not the embedded default.
func InjectAfterIdentity(prompt string, directives []string) string {
	if len(directives) == 0 {
		return prompt
	}
	block := FormatDirectives(directives)
	if identity := strings.TrimSpace(IdentityPrompt); identity != "" {
		if i := strings.Index(prompt, identity); i >= 0 {
			pos := i + len(identity)
			return prompt[:pos] + "\n\n" + block + prompt[pos:]
		}
	}
	if prompt == "" {
		return block
	}
	return prompt + "\n\n" + block
}

// InjectAfterIdentityAt inserts the directives block after the identity
// block, anchoring on identityEnd — the offset BuildMarked returns — when
// the embedded identity cannot be located by substring search, which is
// the case for a prompt whose identity is not the embedded default (a
// custom persona). A prompt that does carry the embedded identity resolves
// the anchor to exactly the position InjectAfterIdentity finds, so both
// entry points place the block byte-for-byte identically there. A prompt
// with neither the embedded identity nor a usable anchor (unset or out of
// bounds, e.g. test-constructed) falls back to InjectAfterIdentity, whose
// last resort is appending at the end. Returns prompt unchanged when
// directives is empty.
func InjectAfterIdentityAt(prompt string, identityEnd int, directives []string) string {
	if len(directives) == 0 {
		return prompt
	}
	anchor := -1
	if identity := strings.TrimSpace(IdentityPrompt); identity != "" {
		if i := strings.Index(prompt, identity); i >= 0 {
			anchor = i + len(identity)
		}
	}
	if anchor < 0 && identityEnd > 0 && identityEnd <= len(prompt) {
		// Provenance check (yaah-21uk.17): trust the BuildMarked anchor
		// only when it lands on a line boundary (start of a line or EOF).
		// A foreign prompt's offset pointing mid-line is not a valid
		// identity anchor; fall back to InjectAfterIdentity instead.
		if identityEnd == len(prompt) || prompt[identityEnd] == '\n' {
			anchor = identityEnd
		}
	}
	if anchor < 0 {
		return InjectAfterIdentity(prompt, directives)
	}
	return prompt[:anchor] + "\n\n" + FormatDirectives(directives) + prompt[anchor:]
}

// InjectNoToolsIdentity swaps the standard sub-agent identity inside
// prompt for the zero-tool variant, which leads with an explicit
// "You have NO tools" directive placed before the identity text — early
// position matters because flash-tier models weight early instructions.
// The variant drops the tool-batching cardinal rule and all named-tool
// guidance, which are contradictions a tool-less role would otherwise
// resolve by fabricating command output (#329). If the standard identity
// is not present (e.g. a custom base prompt), the zero-tool block is
// prepended instead.
func InjectNoToolsIdentity(prompt string) string {
	block := strings.TrimSpace(subAgentIdentityNoToolsRaw)
	if identity := strings.TrimSpace(SubAgentIdentityPrompt); identity != "" {
		if i := strings.Index(prompt, identity); i >= 0 {
			return prompt[:i] + block + prompt[i+len(identity):]
		}
	}
	if strings.TrimSpace(prompt) == "" {
		return block
	}
	return block + "\n\n" + prompt
}

// MemoryGuidance says which halves of the memory-tool guidance the system
// prompt may carry. The halves are independent because a session can hold
// the readers without the writers: a one-shot run against a populated store
// can recall but has nothing to persist into that outlives it (yaah-zx18).
//
// Each flag must be derived from what the session actually registered, never
// from what it intended to register — an `agents.default.tools` allowlist can
// refuse a tool at registration, and a prompt that names a tool absent from
// the request teaches the model to call something that will fail.
type MemoryGuidance struct {
	Recall  bool // memory_search and memory_search_sessions are registered
	Writers bool // memory_add, memory_update, memory_delete, memory_promote are registered
}

// Layers holds the composable pieces of the system prompt assembled
// from multiple sources.
type Layers struct {
	Identity               string // the session identity: the embedded prompt, or the persona body under `system: replace`
	Persona                string // orchestrator persona guidance layered after the identity (not for sub-agent prompts)
	Environment            string // runtime OS/arch/shell context
	SubAgentDispatch       string // resolved sub-agent provider/model + limits
	UserContext            string // ~/.yaah/AGENTS.md (optional)
	Project                string // walked-up AGENTS.md/CLAUDE.md from cwd
	Memory                 string // stored facts from SQLite
	Skills                 string // formatted skill index (name + description)
	MaxSubAgentConcurrency int    // injected into prompt so the model knows the semaphore limit
}

// PersonaGuidanceBlock wraps a persona body in explicit delimiters. The
// body is a committed role file whose text becomes orchestrator prompt
// content; without delimiters it could emit its own "## Session directives"
// heading that visually forges the real block injected later. The
// delimiters make the boundary unambiguous (yaah-21uk.17).
//
// A body that spells the closing delimiter cannot close the frame early
// either: every literal </persona-guidance> gains a zero-width space after
// the ">" so the only real terminator is the one added here. Without that,
// a role file could end the frame itself and let a forged heading sit
// outside it.
func PersonaGuidanceBlock(body string) string {
	body = strings.ReplaceAll(body, "</persona-guidance>", "</persona-guidance>\u200b")
	return "<persona-guidance>\n" + body + "\n</persona-guidance>"
}

// Build assembles the full system prompt from the given layers by
// joining non-empty components with double-newline separators. Callers
// that inject after the identity block use BuildMarked instead, so the
// injection can anchor without re-locating the identity by substring
// search.
func Build(l Layers) string {
	prompt, _ := BuildMarked(l)
	return prompt
}

// BuildMarked assembles the prompt exactly as Build does and additionally
// returns the identity anchor: the byte offset just past the identity
// layer's content — the exact position InjectAfterIdentity has always
// inserted at. InjectAfterIdentityAt consumes the anchor to place injected
// blocks immediately after the identity block whatever its text is: a
// prompt whose identity is not the embedded default (an upcoming custom
// persona) is invisible to the substring search and would otherwise push
// every injected block to the end of the prompt. The anchor is -1 when no
// identity layer is present, and it never appears in the prompt bytes.
//
// The persona layer, when non-empty, renders immediately after the identity
// — after the anchor position, so directives injected at the anchor keep
// landing between the identity and the persona. An empty persona layer is
// omitted entirely: the prompt is byte-identical to Layers without the
// field.
func BuildMarked(l Layers) (string, int) {
	var parts []string
	identityEnd := -1
	if identity := strings.TrimSpace(l.Identity); identity != "" {
		parts = append(parts, l.Identity)
		// Mirror InjectAfterIdentity's insertion point — the index of the
		// trimmed identity plus its length. The identity layer leads the
		// assembled prompt, so the offset within the layer is the offset
		// within the prompt.
		identityEnd = strings.Index(l.Identity, identity) + len(identity)
	}

	if persona := strings.TrimSpace(l.Persona); persona != "" {
		// Renders after the anchor position computed above, so directives
		// and mode directives injected at identityEnd keep landing
		// immediately after the identity block, before this layer.
		// Delimited so a committed role file cannot emit its own "## Session
		// directives" heading that visually forges the real block injected
		// later (yaah-21uk.17).
		parts = append(parts, PersonaGuidanceBlock(persona))
	}

	if l.MaxSubAgentConcurrency > 0 {
		parts = append(parts, fmt.Sprintf(
			"Your sub-agent concurrency limit is %d. You can dispatch up to %d delegate calls "+
				"per turn; additional calls queue behind the semaphore. Batch dispatches in waves of "+
				"%d or fewer for optimal throughput.",
			l.MaxSubAgentConcurrency, l.MaxSubAgentConcurrency, l.MaxSubAgentConcurrency,
		))
	}

	if strings.TrimSpace(l.Environment) != "" {
		// The environment layer carries its own heading (rendered from
		// environment_header.md); append it verbatim.
		parts = append(parts, strings.TrimSpace(l.Environment))
	}

	if strings.TrimSpace(l.SubAgentDispatch) != "" {
		parts = append(parts, strings.TrimSpace(l.SubAgentDispatch))
	}

	if strings.TrimSpace(l.UserContext) != "" {
		parts = append(parts, "<user-preferences>\n"+strings.TrimSpace(l.UserContext)+"\n</user-preferences>")
	}

	if strings.TrimSpace(l.Project) != "" {
		parts = append(parts, l.Project)
	}

	if strings.TrimSpace(l.Memory) != "" {
		parts = append(parts, "## Memory\n"+strings.TrimSpace(l.Memory))
	}

	if strings.TrimSpace(l.Skills) != "" {
		parts = append(parts, l.Skills)
	}

	return strings.Join(parts, "\n\n"), identityEnd
}

// skillDescMaxChars caps each skill description inlined into the always-on
// index. Full descriptions remain available via the on-demand skill tool.
// Without a cap, a large skill set (200+) inlines tens of thousands of tokens
// into the system prompt every turn — most of it wasted, since a session
// typically loads 0–2 skills.
const skillDescMaxChars = 120

// BuildSkillsIndex returns a formatted "## Available Skills" section with the
// name plus a one-line description per skill. Descriptions are capped (see
// truncateSkillDesc); the full text is fetched on demand via the skill tool.
// Returns "" if no skills found.
func BuildSkillsIndex(skillList []skills.Skill) string {
	if len(skillList) == 0 {
		return ""
	}
	sorted := make([]skills.Skill, len(skillList))
	copy(sorted, skillList)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Name < sorted[j].Name
	})

	var sb strings.Builder
	sb.WriteString("## Available Skills\n")
	for _, s := range sorted {
		desc := truncateSkillDesc(s.Description, s.Name)
		sb.WriteString(fmt.Sprintf("- **%s**: %s\n", s.Name, desc))
	}
	return sb.String()
}

// truncateSkillDesc reduces a skill description to a single line of at most
// skillDescMaxChars runes, breaking at a word boundary and appending an
// ellipsis when shortened. It is rune-aware so multibyte characters (em-dashes,
// etc.) are never split. The fallback is returned when desc is empty.
func truncateSkillDesc(desc, fallback string) string {
	desc = strings.TrimSpace(desc)
	if desc == "" {
		return fallback
	}
	if i := strings.IndexByte(desc, '\n'); i >= 0 {
		desc = strings.TrimSpace(desc[:i]) // first line only
	}
	r := []rune(desc)
	if len(r) <= skillDescMaxChars {
		return desc
	}
	cut := skillDescMaxChars
	for cut > 0 && r[cut-1] != ' ' {
		cut--
	}
	if cut == 0 {
		cut = skillDescMaxChars // no space within range; hard cut
	}
	return strings.TrimRight(string(r[:cut]), " ,;:-—") + "…"
}

// DetectEnvironment returns the environment block describing the
// current OS, architecture, default shell, and working directory.
// It renders the embedded environment_header.md template so the main
// agent and sub-agents share one source of truth.
func DetectEnvironment(cwd string) string {
	shell := "bash"
	if runtime.GOOS == "windows" {
		shell = "powershell (pwsh 7+ or Windows PowerShell)"
	}
	return EnvironmentHeader(runtime.GOOS, runtime.GOARCH, shell, cwd)
}

// LoadUserContext reads the user-level AGENTS.md from the yaah home
// directory. Returns empty string if the file doesn't exist.
func LoadUserContext(homeDir string) string {
	data, err := instructions.ReadFile(homeDir)
	if err != nil {
		return ""
	}
	return string(data)
}
