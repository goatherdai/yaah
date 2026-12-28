---
name: cad-studio
description: Canvas-first 3D design studio as an ACP client of yaah, with a CAD tool pack and a viewer bridge
status: draft
---

## Objective

A 3D design harness where the model is the main surface and the conversation
rides alongside it: the human looks at the part, points at it, asks for a
change; the agent edits the parametric script, builds, checks manufacturability,
shows the result, and the window moves with it.

The chosen shape is **option 3 — fork the surface, not the engine**:

- **yaah stays unmodified** as the agent host. Everything domain-agnostic
  (sessions, streaming, ACP server, sub-agent dispatch, proposals, review
  panel, memory, plan mode) is reused as-is.
- **cad-studio** is a new, separate ACP client — its own Go/Wails app with a
  React + three.js frontend — forked from `desktop/`'s shell and
  `desktop/services/acpclient.go`, not from yaah's agent core.
- **cad-bridge** is one process with two faces: an MCP stdio server that yaah
  spawns (tools, host-side) and a websocket listener the studio connects to
  (the viewport). It owns the project files and the build venv.
- **cad-pack** is the configuration: roles, workflow docs, skills, theme.

### What this is NOT

- Not a yaah fork. No changes to the agent loop, the session model, or the
  ACP server. If the pack needs something from yaah, it is proposed upstream
  as a general feature (e.g. artifact revisions), not patched into a fork.
- Not an in-browser CAD editor. **The parametric script is the source of
  truth.** Direct manipulation creates parameter changes or script edits,
  never hand-authored geometry.
- Not a slicer or a printer controller. PrusaSlicer CLI is called, its output
  is inspected; the print handoff stays what it is today (gcode → SD card).

### Why the kernel doesn't need to change

A design is still files: the build script, the params, the exported STEP/STL
and the g-code. Session/message/file semantics cover that. Revisions live as
directories in the project, ordered by an index file — a tool concern, not a
kernel one. The upgrade path is explicit: if geometry revisions, part version
graphs, or "diff these two solids" ever need to be first-class *kernel*
concepts rather than tool outputs, that is an upstream yaah change (artifact
revisions — useful for code too), and this plan is written so that it can be
added later without redesigning the studio.

---

## Architecture

Three components, two seams.

```
┌────────────────────────────────┐         ┌─────────────────────────────────┐
│  cad-studio  (new app)         │         │  yaah  (unmodified engine)      │
│  Go/Wails shell + React + r3f  │◀── ACP ─▶│  sessions · prompts · updates   │
│  viewport · transcript · revs  │         │  sub-agents · proposals · mem   │
└───────────────┬────────────────┘         └────────────────┬────────────────┘
                │ ws  (bridge, studio-owned port)            │ stdio MCP
                ▼                                            ▼
        ┌──────────────────────────────────────────────────────────┐
        │  cad-bridge  — one process, two faces                    │
        │    cad.*     project · build · check · export · slice    │
        │    viewer.*  show · highlight · camera · section · snap  │
        └───────────────────────────┬──────────────────────────────┘
                                    ▼
        <project>/revisions/<rev>/{rev.json, model.glb, model.step,
                                   features.json, checks.json, thumb.png}
```

**Seam 1 — ACP (agent ↔ studio).** Already specified and implemented in yaah.
The studio is just another ACP client: `session/new`, `session/prompt`,
`session/update` (streamed text, tool calls, plans), `session/request_permission`.
Prompts carry ACP content blocks, so a studio context block and a rendered
snapshot image ride in the same message as the human's sentence
(yaah already surfaces multimodal + resource content).

**Seam 2 — the bridge (tools ↔ viewport).** JSON over websocket. Commands
one way (agent → scene), events the other (human → context). The agent's tool
calls are ordinary MCP tools; the scene is a normal three.js app; neither
knows about the other beyond the message vocabulary below.

**Honesty rule.** If no studio is attached, `viewer.*` returns an explicit
"no studio attached — the human sees nothing" tool result. It never pretends
the view changed.

---

## Repository layout

```
cad-studio/                 new app, lives beside desktop/ in the yaah repo
  main.go  app.go           Wails shell (copied from desktop/, trimmed)
  services/acpclient.go     ACP client (copied from desktop/services/)
  frontend/                 React + TS
    src/viewport/           r3f scene, picking, ghosting, section, measure
    src/transcript/         streaming text + collapsed tool calls
    src/revisions/          picker, timeline, thumbnails, diff card
    src/context/            context chip → ACP content blocks
cad-bridge/                 Go binary, one process
  cmd/cadbridge/            `cadbridge mcp --project DIR` | `cadbridge serve --project DIR`
  internal/project/         project.json, revisions, index
  internal/build/           venv runner: design.py → GLB/STEP + features.json
  internal/checks/          watertight · volume · walls · overhang · bed fit
  internal/viewer/          ws hub, snapshot, view-state
  internal/mcp/             cad.* and viewer.* tool definitions
cad-pack/                   configuration shipped as an installable preset
  roles/cad-engineer.md
  workflows/design-iteration.yaml
  themes/cad-studio.yml
  skills/cad-*/SKILL.md
```

---

## The studio window

```
┌──────────────────────────────────────────────────────────────────────────┐
│  project: esp32-case     rev 4f2a  ▾  ● rev 3c19 ══ rev 4f2a   [diff]    │
├───────────────────────────────────┬──────────────────────────────────────┤
│                                   │                                      │
│         ███████████████           │  transcript (streamed)               │
│      ███               ███        │   you: thicken the lid 1 mm          │
│     ██   ███████████   ██         │   ● edit design.py                   │
│     ██  ██  USB ██ ██  ██         │   ● cad.build → rev 4f2a             │
│     ██  ███████████ ██ ██         │   ● cad.check → 6/6 pass             │
│     ██                ██          │   agent: lid is now 3.0 mm…          │
│      ███            ███           │                                      │
│         ██████████████            │  ┌────────────────────────────────┐  │
│                                   │  │ [rev 4f2a] [usb_cutout] [34.2mm]│ │
├───────────────────────────────────┤  │ thicken the lid 1 mm…        ▍ │  │
│ params  lid_wall  2.0 → 3.0  [▮]  │  └────────────────────────────────┘  │
│ [solid][ghost][section]  measure  │                                      │
└───────────────────────────────────┴──────────────────────────────────────┘
```

- **Viewport is primary: ~2/3 of the window.** Orbit/zoom, grid, axis gizmo,
  edges, named-part selection, highlight, section plane, measure, annotations
  pinned in 3D.
- **Context chip** above the input: the current revision, the selection
  (labels), the last measurement, the current section — attached automatically
  to every prompt, alongside a snapshot image when the human presses "ask
  about this view".
- **Params panel**: `params.json` values become controls; "apply" means
  `cad.build` with new params → a new revision (never a silent edit).
- **Revision strip**: timeline with thumbnails; pick any rev to view;
  `diff` toggles ghost overlay of the previous rev plus added/removed volumes.
- **Transcript** is the existing desktop component pattern: streamed text,
  collapsed tool calls with durations, plan/todo lists, permission prompts.

---

## Data model (files in the project folder)

```
<project>/
  project.json            name · units · slicer profile · venv path · bridge port
  model/design.py         entry: build(params) -> shape; every feature .label()'d
  model/params.json       the authorable parameters (defaults + ranges)
  revisions/index.json    timeline: [{rev, parent, created, note, params, ok}]
  revisions/<rev>/
    rev.json              rev · parent · source sha · params · note · created
    model.glb             preview: node names == feature labels
    model.step            interchange (CAD-exact; for print export)
    features.json         {label: {kind, source_line, params}}  — geometry source map
    checks.json           the manufacturability report
    thumb.png             timeline thumbnail
```

- **rev id**: 8-char hash of (source bytes + canonical params). Identical
  source and params produce no new revision.
- **features.json + GLB node names** is the geometry source map: it is what
  makes selection meaningful (the human clicks `usb_cutout`, the agent gets a
  name, not a triangle index) and what makes highlighting and diffing possible
  without a mesh-comparison problem.
- **checks.json** is the gate. Port today's `check.py` and extend:
  watertight · normal orientation · volume · bbox · min wall thickness
  (sampled) · overhang by face normal · bed fit · declared-parts clearance
  (boolean intersection volume == 0 for the ESP32 board and the PCM5102).
- **parts table** in `project.json`: declared component footprints and
  clearances. This is what lets the agent prove a fit instead of asserting it.

---

## Bridge protocol

Command (agent → studio), `ws`: `{"id": 1, "op": "highlight", "args": {"labels": ["usb_cutout"], "focus": true}}`
→ `{"id": 1, "ok": true, "result": {...}}` or `{"id": 1, "ok": false, "error": "..."}`

Events (studio → agent, folded into the next prompt's context block):
`selection` (labels, point) · `measure` (a, b, mm) · `annotation` (label, text,
point) · `view` (rev, camera, section).

### cad.* tools (project files, host side)

| Tool | Does | Returns |
|---|---|---|
| `cad.open(path)` | open/create a project | project info, latest rev |
| `cad.build({source?, params?, note?})` | run `design.py` in the project venv; new rev on change | `{rev, ok, errors[], checks, artifacts}` |
| `cad.check(rev)` | re-run the manufacturability gate | `checks.json` |
| `cad.list()` | the revision timeline | `[{rev, parent, note, ok, created}]` |
| `cad.measure(rev, a, b)` | exact point-to-point distance via trimesh raycast | mm |
| `cad.diff(a, b)` | geometric difference between two revisions | `{added_mm3, removed_mm3, bbox_delta, overlay_glb}` |
| `cad.export(rev, fmt)` | step / stl / 3mf / glb | path |
| `cad.slice(rev, profile?)` | PrusaSlicer CLI with the project profile | `{gcode, grams, minutes, layers}` |

### viewer.* tools (forwarded to the studio)

| Tool | Does |
|---|---|
| `viewer.show(rev, {mode})` | display a revision: `solid` · `ghost` · `diff` |
| `viewer.highlight(labels, {color, focus})` | highlight features, optionally focus the camera |
| `viewer.camera({target, distance, az, el})` | place the camera |
| `viewer.section({axis, offset})` | cut plane through the model |
| `viewer.snapshot({size, labels})` | render PNG → returned as an image content block **so the agent can see its own work** |
| `viewer.view_state()` | what the human is currently looking at (rev, camera, selection, annotations) |

`viewer.snapshot` is the load-bearing tool: it closes the loop. Today the loop
was script → `check.py` numbers → PNG on disk → the human looks. With it, the
agent looks too.

---

## A design turn, end to end

1. Human selects the lid face, types "make the wall 3 mm" — the studio
   attaches `<studio-context rev="4f2a" selected="lid_wall" />` + a snapshot.
2. Studio sends the ACP prompt; yaah routes it to the `cad-engineer` role with
   the `cad` MCP server mounted.
3. Agent reads the model source, edits `design.py` (or sets
   `params.lid_wall`), calls `cad.build` → new revision; `cad.check` → gate;
   `viewer.show` + `viewer.snapshot` → looks at it; iterates if a check fails.
4. Studio receives the tool-call updates over ACP and shows progress; when the
   build lands, the viewport switches and a "new revision ready" card reports
   the diff (added/removed volume).
5. Human accepts (marks canonical) or replies — the context chip now carries
   the new rev and whatever they select on it.

---

## Phases and gates

### Phase 0 — spike: studio shell, viewport, ACP loop (~1 day)

- New Go/Wails app `cad-studio/` from `desktop/`'s shell, trimming to the
  transcript + input + one viewport pane.
- r3f viewport: load a `model.glb`, orbit/zoom, grid, edges, parts list.
- ACP connect: spawn `yaah acp`, `session/new`, prompt, stream the reply with
  collapsed tool calls.
- **Gate**: type a prompt in the studio, the agent answers, its tool calls
  appear, and the case's `model.glb` is on screen.

### Phase 1 — the view bridge: source map, picking, snapshot (~2–3 days)

- Export path: the build script writes GLB with node names = labels plus
  `features.json`; add it to the ESP32 case as the reference project.
- three-mesh-bvh picking → label → selection chip in the input.
- `cad-bridge` with the `viewer.*` face only: stdio MCP + ws.
- **Gate**: in the studio, select a face, ask "what's the wall thickness
  here?" — the agent calls `viewer.snapshot` / `cad.measure`, *sees* the
  image, and answers with a number that matches the check report.

### Phase 2 — the build loop: cad.* tools and revisions (~3–5 days)

- `cad-bridge` gains project/build/check: subprocess in the project venv,
  cwd = project, timeout, stdout/stderr → structured diagnostics; success
  writes the revision directory + index entry + thumbnail.
- Port `check.py` into `internal/checks`; add walls/overhang/bed-fit/parts.
- Studio: revision picker, auto-reload on new revision, diff card.
- **Gate**: from the studio, "make the lid 1 mm thicker" → the agent edits,
  builds, passes the gate, the window shows the new revision, and
  `cad.slice` still produces a gcode whose start block is the known-good one
  (heat → home → mesh → purge line).

### Phase 3 — the design UX (~1 week)

- Params panel (ranges, units, "apply"), measurement tool, 3D annotations,
  diff/ghost overlay with added/removed colouring, timeline thumbnails,
  accept/canonical marking.

### Phase 4 — the print gate and second opinions (optional)

- PrusaSlicer CLI per project profile; layer preview (gcode-preview); the
  printability checklist; the SD-card export helper.
- Route a candidate revision through yaah's `review_panel` for an independent
  printability review.

### Phase 5 — the pack

- `roles/cad-engineer.md`: measure before asserting; always `cad.build` +
  `cad.check` before claiming; label every feature; look at a snapshot before
  reporting done; never edit params silently.
- `workflows/design-iteration.yaml`: build → check → show → critique.
- `skills/cad-*`: build123d idioms, printability rules, the checks contract.
- Theme, docs, and the ESP32 case committed as the reference project.

---

## Risks and decisions to record

1. **The riskiest assumption is Phase 1's gate** — that the agent seeing a
   snapshot of its own geometry measurably improves the loop. Spike that
   before building the rest.
2. **Shell reuse**: copy `desktop/services/acpclient.go` and the transcript
   components first; extract a shared module only if they genuinely converge.
3. **Preview format**: GLB is enough for the viewer (exported by the build).
   STEP import (cascadio / occt-import-js) is deferred until a model arrives
   as STEP from elsewhere (e.g. FreeCAD).
4. **Bridge lifetime**: the studio owns the ws port (recorded in
   project.json, one studio per project lockfile); yaah's MCP entry
   (`cadbridge mcp --project DIR`) connects to the same socket. Files on disk
   are the source of truth, so a detached bridge is degraded, not broken.
5. **Build execution is host code**: run in the project venv with cwd confined
   to the project and a timeout; path arguments validated inside the project.
6. **Snapshot size**: 1024 px PNG, downscaled; it rides the ACP content block
   as an image.
7. **Naming**: `cad-studio` / `cad-bridge` / `cad-pack` are working names.

## Non-goals

Kernel fork · in-browser geometry editing · multi-user/cloud · being a slicer
or printer controller · replacing the script with a visual feature tree.
