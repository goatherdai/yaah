# yaah themes

Ready-to-use TUI colour themes for yaah. A theme file is YAML merged onto
yaah's builtin dark theme — see **Theme reference** in
[docs/configuration.md](../docs/configuration.md) for the full key surface
and format rules.

## Install

```sh
cp themes/tokyo-night.yml ~/.yaah/themes/
```

Then select it in `~/.yaah/config.yaml`:

```yaml
theme: tokyo-night
```

`default` (yaah's signature dark look), `dark`, and `light` are builtin names; any other name loads
`~/.yaah/themes/<name>.yml`. A theme that fails to load is a hard error at
TUI startup (`yaah tui` only — it never blocks other commands).

## Included themes

| File | Description |
|---|---|
| `tokyo-night.yml` | [Tokyo Night](https://github.com/folke/tokyonight.nvim) (night variant) — `#1a1b26` surfaces, blue `#7aa2f7` primary, magenta `#bb9af7` accents; full colour surface including all tool and role colours |
| `monokai.yml` | Classic Monokai (Sublime/TextMate) — `#272822` editor surface, pink `#f92672` user accent, rainbow markdown headings; full colour surface including all tool and role colours |
| `newblue.yml` | Muted blue palette — blue-black `#161D27` surface, desaturated red/orange/blue accents; scalar overrides on the dark base |
| `sunset.yml` | Warm red/orange/yellow palette on the dark base, with a few role/tool overrides |
| `default.yml` | yaah's default look — a full explicit copy of the builtin dark theme, also a starting template for authoring your own |
| `dracula.yml` | [Dracula](https://draculatheme.com) — `#282a36` surface, purple `#bd93f9` primary, pink `#ff79c6` user accent; full colour surface |
| `catppuccin-mocha.yml` | [Catppuccin](https://github.com/catppuccin/catppuccin) Mocha — pastel accents on deep blue-black `#1e1e2e`; full colour surface |
| `nord.yml` | [Nord](https://www.nordtheme.com) — arctic muted blues on `#2e3440`; full colour surface |
| `gruvbox-dark.yml` | [Gruvbox](https://github.com/morhetz/gruvbox) dark — retro earthy warmth on `#282828`; full colour surface |
| `catppuccin-latte.yml` | [Catppuccin](https://github.com/catppuccin/catppuccin) Latte — the light flavor: dark accents on `#eff1f5`, paired with dark `conversation_fg`/`surround_fg`; full colour surface |
| `synthwave.yml` | [Synthwave '84](https://github.com/robb0wen/synthwave-vscode) — pastel neon on deep purple `#262335`, hot pink `#ff7edb` and cyan `#36f9f6` accents; full colour surface including all tool and role colours |
| `catppuccin-frappe.yml` | [Catppuccin](https://github.com/catppuccin/catppuccin) Frappé — mid-dark pastel flavor on `#303446`; full colour surface |
| `catppuccin-macchiato.yml` | [Catppuccin](https://github.com/catppuccin/catppuccin) Macchiato — darker pastel flavor on `#24273a`; full colour surface |
| `gruvbox-light.yml` | [Gruvbox](https://github.com/morhetz/gruvbox) light — faded accents on cream `#fbf1c7` with dark `conversation_fg`/`surround_fg`; full colour surface |
| `onedark.yml` | [Atom One Dark](https://github.com/atom/one-dark-syntax) — `#282c34` editor surface, `#abb2bf` text, hue-based accents (HSL from upstream less source); full colour surface |
| `rose-pine.yml` | [Rosé Pine](https://github.com/rose-pine/rose-pine) main — moonlit `#191724`, love/iris/foam accents; full colour surface |
| `rose-pine-moon.yml` | [Rosé Pine](https://github.com/rose-pine/rose-pine) moon — darker `#232136` variant; full colour surface |
| `rose-pine-dawn.yml` | [Rosé Pine](https://github.com/rose-pine/rose-pine) dawn — light variant on `#faf4ed`; full colour surface |
| `palenight.yml` | [Palenight](https://github.com/whizkydee/vscode-palenight-theme) — purple-tinted `#292d3e` surface, `#c792ea` keyword purple; full colour surface |
| `ayu-dark.yml` | [Ayu](https://github.com/dempfi/ayu) dark (uniform port via [iTerm2-Color-Schemes](https://github.com/mbadolato/iTerm2-Color-Schemes)) — `#0b0e14` surface, warm `#ffb454` accents; full colour surface |
| `ayu-mirage.yml` | Ayu Mirage (uniform port via iTerm2-Color-Schemes) — `#1f2430` surface variant; full colour surface |
| `kanagawa.yml` | [Kanagawa](https://github.com/rebelot/kanagawa.nvim) wave — sumi ink `#1f1f28`, fuji white `#dcd7ba`, autumn/spring accents (named palette from upstream `colors.lua`); full colour surface |
| `everforest.yml` | [Everforest](https://github.com/sainnhe/everforest) dark medium — green-grey `#2d353b` with `#a7c080` greens; full colour surface |
| `solarized-dark.yml` | [Solarized](https://ethanschoonover.com/solarized/) dark — canonical Schoonover base03 `#002b36`; full colour surface |
| `solarized-light.yml` | Solarized light — canonical base3 `#fdf6e3`; `connected` keeps the authentic `#859900` green (2.97:1 on base, upstream fidelity over the 3:1 UI floor) |

## Writing a theme

Every colour must be a quoted `#RRGGBB` — an unquoted `#` starts a YAML
comment, and the loader rejects the resulting empty value rather than
silently keeping the default. One YAML document per file; unknown keys are
rejected. `surround_bg` also accepts `""` as a sentinel for the terminal's
own background; `conversation_bg: ""` is accepted but the pane guards it and paints true black.

Ten desktop-only keys — `surround_pane`, `pane_header`, `surround_panel`,
`conversation_surface`, `conversation_inset`, `selection`, and
`status_success` / `status_danger` / `status_info` / `status_warning` — colour
the desktop app's chrome and status indicators. They are optional and ignored
by the TUI; when absent the desktop derives them from `surround_bg`,
`conversation_bg` and `heading`. See the **Theme reference** in
`docs/configuration.md` for the full list.

### From a palette

`scripts/new-theme.sh` generates a theme from a handful of palette roles —
surfaces, text tiers, accents, status colours — so you never have to name the
sixty-odd keys. Edit the PALETTE block at the top of the script (yaah's
signature look, spelled as roles) or keep palettes in their own files;
`scripts/theme-palettes/dusk.sh` sets only the ten core roles and lets the
muted text tiers and status refinements derive from them:

```sh
scripts/new-theme.sh                                          # PALETTE block → ~/.yaah/themes/<name>.yml
scripts/new-theme.sh scripts/theme-palettes/dusk.sh            # → ~/.yaah/themes/dusk.yml
scripts/new-theme.sh scripts/theme-palettes/dusk.sh -o themes/dusk.yml
```

The RECIPE further down maps roles onto every key, including every tool and
role colour, and the script warns about text pairs under 3:1 contrast. Not
sure where to start? `--seed "#de747f"` derives a whole palette from one
colour in OKLCH, every lightness solved for contrast. The
role reference, the derivation rules and the checks the script runs are in
[scripts/theme-palettes/README.md](../scripts/theme-palettes/README.md). The
`internal/tui/colors` tests generate both palettes and load them through the
real loader, so the recipe cannot drift from the key surface.
