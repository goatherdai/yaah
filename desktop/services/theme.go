package services

import (
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/tui/colors"
)

// ThemeInfo is the display contract for the renderer: the yaah config `theme:`
// selection reduced to the three Radix Theme props the desktop can honour
// (appearance, accentColor, grayColor), plus the source colours for future,
// finer-grained use.
type ThemeInfo struct {
	// Name is the configured theme selection (a builtin name or a file base
	// name), or "default" when none is set.
	Name string `json:"name"`
	// Appearance is "dark" or "light". The TUI's light theme keeps the
	// conversation pane dark and lightens the surround; the desktop currently
	// honours the surround side of that split.
	Appearance string `json:"appearance"`
	// Accent is the nearest Radix Themes accentColor scale for the theme's
	// heading colour.
	Accent string `json:"accent"`
	// Gray is the nearest Radix Themes grayColor scale for the theme's
	// surround background (mauve for purple-tinted themes, slate otherwise).
	Gray string `json:"gray"`
	// HeadingHex and SurroundBgHex are the resolved source colours, exposed
	// so a later pass can drive fine-grained tokens instead of a named scale.
	HeadingHex        string `json:"headingHex"`
	SurroundBgHex     string `json:"surroundBgHex"`
	ConversationBgHex string `json:"conversationBgHex"`
	// SurroundPaneHex through SelectionHex are the optional desktop surface
	// overrides. Empty means the frontend derives the colour from the base
	// surfaces, as it does for themes that predate these keys.
	SurroundPaneHex        string `json:"surroundPaneHex"`
	PaneHeaderHex          string `json:"paneHeaderHex"`
	SurroundPanelHex       string `json:"surroundPanelHex"`
	ConversationSurfaceHex string `json:"conversationSurfaceHex"`
	ConversationInsetHex   string `json:"conversationInsetHex"`
	SelectionHex           string `json:"selectionHex"`

	// The text hierarchy the TUI pairs with those two surfaces:
	// ConversationFgHex/SurroundFgHex are the untagged foregrounds, and
	// SecondaryHex/DimHex are the muted and faint tiers. The renderer drives
	// its text tokens from these instead of the old hardcoded light-slate
	// palette, so a light conversation or surround reads dark-on-light.
	ConversationFgHex string `json:"conversationFgHex"`
	SurroundFgHex     string `json:"surroundFgHex"`
	SecondaryHex      string `json:"secondaryHex"`
	DimHex            string `json:"dimHex"`
	// StatusSuccessHex through StatusWarningHex are the optional semantic
	// status colours. Empty means the frontend keeps its appearance-derived
	// defaults.
	StatusSuccessHex string `json:"statusSuccessHex"`
	StatusDangerHex  string `json:"statusDangerHex"`
	StatusInfoHex    string `json:"statusInfoHex"`
	StatusWarningHex string `json:"statusWarningHex"`

	// User is the theme's user-message colour (colors.Theme.User); the desktop
	// tints the user prompt bubble with it the way the TUI paints user text.
	User string `json:"user"`
	// Markdown mirrors the TUI's tviewmd overrides so the transcript's
	// markdown uses the same themed colours as the terminal.
	Markdown MarkdownThemeInfo `json:"markdown"`
	// ToolColors is the per-tool palette (tool name → hex) the TUI paints a
	// tool block's label with; MCPTool is the fallback for an MCP-served name
	// that has no entry (mirrors colors.Theme.ToolHex).
	ToolColors map[string]string `json:"toolColors"`
	MCPTool    string            `json:"mcpTool"`
}

// MarkdownThemeInfo is the renderer subset of colors.Theme's markdown
// overrides (md_heading, md_link, md_code_fg, md_quote_fg, md_hr).
type MarkdownThemeInfo struct {
	Headings [6]string `json:"headings"`
	Link     string    `json:"link"`
	CodeFg   string    `json:"codeFg"`
	QuoteFg  string    `json:"quoteFg"`
	Hr       string    `json:"hr"`
}

var hexRe = regexp.MustCompile(`^#([0-9a-fA-F]{6})$`)

// LoadThemeInfo resolves the yaah `theme:` selection to the renderer contract.
// A missing config file (or an empty selection) resolves the builtin default
// the TUI would use; a selected theme that fails to load is an error, matching
// the TUI's fail-fast behaviour.
func LoadThemeInfo(path string) (ThemeInfo, error) {
	cfg, err := loadYaahConfig(path)
	if err != nil {
		return ThemeInfo{}, err
	}
	name := strings.TrimSpace(cfg.Theme)
	if name == "" {
		name = "default"
	}
	th, err := colors.FromName(cfg.Theme, filepath.Join(config.HomeDir(), "themes"))
	if err != nil {
		return ThemeInfo{}, err
	}
	return ThemeInfo{
		Name:              name,
		Appearance:        appearanceOf(name, th.SurroundBg),
		Accent:            nearestAccent(th.Heading),
		Gray:              nearestGray(th.SurroundBg),
		HeadingHex:        th.Heading,
		SurroundBgHex:     th.SurroundBg,
		ConversationBgHex: th.ConversationBg,

		SurroundPaneHex:        th.SurroundPane,
		PaneHeaderHex:          th.PaneHeader,
		SurroundPanelHex:       th.SurroundPanel,
		ConversationSurfaceHex: th.ConversationSurface,
		ConversationInsetHex:   th.ConversationInset,
		SelectionHex:           th.Selection,

		ConversationFgHex: th.ConversationFg,
		SurroundFgHex:     th.SurroundFg,
		SecondaryHex:      th.Secondary,
		DimHex:            th.Dim,

		StatusSuccessHex: th.StatusSuccess,
		StatusDangerHex:  th.StatusDanger,
		StatusInfoHex:    th.StatusInfo,
		StatusWarningHex: th.StatusWarning,

		User: th.User,
		Markdown: MarkdownThemeInfo{
			Headings: th.MDHeading,
			Link:     th.MDLink,
			CodeFg:   th.MDCodeFG,
			QuoteFg:  th.MDQuoteFG,
			Hr:       th.MDHr,
		},
		ToolColors: th.ToolColors,
		MCPTool:    th.MCPTool,
	}, nil
}

// appearanceOf reports the surround-side appearance. The builtin "light" is
// explicit; a custom theme that lightens surround_bg (catppuccin-latte) is
// detected by luminance, mirroring how the TUI treats the two surfaces.
func appearanceOf(name, surroundBg string) string {
	if strings.EqualFold(name, "light") {
		return "light"
	}
	r, g, b, ok := parseHex(surroundBg)
	if !ok {
		return "dark"
	}
	if relativeLuminance(r, g, b) > 0.55 {
		return "light"
	}
	return "dark"
}

// nearestAccent maps a theme colour to the closest Radix Themes accent scale
// by hue: the named scales differ mostly in hue, and step brightness is
// re-derived by the appearance, so a hue match keeps the identity while the
// scale keeps the contrast.
func nearestAccent(hex string) string {
	return nearestByHue(hex, radixAccentSteps)
}

// nearestGray picks the gray scale: mauve for a purple-tinted surround, slate
// (the app's default) for everything else.
func nearestGray(hex string) string {
	_, _, _, ok := parseHex(hex)
	if !ok {
		return "slate"
	}
	h, s, _ := rgbToHsl(hex)
	if s >= 0.04 && h >= 220 && h <= 300 {
		return "mauve"
	}
	return "slate"
}

func nearestByHue(hex string, candidates map[string]string) string {
	if _, _, _, ok := parseHex(hex); !ok {
		return "sky"
	}
	h, s, _ := rgbToHsl(hex)
	best, bestDist := "sky", 360.0
	for name, cand := range candidates {
		ch, cs, _ := rgbToHsl(cand)
		if s < 0.06 || cs < 0.06 {
			continue
		}
		d := circularDistance(h, ch)
		if d < bestDist {
			best, bestDist = name, d
		}
	}
	return best
}

func parseHex(hex string) (int, int, int, bool) {
	m := hexRe.FindStringSubmatch(hex)
	if m == nil {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(m[1], 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff), true
}

func rgbToHsl(hex string) (h, s, l float64) {
	r, g, b, ok := parseHex(hex)
	if !ok {
		return 0, 0, 0
	}
	rf, gf, bf := float64(r)/255, float64(g)/255, float64(b)/255
	max, min := rf, rf
	for _, v := range []float64{gf, bf} {
		if v > max {
			max = v
		}
		if v < min {
			min = v
		}
	}
	l = (max + min) / 2
	if max == min {
		return 0, 0, l
	}
	d := max - min
	if l > 0.5 {
		s = d / (2 - max - min)
	} else {
		s = d / (max + min)
	}
	switch max {
	case rf:
		h = (gf - bf) / d
		if gf < bf {
			h += 6
		}
	case gf:
		h = (bf-rf)/d + 2
	default:
		h = (rf-gf)/d + 4
	}
	h *= 60
	return h, s, l
}

func circularDistance(a, b float64) float64 {
	d := a - b
	if d < 0 {
		d = -d
	}
	if d > 180 {
		d = 360 - d
	}
	return d
}

func relativeLuminance(r, g, b int) float64 {
	f := func(v int) float64 {
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		x := (c + 0.055) / 1.055
		return math.Pow(x, 2.4)
	}
	return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(b)
}

// radixAccentSteps is the Radix Themes accent palette (step 9) keyed by the
// scale name accepted by the Theme component's accentColor prop.
var radixAccentSteps = map[string]string{
	"gray":    "#8d8d8d",
	"gold":    "#978365",
	"bronze":  "#a18072",
	"brown":   "#ad7f58",
	"yellow":  "#ffe629",
	"amber":   "#ffc53d",
	"orange":  "#f76b15",
	"tomato":  "#e54d2e",
	"red":     "#e5484d",
	"ruby":    "#e54666",
	"crimson": "#e93d82",
	"pink":    "#d6409f",
	"plum":    "#ab4aba",
	"purple":  "#8e4ec6",
	"violet":  "#6e56cf",
	"iris":    "#5b5bd6",
	"indigo":  "#3e63dd",
	"blue":    "#0090ff",
	"cyan":    "#00a2c7",
	"teal":    "#12a594",
	"jade":    "#29a383",
	"green":   "#30a46c",
	"grass":   "#46a758",
	"lime":    "#99d52a",
	"mint":    "#86ead4",
	"sky":     "#7ce2fe",
}
