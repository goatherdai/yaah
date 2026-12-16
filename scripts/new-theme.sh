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

usage() {
  cat <<'EOF'
new-theme.sh — generate a yaah theme file from a palette

  scripts/new-theme.sh                   PALETTE block → ~/.yaah/themes/$THEME_NAME.yml
  scripts/new-theme.sh palette.sh        a palette file instead of the block
  scripts/new-theme.sh -o out.yml        write elsewhere; "-o -" prints to stdout

Options:
  -o, --out FILE   destination ("-" for stdout); default ~/.yaah/themes/<name>.yml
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
while [ $# -gt 0 ]; do
  case "$1" in
    -o|--out) [ $# -ge 2 ] || die "-o needs a path"; OUT=$2; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    -*) die "unknown option: $1 (try --help)" ;;
    *) [ -z "$PALETTE_FILE" ] || die "one palette file at a time; already have $PALETTE_FILE"
       PALETTE_FILE=$1; shift ;;
  esac
done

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

is_hex() {
  case "$1" in
    \#[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]) return 0 ;;
    *) return 1 ;;
  esac
}

need_hex() {  # NAME VALUE
  is_hex "$2" || die "$1=$2 is not a #RRGGBB colour"
}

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

hex_rgb() {  # #rrggbb → R G B
  local h=${1#\#}
  R=$((16#${h:0:2})); G=$((16#${h:2:2})); B=$((16#${h:4:2}))
}

mix() {  # mix A B PERCENT_OF_A → #rrggbb
  local pa=$3 pb=$((100 - $3)) r1 g1 b1
  hex_rgb "$1"; r1=$R; g1=$G; b1=$B
  hex_rgb "$2"
  printf '#%02x%02x%02x' $(((r1 * pa + R * pb) / 100)) $(((g1 * pa + G * pb) / 100)) $(((b1 * pa + B * pb) / 100))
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

for v in PANE_INK INK_MUTED INK_FAINT DANGER SUCCESS AMBER REVIEW MEMORY; do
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
# Relative luminance (WCAG) via awk: macOS awk has no strtonum, so the hex
# digits are looked up by hand. exp(log(x) * 2.4) is x ** 2.4 portably.
luminance() {
  printf '%s' "${1#\#}" | tr 'A-F' 'a-f' | awk '{
    d = "0123456789abcdef"
    for (i = 0; i < 3; i++) {
      v = (index(d, substr($1, i * 2 + 1, 1)) - 1) * 16 + index(d, substr($1, i * 2 + 2, 1)) - 1
      v /= 255
      c[i] = (v <= 0.03928) ? v / 12.92 : exp(log((v + 0.055) / 1.055) * 2.4)
    }
    printf "%.4f", 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2] }'
}

contrast() {  # FG BG → ratio, highest first
  local a b
  a=$(luminance "$1"); b=$(luminance "$2")
  awk -v a="$a" -v b="$b" 'BEGIN { if (a < b) { t = a; a = b; b = t } printf "%.2f", (a + 0.05) / (b + 0.05) }'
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
