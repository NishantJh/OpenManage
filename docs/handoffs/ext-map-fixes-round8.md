# Tasks for an outside agent, round 8: Map fixes from Nishant's screenshot (2026-11-21)

Written 2026-11-21 against `main` (after #734-#736). Six tasks, **two PRs** (one PR per area, one commit per task, in order; each commit builds and passes tests alone). Rules, report format and "Differs from mockup" handling: [ext-ui-leftovers.md](ext-ui-leftovers.md) "Rules for this round" 1-8, plus [ext-ui-round5.md](ext-ui-round5.md) header (web first; no `permissions.go`, firmware, VLAN, backup/restore, `.github/`, `go.mod`, `package.json`, lockfiles, `LICENSE`, `AGENTS.md`). Draft PRs against `main`, `[ext]` title, branches by function. Claude fixes CI and conflicts.

**Skills to use** (read first, follow in order): `ui-build-standard` (his UI skill: step list, element checklist; paste the checklist in each PR), `dataviz` (M3 only: colour ramp, legend, validator for colour-blind safety), `break-ui` (stress pass on M1, M2, M5). `open-design-agent-kit` is not needed: the kit is `web/src/components/ui/`. Do not hand-roll controls: `scripts/ui-control-gate.sh` stays green.

Every UI task: 1440 and 390, light and dark (`localStorage om_theme`), Simple and Expert, normal and `?stress`, real side-by-side **mockup | build** in Library `designs/ui-v3/map-fixes/<task>/` with an empty "Differs from mockup" list. Where no mockup exists (M2, M3, M5, M6) the first commit of that task adds one (`docs/mockups/ui-v3/`, same method as `map-light-1440.png`) and the build is compared with it. Docs in place, same PR: [ui-redesign](../ui-redesign.md) UX10 rows, [ui.md](../ui.md) Map items 5-9, [device-data.md](../device-data.md) 9.1 (M5, M6 only; "no change" otherwise), `plan.md` one line in the UI redesign bullet. Words: "device", plain.

Before each task: `gh pr list --state all --limit 40`; stop if an open PR touches the same file. Verify the problem in `VITE_DEMO=1 npm run dev` first.

## PR A. Map UI fixes (web only)  Branch `ext/map-popover-walls-reach`

### M1. Tracking settings popover is clipped on the left
- Where: `web/src/components/ui/controls.tsx:291` (`Menu`), `web/src/components/ui/ui.css:336` (`.ui-menu-pop {right:0}`), `web/src/components/floorplan/TrackingSettings.tsx:22`, `.fp-track-pop` `web/src/styles.css:4272`.
- Cause: the panel is right-anchored (`right:0`) and 240 px+ wide, but the trigger wraps to the left edge of the toolbar row, so the panel grows left out of the card and is cut off.
- Fix: add `align?: "start" | "end"` to `Menu` (default `end`, no change for other menus) and pass `start` here; on open, measure and flip if the panel would leave its scroll container or the viewport (small pure helper, Vitest); `max-width: min(320px, calc(100vw - 24px))`; check no ancestor has `overflow:hidden` that still clips (`.fp-card`, `.fp-toolbar`).
- Done when: trigger at left, middle and right of the row at 1440 and 390: panel fully visible every time; Esc and outside click still close; keyboard focus order unchanged; other `Menu` users look identical; guard clean.

### M2. Walls for many rooms at once
- Where: `web/src/components/floorplan/WallsTab.tsx` (top of the tab), `Inspector.tsx:75`, helpers in `geometry.ts` (near `wallLines`, `:197`), save path `MapPage.tsx:811` (`patchRoom`).
- Fix: a card "All walls" at the top of the Walls tab: kit `Select` "Set to" (the six `wallChoices`) + kit `Select` "Which walls" (Outside walls, Inside walls between rooms, All walls; default Outside) + button "Apply to this floor". Click opens the kit confirm dialog (no `window.confirm`): "Changes 14 walls in 9 rooms on Ground." One save, one undo step. New pure helpers `outerSides(room, rooms)` / `innerSides(room, rooms)` in `geometry.ts` (side has a touching neighbour = inner) with Vitest incl. partial contact. Also a "New rooms start as" select (default Drywall): stored as `default_wall` in the floor_plan document (optional string, missing = drywall; validate in `cmd/openmanage/floor_plan.go:229` against `wallMaterials`; `device-data.md` 9.1 in place; Go test); the draw tool copies it into the new room's `walls`.
- Done when: demo with 9 rooms: Outside=Brick changes only outer sides; Inside=Open sets every shared edge; confirm text counts match; Undo restores in one step; viewer role (no edit) sees no card; Vitest for both helpers; guard clean.

### M3. Signal strength readable at a glance
- Where: `web/src/styles.css:1584-1588` (`--reach-*`), `web/src/components/coverage/ReachLayer.tsx` (layer `:18`, `ReachLegend` `:78`), `reach.ts` (`reachAt` `:55`, `heatStops` `:84`), legend CSS `styles.css:1853-1985`, room tints `styles.css:1011+` (`data-tint`).
- Cause: all three bands are one teal hue at alpha 0.12 / 0.06 / 0.03, so Strong, Good and Weak look the same; the legend swatches are almost invisible; the six pastel room tints (purple, orange, pink) fight the heat; dashed arcs add noise. The screenshot shows exactly this.
- Fix (use `dataviz`; validate the palette with its validator in light and dark and for colour-blind safety):
  1. **Three distinct banded zones**, not overlapping fades: sample a grid (about 0.25 m cell, drawn as one `<canvas>` or merged SVG paths, clipped to the plan) coloured by `reachAt` band using the existing `pointDBM`. Ordered ramp Strong = green, Good = amber, Weak = red-orange, fill alpha about 0.35 / 0.30 / 0.28 (tune), as new tokens `--reach-strong/usable/weak` (light and dark). Weak also gets a fine hatch so it is not colour alone.
  2. When "Wi-Fi reach" is on, room fills go neutral (no `data-tint`) so only reach colour speaks; names and sizes stay.
  3. A bold **band chip per room** at its centre ("Strong" / "Good" / "Weak", from the worst of centre and corners via `reachAt`), same colours; hide chips on rooms smaller than the label.
  4. Legend: bigger solid swatches, plain meaning: "Strong: great for video and games", "Good: fine for browsing and calls", "Weak: may drop or be slow". Keep dBm in the tooltip only. Legend stays one pill; on 390 it drops below the map.
  5. Arcs: keep the moving arcs (his choice) but thin and low contrast so they sit under the zones.
  6. Honest label stays: "Estimated from wall types, not measured."
- Done when: one look at the demo map says where it is green, amber, red without reading; palette passes the validator; 390 legible; reduced-motion unchanged; `reach.test.ts` extended (band at a point, chip rule); guard clean on `/map`.

## PR B. Walls, doors and L-shaped rooms (web + Go)  Branch `ext/map-shared-walls-doors-joined-rooms`

### M4. Shared (inner) walls ignore the wall you pick
- Where: `geometry.ts:157` (`sharedWall` uses `strongerWall(a, b)`), `geometry.ts:197`, `cmd/openmanage/reach.go:65` (`reachRoomWalls`) and `:115` (`wallCrossings` merges to the stronger loss), `WallsTab.tsx:49`, `Inspector.tsx:75`.
- Cause: each room stores its own four sides, and a shared edge takes the **stronger** of the two. Setting Bedroom 1's east side to Open does nothing while Bathroom 1's west side is still Drywall, and the UI gives no hint.
- Fix: a shared edge is **one wall**. Editing either side writes both rooms' sides (same value); the UI shows the neighbour ("East: shared with Bathroom 1"). Existing plans: when the two sides differ keep today's stronger result, show a small "Sides differ, fixed on next edit" hint, no migration. Keep Go `reachRoomWalls` and TS `sharedWall` in agreement (same rule, same test cases).
- Done when: set shared edge to Open in either room: map line, reach and the other room's select all show Open; Go and Vitest cases for equal, unequal, partial contact; guard clean.

### M5. Doors (and open doorways) in walls
- Where: new optional `doors` list in the floor_plan document (`floor_plan.go:31` area, validate `:229`; `types.ts:213`; `device-data.md` 9.1 in place), `reach.go:115` (a ray that crosses a wall inside a door span uses the door's loss, not the wall's), `geometry.ts:197`, `PlanCanvas.tsx` (draw as a gap or arc on the wall line), `EditorToolbar.tsx` (new tool "Door").
- Fix: door = `{id, room, side, at, width}` (`at` = distance along that side in m, `width` default 0.9 m, `kind`: `doorway` 0 dB, `door` about 3 dB wood, `glass` about 2 dB; optional `floor`). Tool: click a wall to place, drag to move, Delete to remove; Inspector shows kind and width. On a shared edge a door belongs to the edge (both rooms). Reach honours doors in both bands; `estimateReach` tests: ray through doorway, through door, beside the door.
- Done when: a doorway in a brick wall visibly lets Good/Strong zones leak through it (demo); Go tests pass; old plans with no `doors` read unchanged; keyboard: door selectable and deletable; guard clean.

### M6. L-shaped rooms
- Status today: **not supported.** A room is one axis-aligned rectangle (`floorRoom` `floor_plan.go:31`, `FloorRoom` `types.ts:213`, drawn as one `<rect>` in `PlanCanvas.tsx:~395`); overlap is rejected (`floor_plan.go:181`). Workaround is two touching rooms, but their shared edge counts as a wall and the two parts get separate names and tints.
- Fix (smallest design; full free polygons are a later item): **joined rooms.** Optional `group` string on `floorRoom` (same value = one room). Parts in one group: (a) shared edge between them is open: no line, no loss (`geometry.ts:157/197`, `reach.go:65`); (b) one outline drawn around the union, one name label on the largest part, one tint; (c) coverage and client-dot roomming treat the group as one room (`cmd/openmanage/coverage.go:86`); (d) area label is the sum. Edit map: select two touching rooms, "Join into one room" / "Split" in the Inspector (kit buttons); validate that grouped parts touch and are on one floor. Walls tab and M2 treat each outer side of a group normally.
- Done when: demo has an L-shaped living room (two joined parts) with one label, one outline, no inner wall, reach flowing through the join; split restores two rooms; Go validation test (non-touching group rejected); Vitest for union outline; old plans unchanged; guard clean.

## Report
Per task: commit hash, screenshots path, "Differs from mockup" (empty), guard output, tests added. Claude reviews in the evening against this file, CI and the real mockup | build compare, then merges.
