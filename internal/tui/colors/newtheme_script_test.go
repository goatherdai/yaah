package colors

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// newtheme_script_test.go — scripts/new-theme.sh generates a theme file from
// a palette. These tests run it through the real loader so its RECIPE cannot
// drift from the key surface: a renamed key fails to load, a builtin tool or
// role without a palette group fails the key-set comparison, a scalar the
// recipe stops setting fails the completeness check, and the script's own
// palette must reproduce NewDarkTheme exactly.

const newThemeScript = "../../../scripts/new-theme.sh"

// runNewTheme runs the generator and returns its stdout (the YAML, or the
// palette in seed mode) and its stderr (warnings). Skipped where bash is
// not available (windows CI).
func runNewTheme(t *testing.T, args ...string) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("scripts/new-theme.sh needs bash; skipped on windows")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not on PATH")
	}
	script, err := filepath.Abs(newThemeScript)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bash, append([]string{script}, args...)...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("new-theme.sh %s: %v\nstderr:\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String(), stderr.String()
}

// runNewTheme2 is runNewTheme for callers that only need stdout.
func runNewTheme2(t *testing.T, args ...string) string {
	t.Helper()
	stdout, _ := runNewTheme(t, args...)
	return stdout
}

// loadGenerated runs generator output through the real loader, with NO_COLOR
// cleared so the result compares to a hand-built builtin.
func loadGenerated(t *testing.T, yaml string) Theme {
	t.Helper()
	if v, ok := os.LookupEnv("NO_COLOR"); ok {
		os.Unsetenv("NO_COLOR")
		t.Cleanup(func() { os.Setenv("NO_COLOR", v) })
	}
	path := filepath.Join(t.TempDir(), "theme.yml")
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	th, err := Load(path)
	if err != nil {
		t.Fatalf("generated theme does not load: %v", err)
	}
	return th
}

// themeDiff names every scalar, heading and map entry where a and b differ.
func themeDiff(a, b Theme) string {
	scalars := []struct {
		name string
		a, b string
	}{
		{"heading", a.Heading, b.Heading},
		{"detail", a.Detail, b.Detail},
		{"secondary", a.Secondary, b.Secondary},
		{"dim", a.Dim, b.Dim},
		{"user", a.User, b.User},
		{"system", a.System, b.System},
		{"error", a.Error, b.Error},
		{"connected", a.Connected, b.Connected},
		{"conversation_bg", a.ConversationBg, b.ConversationBg},
		{"surround_bg", a.SurroundBg, b.SurroundBg},
		{"conversation_fg", a.ConversationFg, b.ConversationFg},
		{"surround_fg", a.SurroundFg, b.SurroundFg},
		{"surround_pane", a.SurroundPane, b.SurroundPane},
		{"pane_header", a.PaneHeader, b.PaneHeader},
		{"surround_panel", a.SurroundPanel, b.SurroundPanel},
		{"conversation_surface", a.ConversationSurface, b.ConversationSurface},
		{"conversation_inset", a.ConversationInset, b.ConversationInset},
		{"selection", a.Selection, b.Selection},
		{"status_success", a.StatusSuccess, b.StatusSuccess},
		{"status_danger", a.StatusDanger, b.StatusDanger},
		{"status_info", a.StatusInfo, b.StatusInfo},
		{"status_warning", a.StatusWarning, b.StatusWarning},
		{"watch_fire", a.WatchFire, b.WatchFire},
		{"mcp_tool", a.MCPTool, b.MCPTool},
		{"reasoning", a.Reasoning, b.Reasoning},
		{"tool_detail", a.ToolDetail, b.ToolDetail},
		{"input_border", a.InputBorder, b.InputBorder},
		{"info_pane_border", a.InfoPaneBorder, b.InfoPaneBorder},
		{"tasks_pane_border", a.TasksPaneBorder, b.TasksPaneBorder},
		{"subagents_border", a.SubAgentsBorder, b.SubAgentsBorder},
		{"workflow_pane_border", a.WorkflowPaneBorder, b.WorkflowPaneBorder},
		{"conversation_border", a.ConversationBorder, b.ConversationBorder},
		{"md_link", a.MDLink, b.MDLink},
		{"md_code_fg", a.MDCodeFG, b.MDCodeFG},
		{"md_quote_fg", a.MDQuoteFG, b.MDQuoteFG},
		{"md_hr", a.MDHr, b.MDHr},
	}
	var d []string
	for _, s := range scalars {
		if s.a != s.b {
			d = append(d, fmt.Sprintf("%s: got %q want %q", s.name, s.a, s.b))
		}
	}
	if a.MDHeading != b.MDHeading {
		d = append(d, fmt.Sprintf("md_heading: got %v want %v", a.MDHeading, b.MDHeading))
	}
	for _, m := range []struct {
		name string
		a, b map[string]string
	}{{"tool_colors", a.ToolColors, b.ToolColors}, {"role_colors", a.RoleColors, b.RoleColors}} {
		for _, k := range unionKeys(m.a, m.b) {
			x, xa := m.a[k]
			y, yb := m.b[k]
			switch {
			case !xa:
				d = append(d, fmt.Sprintf("%s.%s: missing from generated (builtin %q)", m.name, k, y))
			case !yb:
				d = append(d, fmt.Sprintf("%s.%s: not a builtin entry (generated %q)", m.name, k, x))
			case x != y:
				d = append(d, fmt.Sprintf("%s.%s: got %q want %q", m.name, k, x, y))
			}
		}
	}
	return strings.Join(d, "\n")
}

// unionKeys returns the sorted union of both maps' keys.
func unionKeys(a, b map[string]string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	for k := range a {
		seen[k] = true
	}
	for k := range b {
		seen[k] = true
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestNewThemeScript_BuiltinPaletteIsDarkBuiltin pins the script's own
// palette — yaah's signature look spelled as roles — to the builtin dark
// theme for the TUI keys: the RECIPE must reach every value the builtin sets,
// with the same colour, or the recipe is not a faithful spelling of the look
// it claims. The desktop surface keys are intentionally empty in the builtin
// and explicitly derived by the RECIPE, so they are excluded from this
// equality check and covered by the loader and completeness tests instead.
func TestNewThemeScript_BuiltinPaletteIsDarkBuiltin(t *testing.T) {
	got := loadGenerated(t, runNewTheme2(t, "-o", "-"))
	want := NewDarkTheme()
	// The builtins leave desktop surfaces empty for downstream derivation;
	// the generator writes them explicitly. Copy them into the expected value
	// so themeDiff still checks every pre-existing key exactly.
	want.SurroundPane = got.SurroundPane
	want.PaneHeader = got.PaneHeader
	want.SurroundPanel = got.SurroundPanel
	want.ConversationSurface = got.ConversationSurface
	want.ConversationInset = got.ConversationInset
	want.Selection = got.Selection
	want.StatusSuccess = got.StatusSuccess
	want.StatusDanger = got.StatusDanger
	want.StatusInfo = got.StatusInfo
	want.StatusWarning = got.StatusWarning
	if diff := themeDiff(got, want); diff != "" {
		t.Fatalf("generated builtin palette differs from NewDarkTheme():\n%s", diff)
	}
}

// TestNewThemeScript_SetsEveryLoaderKey pins completeness: every key the
// loader accepts is written, so a generated theme never silently inherits a
// builtin colour the palette did not choose. The keys are read off the
// loader's own struct, so a new key fails here until the RECIPE sets it.
func TestNewThemeScript_SetsEveryLoaderKey(t *testing.T) {
	yaml := "\n" + runNewTheme2(t, "-o", "-")
	typ := reflect.TypeOf(themeFile{})
	for i := 0; i < typ.NumField(); i++ {
		key := strings.Split(typ.Field(i).Tag.Get("yaml"), ",")[0]
		if !strings.Contains(yaml, "\n"+key+":") {
			t.Errorf("generated theme does not set loader key %q", key)
		}
	}
}

// TestNewThemeScript_ExamplePaletteLoads checks the deriving path: a palette
// that names only the core roles produces a loadable theme whose tool and
// role maps cover exactly the builtin entries (a new builtin tool without a
// palette group shows up here), with the tiers and refinements derived.
func TestNewThemeScript_ExamplePaletteLoads(t *testing.T) {
	yaml := runNewTheme2(t, filepath.Join("..", "..", "..", "scripts", "theme-palettes", "dusk.sh"), "-o", "-")
	got := loadGenerated(t, yaml)
	dark := NewDarkTheme()

	for _, m := range []struct {
		name    string
		got     map[string]string
		builtin map[string]string
	}{{"tool_colors", got.ToolColors, dark.ToolColors}, {"role_colors", got.RoleColors, dark.RoleColors}} {
		for _, k := range unionKeys(m.got, m.builtin) {
			if _, ok := m.got[k]; !ok {
				t.Errorf("%s: builtin entry %q has no palette group", m.name, k)
			}
			if _, ok := m.builtin[k]; !ok {
				t.Errorf("%s: %q is not a builtin entry", m.name, k)
			}
		}
	}

	if got.SurroundBg != "#1f2335" || got.ConversationBg != "#1a1b26" || got.Heading != "#7aa2f7" {
		t.Errorf("palette values did not reach the theme: surround %q pane %q heading %q", got.SurroundBg, got.ConversationBg, got.Heading)
	}
	// Derived: the text tiers blend INK toward CANVAS and sit strictly between
	// them; the refinements fall back to their base roles; headings are ACCENT.
	if !(got.Secondary != got.SurroundFg && got.Dim != got.SurroundFg && got.Secondary != got.Dim) {
		t.Errorf("text tiers did not derive: ink %q secondary %q dim %q", got.SurroundFg, got.Secondary, got.Dim)
	}
	if got.Connected != "#9ece6a" || got.ToolHex("delete") != got.Error {
		t.Errorf("refinements did not derive: connected %q (want RUN #9ece6a), delete tool %q (want DANGER = ERROR %q)", got.Connected, got.ToolHex("delete"), got.Error)
	}
	want := [6]string{"#7aa2f7", "#7aa2f7", "#7aa2f7", "#7aa2f7", "#7aa2f7", "#7aa2f7"}
	if got.MDHeading != want {
		t.Errorf("md_heading = %v, want six times ACCENT", got.MDHeading)
	}
}

// TestNewThemeScript_SeedModeSolvesForContrast pins --seed: the derived
// palette generates a loadable theme with no contrast warning in either
// polarity — the point of solving each lightness against its surface — and
// keeps the roles distinct. An accent that collapsed onto the text, or an
// error that matched the prompt colour, would be a derivation bug.
func TestNewThemeScript_SeedModeSolvesForContrast(t *testing.T) {
	for _, mode := range []string{"--dark", "--light"} {
		t.Run(mode, func(t *testing.T) {
			yaml, stderr := runNewTheme(t, "--seed", "#DE747F", "--seed", "#F29F05", mode, "--apply", "-o", "-")
			if strings.Contains(stderr, "warning") {
				t.Fatalf("seed mode left contrast warnings:\n%s", stderr)
			}
			got := loadGenerated(t, yaml)
			if got.Heading == got.SurroundFg || got.Error == got.User || got.Connected == got.Error {
				t.Errorf("roles collapsed: heading %q ink %q user %q error %q connected %q",
					got.Heading, got.SurroundFg, got.User, got.Error, got.Connected)
			}
			if got.User == "" || got.SurroundBg == "" || got.ConversationBg == "" {
				t.Errorf("seed palette left a core role empty: canvas %q pane %q user %q", got.SurroundBg, got.ConversationBg, got.User)
			}
		})
	}
}

// TestNewThemeScript_SeedPaletteRoundTrips pins the printed-palette path:
// --seed without --apply prints a palette FILE — valid shell, every core
// role set — that the script then accepts as its input.
func TestNewThemeScript_SeedPaletteRoundTrips(t *testing.T) {
	palette, _ := runNewTheme(t, "--seed", "#DE747F")
	if !strings.Contains(palette, "THEME_NAME=\"") || !strings.Contains(palette, "\nCANVAS=\"") {
		t.Fatalf("--seed did not print a palette file:\n%s", palette)
	}
	path := filepath.Join(t.TempDir(), "seed.sh")
	if err := os.WriteFile(path, []byte(palette), 0o644); err != nil {
		t.Fatal(err)
	}
	yaml, stderr := runNewTheme(t, path, "-o", "-")
	if strings.Contains(stderr, "warning") {
		t.Fatalf("generating from the printed palette warned:\n%s", stderr)
	}
	got := loadGenerated(t, yaml)
	if got.SurroundBg == "" || got.ConversationBg == "" {
		t.Errorf("printed palette lost a surface: canvas %q pane %q", got.SurroundBg, got.ConversationBg)
	}
}
