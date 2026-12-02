# Tasks for Neon, launch round 2 (2026-11-25)

Written against `main` (846cca3). Adds to [ext-launch-neon.md](ext-launch-neon.md) (N1-N3, do those first). Full settings (L0-L24) stays **paused**. Verified against plan.md, roadmap, [remaining-work plan](../roadmap.md) and PRs open or merged since 2026-11-20 (none open from ext agents). Rules: ext-launch-neon.md "Extra rules" 1-6 apply to every task here. File clashes: none with N1-N3, D1-D4, DFS1-3, DeepSeek B/C files; web CSS is touched by NB1 only (do it first; N2/N3/NB2+ rebase on it).

Already done, skip: raw controls (Dashboard, Usage, Users, NetworkPlan, GuestWifiQR: round 9 U1), UX5, UX14, UX13 welcome flow, map floors/heat/walls tab (ui.md Map item 9), Connections C1-C9 (C3p is D4).

## Dark rule for held work
B3 and AO (held by owner until lab tests) land **dark**: backend gate const in its own file `cmd/openmanage/<feature>_gate.go` (`const <feature>Unlocked = false`, never env or browser). Locked = behaviour identical to today, UI hidden, tests for both values. Claude flips it after the lab step named in [lab-launch.md](lab-launch.md).

## Order
NB1 -> NB2 -> NB3 -> NB4 -> NB5 -> NB6 -> NB7 (NB5 waits for DeepSeek B2; NB7 waits for DeepSeek B5). One PR per task, branch `ext/<function>`, draft, `[ext]` title.

Status 2026-12-02: NB1 (#871), NB2 (#719), NB3 (#874), NB5 (#872), NB6 (PWA, merged) and NB7 (#873) are done. **Open: NB4 only** (see below).

## NB1. W5 duplicate CSS (decided option c)
Spec: [ext-css-dedupe.md](ext-css-dedupe.md), tasks T1-T5 in order. Done when: its gates pass, pixel diff zero.

## NB2. Map fixes M1-M3 (web only)
Spec: [ext-map-fixes-round8.md](ext-map-fixes-round8.md) PR A. Branch `ext/map-popover-walls-reach`. First check what is merged: `TrackingSettings.tsx` popover clip (M1), `WallsTab.tsx` apply-to-many rooms (M2), reach legibility `PlanCanvas.tsx` (M3). The "Strong, Good, Weak" names are already built: skip that part. Mockup first where none exists.
Done when: round8 M1-M3 done-when lines, mockup | build in `designs/ui-v3/map-fixes/`, empty "Differs from mockup".

## NB3. Map M4-M6: shared walls, doors, L-shaped rooms (web + Go)
Spec: ext-map-fixes-round8.md PR B. Branch `ext/map-shared-walls-doors-joined-rooms`. Rooms are in the `floor_plan` JSON (no migration, ui.md Map item 7): polygon rooms and doors are JSON fields; old plans must read unchanged (test). Reach estimator stays on the active floor.
Done when: round8 M4-M6 done-when lines; `device-data.md` 9.1 updated for the new fields; `api.md` payload; mockup | build.

## NB4. UX12 rest + UX11 non-Expert leftovers + UX15 phone/dark remains
- Spec rows: [ui-redesign.md](../ui-redesign.md) UX12 (line 386), UX11 (385), UX15 (390); audit leftovers in [ui-v3-audit](../reviews/ui-v3-audit-2026-11-17.md); round 9 U2/U4 in [ext-cleanup-ui-finish-round9.md](ext-cleanup-ui-finish-round9.md).
- Fix: one banner per page, title inside its card, wording pass (`web/src/ui/labels.ts`) on Settings People and Appearance, Login, Updates list; run the layout guard, list every remaining baseline finding (230 today) and fix those that are real; delete baseline lines that no longer occur. N3 owns the Expert probe: do not touch `NetworkTopology*.tsx`.
- Done when: guard rules "one banner", "title in card", "repeated sentences" pass; baseline smaller; mockup | build for each page changed; `ui.md` and `ui-redesign.md` rows moved from "part built" to "built" only for what is verified. Real-device check is Claude's lab step (L9 in lab-launch.md).

## NB5. B3b Live connections card (UI, dark)
- Wait for DeepSeek B2 (B3a backend) merged. Spec: [bandwidth.md](../bandwidth.md) "B3b: Live connections card".
- Where: `web/src/components/Usage.tsx` last section; admin only; button "Show now"; row per device, click for top 10; one line "bytes since each connection opened, not speed". Card shown only when `GET /api/usage/flows` says `available` and the gate is open (API field `live_connections_enabled`, added by B2). No polling.
- Done when: Vitest for locked (card absent), unavailable, accounting-off, normal; layout guard + control gate; mockup | build `designs/ui-v3/live-connections/`; `ui.md`, `ui-redesign.md`, `bandwidth.md` in place.

## NB6. Installable app (PWA), safe version
- State today: `web/public/manifest.webmanifest` and icons exist; no service worker.
- Fix: register a service worker that caches **only** the static app shell (hashed JS/CSS/icons). Never cache `/api/*`, any response with `Authorization`/cookies, or HTML after login; offline shows a plain "You are offline" page. Update on new version without a stuck old shell. Phone: bottom navigation and 44 px targets already in ui.md; verify only.
- Done when: test that `/api/*` and authenticated responses never enter the cache (unit test on the fetch handler); Lighthouse-style installability noted in PR; `ui.md` mobile section and `operations.md` (HTTPS needed for install) in place; `device-data.md` says no change.

## NB7. AP-only mode UI: AO1 greyed pages, AO5 foreign router node (dark)
- Wait for DeepSeek B5 (AO0 backend) for AO1; AO2 for AO5. Spec: [ap-only-mode.md](../ap-only-mode.md) slices AO1, AO5, and [ui-redesign.md](../ui-redesign.md) section 1.4.
- Fix: greyed router pages and cards from the capability table in `/api/network-state` (`network_mode`, `router_kind`), "add an OpenWrt router" prompt, Home card, Expert reason list; foreign router as an unmanaged node on Topology and Map with no actions. Hidden unless the gate (`ap_only_gate.go`, DeepSeek B5) is open.
- Done when: Vitest per card in both modes; demo build shows both; layout guard + control gate; mockup | build `designs/ui-v3/ap-only/`; docs in place.

## Report
Per task: branch, PR number, commit hash, screenshot folder (UI), guard output, "Differs from mockup" list, what you found already merged.
