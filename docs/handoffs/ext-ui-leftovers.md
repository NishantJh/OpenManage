# Tasks for an outside agent, round 4: UI leftovers

Written 2026-11-21 against `main`. Nine tasks in **three PRs** (Nishant's rule 2026-11-19: one PR per area, one commit per task): PR A = K1-K4 Map leftovers (branch `ext/map-reach-leftovers`), PR B = W1-W3 welcome flow and empty-state pictures (branch `ext/welcome-empty-states`), PR C = L1-L2 later-list cleanup (branch `ext/ui-later-list`). Inside a PR, one commit per task, in order. Each commit builds and passes tests alone. Per-task docs sync, side-by-side images and "Differs from mockup" list go in the PR body, one heading per task. Open PR B and PR C only after PR A is merged if they touch the same file. Format and rules follow [development.md](../development.md#outside-agents-handoff-briefs) and [ext-audit-leftovers-map-coverage.md](ext-audit-leftovers-map-coverage.md) ("Rule changes for this round", rules 1-8 there apply here too). Rules below only add or change.

Sources: [ui.md](../ui.md) section 11 items 1-4 and 9; [ui-redesign](../ui-redesign.md) UX10d and UX13; mockups `docs/mockups/ui-v3/` (`map-light-1440.png`, `home-*`, `html/`).

## Before each task

Run `gh pr list --state all --limit 40`. Stop if an open PR touches the same file. At writing, no open ext PR exists. Do not redo anything marked built.

## Rules for this round

1. Branch `ext/<function>`, draft PR, title `[ext] ...`, never mark ready, never merge.
2. Web only, except K1 (Go files named there). Still never: `permissions.go`, firmware, VLAN, backup/restore, `.github/`, `go.mod`, `package.json`, lockfiles, `LICENSE`, `AGENTS.md`. **No SQL migration**: the floor plan is one JSONB document; new fields live inside it, old rows read as before.
3. Every UI task: side-by-side mockup | build at 1440 and 390, light and dark, Simple and Expert, normal and `?stress` (5 APs, long names); `/?empty` for empty states. Where no mockup exists, show before | after and say so. List every difference under "Differs from mockup"; **empty list = Claude merges, else Claude asks Nishant**. Mockup diffs are to be fixed, not accepted.
4. Layout guard: `node scripts/ui-layout-guard.mjs --serve web/dist <outdir>` shows "no new findings"; remove cured lines from `scripts/ui-layout-baseline.txt`. New routes need an entry in `scripts/ui-mockup-map.json`.
5. Docs in place, same PR, never appended at file end: [ui-redesign](../ui-redesign.md) slice rows, [ui.md](../ui.md) page paragraphs and section 11 item status, [device-data.md](../device-data.md) (only K1 changes stored data; others write "device-data: no change"). `plan.md`: one line inside the existing UI redesign bullet, no new bullet.
6. No GPL code (LuCI, untangled, openUF). No CDN, no new dependency, no raster images; pictures are token-built SVG (under 3 KB each). Words: "device", not "router", in generic text; plain words.
7. Tests: Vitest for every new pure helper; a list or picture that draws N items gets a test for 1..max items with long names. Go: `gofmt -l`, `go vet ./...`, `go test ./...`.
8. PR body starts with the two attribution lines ([development.md](../development.md#outside-agents-handoff-briefs)). Report format (terse): `K1-K4: PR link, checks green/red, notes`.

## PR A. Map leftovers (ui.md section 11 item 9, UX10d follow-ups)

### K1. Floors: data + tabs in the page header
- Where (Go): `cmd/openmanage/floor_plan.go` (floor plan document), `floor_plan_test.go`. Web: `web/src/types.ts`, `components/floorplan/MapPage.tsx`, `usePlan.ts`, `PlanCanvas.tsx`, `RoomDetail.tsx`.
- Design (fixed): document gets `floors: [{id, name}]` (max 6; none = one floor "Ground"). Rooms and placements get optional `floor` (id; missing = first floor). Old documents read unchanged and the saved JSON does not change until the user adds a floor. Validate on write only: unknown floor id = 400, duplicate id = 400, empty name = 400. The no-overlap rule for rooms applies per floor.
- UI: tabs in the page header (as the mockup) show one floor; "Add floor" at the end (admin only), rename and remove (remove asks, and only when empty or after moving rooms). New room and AP placement go to the active floor. Active floor in the URL (`?floor=`). Phone: tabs scroll sideways inside their own row, never the page.
- Reach: `reach.go` filters rooms and APs by floor (an AP only reaches its own floor; no cross-floor loss in this round). Table test: two floors, AP on floor 2 draws nothing on floor 1.
- Done when: demo has two floors; add, rename, remove work; reload keeps them; old plan opens as one floor with unchanged JSON; Go and Vitest pass; device-data.md "Map layout" row names floors in place; ui.md item 7 "Floors" and item 9 "Floor tabs" marked built; UX10d row updated.

### K2. Heat as soft round gradients per access point
- Where: `web/src/components/coverage/ReachLayer.tsx`, `reach.ts`.
- Problem: heat is nested band polygons from the wall rays; where several APs overlap it looks blocky.
- Fix: per AP, fill each band polygon with a radial gradient centred on the AP (opacity falls toward the edge, hue ramp from the existing `--reach-*` tokens); gradient stops only, no raster. Walls still shape the reach (same polygons as clip). Overlaps add up softly (`mix-blend-mode: multiply` light / `screen` dark, or an equal opacity cap). Arcs stay as built.
- Done when: 1, 3 and 5 APs overlapping show no hard seams; text and AP labels keep 4.5:1 over the heat in both themes; Vitest for the gradient stop helper; 5-AP stress shows no visible jank; reduced motion unchanged; guard clean on `/floor-plan`.

### K3. Band names "Strong, Good, Weak"
- Where: `ReachLayer.tsx`, legend, readout, side panel, `reach.ts` labels, tests, [ui-redesign](../ui-redesign.md) and [ui.md](../ui.md) wording, `docs/api.md` only if it names the word (the JSON keys `strong`, `usable`, `weak` stay; do not rename keys).
- Fix: show "Strong", "Good", "Weak" everywhere the word "Usable" is shown to the user. Legend text: "Strong, about -60 dBm or better", "Good, about -67", "Weak, about -75".
- Done when: `grep -rn "Usable" web/src` shows no user-facing hit; readout reads "about -63 dBm, good"; Vitest updated; docs say Good in place.

### K4. Walls tab with a room picker in the side panel
- Where: `components/floorplan/` side panel (`RoomDetail.tsx`, `MapPage.tsx`), new `WallsTab.tsx` (under 150 lines).
- Fix: side panel gets tabs "Room" and "Walls". Walls tab: room picker (select, plus click on a room selects it), four material selects (kit `Field`) with swatch + dash name, "Estimates are a guide, not a measurement." Same save path as today (no new route). The room editor keeps working as before; the legend link "Set wall types" opens the Walls tab for the selected room.
- Done when: setting brick on a side in Walls tab equals setting it in the room editor (same saved JSON); picker works with 30-char room names; 390 px usable; guard clean; ui.md item 9 marked built.

Not in PR A: the mockup's icon tool rail and "Weak Wi-Fi in the corner" suggestion card (need new backend data), L-shaped rooms, per-room colour saved on the server (ui.md item 7).

## PR B. Welcome flow and empty-state pictures (UX13)

Read first: `Home.tsx`, `FinishSetupCard.tsx`, `components/ui/Illustration.tsx`, `/?empty` demo, ui-redesign UX13 row and the "Illustration" component note (about eight two-tone SVGs, under 3 KB each).

### W1. Illustrations on every empty state
- Where: every page and tab that has an empty state (find with `/?empty` and `grep -rn EmptyState web/src`); `Illustration.tsx` for new pictures.
- Fix: each empty state gets one picture (reuse the nearest of the existing set; add at most six new ones: devices, map, usage, activity, guest Wi-Fi, addresses), one plain sentence, one button that does the next thing. Pictures use tokens, follow the theme, `aria-hidden`, no text inside. Phone: picture shrinks, never pushes the button below the fold.
- Done when: `/?empty` shows picture + sentence + button on every route and tab (list them in the PR body, one row each); both themes; 390 and 1440; Vitest renders each `Illustration` name; guard clean; ui-redesign UX13 "illustrations" part moved to built in place.

### W2. Welcome as `FlowShell` steps
- Where: new `WelcomeFlow.tsx` (under 150 lines, steps as small components), `Home.tsx` entry, `FlowShell` kit component.
- Fix: first admin visit on a fresh database opens a `FlowShell` with up to four steps: (1) "Welcome" (what happens, one picture), (2) "Add your first device" (opens the existing add-device form, address filled as today), (3) "Keep backups" (opens the backup toggle), (4) "Done" with the Finish-setting-up list. Every step has Skip; closing returns to Home with the empty state; progress kept per browser (`om_welcome`), never blocks other pages. Step order has a slot for the future router question (AO2): a hook point and a comment, no UI. Read-only users never see it.
- No new API, no device call; every tick comes from stored data as the Finish card does.
- Done when: fresh demo (`/?empty`) opens the flow once; Skip and Esc close it; reload does not reopen it after Skip; keyboard focus trapped and returned; 390 px usable; Vitest for the pure "should show welcome" helper (fresh db, admin, not skipped); ui-redesign UX13 "welcome" part in place.

### W3. One coach mark per page
- Where: new `CoachMark.tsx` + `useCoachMark.ts` (kit), pages Home, Devices, Map, Wi-Fi, Usage, Settings.
- Fix: one small dismissible hint per page, shown once per browser (`om_coach_<page>`), anchored to the main control (plain lines, max 90 characters, e.g. "Pick a device to see its health"). "Got it" closes; Esc closes; never covers the control; never shown when an empty state or the welcome flow is open; off in Expert mode. `prefers-reduced-motion`: no animation.
- Done when: each of the six pages shows its hint once; dismissing persists; no hint in Expert, empty or welcome state; no layout shift at 390; Vitest for the show/hide helper; ui-redesign UX13 "coach mark" part marked built in place; UX13 row no longer says "part built" once W1-W3 are all in.

## PR C. "UI later" list cleanup (ui.md section 11 items 1-4)

Read first: ui.md section 11 items 1-4 and the "v3 shell (UX2)" paragraph: Addresses already has its own sidebar item and People is already a tab of Settings, so items 1-2 may already be built. **Verify each in the running demo before changing code.**

### L1. Verify and close items 1-3
- Check in the demo: (1) Addresses own top-level page with its own route, not a Devices tab; (2) People a tab of Settings, `/people` still redirects; (3) Guest QR lives in the Guest Wi-Fi page (QR, send to a chat), ideally as a tab.
- For each, outcome is one of: already built (mark the item "built" with date in place in ui.md section 11, fix any stale text elsewhere, e.g. the D5 row and the "Devices tabs" row), or missing (build it: move the control, keep the old URL as redirect, update `ui-mockup-map.json`).
- Guest QR as a tab: if the Guest Wi-Fi page is one long page, make tabs "Share" (QR, send) and "Networks" (existing list and the E4 create card slot) using the kit `Tabs`, `?tab=` in the URL. No change in what is shown or sent. Phone: tabs do not scroll the page sideways.
- Done when: the PR body lists items 1-3 with "already built" or "built here" and the evidence (route or screenshot); ui.md section 11 items 1-3 and the sidebar/tab paragraphs agree in place; palette "share guest Wi-Fi" still lands on the QR; guard clean on `/addresses`, `/preferences?tab=people`, `/guest-wifi`.

### L2. Map: subtle room selection
- Where: `web/src/components/floorplan/PlanCanvas.tsx` (selected room outline), `geometry.ts` if the outline is built there.
- Problem (item 4): selecting a room draws a thick black oval. Check first whether it still happens (select each room in the demo at normal zoom and at 390 px, light and dark; also in edit mode). If it is gone, say so and mark item 4 built with the date in place.
- Fix if present: replace with a 2 px outline following the room rectangle in the accent token, a faint accent fill (about 8 % opacity), small corner handles only in edit mode; no thick stroke, no oval, no black. Selection is not shown by colour alone: the room name chip also gets the accent border. Handles stay 44 px touch targets on phone.
- Done when: all rooms (including a very narrow one) show a rectangle selection, both themes, 1440 and 390; edit keys, drag and resize unchanged; Vitest for any new outline helper; ui.md item 4 marked built in place.

## Review before merge (Claude)

Same as the general brief rules plus: K1 diff touches no migration and only the Go files named; K1-K4 images show both themes and the reduced-motion state; W1 lists every empty state; no new colour hex, px font or z-index literals; docs rows updated in place and `plan.md` one line; "Differs from mockup" empty or Nishant asked.

## NOT for this agent

Anything needing the lab or device traffic, L-shaped rooms, per-room colour on the server, cross-floor Wi-Fi loss, the Map icon tool rail and suggestion card, Device page Status/Tools/Software tabs and Wi-Fi radios card (ui.md item 8), `permissions.go`, new dependencies.
