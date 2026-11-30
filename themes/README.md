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

`dark` and `light` are builtin names; any other name loads
`~/.yaah/themes/<name>.yml`. A theme that fails to load is a hard error at
TUI startup (`yaah tui` only — it never blocks other commands).

## Included themes

| File | Description |
|---|---|
| `tokyo-night.yml` | [Tokyo Night](https://github.com/folke/tokyonight.nvim) (night variant) — `#1a1b26` surfaces, blue `#7aa2f7` primary, magenta `#bb9af7` accents; full colour surface including all tool and role colours |
| `monokai.yml` | Classic Monokai (Sublime/TextMate) — `#272822` editor surface, pink `#f92672` user accent, rainbow markdown headings; full colour surface including all tool and role colours |

## Writing a theme

Every colour must be a quoted `#RRGGBB` — an unquoted `#` starts a YAML
comment, and the loader rejects the resulting empty value rather than
silently keeping the default. One YAML document per file; unknown keys are
rejected. The two background keys (`conversation_bg`, `surround_bg`) also
accept `""` as a sentinel for the terminal's own background.
