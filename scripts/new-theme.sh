#!/usr/bin/env bash
#
# new-theme.sh — generate a yaah theme file from a small palette.
#
# A theme names about sixty keys (themes/README.md); a designer should not
# have to. The work is split in two:
#
#   PALETTE — the block below. Roughly ten roles a designer thinks in —
#             surfaces, text tiers, accents, status colours — plus optional
#             refinements that derive from them when left empty. Edit it in
#             place, or keep palettes in their own files and pass one as the
#             first argument (scripts/theme-palettes/ holds an example).
#   RECIPE  — the mapping from roles onto yaah's theme keys, further down.
#             Theme authors change this; designers never need to.
#
#   --seed "#de747f" derives a whole palette from one colour (two, with a
#             second --seed): the recipe in OKLCH, every lightness solved for
#             contrast. It prints a palette you edit before generating.
#
# Every colour is a #RRGGBB (quoted for you on output — an unquoted # is a
# YAML comment). CANVAS and PANE also accept "" — the terminal's own
# background. The palette is validated before anything is written, and text
# pairs under 3:1 contrast (4.5:1 for primary text) draw a warning.
#
# Runs on bash 3.2, macOS's /bin/bash: no associative arrays, mapfile, or
# case-modifying expansions. internal/tui/colors/newtheme_script_test.go runs
# this script through the real loader, so a renamed key or a new builtin tool
# colour fails there until the RECIPE catches up.
set -euo pipefail

die() { printf 'new-theme.sh: %s\n' "$*" >&2; exit 1; }
warn() { printf 'new-theme.sh: warning: %s\n' "$*" >&2; }

is_hex() {
  case "$1" in
    \#[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]) return 0 ;;
    *) return 1 ;;
  esac
}

need_hex() {  # NAME VALUE
  is_hex "$2" || die "$1=$2 is not a #RRGGBB colour"
}

usage() {
  cat <<'EOF'
new-theme.sh — generate a yaah theme file from a palette

  scripts/new-theme.sh                   PALETTE block → ~/.yaah/themes/$THEME_NAME.yml
  scripts/new-theme.sh palette.sh        a palette file instead of the block
  scripts/new-theme.sh -o out.yml        write elsewhere; "-o -" prints to stdout
  scripts/new-theme.sh --seed "#de747f"  derive a palette from one colour (text + accent
                                        seed); a second --seed is the accent. Prints the
                                        palette; --apply also generates the theme.

Options:
  -o, --out FILE   destination ("-" for stdout); default ~/.yaah/themes/<name>.yml
                   (seed mode without --apply: the palette file; default stdout)
      --seed HEX   derive from a colour; give it twice for text + accent seeds
      --dark|--light   seed mode surface polarity (default dark)
      --apply      seed mode: generate the theme from the derived palette too
  -h, --help       this text
EOF
}

# ═══════════════════════════════ PALETTE ═════════════════════════════════════
# yaah's signature dark look spelled as a palette, with every role set so the
# comments can show the whole surface. Replace the values; the RECIPE below
# lists the exact keys each role drives. A palette file sets the same
# variables and may leave any optional role out.
palette_builtin() {
  THEME_NAME="my-theme"            # ~/.yaah/themes/<name>.yml and the `theme:` value
  THEME_DESCRIPTION="yaah's signature look — cyan and pink on black, grey chrome"

  # Surfaces
  CANVAS="#262626"                 # the chrome around the conversation
  PANE="#000000"                   # the conversation pane itself

  # Text
  INK="#ffffff"                    # chrome text: input, todo content, pickers, modal labels
  PANE_INK="$INK"                  # conversation text; set separately for a light pane
  INK_MUTED="#9988bb"              # secondary text, conversation border, quotes   (default: INK toward CANVAS)
  INK_FAINT="#888888"              # faded chrome: separators, placeholders, tool rows (default: INK and CANVAS mixed)

  # Accents
  ACCENT="#00ffff"                 # headings, links, info pane, reading and inspecting tools
  ACCENT_ALT="#cc99ff"             # detail values, code, reasoning, MCP and subagent labels
  HIGHLIGHT="#ff00ff"              # your voice: prompts, input border, fired watches, patch tools

  # Status
  ERROR="#ff5555"                  # error messages
  WARN="#ffff00"                   # to-do / caution: tasks pane border, writing tools, reviewer
  INFO="#4488ff"                   # workflow pane border, orchestration tools, plan
  RUN="#00ff88"                    # shell and execution tools, developer roles

  # Refinements — empty means "derive from the role on the right".
  DANGER="#ff0044"                 # destructive tools (delete, rmdir, skill)    ← ERROR
  SUCCESS="$ACCENT"                # connected indicator; the signature dot is cyan ← RUN
  AMBER="#ff8c00"                  # search, git, timers                          ← WARN
  REVIEW="#00cc88"                 # the review panel                             ← RUN
  MEMORY="#ff66aa"                 # memory tools                                 ← HIGHLIGHT

  # Optional: six markdown heading colours, outermost first. Empty = all ACCENT.
  MD_HEADINGS=()

  # Optional: pin individual tool or role colours as "name=#hex" pairs.
  TOOL_OVERRIDES="golang-tester=#88ff00 goat-joke-teller=#ff4488"
}

# ───────────────────────────────── arguments ─────────────────────────────────

OUT=""
PALETTE_FILE=""
SEED=""; SEED2=""; MODE=dark; APPLY=no
while [ $# -gt 0 ]; do
  case "$1" in
    -o|--out) [ $# -ge 2 ] || die "-o needs a path"; OUT=$2; shift 2 ;;
    --seed) [ $# -ge 2 ] || die "--seed needs a #RRGGBB colour"
            if [ -z "$SEED" ]; then SEED=$2
            elif [ -z "$SEED2" ]; then SEED2=$2
            else die "at most two --seed colours"; fi
            shift 2 ;;
    --dark) MODE=dark; shift ;;
    --light) MODE=light; shift ;;
    --apply) APPLY=yes; shift ;;
    -h|--help) usage; exit 0 ;;
    -*) die "unknown option: $1 (try --help)" ;;
    *) [ -z "$SEED$PALETTE_FILE" ] || die "give either a palette file or --seed, not both"
       PALETTE_FILE=$1; shift ;;
  esac
done

# ───────────────────────────────── OKLCH engine ──────────────────────────────
# sRGB ↔ OKLCH (Björn Ottosson's matrices) in awk, so the script needs nothing
# beyond bash and POSIX awk: no python, no bash 4. OKLCH because its lightness
# is perceptual and its chroma is separate from hue — "a step lighter" means
# the same at every hue, which neither HSL nor sRGB blending can promise.
OKLCH_AWK='
function hv(c) { return index("0123456789abcdef", c) - 1 }
function byte(hx, i) { return hv(substr(hx, i * 2 + 1, 1)) * 16 + hv(substr(hx, i * 2 + 2, 1)) }
function to_lin(c) { c = c / 255; return (c <= 0.04045) ? c / 12.92 : ((c + 0.055) / 1.055) ^ 2.4 }
function to_srgb(c) { if (c < 0) c = 0; if (c > 1) c = 1; return (c <= 0.0031308) ? 12.92 * c : 1.055 * c ^ (1 / 2.4) - 0.055 }
function cbrt(x) { return exp(log(x) / 3) }
function oklch_of(hx,    r, g, b, l, m, s, a, bb) {
  hx = tolower(hx); sub(/^#/, "", hx)
  r = to_lin(byte(hx, 0)); g = to_lin(byte(hx, 1)); b = to_lin(byte(hx, 2))
  l = cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
  m = cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
  s = cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
  oL = 0.2104542553 * l + 0.7936177850 * m - 0.0040720468 * s
  a = 1.9779984951 * l - 2.4285922050 * m + 0.4505937099 * s
  bb = 0.0259040371 * l + 0.7827717662 * m - 0.8086757660 * s
  oC = sqrt(a * a + bb * bb); oH = atan2(bb, a) * 180 / 3.141592653589793
  if (oH < 0) oH += 360
}
function hex_of(L, C, h,    a, bb, l_, m_, s_, l, m, s, r, g, b) {
  h = h * 3.141592653589793 / 180
  a = C * cos(h); bb = C * sin(h)
  l_ = L + 0.3963377774 * a + 0.2158037573 * bb
  m_ = L - 0.1055613458 * a - 0.0638541728 * bb
  s_ = L - 0.0894841775 * a - 1.2914855480 * bb
  l = l_ * l_ * l_; m = m_ * m_ * m_; s = s_ * s_ * s_
  r = 4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s
  g = -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s
  b = -0.0041960863 * l - 0.7034186147 * m + 1.7076147010 * s
  return sprintf("#%02x%02x%02x", int(to_srgb(r) * 255 + 0.5), int(to_srgb(g) * 255 + 0.5), int(to_srgb(b) * 255 + 0.5))
}
function lum_of(hx,    i, v, c, t) {
  hx = tolower(hx); sub(/^#/, "", hx)
  t = 0
  for (i = 0; i < 3; i++) {
    v = byte(hx, i) / 255
    c = (v <= 0.03928) ? v / 12.92 : ((v + 0.055) / 1.055) ^ 2.4
    t += (i == 0 ? 0.2126 : i == 1 ? 0.7152 : 0.0722) * c
  }
  return t
}
function contrast(f, b,    x, y, t) {
  x = lum_of(f); y = lum_of(b)
  if (x < y) { t = x; x = y; y = t }
  return (x + 0.05) / (y + 0.05)
}
# The smallest change of L in direction dir (+1 dark: lighten, -1 light: darken)
# that puts (L, C, h) at or above floor on surf. Bounded, so a colour that can
# never reach the floor (a yellow on white) returns at the bound instead of
# looping; the contrast report then still names it.
function solve_L(L, C, h, surf, floor, dir,    i) {
  for (i = 0; i < 100; i++) {
    if (contrast(hex_of(L, C, h), surf) >= floor) break
    L += dir * 0.01
    if (L > 0.98) { L = 0.98; break }
    if (L < 0.02) { L = 0.02; break }
  }
  return L
}
function solve2(L, C, h, s1, f1, s2, f2, dir) {
  L = solve_L(L, C, h, s1, f1, dir)
  return solve_L(L, C, h, s2, f2, dir)
}
function mix(a, b, pct,    la, ca, ha, dh) {
  oklch_of(a); la = oL; ca = oC; ha = oH
  oklch_of(b); dh = ((oH - ha + 540) % 360) - 180
  return hex_of(la + (oL - la) * (100 - pct) / 100, ca + (oC - ca) * (100 - pct) / 100, (ha + dh * (100 - pct) / 100 + 360) % 360)
}
function note(hx) { oklch_of(hx); return sprintf("L%.2f C%.2f h%.0f°", oL, oC, oH) }
function line(name, hx, what,    pad, k) {
  pad = ""
  for (k = length(name); k < 10; k++) pad = pad " "
  printf "%s=\"%s\"%s   # %s — %s\n", name, hx, pad, note(hx), what
}
function derive(seed, seed2, mode,    dark, dir, name, sC, sh, aC, ah, cvL, cvC, cvH, pnL, pnC, pnH, CANVAS, PANE, INK, MUTED, FAINT, ACCENT, ALT, HL, ERROR, WARN, INFO, RUN) {
  dark = (mode != "light"); dir = dark ? 1 : -1
  name = "seed-" tolower(seed); gsub(/#/, "", name)
  oklch_of(seed); sC = oC; sh = oH
  if (seed2 != "") { oklch_of(seed2); aC = oC; ah = oH } else { aC = 0.16; ah = (sh + 45) % 360 }
  cvL = dark ? 0.24 : 0.95; cvC = dark ? 0.045 : 0.012; cvH = (sh + 250) % 360
  pnL = dark ? 0.19 : 0.99; pnC = dark ? 0.055 : 0.008; pnH = (cvH + 15) % 360
  CANVAS = hex_of(cvL, cvC, cvH); PANE = hex_of(pnL, pnC, pnH)
  INK = hex_of(dark ? 0.90 : 0.25, 0.03, sh)
  MUTED = hex_of(solve2(dark ? 0.76 : 0.42, 0.045, sh, CANVAS, 3, PANE, 3, dir), 0.045, sh)
  FAINT = hex_of(solve2(dark ? 0.64 : 0.58, 0.035, sh, CANVAS, 3, PANE, 3, dir), 0.035, sh)
  ACCENT = hex_of(solve2(dark ? 0.78 : 0.55, aC, ah, PANE, 4.5, CANVAS, 3, dir), aC, ah)
  ALT = hex_of(solve_L(dark ? 0.89 : 0.48, aC * 0.5, (ah + 20) % 360, PANE, 4.5, dir), aC * 0.5, (ah + 20) % 360)
  HL = hex_of(solve2(dark ? 0.75 : 0.55, sC, sh, PANE, 4.5, CANVAS, 3, dir), sC, sh)
  ERROR = hex_of(solve2(dark ? 0.62 : 0.55, 0.19, 25, PANE, 4.5, CANVAS, 4.5, dir), 0.19, 25)
  WARN = hex_of(solve2(dark ? 0.80 : 0.50, 0.14, 85, PANE, 4.5, CANVAS, 3, dir), 0.14, 85)
  INFO = hex_of(solve2(dark ? 0.65 : 0.50, 0.09, cvH, PANE, 4.5, CANVAS, 3, dir), 0.09, cvH)
  RUN = hex_of(solve2(dark ? 0.78 : 0.52, 0.13, 150, PANE, 4.5, CANVAS, 3, dir), 0.13, 150)
  printf "# %s.sh — derived by scripts/new-theme.sh --seed %s%s (%s mode)\n", name, seed, (seed2 != "" ? " --seed " seed2 : ""), mode
  print "# Recipe: analogous accents from the seed (accent h+45°, or the second seed), cool"
  print "# surfaces from the far side of the wheel (h+250°), text tiers by lower chroma,"
  print "# semantic hues conventional, every lightness solved for WCAG contrast on the"
  print "# surface it sits on. Edit freely, then regenerate with:"
  printf "#   scripts/new-theme.sh %s.sh\n", name
  print "# Comments give each colour as OKLCH. Out-of-gamut colours are clipped to sRGB."
  print ""
  printf "THEME_NAME=\"%s\"\n", name
  printf "THEME_DESCRIPTION=\"Derived from %s — %s\"\n", seed, (dark ? "warm accents over a cool dark surface" : "cool light surfaces with warm accents")
  print ""
  print "# Surfaces"
  line("CANVAS", CANVAS, "the chrome around the conversation")
  line("PANE", PANE, "the conversation pane itself")
  print ""
  print "# Text"
  line("INK", INK, "chrome text; PANE_INK derives")
  line("INK_MUTED", MUTED, "solved for 3:1 on both surfaces")
  line("INK_FAINT", FAINT, "solved for 3:1 on both surfaces")
  print ""
  print "# Accents"
  line("ACCENT", ACCENT, "solved for 4.5:1 on the pane, 3:1 on the chrome")
  line("ACCENT_ALT", ALT, "solved for 4.5:1 on the pane")
  line("HIGHLIGHT", HL, "the seed itself, solved like ACCENT")
  print ""
  print "# Status — hues are conventional, lightness solved"
  line("ERROR", ERROR, "h25°")
  line("WARN", WARN, "h85°")
  line("INFO", INFO, "the surface hue")
  line("RUN", RUN, "h150°")
}
BEGIN {
  if (cmd == "lch") { oklch_of(a); printf "%.3f %.3f %.1f\n", oL, oC, oH; exit }
  if (cmd == "lum") { printf "%.4f\n", lum_of(a); exit }
  if (cmd == "hex") { print hex_of(a + 0, b + 0, c + 0); exit }
  if (cmd == "mix") { print mix(a, b, c + 0); exit }
  if (cmd == "contrast") { printf "%.2f\n", contrast(a, b); exit }
  if (cmd == "derive") { derive(a, b, c); exit }
}
'

oklch() {  # CMD A [B] [C] — the engine above. Options precede the program text:
           # BWK awk reads anything after it as a file name.
  awk -v cmd="$1" -v a="${2:-}" -v b="${3:-}" -v c="${4:-}" "$OKLCH_AWK"
}

# ───────────────────────────────── seed mode ─────────────────────────────────
# One or two colours in, a palette out. Prints the palette so it can be edited
# before anything is generated; --apply generates the theme in the same run.
if [ -n "$SEED" ]; then
  is_hex "$SEED" || die "--seed needs a #RRGGBB colour; got \"$SEED\""
  [ -z "$SEED2" ] || is_hex "$SEED2" || die "a second --seed needs a #RRGGBB colour; got \"$SEED2\""
  derived=$(oklch derive "$SEED" "$SEED2" "$MODE")
  if [ "$APPLY" = yes ]; then
    PALETTE_FILE=$(mktemp "${TMPDIR:-/tmp}/new-theme-palette.XXXXXX")
    trap 'rm -f "$PALETTE_FILE"' EXIT
    printf '%s\n' "$derived" > "$PALETTE_FILE"
  elif [ -n "$OUT" ] && [ "$OUT" != "-" ]; then
    mkdir -p "$(dirname "$OUT")"
    printf '%s\n' "$derived" > "$OUT"
    printf 'wrote palette %s — edit it, then: scripts/new-theme.sh %s\n' "$OUT" "$OUT" >&2
    exit 0
  else
    printf '%s\n' "$derived"
    exit 0
  fi
fi

# Optional roles start empty — "" means derive — so a palette file sets only
# what it wants. The two surfaces take "" as a real value (the terminal's own
# background), so "not set" needs a marker of its own.
THEME_NAME=""; THEME_DESCRIPTION=""
PANE_INK=""; INK_MUTED=""; INK_FAINT=""
DANGER=""; SUCCESS=""; AMBER=""; REVIEW=""; MEMORY=""
MD_HEADINGS=(); TOOL_OVERRIDES=""
CANVAS="__unset__"; PANE="__unset__"

if [ -n "$PALETTE_FILE" ]; then
  [ -f "$PALETTE_FILE" ] || die "palette file not found: $PALETTE_FILE"
  # shellcheck source=/dev/null
  . "$PALETTE_FILE"
  [ -n "$THEME_NAME" ] || THEME_NAME=$(basename "$PALETTE_FILE" .sh | tr 'A-Z' 'a-z')
else
  palette_builtin
fi

# ───────────────────────────────── validation ────────────────────────────────

case "$THEME_NAME" in
  ""|[-]*|*[!a-z0-9-]*) die "THEME_NAME must be lowercase letters, digits and dashes; got \"$THEME_NAME\"" ;;
  default|dark|light) die "\"$THEME_NAME\" is a builtin theme name; a file of that name never loads" ;;
esac
for v in INK ACCENT ACCENT_ALT HIGHLIGHT ERROR WARN INFO RUN; do
  is_hex "${!v}" || die "$v=${!v} is not a #RRGGBB colour"
done
[ "$CANVAS" != __unset__ ] || die "CANVAS is not set — the chrome background (\"\" for the terminal's own)"
[ "$PANE" != __unset__ ] || die "PANE is not set — the conversation pane (\"\" for the terminal's own)"
[ -z "$CANVAS" ] || is_hex "$CANVAS" || die "CANVAS=$CANVAS is not a #RRGGBB colour (or \"\" for the terminal's own background)"
[ -z "$PANE" ] || is_hex "$PANE" || die "PANE=$PANE is not a #RRGGBB colour (or \"\" for the terminal's own background)"

# ───────────────────────────────── derivation ────────────────────────────────

mix() {  # mix A B PERCENT_OF_A → #rrggbb in OKLCH: lightness and chroma
         # interpolate, hue by the short arc, so the step is perceptual
  oklch mix "$1" "$2" "$3"
}

light_surface() {  # HEX → 1 when the surface reads light, else 0. Mirrors the
                   # Go bridge's appearanceOf: relative luminance above 0.55.
  oklch lum "$1" | awk '{ print ($1 > 0.55) ? 1 : 0 }'
}

[ -n "$PANE_INK" ] || PANE_INK=$INK
[ -n "$DANGER" ] || DANGER=$ERROR
[ -n "$SUCCESS" ] || SUCCESS=$RUN
[ -n "$AMBER" ] || AMBER=$WARN
[ -n "$REVIEW" ] || REVIEW=$RUN
[ -n "$MEMORY" ] || MEMORY=$HIGHLIGHT
# The two muted tiers blend the text colour into the surface, so a palette
# that only names INK and CANVAS still gets a hierarchy. A transparent canvas
# has nothing to blend with, so the tiers collapse onto INK.
if [ -z "$INK_MUTED" ]; then
  if [ -n "$CANVAS" ]; then INK_MUTED=$(mix "$INK" "$CANVAS" 70); else INK_MUTED=$INK; fi
fi
if [ -z "$INK_FAINT" ]; then
  if [ -n "$CANVAS" ]; then INK_FAINT=$(mix "$INK" "$CANVAS" 50); else INK_FAINT=$INK; fi
fi

# ───────────────────────── desktop surfaces ──────────────────────────────────
# The ten desktop keys are authorable in the loader but EMPTY in the builtins:
# the desktop derives them in JS from surround_bg/conversation_bg. The RECIPE
# spells that same derivation here in OKLCH so a generated theme carries the
# surfaces explicitly — the palette stays the single source of the look. The
# mixes follow desktop/frontend/src/lib/theme.ts (themeCssVars): the raise
# target is white on a dark surround and black on a light one, the pane header
# and conversation inset recess toward black, and the selection tints the
# surround with the heading colour. A transparent surface ("") has nothing to
# mix, so its derived keys fall back to the other surface, matching the
# frontend's fallback (conversation falls back to surround; an empty surround
# falls back to the conversation).
CANVAS_MIX=$CANVAS; [ -n "$CANVAS_MIX" ] || CANVAS_MIX=$PANE
PANE_MIX=$PANE; [ -n "$PANE_MIX" ] || PANE_MIX=$CANVAS
[ -n "$CANVAS_MIX" ] || CANVAS_MIX="#000000"
[ -n "$PANE_MIX" ] || PANE_MIX="$CANVAS_MIX"

CANVAS_LIGHT=$(light_surface "$CANVAS_MIX")
PANE_LIGHT=$(light_surface "$PANE_MIX")

SURROUND_RAISE="#ffffff"
if [ "$CANVAS_LIGHT" = 1 ]; then SURROUND_RAISE="#000000"; fi
PANE_RAISE="#ffffff"
if [ "$PANE_LIGHT" = 1 ]; then PANE_RAISE="#000000"; fi

SURROUND_PANE=$(mix "$CANVAS_MIX" "$SURROUND_RAISE" 95)    # app-surface: 5% raise
PANE_HEADER=$(mix "$CANVAS_MIX" "#000000" 50)               # 50% toward black (dark)
if [ "$CANVAS_LIGHT" = 1 ]; then PANE_HEADER=$(mix "$CANVAS_MIX" "#000000" 94); fi  # 6% (light)
SURROUND_PANEL=$(mix "$CANVAS_MIX" "$SURROUND_RAISE" 90)   # app-panel: 10% raise
CONVERSATION_SURFACE=$(mix "$PANE_MIX" "$PANE_RAISE" 94)   # 6% raise
CONVERSATION_INSET=$(mix "$PANE_MIX" "#000000" 65)          # 35% toward black (dark)
if [ "$PANE_LIGHT" = 1 ]; then CONVERSATION_INSET=$(mix "$PANE_MIX" "#000000" 94); fi # 6% (light)
SELECTION=$(mix "$CANVAS_MIX" "$ACCENT" 65)                # 35% accent (dark)
if [ "$CANVAS_LIGHT" = 1 ]; then SELECTION=$(mix "$CANVAS_MIX" "$ACCENT" 86); fi     # 14% (light)

# Status colours follow the palette's semantic roles on a dark surface; on a
# light conversation the frontend uses darker variants for contrast, so the
# recipe deepens each role toward black the same way.
STATUS_SUCCESS=$SUCCESS
STATUS_DANGER=$ERROR
STATUS_INFO=$INFO
STATUS_WARNING=$WARN
if [ "$PANE_LIGHT" = 1 ]; then
  STATUS_SUCCESS=$(mix "$SUCCESS" "#000000" 60)
  STATUS_DANGER=$(mix "$ERROR" "#000000" 60)
  STATUS_INFO=$(mix "$INFO" "#000000" 60)
  STATUS_WARNING=$(mix "$WARN" "#000000" 60)
fi

for v in PANE_INK INK_MUTED INK_FAINT DANGER SUCCESS AMBER REVIEW MEMORY; do
  is_hex "${!v}" || die "$v=${!v} is not a #RRGGBB colour"
done
for v in SURROUND_PANE PANE_HEADER SURROUND_PANEL CONVERSATION_SURFACE CONVERSATION_INSET SELECTION STATUS_SUCCESS STATUS_DANGER STATUS_INFO STATUS_WARNING; do
  is_hex "${!v}" || die "$v=${!v} is not a #RRGGBB colour"
done
if [ "${#MD_HEADINGS[@]}" -ne 0 ]; then
  [ "${#MD_HEADINGS[@]}" -eq 6 ] || die "MD_HEADINGS needs exactly six colours (one per heading level); got ${#MD_HEADINGS[@]}"
  for c in "${MD_HEADINGS[@]}"; do need_hex "MD_HEADINGS entry" "$c"; done
fi
for pair in $TOOL_OVERRIDES; do
  case "$pair" in
    *=*) need_hex "TOOL_OVERRIDES ${pair%%=*}" "${pair#*=}" ;;
    *) die "TOOL_OVERRIDES entries look like name=#hex; got \"$pair\"" ;;
  esac
done

# ───────────────────────────────── contrast ──────────────────────────────────
contrast() {  # FG BG → WCAG ratio, highest first
  oklch contrast "$1" "$2"
}

below() {  # FG BG MIN LABEL — warn when the pair is under MIN
  [ -n "$1" ] && [ -n "$2" ] || return 0
  local r; r=$(contrast "$1" "$2")
  if awk -v r="$r" -v m="$3" 'BEGIN { exit !(r < m) }'; then
    warn "$4: $1 on $2 is ${r}:1, under the $3:1 floor"
  fi
}

contrast_report() {
  below "$INK" "$CANVAS" 4.5 "chrome text (INK on CANVAS)"
  below "$PANE_INK" "$PANE" 4.5 "conversation text (PANE_INK on PANE)"
  below "$INK_MUTED" "$CANVAS" 3 "secondary text (INK_MUTED on CANVAS)"
  below "$INK_FAINT" "$CANVAS" 3 "faded chrome (INK_FAINT on CANVAS)"
  below "$INK_MUTED" "$PANE" 3 "quotes in the conversation (INK_MUTED on PANE)"
  below "$INK_FAINT" "$PANE" 3 "tool summary and result rows (INK_FAINT on PANE)"
  below "$ACCENT" "$CANVAS" 3 "accent on chrome"
  below "$ACCENT" "$PANE" 3 "headings and links in the conversation"
  below "$ACCENT_ALT" "$PANE" 3 "detail and code in the conversation"
  below "$HIGHLIGHT" "$PANE" 3 "prompts in the conversation"
  below "$ERROR" "$CANVAS" 3 "errors"
  below "$WARN" "$CANVAS" 3 "tasks border"
  below "$INFO" "$CANVAS" 3 "workflow border"
  below "$RUN" "$CANVAS" 3 "run tools"
  below "$SUCCESS" "$CANVAS" 3 "connected indicator"
}

# ═══════════════════════════════ RECIPE ══════════════════════════════════════
# Theme authors: palette role → yaah theme keys. Keys must match the loader
# (internal/tui/colors/loader.go); the Go test there generates the PALETTE
# above and loads it, so a renamed key or a new builtin tool fails until this
# catches up.

# Every built-in tool, grouped by the role that colours it.
TOOLS_ACCENT="checksum go_mod go_outline go_refactor go_test http read staticcheck tail task webfetch"
TOOLS_WARN="append bulk_files copy copy_tree edit json_query mkdir move move_tree write"
TOOLS_HIGHLIGHT="apply_out calculate patch replace role"
TOOLS_AMBER="bisect diff find git glob grep question wait_for watch"
TOOLS_DANGER="delete rmdir skill"
TOOLS_RUN="bash file_info ls todowrite"
TOOLS_INFO="list_subagents plan powershell relay subagent_jobs workflow_list workflow_run"
TOOLS_ACCENT_ALT="background_process delegate mcp proposal scope_ops supervise toolbelt"
TOOLS_REVIEW="review_panel"
TOOLS_MEMORY="memory_add memory_delete memory_promote memory_search memory_search_sessions memory_update"

# Sub-agent roles, grouped the same way. TOOL_OVERRIDES pins two in the
# signature palette (a lime tester, a hot-pink goat); the groups are their fallback.
ROLES_ACCENT="analyst"
ROLES_ACCENT_ALT="grump"
ROLES_AMBER="counter"
ROLES_DANGER="security_auditor"
ROLES_HIGHLIGHT="goat-joke-teller tester"
ROLES_INK="checker"
ROLES_RUN="developer golang-developer golang-tester"
ROLES_WARN="reviewer"

pin() {  # NAME BASE → BASE, or the TOOL_OVERRIDES entry for NAME
  local pair
  for pair in $TOOL_OVERRIDES; do
    case "$pair" in "$1="*) printf '%s' "${pair#*=}"; return 0 ;; esac
  done
  printf '%s' "$2"
}

kv() {  # KEY VALUE [COMMENT] — one quoted scalar, aligned like themes/default.yml
  printf '%-24s"%s"%s\n' "$1:" "$2" "${3:+   # $3}"
}

group() {  # TITLE COLOUR "NAMES…" → map entries under a comment, sorted
  printf '  # %s\n' "$1"
  local n
  for n in $(printf '%s\n' $3 | sort); do
    printf '  %s: "%s"\n' "$n" "$(pin "$n" "$2")"
  done
}

md_heading() {  # LEVEL → colour
  if [ "${#MD_HEADINGS[@]}" -eq 6 ]; then printf '%s' "${MD_HEADINGS[$1]}"; else printf '%s' "$ACCENT"; fi
}

render() {
  printf '# %s.yml%s\n' "$THEME_NAME" "${THEME_DESCRIPTION:+ — $THEME_DESCRIPTION}"
  printf '# Generated by scripts/new-theme.sh from a palette; edit the palette, not this file.\n'
  printf '# Activate with `theme: %s` in ~/.yaah/config.yaml.\n' "$THEME_NAME"
  printf '# Every value is quoted: an unquoted #RRGGBB parses as a YAML comment.\n\n'

  printf '# Text hierarchy\n'
  kv heading "$ACCENT" 'section headers, bold primary text'
  kv detail "$ACCENT_ALT" 'info pane data values'
  kv secondary "$INK_MUTED" 'descriptive text — task descriptions, elapsed times'
  kv dim "$INK_FAINT" 'faded chrome — separators, placeholder text'
  printf '\n# Message roles\n'
  kv user "$HIGHLIGHT" 'user messages'
  kv system "$INK_FAINT" 'system/info messages'
  kv error "$ERROR" 'error messages'
  printf '\n# Status\n'
  kv connected "$SUCCESS" 'active/connected indicator'
  printf '\n# Backgrounds\n'
  kv conversation_bg "$PANE" 'conversation pane fill'
  kv surround_bg "$CANVAS" 'everything around the conversation'
  printf '\n# Default foregrounds for text with no colour tag of its own\n'
  kv conversation_fg "$PANE_INK" 'plain conversation text (assistant markdown)'
  kv surround_fg "$INK" 'chrome: input text, todo content, picker items, modal labels'
  printf '\n# Desktop surfaces — derived from CANVAS/PANE above; edit to override\n'
  kv surround_pane "$SURROUND_PANE" 'side columns: workspace sidebar, tools panel'
  kv pane_header "$PANE_HEADER" 'the three pane header strips'
  kv surround_panel "$SURROUND_PANEL" 'raised bars and cards on the surround'
  kv conversation_surface "$CONVERSATION_SURFACE" 'raised surface in the conversation: composer, autocomplete'
  kv conversation_inset "$CONVERSATION_INSET" 'recessed inset: code blocks, inline code, inputs'
  kv selection "$SELECTION" 'list/selection highlight background'
  printf '\n# Desktop status colours\n'
  kv status_success "$STATUS_SUCCESS" 'success colour'
  kv status_danger "$STATUS_DANGER" 'error/danger colour'
  kv status_info "$STATUS_INFO" 'info colour'
  kv status_warning "$STATUS_WARNING" 'warning colour'
  printf '\n# Harness wake\n'
  kv watch_fire "$HIGHLIGHT" 'fired-watch transcript row'
  printf '\n# Tool blocks\n'
  kv mcp_tool "$ACCENT_ALT" 'MCP-served tool labels (tool_colors name misses)'
  kv tool_detail "$INK_FAINT" 'tool block args/duration/result rows'
  kv reasoning "$ACCENT_ALT" 'reasoning block header (glyph, icon, label)'
  printf '\n# Borders\n'
  kv input_border "$HIGHLIGHT" 'input field border'
  kv info_pane_border "$ACCENT" 'info pane border'
  kv tasks_pane_border "$WARN" 'tasks pane border'
  kv subagents_border "$ACCENT_ALT" 'subagents pane border'
  kv workflow_pane_border "$INFO" 'workflow pane border'
  kv conversation_border "$INK_MUTED" 'conversation pane border + title'

  printf '\n# Markdown rendering in the conversation\n'
  local list="" i
  for i in 0 1 2 3 4 5; do list="$list\"$(md_heading "$i")\", "; done
  printf 'md_heading: [%s]\n' "${list%, }"
  kv md_link "$ACCENT"
  kv md_code_fg "$ACCENT_ALT"
  kv md_quote_fg "$INK_MUTED"
  kv md_hr "$INK_FAINT"

  printf '\n# Sub-agent roles — coloured by palette role; merged entry-by-entry by the loader\n'
  printf 'role_colors:\n'
  group 'ACCENT — reading and inspecting' "$ACCENT" "$ROLES_ACCENT"
  group 'ACCENT_ALT — orchestration and MCP' "$ACCENT_ALT" "$ROLES_ACCENT_ALT"
  group 'WARN — review' "$WARN" "$ROLES_WARN"
  group 'HIGHLIGHT — patching' "$HIGHLIGHT" "$ROLES_HIGHLIGHT"
  group 'AMBER — counting' "$AMBER" "$ROLES_AMBER"
  group 'DANGER — security audit' "$DANGER" "$ROLES_DANGER"
  group 'RUN — building and testing' "$RUN" "$ROLES_RUN"
  group 'INK — neutral' "$INK" "$ROLES_INK"

  printf '\n# Tools — every built-in tool, coloured by palette role\n'
  printf 'tool_colors:\n'
  group 'ACCENT — reading and inspecting' "$ACCENT" "$TOOLS_ACCENT"
  group 'WARN — writing and moving' "$WARN" "$TOOLS_WARN"
  group 'HIGHLIGHT — patching' "$HIGHLIGHT" "$TOOLS_HIGHLIGHT"
  group 'AMBER — search, git, timers' "$AMBER" "$TOOLS_AMBER"
  group 'DANGER — destructive' "$DANGER" "$TOOLS_DANGER"
  group 'RUN — shell and execution' "$RUN" "$TOOLS_RUN"
  group 'INFO — orchestration' "$INFO" "$TOOLS_INFO"
  group 'ACCENT_ALT — delegation and MCP' "$ACCENT_ALT" "$TOOLS_ACCENT_ALT"
  group 'REVIEW — the review panel' "$REVIEW" "$TOOLS_REVIEW"
  group 'MEMORY — memory tools' "$MEMORY" "$TOOLS_MEMORY"
}

# ───────────────────────────────── write ─────────────────────────────────────

contrast_report
yaml=$(render)

for pair in $TOOL_OVERRIDES; do
  n=${pair%%=*}
  # The map spells every entry as two spaces, the name, a colon and a space.
  case "$yaml" in *"  $n: "*) ;; *) die "TOOL_OVERRIDES: \"$n\" is not a tool or role this script knows" ;; esac
done

if [ -z "$OUT" ]; then
  OUT="$HOME/.yaah/themes/$THEME_NAME.yml"
fi
if [ "$OUT" = "-" ]; then
  printf '%s\n' "$yaml"
else
  mkdir -p "$(dirname "$OUT")"
  printf '%s\n' "$yaml" > "$OUT"
  printf 'wrote %s — activate with `theme: %s` in ~/.yaah/config.yaml\n' "$OUT" "$THEME_NAME" >&2
fi
