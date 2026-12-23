package colors

import (
	"os"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// Theme holds all display colors for the TUI. Zero hardcoded hex strings
// exist outside this struct — edit here to change the entire look.
type Theme struct {
	// --- Text hierarchy ---
	Heading   string // section headers, bold primary text (cyan)
	Detail    string // info pane data values (lavender)
	Secondary string // descriptive text — task descs, elapsed times (muted purple)
	Dim       string // faded chrome — pipe separators, placeholder text (gray)

	// --- Message roles ---
	User   string // user messages (hot pink)
	System string // system/info messages (gray)
	Error  string // error messages (red)

	// --- Status ---
	Connected string // active/connected indicator (green)

	// --- Backgrounds ---

	// ConversationBg fills the conversation pane. True black, not ANSI
	// ColorBlack: terminal themes may remap ANSI color 0, and the
	// conversation's colours are picked against black. Both BUILTINS set
	// it black — the pane reads as the same dark surface on a light
	// theme — but a theme file may set a light pane: untagged text then
	// takes ConversationFg, so a light surface still reads. Empty is a
	// legal-but-not-recommended sentinel: it resolves to
	// tcell.ColorDefault, i.e. the terminal's own background showing
	// through the conversation — the transparent-pane regression of
	// 0.223.0. buildUI guards it and paints true black instead.
	ConversationBg string

	// SurroundBg backgrounds everything around the conversation — the
	// side panes, the seams between regions, the activity line, modals.
	// Explicit grey rather than whatever the terminal's default happens
	// to be, so the pane's black stays a distinct surface on a terminal
	// whose background is anything but black (Ubuntu's purple, a light
	// terminal). Empty is the sentinel for the terminal's own background
	// (tcell.ColorDefault), which keeps the pre-yaah-wuny implicit look
	// available as an opt-out; SurroundColor also resolves to it when
	// NO_COLOR is set, so the convention wins over the configured grey.
	SurroundBg string

	// ConversationFg is the default foreground for untagged conversation
	// text — plain assistant markdown, which carries no colour tag of its
	// own. It is theme-derived rather than taken from the tview global
	// (see Pane.textColor): the conversation is a surface of its own, so a
	// theme can pair a light ConversationBg with a dark foreground and
	// still read, while the global stays chrome.
	ConversationFg string

	// SurroundFg is the default foreground for untagged chrome sitting on
	// the surround: input text, todo content, picker main text, modal
	// labels, and the tview.Styles.PrimaryTextColor fallback buildUI
	// publishes for any widget that tags nothing. It exists for the same
	// reason as ConversationFg in the other direction — a light surround
	// with the old hardcoded white made every one of those unreadable.
	SurroundFg string

	// --- Desktop surfaces ---
	// Authorable overrides for the surfaces the desktop currently derives
	// in JS from SurroundBg/ConversationBg (desktop/frontend themeCssVars).
	// All ten are EMPTY in the builtins: empty means "derive at the desktop
	// layer", so nothing changes until the frontend reads them. They carry
	// NO empty-string sentinel in the loader — an explicit "" is rejected
	// like heading/detail; a theme author OMITS the key to keep deriving.

	// SurroundPane is the side columns: the left workspace sidebar and the
	// right tools panel.
	SurroundPane string
	// PaneHeader is the three pane header strips (sidebar/chat/panel).
	PaneHeader string
	// SurroundPanel is the raised bars and cards on the surround: the
	// activity line, composer, settings header, panel cards.
	SurroundPanel string
	// ConversationSurface is the raised surface inside the conversation
	// pane: composer input, autocomplete.
	ConversationSurface string
	// ConversationInset is the recessed inset inside the conversation:
	// code blocks, inline code, inputs.
	ConversationInset string
	// Selection is the list/selection highlight background.
	Selection string

	// --- Desktop status colours ---
	// The semantic status colours the desktop currently hardcodes per
	// appearance. Empty in the builtins, like the surfaces above.
	StatusSuccess string // success colour
	StatusDanger  string // error/danger colour
	StatusInfo    string // info colour
	StatusWarning string // warning colour

	// --- Harness wake ---
	// WatchFire paints a fired-watch transcript row: its icon and the
	// condition-only summary (hot pink). Named for the role, not the value.
	WatchFire string

	// --- Tool blocks ---
	// MCPTool is the fallback colour for a tool block's label when
	// ToolColors has no entry for the name. Every built-in tool has an
	// entry, so a miss is an MCP-served tool's "<server>_<tool>" name:
	// without its own key those labels sank into the detail text (yaah-1616.8).
	MCPTool string
	// Reasoning is a reasoning block's header colour: the state glyph, the
	// brain icon and the label. ONE colour for the whole header, held here
	// rather than taken from ToolColors because a reasoning block is not a
	// tool call (there is no tool name to look up). Before it existed the
	// header was painted by the lolcat rainbow, which no theme could reach
	// (yaah-u8pf).
	Reasoning string
	// ToolDetail is the colour of a tool block's detail rows — the
	// abbreviated arguments, the tag/duration line, and the result lines.
	// Held separately from Dim so a theme can keep the chrome faded while
	// the payloads stay readable.
	ToolDetail string

	// --- Borders ---
	InputBorder        string // input field border (hot pink)
	InfoPaneBorder     string // info pane border (cyan)
	TasksPaneBorder    string // tasks pane border (yellow)
	SubAgentsBorder    string // sub-agents pane border (lavender)
	WorkflowPaneBorder string // workflow pane border (blue, matching the workflow_run tool)
	ConversationBorder string // conversation pane border + title (muted purple)

	// --- Modifiers ---
	NoColor bool // set when NO_COLOR is in the environment

	// --- Role / tool color maps ---
	ToolColors map[string]string // tool name → hex
	RoleColors map[string]string // role name → hex

	// Tviewmd overrides — applied to markdown rendering in conversation.
	MDHeading [6]string
	MDLink    string
	MDCodeFG  string
	MDQuoteFG string
	MDHr      string
}

func newToolColors() map[string]string {
	return map[string]string{
		"read":                   "#00ffff",
		"write":                  "#ffff00",
		"edit":                   "#ffff00",
		"append":                 "#ffff00",
		"apply_out":              "#ff00ff",
		"bulk_files":             "#ffff00",
		"checksum":               "#00ffff",
		"copy":                   "#ffff00",
		"copy_tree":              "#ffff00",
		"delegate":               "#cc99ff",
		"find":                   "#ff8c00",
		"mcp":                    "#cc99ff",
		"mkdir":                  "#ffff00",
		"move":                   "#ffff00",
		"move_tree":              "#ffff00",
		"proposal":               "#cc99ff",
		"review_panel":           "#00cc88",
		"relay":                  "#4488ff",
		"rmdir":                  "#ff0044",
		"subagent_jobs":          "#4488ff",
		"supervise":              "#cc99ff",
		"scope_ops":              "#cc99ff",
		"tail":                   "#00ffff",
		"toolbelt":               "#cc99ff",
		"wait_for":               "#ff8c00",
		"watch":                  "#ff8c00",
		"workflow_run":           "#4488ff",
		"workflow_list":          "#4488ff",
		"delete":                 "#ff0044",
		"patch":                  "#ff00ff",
		"replace":                "#ff00ff",
		"grep":                   "#ff8c00",
		"glob":                   "#ff8c00",
		"ls":                     "#00ff88",
		"file_info":              "#00ff88",
		"http":                   "#00ffff",
		"webfetch":               "#00ffff",
		"bash":                   "#00ff88",
		"powershell":             "#4488ff",
		"git":                    "#ff8c00",
		"diff":                   "#ff8c00",
		"bisect":                 "#ff8c00",
		"go_test":                "#00ffff",
		"go_outline":             "#00ffff",
		"go_refactor":            "#00ffff",
		"staticcheck":            "#00ffff",
		"go_mod":                 "#00ffff",
		"json_query":             "#ffff00",
		"calculate":              "#ff00ff",
		"todowrite":              "#00ff88",
		"question":               "#ff8c00",
		"plan":                   "#4488ff",
		"list_subagents":         "#4488ff",
		"skill":                  "#ff0044",
		"role":                   "#ff00ff",
		"memory_search":          "#ff66aa",
		"memory_add":             "#ff66aa",
		"memory_update":          "#ff66aa",
		"memory_delete":          "#ff66aa",
		"memory_promote":         "#ff66aa",
		"memory_search_sessions": "#ff66aa",
		"background_process":     "#cc99ff",
		"task":                   "#00ffff",
	}
}

func newRoleColors() map[string]string {
	return map[string]string{
		"analyst":          "#00ffff",
		"developer":        "#00ff88",
		"reviewer":         "#ffff00",
		"tester":           "#ff00ff",
		"checker":          "#ffffff",
		"counter":          "#ff8c00",
		"security_auditor": "#ff0044",
		"goat-joke-teller": "#ff4488",
		"golang-developer": "#00ff88",
		"golang-tester":    "#88ff00",
		"grump":            "#cc99ff",
	}
}

func NewDarkTheme() Theme {
	return Theme{
		Heading:            "#00ffff",
		Detail:             "#cc99ff",
		Secondary:          "#9988bb",
		Dim:                "#888888",
		User:               "#ff00ff",
		System:             "#888888",
		Error:              "#ff5555",
		Connected:          "#00ffff",
		ConversationBg:     "#000000",
		ConversationFg:     "#ffffff",
		SurroundBg:         "#262626",
		SurroundFg:         "#ffffff",
		InputBorder:        "#ff00ff",
		InfoPaneBorder:     "#00ffff",
		TasksPaneBorder:    "#ffff00",
		SubAgentsBorder:    "#cc99ff",
		WorkflowPaneBorder: "#4488ff",
		ConversationBorder: "#9988bb",
		WatchFire:          "#ff00ff",
		MCPTool:            "#cc99ff",
		Reasoning:          "#cc99ff",
		ToolDetail:         "#888888",
		ToolColors:         newToolColors(),
		RoleColors:         newRoleColors(),
		MDHeading: [6]string{
			"#00ffff", "#00ffff", "#00ffff",
			"#00ffff", "#00ffff", "#00ffff",
		},
		MDLink:    "#00ffff",
		MDCodeFG:  "#cc99ff",
		MDQuoteFG: "#9988bb",
		MDHr:      "#888888",
	}
}

func NewLightTheme() Theme {
	return Theme{
		Heading:            "#005faf",
		Detail:             "#af005f",
		Secondary:          "#775588",
		Dim:                "#8a8a8a",
		User:               "#005faf",
		System:             "#666666",
		Error:              "#d70000",
		Connected:          "#005faf",
		ConversationBg:     "#000000",
		ConversationFg:     "#ffffff",
		SurroundBg:         "#dcdcdc",
		SurroundFg:         "#333333",
		InputBorder:        "#d75f87",
		InfoPaneBorder:     "#005faf",
		TasksPaneBorder:    "#7f6f00",
		SubAgentsBorder:    "#7f3faf",
		WorkflowPaneBorder: "#005faf",
		ConversationBorder: "#775588",
		WatchFire:          "#d70087",
		MCPTool:            "#7f3faf",
		Reasoning:          "#7f3faf",
		ToolDetail:         "#8a8a8a",
		ToolColors:         newToolColors(),
		RoleColors:         newRoleColors(),
		MDHeading: [6]string{
			"#005faf", "#005faf", "#005faf",
			"#005faf", "#005faf", "#005faf",
		},
		MDLink:    "#005faf",
		MDCodeFG:  "#af005f",
		MDQuoteFG: "#775588",
		MDHr:      "#9e9e9e",
	}
}

func DetectTheme() Theme {
	var th Theme
	switch strings.ToLower(os.Getenv("YAAH_THEME")) {
	case "light":
		th = NewLightTheme()
	default:
		th = NewDarkTheme()
	}
	return applyEnv(th)
}

// applyEnv layers the environment-only settings onto a theme. NO_COLOR is
// presence-based (LookupEnv, not Getenv): an empty NO_COLOR still counts, the
// convention every Theme tag helper already honours. Shared by DetectTheme
// and the loader so a theme selected in config obeys the same opt-out as one
// detected from the environment.
func applyEnv(th Theme) Theme {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		th.NoColor = true
	}
	return th
}

// bgColor resolves a background hex, where the empty string is the sentinel
// for the terminal's own background (tcell.ColorDefault) rather than a color.
func bgColor(hex string) tcell.Color {
	if hex == "" {
		return tcell.ColorDefault
	}
	return tcell.GetColor(hex)
}

// fgColor resolves a foreground hex, where the empty string is the sentinel
// for the terminal's own foreground (tcell.ColorDefault). Unlike the two
// background keys the loader refuses an empty foreground, so only a
// hand-built Theme reaches this — where the terminal's default is still the
// honest answer.
func fgColor(hex string) tcell.Color {
	if hex == "" {
		return tcell.ColorDefault
	}
	return tcell.GetColor(hex)
}

// ConversationColor is the conversation pane's fill.
func (th *Theme) ConversationColor() tcell.Color { return bgColor(th.ConversationBg) }

// SurroundColor is the background of everything around the conversation. An
// empty SurroundBg keeps the terminal's own background, and so does NO_COLOR:
// the convention is to leave the terminal's appearance alone, so a forced
// grey would override exactly the thing the user asked yaah not to touch.
// Every surround consumer (the tview global, the activity line, the pane's
// edge cells, the pickers) resolves through here, so the opt-out is one rule
// rather than a per-widget check.
func (th *Theme) SurroundColor() tcell.Color {
	if th.NoColor {
		return tcell.ColorDefault
	}
	return bgColor(th.SurroundBg)
}

// ConversationFgColor is the default foreground for untagged conversation
// text. NO_COLOR resolves to the terminal's own foreground, matching
// SurroundColor's convention: the opt-out means leaving the terminal's
// appearance alone, foregrounds included.
func (th *Theme) ConversationFgColor() tcell.Color {
	if th.NoColor {
		return tcell.ColorDefault
	}
	return fgColor(th.ConversationFg)
}

// SurroundFgColor is the default foreground for untagged chrome on the
// surround — input text, todo content, picker main text, modal labels, and
// the tview.Styles.PrimaryTextColor fallback. It resolves NO_COLOR and the
// empty string exactly like SurroundColor does, so the opt-out stays one rule
// rather than a per-widget check.
func (th *Theme) SurroundFgColor() tcell.Color {
	if th.NoColor {
		return tcell.ColorDefault
	}
	return fgColor(th.SurroundFg)
}

func (th *Theme) ToolHex(name string) string {
	if c, ok := th.ToolColors[name]; ok {
		return c
	}
	// Every built-in tool has an entry, so a miss is an MCP-served tool's
	// "<server>_<tool>" name: fall back to the themeable MCP colour rather
	// than Dim, so the label never sinks into the detail text. A specific
	// MCP tool stays overridable by its full name in tool_colors.
	return th.MCPTool
}

// ReasoningHex is the reasoning header's themeable colour. The block resolves
// it once per render rather than per glyph, so a header keeps one colour for
// its glyph, its icon and its label.
func (th *Theme) ReasoningHex() string { return th.Reasoning }

func (th *Theme) RoleHex(role string) string {
	if c, ok := th.RoleColors[role]; ok {
		return c
	}
	return th.Heading
}

func (th *Theme) Tag(color, text string) string {
	if th.NoColor {
		return text
	}
	return "[" + color + "]" + text + "[-]"
}

// FgTag spells a foreground tag for an already-resolved colour, for a
// component that carries no theme of its own (the approval and help modals
// take caller-resolved colours). tcell.ColorDefault — what NO_COLOR resolves
// every theme colour to — is spelled as no tag at all, so an opted-out
// overlay renders plain text rather than pinning an explicit colour over the
// terminal's own.
func FgTag(c tcell.Color, text string) string {
	if c == tcell.ColorDefault || !c.Valid() {
		return text
	}
	return "[" + c.CSS() + "]" + text + "[-]"
}

func (th *Theme) TagBold(color, text string) string {
	if th.NoColor {
		return text
	}
	return "[" + color + "::b]" + text + "[-:-:-]"
}

func (th *Theme) DimTag() string {
	if th.NoColor {
		return ""
	}
	return "[" + th.Dim + "::d" + "]"
}

func (th *Theme) SecondaryTag() string {
	if th.NoColor {
		return ""
	}
	return "[" + th.Secondary + "]"
}

// ToolDetailTag is the tag for a tool block's detail rows — arguments,
// duration, results. It deliberately omits DimTag's "::d" modifier: a theme
// that raises tool_detail above the dim chrome expects the hex it wrote, not
// the hex dimmed a second time.
func (th *Theme) ToolDetailTag() string {
	if th.NoColor {
		return ""
	}
	return "[" + th.ToolDetail + "]"
}

func (th *Theme) ColorTag(hex string) string {
	if th.NoColor {
		return ""
	}
	return "[" + hex + "]"
}

// ResetTag fully resets foreground, background, and attributes. The short
// form [-] resets only the foreground color in tview, which lets attributes
// like dim (::d) leak into following text.
func (th *Theme) ResetTag() string {
	if th.NoColor {
		return ""
	}
	return "[-:-:-]"
}
