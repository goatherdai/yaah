# Theme palettes

A palette is a small shell file that names the colours of a yaah theme in the
roles a designer thinks in — surfaces, text tiers, accents, status — instead
of the theme's sixty-odd keys. [`../new-theme.sh`](../new-theme.sh) turns one
into a theme file, filling in every key including all tool and role colours.

This directory holds example palettes. Keep your own anywhere you like
(`~/.yaah/palettes/` is a good home); a palette file is not tied to the repo.

## Quick start

```sh
cp scripts/theme-palettes/dusk.sh ~/.yaah/palettes/mine.sh   # start from the example
$EDITOR ~/.yaah/palettes/mine.sh                             # name your colours
scripts/new-theme.sh ~/.yaah/palettes/mine.sh                # → ~/.yaah/themes/mine.yml
```

Then select it in `~/.yaah/config.yaml`:

```yaml
theme: mine
```

and start `yaah tui`. Re-run the script after every edit; it overwrites the
theme file, whose header says it is generated — edit the palette, not the YAML.

Other invocations:

```sh
scripts/new-theme.sh                                   # the PALETTE block inside the script (yaah's signature look)
scripts/new-theme.sh palette.sh -o -                   # print the YAML instead of writing it
scripts/new-theme.sh palette.sh -o themes/mine.yml     # write into the repo, to bundle the theme
```

## Seed mode — start from one colour

Not sure where to start? Give the script a colour and let it derive a palette,
then edit the result like any other:

```sh
scripts/new-theme.sh --seed "#de747f"                                  # prints a palette
scripts/new-theme.sh --seed "#de747f" -o ~/.yaah/palettes/rose.sh       # …or saves it
scripts/new-theme.sh --seed "#de747f" --seed "#f29f05" --apply         # text + accent seeds → theme too
scripts/new-theme.sh --seed "#de747f" --light --apply                    # light surfaces
```

The derivation works in OKLCH — perceptual lightness, chroma separate from
hue — so "a step lighter" means the same at every hue:

- **Accents** are analogous steps from the seed (the accent at `h+45°`, its
  lighter partner at `h+65°`), or the second seed when you give one; the
  highlight is the seed itself.
- **Surfaces** come from the far side of the wheel (`h+250°`) at low chroma,
  the pane a step darker and `+15°` further round — a cool chrome around a
  tinted pane, as in a sunset.
- **Text** is the seed hue at low chroma: a near-white `INK`, then two tiers
  by lower chroma and lightness.
- **Status** hues are conventional (red `25°`, amber `85°`, green `150°`, the
  surface hue for info); only their lightness is derived.
- Every lightness is then **solved** against the surface the role sits on until
  it clears the WCAG floor (4.5:1 for text, 3:1 for accents and tiers),
  lightening on dark surfaces and darkening on light ones.

The recipe's constants — surface lightness and chroma, the hue offsets, each
role's starting lightness — are the literals at the top of `derive` in
[`../new-theme.sh`](../new-theme.sh); change them there to change the house
recipe. Out-of-gamut colours are clipped to sRGB, and the generator proposes
rather than decides: the moves it cannot make are exactly the ones worth making
yourself — how colourful the chrome should be, whether `RUN` is a semantic
green or your cream.

## The palette file

A palette sets shell variables. `dusk.sh` sets only the ten core roles; the
rest derives. Every colour is a quoted `#RRGGBB`.

### Core roles — required

| Role | Drives |
|---|---|
| `THEME_NAME` | the file name (`~/.yaah/themes/<name>.yml`) and the `theme:` value. Lowercase letters, digits and dashes; `default`, `dark` and `light` are builtin names and are refused. Defaults to the palette file's base name. |
| `THEME_DESCRIPTION` | optional, one line for the file header |
| `CANVAS` | the chrome around the conversation (`surround_bg`). `""` keeps the terminal's own background. |
| `PANE` | the conversation pane itself (`conversation_bg`). `""` is accepted but the pane paints true black. |
| `INK` | chrome text: input, todo content, pickers, modal labels (`surround_fg`) |
| `ACCENT` | headings, markdown headings and links, the info pane border, reading and inspecting tools, the analyst role |
| `ACCENT_ALT` | info-pane detail values, code, reasoning headers, the subagents border, delegation and MCP tools, the grump role |
| `HIGHLIGHT` | your voice: prompts, the input border, fired-watch rows, patching tools, the tester and goat roles |
| `ERROR` | error messages |
| `WARN` | the tasks pane border, writing and moving tools, the reviewer role |
| `INFO` | the workflow pane border, orchestration tools and plan |
| `RUN` | shell and execution tools, developer roles |

### Refinements — empty means derive

Leave these out and they derive from the core roles; set them when the look
needs more than the core.

| Role | Default | Drives |
|---|---|---|
| `PANE_INK` | `INK` | plain conversation text (`conversation_fg`) — set it for a light pane with dark text |
| `INK_MUTED` | `INK` blended 70 % toward `CANVAS`, in OKLCH | secondary text, the conversation border, quotes |
| `INK_FAINT` | `INK` blended 50 % toward `CANVAS`, in OKLCH | faded chrome: separators, placeholders, system messages, tool detail rows, rules |
| `DANGER` | `ERROR` | destructive tools (delete, rmdir, skill), the security-auditor role |
| `SUCCESS` | `RUN` | the connected indicator |
| `AMBER` | `WARN` | search, git and timer tools, the counter role |
| `REVIEW` | `RUN` | the review-panel tool |
| `MEMORY` | `HIGHLIGHT` | the memory tools |

With a transparent `CANVAS` (`""`) there is nothing to blend toward, so the
two muted tiers collapse onto `INK` — set them by hand if you want a hierarchy.

### Optional knobs

```sh
# Six markdown heading colours, outermost first. Default: all ACCENT.
MD_HEADINGS=("#7aa2f7" "#bb9af7" "#f7768e" "#e0af68" "#9ece6a" "#7dcfff")

# Pin individual tools or roles as name=#hex pairs. The name must be one the
# script knows; a typo is refused.
TOOL_OVERRIDES="bash=#ff0000 goat-joke-teller=#ff4488"
```

## What the script checks

It validates the palette before writing anything and stops on: a colour that
is not `#RRGGBB`, a missing core role, an invalid `THEME_NAME`, a
`MD_HEADINGS` that is set but not six long, or an override naming an unknown
tool or role.

It then warns — without stopping — about text pairs under WCAG contrast
floors: 4.5:1 for `INK` on `CANVAS` and `PANE_INK` on `PANE`, 3:1 for the
muted tiers and every accent and status colour on the surface it sits on.
A dark surface with dark "accents" is the usual cause; lighten the role or
accept the warning if the element is decorative.

## Tips

- **A palette rarely has a semantic red.** Colours shared from a colour wheel
  are picked for harmony, not for meaning. If none of yours reads as an error
  on your dark surface, step outside the palette for `ERROR` alone — one
  muted rose-red costs less than unreadable errors.
- **Four lights, seven roles.** Palettes often carry a handful of light tones
  for dark surfaces. The accents and the status roles then share colours
  (`WARN` with `HIGHLIGHT`, `INFO` with `ACCENT`, `RUN` with `ACCENT_ALT`);
  that is fine, and the refinements collapse onto them automatically.
- **Light themes.** Set a light `PANE` and `CANVAS`, a dark `INK` and
  `PANE_INK`, and dark accents; the muted tiers blend toward the light surface
  on their own.
- **`INK_FAINT` does more than separators.** It also paints the tool blocks'
  summary and result rows, which sit on `PANE`, and the banner tagline, which
  `banner.go` paints with the terminal's dim attribute *on top* of the colour.
  A faint tier that passes 3:1 on `CANVAS` can still be unreadable in either
  place; the script checks it on `PANE` too, and a pane lighter than the
  canvas usually needs the tier set by hand rather than derived.
- **Check the result in your terminal**, not only on paper: terminals differ
  in how they draw truecolour and how they render block glyphs.

## Where the keys go

The mapping from roles to theme keys lives in the RECIPE section of
[`../new-theme.sh`](../new-theme.sh), grouped by role; the theme keys
themselves are documented in [Theme reference](../../docs/configuration.md#theme-reference)
and [themes/README.md](../../themes/README.md). The tests in
`internal/tui/colors/newtheme_script_test.go` generate the script's own
palette and `dusk.sh` through the real loader, so the recipe cannot drift
from the key surface.
