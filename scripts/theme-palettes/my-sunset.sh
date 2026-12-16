# dusk.sh — an example palette for scripts/new-theme.sh.
#
# Only the ten core roles are set; the text tiers blend INK into CANVAS and
# the status refinements fall back to their base roles, so this is the whole
# file. Generate with:
#   scripts/new-theme.sh scripts/theme-palettes/dusk.sh -o ~/.yaah/themes/dusk.yml
# then `theme: dusk` in ~/.yaah/config.yaml.

THEME_NAME="my-sunset"
THEME_DESCRIPTION="A test"

# Surfaces
CANVAS="#1E1E59"        # the chrome around the conversation — the palette navy, hue nudged 20° toward the pane's violet
PANE="#38273F"          # the conversation pane itself — the palette plum, 40% darker so the rose text clears 4.5:1

# Text
INK="#E27F8A"           # chrome text; PANE_INK derives from this — the palette rose, lightened to clear 4.5:1 on the navy
INK_MUTED="#D9A0AC"     # rose-grey — 5.8:1 on the canvas, 3.9:1 on the pane (quotes)
INK_FAINT="#B4A3AA"     # rose-grey — 5.3:1 / 3.6:1 (tool rows; the banner is dimmed again by ::d)

# Accents
ACCENT="#F29F05"        # headings, links, info pane, reading and inspecting tools
ACCENT_ALT="#FDD396"    # detail values, code, reasoning, MCP and subagent labels
HIGHLIGHT="#F28705"     # your voice: prompts, input border, fired watches, patch tools

# Status
ERROR="#F25430"         # error messages (DANGER derives from this)
WARN="#F2B730"          # to-do / caution: tasks pane border, writing tools (AMBER derives)
INFO="#6880AD"          # workflow pane border, orchestration tools, plan
RUN="#EBD4B2"           # shell and execution tools; SUCCESS and REVIEW derive from this
