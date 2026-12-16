# dusk.sh — an example palette for scripts/new-theme.sh.
#
# Only the ten core roles are set; the text tiers blend INK into CANVAS and
# the status refinements fall back to their base roles, so this is the whole
# file. Generate with:
#   scripts/new-theme.sh scripts/theme-palettes/dusk.sh -o ~/.yaah/themes/dusk.yml
# then `theme: dusk` in ~/.yaah/config.yaml.

THEME_NAME="dusk"
THEME_DESCRIPTION="Tokyo-night indigo surfaces with blue and lilac accents"

# Surfaces
CANVAS="#1f2335"        # the chrome around the conversation
PANE="#1a1b26"          # the conversation pane itself

# Text
INK="#c0caf5"           # chrome text; PANE_INK, INK_MUTED and INK_FAINT derive from this

# Accents
ACCENT="#7aa2f7"        # headings, links, info pane, reading and inspecting tools
ACCENT_ALT="#bb9af7"    # detail values, code, reasoning, MCP and subagent labels
HIGHLIGHT="#f7768e"     # your voice: prompts, input border, fired watches, patch tools

# Status
ERROR="#e06c75"         # error messages (DANGER derives from this)
WARN="#e0af68"          # to-do / caution: tasks pane border, writing tools (AMBER derives)
INFO="#7dcfff"          # workflow pane border, orchestration tools, plan
RUN="#9ece6a"           # shell and execution tools; SUCCESS and REVIEW derive from this
