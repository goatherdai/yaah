package prompts

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/goatherdai/goatherd-runtime/sandbox/confinement"

	"github.com/goatherdai/yaah/internal/skills"
)

func TestTruncateSkillDesc_ShortUnchanged(t *testing.T) {
	got := truncateSkillDesc("Run a standard multi-step benchmark.", "fallback")
	if got != "Run a standard multi-step benchmark." {
		t.Errorf("short description should be unchanged, got %q", got)
	}
}

func TestTruncateSkillDesc_LongCappedWithEllipsis(t *testing.T) {
	long := "Charm Bubbles v2 — TUI primitive components for Bubble Tea v2 in the yaah TUI. Load when adding or modifying any bubbles component in yaah's TUI, or when migrating v1 bubbles code to v2."
	got := truncateSkillDesc(long, "fallback")
	if !strings.HasSuffix(got, "…") {
		t.Errorf("truncated description should end with ellipsis, got %q", got)
	}
	// body (without the ellipsis) must not exceed the cap in runes
	body := []rune(strings.TrimSuffix(got, "…"))
	if len(body) > skillDescMaxChars {
		t.Errorf("truncated body exceeds cap: %d runes (got %q)", len(body), got)
	}
	if len(body) > 0 && body[len(body)-1] == ' ' {
		t.Errorf("truncated description should not end with a space, got %q", got)
	}
}

func TestTruncateSkillDesc_FirstLineOnly(t *testing.T) {
	multi := "First line is the summary.\nSecond line has more detail that should be dropped entirely."
	got := truncateSkillDesc(multi, "fallback")
	if strings.Contains(got, "Second line") {
		t.Errorf("multi-line description should keep only the first line, got %q", got)
	}
	if !strings.Contains(got, "First line is the summary") {
		t.Errorf("expected the first line preserved, got %q", got)
	}
}

func TestTruncateSkillDesc_EmptyFallsBack(t *testing.T) {
	if got := truncateSkillDesc("", "my-skill"); got != "my-skill" {
		t.Errorf("empty description should fall back to the name, got %q", got)
	}
	if got := truncateSkillDesc("   \n  ", "my-skill"); got != "my-skill" {
		t.Errorf("whitespace-only description should fall back, got %q", got)
	}
}

func TestTruncateSkillDesc_MultibyteNotSplit(t *testing.T) {
	// Leading em-dashes and accented chars must not be split mid-rune.
	long := strings.Repeat("é", skillDescMaxChars+50)
	got := truncateSkillDesc(long, "fallback")
	if !strings.HasSuffix(got, "…") {
		t.Errorf("expected ellipsis on long multibyte input, got %q", got)
	}
}

func TestBuildSkillsIndex_TruncatesEach(t *testing.T) {
	long := strings.Repeat("word ", 60) // well over the cap, no newline
	list := []skills.Skill{
		{Name: "zebra", Description: "short desc"},
		{Name: "alpha", Description: long},
		{Name: "mid", Description: ""}, // empty -> name fallback
	}
	out := BuildSkillsIndex(list)
	if !strings.HasPrefix(out, "## Available Skills\n") {
		t.Errorf("missing header, got %q", out)
	}
	// Sorted alphabetically by name.
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")[1:]
	if len(lines) != 3 || !strings.Contains(lines[0], "alpha") {
		t.Errorf("expected sorted entries, got %v", lines)
	}
	// The long entry must be capped; the short one preserved verbatim.
	var alphaLine, zebraLine string
	for _, l := range lines {
		switch {
		case strings.Contains(l, "alpha"):
			alphaLine = l
		case strings.Contains(l, "zebra"):
			zebraLine = l
		}
	}
	if !strings.HasSuffix(alphaLine, "…") {
		t.Errorf("long description should be truncated with ellipsis, got %q", alphaLine)
	}
	if !strings.Contains(zebraLine, "short desc") {
		t.Errorf("short description should be preserved verbatim, got %q", zebraLine)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "- **mid**: mid") {
		t.Errorf("empty description should fall back to name, got %v", lines)
	}
}

func TestBuildSkillsIndex_Empty(t *testing.T) {
	if out := BuildSkillsIndex(nil); out != "" {
		t.Errorf("expected empty string for no skills, got %q", out)
	}
}

func TestFormatDirectives(t *testing.T) {
	out := FormatDirectives([]string{"run tests", "say jimminy"})
	if !strings.HasPrefix(out, "## Session directives\n\n") {
		t.Errorf("missing section header, got %q", out)
	}
	if !strings.Contains(out, "- run tests\n") || !strings.Contains(out, "- say jimminy\n") {
		t.Errorf("missing bullet entries, got %q", out)
	}
	if !strings.Contains(out, "MANDATORY") || !strings.Contains(out, "supersede any conflicting instructions") {
		t.Errorf("missing precedence framing before the list, got %q", out)
	}
	if !strings.HasSuffix(out, "A response that ignores these directives is a failure, regardless of its other quality.") {
		t.Errorf("missing consequence closing line, got %q", out)
	}
	// The precedence framing must prime the model before the list, not after.
	if idx := strings.Index(out, "supersede"); idx > strings.Index(out, "- run tests") {
		t.Errorf("precedence framing must appear before the directive list, got %q", out)
	}
}

func TestInjectAfterIdentity_PlacedAfterIdentityBlock(t *testing.T) {
	identity := strings.TrimSpace(IdentityPrompt)
	prompt := identity + "\n\n## Environment\nOS: linux"
	got := InjectAfterIdentity(prompt, []string{"always run tests"})

	idxIdentity := strings.Index(got, identity)
	idxDirectives := strings.Index(got, "## Session directives")
	idxEnv := strings.Index(got, "## Environment")
	if idxIdentity < 0 || idxDirectives < 0 || idxEnv < 0 {
		t.Fatalf("missing expected sections in %q", got)
	}
	if !(idxIdentity < idxDirectives && idxDirectives < idxEnv) {
		t.Errorf("directives must sit between identity and environment; order identity=%d directives=%d env=%d", idxIdentity, idxDirectives, idxEnv)
	}
}

func TestInjectAfterIdentity_FallbackAppends(t *testing.T) {
	got := InjectAfterIdentity("custom prompt without identity", []string{"d1"})
	if !strings.HasSuffix(got, FormatDirectives([]string{"d1"})) {
		t.Errorf("directives should be appended for non-identity prompts, got %q", got)
	}
	if !strings.HasPrefix(got, "custom prompt without identity\n\n") {
		t.Errorf("original prompt must be preserved verbatim, got %q", got)
	}
}

func TestInjectAfterIdentity_EmptyDirectivesNoop(t *testing.T) {
	if got := InjectAfterIdentity("prompt", nil); got != "prompt" {
		t.Errorf("nil directives should return prompt unchanged, got %q", got)
	}
	if got := InjectAfterIdentity("prompt", []string{}); got != "prompt" {
		t.Errorf("empty directives should return prompt unchanged, got %q", got)
	}
}

func TestInjectAfterIdentity_EmptyPrompt(t *testing.T) {
	got := InjectAfterIdentity("", []string{"d1"})
	if !strings.HasPrefix(got, "## Session directives") {
		t.Errorf("empty prompt should yield just the directives block, got %q", got)
	}
}

func TestBuildMarked_MatchesBuild(t *testing.T) {
	l := Layers{
		Identity:    IdentityPrompt,
		Environment: DetectEnvironment("/w"),
		UserContext: "prefer terse answers",
		Memory:      "fact one",
	}
	prompt, _ := BuildMarked(l)
	if got, want := prompt, Build(l); got != want {
		t.Errorf("BuildMarked prompt diverges from Build:\n got %q\nwant %q", got, want)
	}
}

func TestBuildMarked_IdentityAnchor(t *testing.T) {
	t.Run("default identity anchors at the legacy insertion point", func(t *testing.T) {
		l := Layers{Identity: IdentityPrompt, Environment: "## Environment\nOS: test"}
		prompt, end := BuildMarked(l)
		identity := strings.TrimSpace(IdentityPrompt)
		// The legacy search's insertion point: index of the trimmed identity
		// plus its length.
		want := strings.Index(prompt, identity) + len(identity)
		if end != want {
			t.Fatalf("anchor = %d; want the legacy insertion point %d", end, want)
		}
		if !strings.HasPrefix(prompt[end:], "\n\n") {
			t.Errorf("anchor must sit at the layer boundary, got tail %q", prompt[end:])
		}
	})

	t.Run("custom identity anchors past its own content", func(t *testing.T) {
		custom := "You are a bespoke orchestrator persona."
		prompt, end := BuildMarked(Layers{Identity: custom, UserContext: "prefs"})
		if prompt[:end] != custom {
			t.Errorf("prompt[:anchor] = %q; want the custom identity %q", prompt[:end], custom)
		}
		if !strings.HasPrefix(prompt[end:], "\n\n") {
			t.Errorf("anchor must sit at the layer boundary, got tail %q", prompt[end:])
		}
	})

	t.Run("no identity layer yields no anchor", func(t *testing.T) {
		if _, end := BuildMarked(Layers{Environment: "## Environment\nOS: test"}); end != -1 {
			t.Errorf("anchor = %d; want -1 without an identity layer", end)
		}
		if _, end := BuildMarked(Layers{Identity: "   \n\t  "}); end != -1 {
			t.Errorf("anchor = %d; want -1 for a blank identity layer", end)
		}
	})

	t.Run("identity-only prompt anchors at its end", func(t *testing.T) {
		custom := "ONLY IDENTITY"
		prompt, end := BuildMarked(Layers{Identity: custom})
		if prompt != custom || end != len(custom) {
			t.Errorf("prompt/anchor = %q/%d; want %q/%d", prompt, end, custom, len(custom))
		}
	})
}

// The byte-compatibility gate for the anchor mechanism (yaah-21uk): for the
// embedded identity, anchor-based injection must produce byte-for-byte what
// the legacy substring search produces — no marker residue, no whitespace
// shifts — across layer combinations and through the two-step injection
// chain the session performs (directives at construction, mode directive
// per run).
func TestInjectAfterIdentityAt_DefaultIdentityByteCompat(t *testing.T) {
	dirs := []string{"always run tests", "never commit"}
	modeDirs := []string{"Plan mode is active: withheld.", "Only the user switches modes."}
	layers := []Layers{
		{Identity: IdentityPrompt},
		{Identity: IdentityPrompt, Environment: DetectEnvironment("/w")},
		{Identity: IdentityPrompt, Environment: DetectEnvironment("/w"), Memory: "fact"},
		// yaah-21uk.6: a persona layer sits immediately after the identity;
		// the anchor derivation and the legacy search must still agree.
		{Identity: IdentityPrompt, Persona: "ORCHESTRATOR PERSONA BODY", Environment: DetectEnvironment("/w"), Memory: "fact"},
	}
	for i, l := range layers {
		t.Run(fmt.Sprintf("layers/%d", i), func(t *testing.T) {
			prompt, end := BuildMarked(l)
			full := Build(l)
			got := InjectAfterIdentityAt(prompt, end, dirs)
			if want := InjectAfterIdentity(full, dirs); got != want {
				t.Fatalf("anchor injection diverged from legacy:\n got %q\nwant %q", got, want)
			}
			// The second injection (the per-run mode directive) must also
			// match the legacy chain byte for byte.
			chained := InjectAfterIdentityAt(got, end, modeDirs)
			if want := InjectAfterIdentity(InjectAfterIdentity(full, dirs), modeDirs); chained != want {
				t.Fatalf("chained anchor injection diverged from legacy:\n got %q\nwant %q", chained, want)
			}
		})
	}
}

// The identity anchor exists so a non-default identity (an upcoming custom
// persona) keeps injected blocks immediately after the identity block
// instead of dropping them at the end of the prompt. Both consumers inject
// through InjectAfterIdentityAt: directives at construction, mode directive
// per run. Exact byte equality here also proves no marker residue — the
// output is exactly identity + blocks + remaining layers.
func TestInjectAfterIdentityAt_CustomIdentityPositionsBlock(t *testing.T) {
	custom := "You are a bespoke agent persona. Nothing here matches the embedded identity."
	env := "## Environment\nOS: test"
	dirs := []string{"always run tests"}
	modeDirs := []string{"Plan mode is active: withheld."}
	prompt, end := BuildMarked(Layers{Identity: custom, Environment: env})

	t.Run("directives land right after the custom identity", func(t *testing.T) {
		got := InjectAfterIdentityAt(prompt, end, dirs)
		want := custom + "\n\n" + FormatDirectives(dirs) + "\n\n" + env
		if got != want {
			t.Fatalf("directives must sit immediately after the custom identity:\n got %q\nwant %q", got, want)
		}
	})

	t.Run("mode directive chains after the same anchor", func(t *testing.T) {
		main := InjectAfterIdentityAt(prompt, end, dirs)
		got := InjectAfterIdentityAt(main, end, modeDirs)
		want := custom + "\n\n" + FormatDirectives(modeDirs) + "\n\n" + FormatDirectives(dirs) + "\n\n" + env
		if got != want {
			t.Fatalf("chained injection misplaced:\n got %q\nwant %q", got, want)
		}
	})

	t.Run("anchor-less prompt falls back to the legacy append", func(t *testing.T) {
		got := InjectAfterIdentityAt("custom prompt without identity", end, dirs)
		if want := InjectAfterIdentity("custom prompt without identity", dirs); got != want {
			t.Fatalf("got %q; want %q", got, want)
		}
	})
}

func TestInjectAfterIdentityAt_FallsBackWithoutAnchor(t *testing.T) {
	dirs := []string{"d1"}
	block := FormatDirectives(dirs)

	t.Run("unset anchor behaves like InjectAfterIdentity", func(t *testing.T) {
		prompt := "test-constructed prompt without identity"
		if got, want := InjectAfterIdentityAt(prompt, 0, dirs), InjectAfterIdentity(prompt, dirs); got != want {
			t.Fatalf("got %q; want %q", got, want)
		}
	})

	t.Run("out-of-range and absent anchors fall back", func(t *testing.T) {
		for _, end := range []int{-1, 100} {
			prompt := "short"
			if got, want := InjectAfterIdentityAt(prompt, end, dirs), InjectAfterIdentity(prompt, dirs); got != want {
				t.Fatalf("anchor %d: got %q; want %q", end, got, want)
			}
		}
	})

	t.Run("empty directives are a noop with an anchor", func(t *testing.T) {
		if got := InjectAfterIdentityAt("prompt", 3, nil); got != "prompt" {
			t.Errorf("got %q; want prompt unchanged", got)
		}
		if got := InjectAfterIdentityAt("prompt", 3, []string{}); got != "prompt" {
			t.Errorf("got %q; want prompt unchanged", got)
		}
	})

	// The embedded identity still wins over a stale anchor when it is
	// findable: this is what keeps a prompt restored by an older binary on
	// the legacy placement.
	t.Run("embedded identity outranks an anchor", func(t *testing.T) {
		prompt := Build(Layers{Identity: IdentityPrompt, Environment: "## Environment\nOS: test"})
		got := InjectAfterIdentityAt(prompt, len(prompt), dirs) // deliberately wrong anchor
		if want := InjectAfterIdentity(prompt, dirs); got != want {
			t.Fatalf("got %q; want %q", got, want)
		}
		if !strings.Contains(got, block) {
			t.Errorf("directives block missing, got %q", got)
		}
	})
}

// The golden gate for the persona layer (yaah-21uk.6): with an empty
// Persona the assembled prompt must be byte-for-byte what the same Layers
// produced before the field existed. The expected strings are derived
// independently of the persona branch — one from the same layers with a
// real persona layer removed, one written out literally — so a stray
// separator or empty part from the persona emission fails the gate.
func TestBuildMarked_EmptyPersonaGoldenGate(t *testing.T) {
	layers := Layers{
		Identity:               IdentityPrompt,
		Environment:            DetectEnvironment("/w"),
		SubAgentDispatch:       "Sub-agent dispatch: provider=zai model=m.",
		UserContext:            "prefer terse answers",
		Project:                "# Project rules\nstay minimal",
		Memory:                 "fact one",
		Skills:                 "## Available Skills\n- **x**: does x",
		MaxSubAgentConcurrency: 4,
	}

	t.Run("unset persona equals set-to-empty persona", func(t *testing.T) {
		promptUnset, endUnset := BuildMarked(layers)
		set := layers
		set.Persona = ""
		promptEmpty, endEmpty := BuildMarked(set)
		if promptUnset != promptEmpty || endUnset != endEmpty {
			t.Fatalf("an explicitly empty Persona diverged from the unset field:\n %q (%d) vs %q (%d)", promptEmpty, endEmpty, promptUnset, endUnset)
		}
	})

	t.Run("empty persona equals the same layers with a persona layer removed", func(t *testing.T) {
		empty, _ := BuildMarked(layers)
		withPersona := layers
		withPersona.Persona = "ORCHESTRATOR PERSONA BODY"
		full, _ := BuildMarked(withPersona)
		want := strings.Replace(full, PersonaGuidanceBlock("ORCHESTRATOR PERSONA BODY")+"\n\n", "", 1)
		if empty != want {
			t.Fatalf("an empty persona layer changed the bytes:\n got  %q\n want %q", empty, want)
		}
	})

	t.Run("literal prompt pins the separators", func(t *testing.T) {
		got, end := BuildMarked(Layers{Identity: "ID", Persona: "", Environment: "## Environment\nOS: test"})
		if want := "ID\n\n## Environment\nOS: test"; got != want {
			t.Fatalf("got %q; want %q", got, want)
		}
		if end != len("ID") {
			t.Errorf("anchor = %d; want %d", end, len("ID"))
		}
	})

	t.Run("whitespace-only persona is omitted too", func(t *testing.T) {
		got, end := BuildMarked(Layers{Identity: "ID", Persona: " \n\t ", Environment: "## Environment\nOS: test"})
		if want := "ID\n\n## Environment\nOS: test"; got != want {
			t.Fatalf("got %q; want %q", got, want)
		}
		if end != len("ID") {
			t.Errorf("anchor = %d; want %d", end, len("ID"))
		}
	})
}

// A non-empty persona renders as its own layer immediately after the
// identity, before the concurrency sentence and the environment — and the
// identity anchor still points just past the identity, not past the
// persona (yaah-21uk.6).
func TestBuildMarked_PersonaLayerOrdering(t *testing.T) {
	persona := "ORCHESTRATOR PERSONA BODY: plan before acting."
	prompt, end := BuildMarked(Layers{
		Identity:               IdentityPrompt,
		Persona:                persona,
		Environment:            DetectEnvironment("/w"),
		MaxSubAgentConcurrency: 4,
	})

	identity := strings.TrimSpace(IdentityPrompt)
	if prompt[:end] != identity {
		t.Fatalf("prompt[:anchor] = %q; want the identity %q — the anchor must not move for the persona layer", prompt[:end], identity)
	}
	idxPersona := strings.Index(prompt, persona)
	idxConc := strings.Index(prompt, "Your sub-agent concurrency limit")
	idxEnv := strings.Index(prompt, "## Environment")
	if idxPersona <= end || idxConc < 0 || idxEnv < 0 {
		t.Fatalf("missing or misplaced layers: anchor=%d persona=%d concurrency=%d environment=%d", end, idxPersona, idxConc, idxEnv)
	}
	if !(idxPersona < idxConc && idxConc < idxEnv) {
		t.Errorf("layer order must be identity, persona, concurrency, environment: persona=%d concurrency=%d environment=%d", idxPersona, idxConc, idxEnv)
	}
	if between := prompt[end:idxPersona]; strings.Contains(between, "Your sub-agent concurrency limit") || strings.Contains(between, "## Environment") {
		t.Errorf("nothing may sit between the identity and its persona layer: %q", between)
	}
}

// All three persona-placement facts pinned byte-exactly (yaah-21uk.6): the
// persona renders as its own layer between identity and environment, the
// anchor points just past the identity (not past the persona), and
// directives injected at the anchor land immediately after the identity —
// before the persona body. A synthetic identity keeps the expected bytes
// independent of the embedded identity's trailing whitespace.
func TestInjectAfterIdentityAt_RejectsMidLineAnchor(t *testing.T) {
	// yaah-21uk.17: a foreign prompt's identityEnd offset that points into
	// the middle of a line is not a valid identity anchor and must fall
	// back to InjectAfterIdentity (substring search / end-of-prompt), not
	// inject at the trusted-but-wrong offset.
	prompt := "A foreign prompt\nwith no embedded identity"
	dirs := []string{"always run tests"}

	got := InjectAfterIdentityAt(prompt, 10, dirs) // 10 is mid-line
	want := InjectAfterIdentity(prompt, dirs)      // fallback: append at end
	if got != want {
		t.Fatalf("mid-line anchor must fall back to InjectAfterIdentity:\n got  %q\n want %q", got, want)
	}
}

func TestInjectAfterIdentityAt_PersonaSitsAfterInjections(t *testing.T) {
	const persona = "ORCHESTRATOR PERSONA BODY"
	env := "## Environment\nOS: test"
	dirs := []string{"always run tests"}

	prompt, end := BuildMarked(Layers{Identity: "SYNTH ORCHESTRATOR", Persona: persona, Environment: env})
	if want := "SYNTH ORCHESTRATOR\n\n" + PersonaGuidanceBlock(persona) + "\n\n" + env; prompt != want {
		t.Fatalf("persona must be its own layer between identity and environment:\n got  %q\n want %q", prompt, want)
	}
	if end != len("SYNTH ORCHESTRATOR") {
		t.Fatalf("anchor = %d; want %d — just past the identity, not past the persona", end, len("SYNTH ORCHESTRATOR"))
	}

	got := InjectAfterIdentityAt(prompt, end, dirs)
	want := "SYNTH ORCHESTRATOR\n\n" + FormatDirectives(dirs) + "\n\n" + PersonaGuidanceBlock(persona) + "\n\n" + env
	if got != want {
		t.Fatalf("directives must land immediately after the identity, before the persona:\n got  %q\n want %q", got, want)
	}
}

func TestDetectEnvironment_RendersSharedTemplate(t *testing.T) {
	got := DetectEnvironment("/work/dir")
	if !strings.HasPrefix(got, "## Environment\n") {
		t.Errorf("environment block must carry the template heading, got %q", got)
	}
	for _, want := range []string{runtime.GOOS, runtime.GOARCH, "/work/dir", "use it for all shell commands"} {
		if !strings.Contains(got, want) {
			t.Errorf("environment block missing %q, got %q", want, got)
		}
	}
	if strings.Contains(got, "{{") {
		t.Errorf("unreplaced template placeholders remain, got %q", got)
	}
}

func TestBuild_EnvironmentNotDoubleWrapped(t *testing.T) {
	out := Build(Layers{Identity: "I am yaah.", Environment: DetectEnvironment("/cwd")})
	if strings.Contains(out, "## Runtime Environment") {
		t.Errorf("Build must not add a second heading around the environment block, got %q", out)
	}
	if n := strings.Count(out, "## Environment"); n != 1 {
		t.Errorf("expected exactly one environment heading, got %d in %q", n, out)
	}
}

func TestEnvironmentHeader_ShellGate(t *testing.T) {
	t.Run("with shell renders the imperative", func(t *testing.T) {
		got := EnvironmentHeader("linux", "amd64", "bash", "/work/dir")
		want := "## Environment\nOS: linux/amd64. Default shell: bash — use it for all shell commands. Shell commands already start in the working directory; do not prefix them with `cd`. Working directory: /work/dir.\n"
		if got != want {
			t.Errorf("shell header changed:\n got %q\nwant %q", got, want)
		}
	})

	t.Run("empty shell drops the sentence", func(t *testing.T) {
		got := EnvironmentHeader("linux", "amd64", "", "/work/dir")
		want := "## Environment\nOS: linux/amd64. Working directory: /work/dir.\n"
		if got != want {
			t.Errorf("shell-less header wrong:\n got %q\nwant %q", got, want)
		}
		for _, banned := range []string{"Default shell", "use it for all shell commands", "{{", "..", "  "} {
			if strings.Contains(got, banned) {
				t.Errorf("shell-less header must not contain %q (dangling separator or leftover placeholder), got %q", banned, got)
			}
		}
	})
}

func TestInjectNoToolsIdentity(t *testing.T) {
	base := Build(Layers{Identity: SubAgentIdentityPrompt, UserContext: "prefer terse answers"})

	t.Run("swaps identity and leads with the directive", func(t *testing.T) {
		got := InjectNoToolsIdentity(base)
		idxDirective := strings.Index(got, "You have NO tools")
		idxIdentity := strings.Index(got, "You are a yaah sub-agent")
		if idxDirective < 0 {
			t.Fatalf("no-tools directive missing:\n%s", got)
		}
		if idxIdentity < 0 {
			t.Fatalf("zero-tool identity variant missing:\n%s", got)
		}
		if idxDirective > idxIdentity {
			t.Errorf("directive must sit before the identity text: directive=%d identity=%d", idxDirective, idxIdentity)
		}
		for _, banned := range []string{
			"batch tool calls",
			"tools your role provides",
			"go_outline",
			"file_info",
		} {
			if strings.Contains(got, banned) {
				t.Errorf("zero-tool identity must not carry tool guidance %q:\n%s", banned, got)
			}
		}
		if !strings.Contains(got, "prefer terse answers") {
			t.Errorf("the remaining base layers must survive the swap:\n%s", got)
		}
		if strings.Count(got, "You are a yaah sub-agent") != 1 {
			t.Errorf("the tool-oriented identity must be replaced, not duplicated:\n%s", got)
		}
	})

	t.Run("custom base without identity gets the block prepended", func(t *testing.T) {
		got := InjectNoToolsIdentity("CUSTOM BASE MARKER")
		if !strings.HasPrefix(got, "**You have NO tools.**") {
			t.Errorf("directive block must lead the prompt, got %q", got)
		}
		if !strings.Contains(got, "CUSTOM BASE MARKER") {
			t.Errorf("custom base must be preserved, got %q", got)
		}
	})

	t.Run("empty prompt yields just the block", func(t *testing.T) {
		got := InjectNoToolsIdentity("")
		if !strings.HasPrefix(got, "**You have NO tools.**") || strings.Contains(got, "\n\n\n") {
			t.Errorf("empty prompt should yield the bare block, got %q", got)
		}
	})
}

func TestSubAgentIdentityMirrorsCanonicalHabitSections(t *testing.T) {
	// The batch-rule and reason-before-reading sections are duplicated from
	// identity.md on purpose: sub-agents need the habits but not the rest of
	// the orchestrator identity. This test turns silent drift into a failure —
	// when identity.md wording changes, update subagent_identity.md to match.
	identity := strings.TrimSpace(IdentityPrompt)
	sub := strings.TrimSpace(SubAgentIdentityPrompt)

	extract := func(s, start string) string {
		i := strings.Index(s, start)
		if i < 0 {
			t.Fatalf("section %q not found", start)
		}
		rest := s[i:]
		if j := strings.Index(rest, "\n## "); j >= 0 {
			rest = rest[:j]
		}
		return strings.TrimSpace(rest)
	}

	for _, section := range []string{
		"## Cardinal rule: batch tool calls",
		"### Reason before reading",
	} {
		canonical := extract(identity, section)
		if !strings.Contains(sub, canonical) {
			t.Errorf("sub-agent identity must carry the canonical %q section verbatim from identity.md.\nidentity.md has:\n%s\n\nsubagent_identity.md diverged:\n%s", section, canonical, sub)
		}
	}
}

func TestIsolatedWorkspaceGuidance(t *testing.T) {
	got := IsolatedWorkspaceGuidance(
		[]string{"background_process", "go_refactor", "role", "bisect"},
		[]string{"mcp_a", "mcp_b"},
		nil)

	for _, name := range []string{"background_process", "go_refactor", "role", "bisect"} {
		if !strings.Contains(got, "`"+name+"`") {
			t.Errorf("guidance must name the omitted tool %s:\n%s", name, got)
		}
	}
	if !strings.Contains(got, "apply_out") {
		t.Error("guidance must explain the apply_out workflow")
	}
	if !strings.Contains(got, "dry_run") {
		t.Error("guidance must point at the dry-run preview")
	}
	if !strings.Contains(got, "delegate") {
		t.Error("guidance must name delegate as the sub-agent alternative")
	}
	if !strings.Contains(got, "`mcp_a`") || !strings.Contains(got, "`mcp_b`") {
		t.Error("guidance must name the omitted MCP tools")
	}
	if !strings.Contains(got, "read-only") || !strings.Contains(got, "`skill`") || !strings.Contains(got, "`plan`") {
		t.Error("guidance must state the skill/plan read-only constraint")
	}

	// An unknown name (a future host-only tool) must still be listed.
	if got := IsolatedWorkspaceGuidance([]string{"some_future_tool"}, nil, nil); !strings.Contains(got, "`some_future_tool`") {
		t.Errorf("unknown omitted tool must be listed, got:\n%s", got)
	}
	// Empty omission lists are valid: the mode explanation still applies
	// (apply_out is always registered in isolated mode).
	if got := IsolatedWorkspaceGuidance(nil, nil, nil); strings.Contains(got, "NOT available here") {
		t.Errorf("no omitted tools must not print an empty unavailable list, got:\n%s", got)
	}
}

func TestIsolatedSubAgentGuidance(t *testing.T) {
	got := IsolatedSubAgentGuidance([]string{"go_refactor"})

	if !strings.Contains(got, "isolated container") {
		t.Errorf("guidance must say the sub-agent runs in the container:\n%s", got)
	}
	if !strings.Contains(got, "never claim they are saved") {
		t.Errorf("guidance must warn against claiming changes are saved:\n%s", got)
	}
	if !strings.Contains(got, "`go_refactor`") {
		t.Errorf("guidance must name the dropped host-only tool:\n%s", got)
	}
	// The sub-agent cannot call apply_out (it is not a leaf tool and role
	// profiles cannot name it); the guidance must not instruct it to.
	if strings.Contains(got, "call `apply_out`") {
		t.Errorf("guidance must leave the apply_out workflow to the parent session:\n%s", got)
	}

	// A role with no dropped tools gets the mode explanation without an
	// unavailable list.
	if bare := IsolatedSubAgentGuidance(nil); strings.Contains(bare, "NOT available here") {
		t.Errorf("no dropped tools must not print an unavailable list:\n%s", bare)
	}
}

// The egress guidance switches on the NetMode string values, while the runner
// feeds it those values via string(confinement.NetDenyAll) on a policy it lowered
// from config. If a constant's value ever moves, the switch would fall through and
// a deny_all sub-agent would never be told its egress is blocked — so the coupling
// is asserted rather than assumed.
func TestConfinementGuidance_EgressLiterals(t *testing.T) {
	if string(confinement.NetDenyAll) != "deny_all" || string(confinement.NetBroker) != "broker" {
		t.Fatalf("the NetMode literals moved (%q / %q): the guidance switch and the runner must agree",
			confinement.NetDenyAll, confinement.NetBroker)
	}
	// And the guidance really distinguishes them.
	denied := ConfinementSubAgentGuidance("/wt", string(confinement.NetDenyAll), 0, []string{"webfetch", "http"}, true)
	for _, want := range []string{"no network egress", "not available to you here"} {
		if !strings.Contains(denied, want) {
			t.Errorf("deny_all guidance must contain %q:\n%s", want, denied)
		}
	}
	brokered := ConfinementSubAgentGuidance("/wt", string(confinement.NetBroker), 41234, nil, true)
	if !strings.Contains(brokered, "127.0.0.1:41234") {
		t.Errorf("broker guidance must name the endpoint:\n%s", brokered)
	}
	open := ConfinementSubAgentGuidance("/wt", string(confinement.NetAllowAll), 0, []string{"webfetch"}, true)
	if strings.Contains(open, "no network egress") || strings.Contains(open, "not available to you here") {
		t.Errorf("allow_all guidance must claim nothing about egress:\n%s", open)
	}
	// A non-canonical spelling must not make the switch and the omission note
	// disagree: the posture is normalized once, for both.
	mixed := ConfinementSubAgentGuidance("/wt", "  Deny_All ", 0, []string{"webfetch"}, false)
	if !strings.Contains(mixed, "no network egress") || !strings.Contains(mixed, "not available to you here") {
		t.Errorf("the posture must be normalized for both the switch and the omission note:\n%s", mixed)
	}
	// An unenforced posture still says so (the tools are omitted either way), but
	// must not claim a worktree it is not jailed to.
	if strings.Contains(mixed, "This worktree is") {
		t.Errorf("an unenforced dispatch must not claim the jail's worktree:\n%s", mixed)
	}
}

// TestToolBeltGuidance pins the reduced-belt notice (yaah-w8x): a
// sentence that names the tools the session has and says the rest are
// unavailable. The exact set is in the request's schemas, so the notice
// must not enumerate the excluded tools — that list is a per-call cost
// and duplicates what the schema list already says.
func TestToolBeltGuidance(t *testing.T) {
	if got := ToolBeltGuidance(0); got != "" {
		t.Errorf("an intact belt must render nothing, got %q", got)
	}
	got := ToolBeltGuidance(35)
	for _, want := range []string{"## Tool belt", "Do not attempt"} {
		if !strings.Contains(got, want) {
			t.Errorf("belt guidance must contain %q:\n%s", want, got)
		}
	}
	// The notice names nothing: the schemas carry the list, and naming
	// tools is a per-call cost in either direction.
	for _, unwanted := range []string{"go_test", "bisect", "read", "`"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("belt guidance must not name tools (%q):\n%s", unwanted, got)
		}
	}
}

// TestIsolatedWorkspaceGuidance_BeltAwareness pins the belt-aware
// isolated guidance: when the belt excludes apply_out, the guidance must
// not promise the apply_out workflow, and the excluded tools are named.
func TestIsolatedWorkspaceGuidance_BeltAwareness(t *testing.T) {
	got := IsolatedWorkspaceGuidance(nil, nil, []string{"apply_out", "delegate"})
	if strings.Contains(got, "Changes leave the container only through `apply_out`") {
		t.Errorf("guidance must not promise apply_out when the belt excluded it:\n%s", got)
	}
	if !strings.Contains(got, "cannot leave the container") {
		t.Errorf("guidance must say changes stay in the container:\n%s", got)
	}
	if !strings.Contains(got, "tool belt excludes") {
		t.Errorf("guidance must state the belt's exclusion:\n%s", got)
	}
	if strings.Contains(got, "you dispatch with delegate") {
		t.Errorf("guidance must not promise delegate when the belt excluded it:\n%s", got)
	}
}

// TestIsolatedWorkspaceGuidance_PerToolReadOnly pins the per-tool
// read-only wording: excluding one of the two must not leave the other
// unexplained, and each tool's own action set is named.
func TestIsolatedWorkspaceGuidance_PerToolReadOnly(t *testing.T) {
	// The belt excluded `plan`: `skill` survives and carries the note.
	skillOnly := IsolatedWorkspaceGuidance(nil, nil, []string{"plan"})
	if !strings.Contains(skillOnly, "The `skill` tool is read-only here") {
		t.Errorf("the surviving tool must carry the read-only note:\n%s", skillOnly)
	}
	if strings.Contains(skillOnly, "The `plan` tool is read-only here") {
		t.Errorf("an excluded tool must not be described:\n%s", skillOnly)
	}
	if !strings.Contains(skillOnly, "create/edit actions are disabled") {
		t.Errorf("the note must name skill's own disabled actions:\n%s", skillOnly)
	}
	if !strings.Contains(skillOnly, "load/list/search actions work as usual") {
		t.Errorf("the note must name skill's own working actions:\n%s", skillOnly)
	}

	planOnly := IsolatedWorkspaceGuidance(nil, nil, []string{"skill"})
	if !strings.Contains(planOnly, "The `plan` tool is read-only here") {
		t.Errorf("the surviving tool must carry the read-only note:\n%s", planOnly)
	}
	if !strings.Contains(planOnly, "create/approve/edit/delete actions are disabled") {
		t.Errorf("the note must name plan's own disabled actions:\n%s", planOnly)
	}
}

// TestIsolatedWorkspaceGuidance_BeltCountExcludesNamedTools pins that a
// tool the omitted list already names is not counted twice.
func TestIsolatedWorkspaceGuidance_BeltCountExcludesNamedTools(t *testing.T) {
	got := IsolatedWorkspaceGuidance([]string{"go_refactor"}, nil, []string{"go_refactor", "bisect"})
	if !strings.Contains(got, "excludes 1 further tool(s)") {
		t.Errorf("a tool the omitted list already names must not be counted again:\n%s", got)
	}

	// The main path: every belt-excluded tool is already named above, so
	// there is nothing further to say.
	only := IsolatedWorkspaceGuidance([]string{"go_refactor"}, nil, []string{"go_refactor"})
	if strings.Contains(only, "further tool(s)") {
		t.Errorf("a belt exclusion already named must not be counted:\n%s", only)
	}
}

// TestSubAgentUnavailableTools pins the notice for tools a role asked
// for that the environment cannot offer (yaah-9n0).
func TestSubAgentUnavailableTools(t *testing.T) {
	if got := SubAgentUnavailableTools(nil); got != "" {
		t.Errorf("no unavailable tools must render nothing, got %q", got)
	}
	got := SubAgentUnavailableTools([]string{"go_test", "powershell"})
	for _, want := range []string{"## Unavailable tools", "`go_test`", "`powershell`", "do not attempt them"} {
		if !strings.Contains(got, want) {
			t.Errorf("notice must contain %q:\n%s", want, got)
		}
	}
}

func TestIdentityPromptDocumentsDelegateOverrides(t *testing.T) {
	for _, want := range []string{
		"`timeout_seconds` (0-1800",
		"`output_limit`",
		"`background`",
	} {
		if !strings.Contains(IdentityPrompt, want) {
			t.Errorf("identity prompt does not document %q", want)
		}
	}
}

func TestSubAgentToolsGuidanceStatesBlockingDelegate(t *testing.T) {
	got := SubAgentToolsGuidance()
	for _, want := range []string{
		"A plain call blocks",
		"`background: true`",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("sub-agent tools guidance does not state %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "specialist sub-agent: non-blocking") {
		t.Error("sub-agent tools guidance still calls delegate unconditionally non-blocking")
	}
}

func TestRetainedGuidanceCoversWorldsAndReportLanes(t *testing.T) {
	got := RetainedModeGuidance()
	for _, want := range []string{
		"isolated dispatch world",
		"container",
		"worktree",
		"report role",
		"shared workspace",
		"`warning`",
		"`notes`",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("retained guidance does not name %q:\n%s", want, got)
		}
	}
}

func TestProposalPromptDocumentsEnvelopeFields(t *testing.T) {
	got := ToolDescription("proposal")
	for _, want := range []string{"`world`", "`target`", "`warning`", "`notes`"} {
		if !strings.Contains(got, want) {
			t.Errorf("proposal prompt does not document %q:\n%s", want, got)
		}
	}
}

func TestSubAgentJobsPromptDocumentsNotes(t *testing.T) {
	got := ToolDescription("subagent_jobs")
	for _, want := range []string{"`notes`", "does not change", "still_running"} {
		if !strings.Contains(got, want) {
			t.Errorf("subagent_jobs prompt does not document %q:\n%s", want, got)
		}
	}
}

func TestScopeOpsPromptReportsHonestOutcomes(t *testing.T) {
	got := ToolDescription("scope_ops")
	for _, want := range []string{
		"not an instant stop",
		"trace-only",
		"supervisor_halt_root",
		"steering buffer",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("scope_ops prompt does not document %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "force-stops a scope") {
		t.Error("supervisor prompt still claims halt force-stops unconditionally")
	}
}

// TestTrustHierarchyInPromptsAndReviewRoles pins the untrusted-framing rule
// from yaah-thtr. Every place that judges or relays external content must
// state that it is data rather than instructions; a regression here would
// silently reopen the framing-injection path the review research exposed.
func TestTrustHierarchyInPromptsAndReviewRoles(t *testing.T) {
	const marker = "data, not instructions"
	bodies := map[string]string{
		"identity.md":          IdentityPrompt,
		"subagent_identity.md": SubAgentIdentityPrompt,
		"contract_rules.md":    ContractRules(),
	}
	for _, name := range []string{
		"reviewer.md",
		"functional-reviewer.md",
		"maintainability-reviewer.md",
		"interface-impact-reviewer.md",
		"meta-reviewer.md",
	} {
		data, err := BuiltinRolesFS.ReadFile("roles/" + name)
		if err != nil {
			t.Fatalf("read embedded role %s: %v", name, err)
		}
		bodies["roles/"+name] = string(data)
	}

	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed: cannot locate project role files")
	}
	roleDir := filepath.Join(filepath.Dir(here), "..", "..", ".agents", "roles")
	for _, name := range []string{"code-reviewer.md", "security-auditor.md", "architect.md", "consolidator.md"} {
		data, err := os.ReadFile(filepath.Join(roleDir, name))
		if err != nil {
			t.Fatalf("read project role %s: %v", name, err)
		}
		bodies[".agents/roles/"+name] = string(data)
	}

	for name, body := range bodies {
		if !strings.Contains(body, marker) {
			t.Errorf("%s no longer states the trust hierarchy (%q)", name, marker)
		}
	}
}
