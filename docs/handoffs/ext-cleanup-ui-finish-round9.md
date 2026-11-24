# Tasks for an outside agent, round 9: code cleanup and UI finish (2026-11-23)

Written 2026-11-23 against `main` (after #753). Rules, report format and "Differs from mockup" handling: [ext-ui-leftovers.md](ext-ui-leftovers.md) "Rules for this round" 1-8, plus [ext-ui-round5.md](ext-ui-round5.md) header (web first; no `permissions.go`, firmware, VLAN, backup/restore, `.github/`, `go.mod`, `package.json`, lockfiles, `LICENSE`, `AGENTS.md`). Draft PRs against `main`, `[ext]` title, branches `ext/<function>`. One PR per area, one commit per task, each commit builds and passes tests alone. Claude fixes CI and conflicts. Do not mark ready: Claude queues CI (`ci-go` label).

Before each task: `gh pr list --state all --limit 40`; stop if an open PR touches the same file. Docs in place, same PR: [ui-redesign](../ui-redesign.md), [ui.md](../ui.md), [device-data.md](../device-data.md) ("no change" is fine), `plan.md` one line.

## PR A. Go cleanup (no behaviour change) Branch `ext/fleet-run-and-background-preview`

### G1. C4 steps 2-3: shared Wi-Fi, template, optimize on `fleet_run.go`

- Where: `cmd/openmanage/fleet_run.go` (step 1 done for roaming profile and shared settings), `shared_wifi.go`, `device_template.go`, `wifi_optimize_apply.go`; spec in [code-review-2026-11-15](../reviews/code-review-2026-11-15.md) C4.
- Fix: move the repeated reap, undo annotation, finish, list and entry helpers, then the preview/claim/undo-start functions, onto `fleet_run.go` hooks. Keep tables, routes, JSON and audit text identical.
- Done when: one copy of each helper; existing tests pass unchanged; `go vet`, `deadcode` clean; no route or response diff.

### G2. Auto channel preview as a background run

- Where: `cmd/openmanage/auto_channel_run.go:729` (`previewAutoChannel` holds one request up to 4 min; `runAutoChannelCycle` `:252`), `handleLong` in `main.go`.
- Fix: `POST` starts a run and returns its id at once; the page polls `GET` for status and result (same shape the other fleet runs use). Dry run only; nothing is written to a device. Remove the route from `handleLong`. Web: the card shows "Checking..." and the result when done; survives a page reload.
- Done when: request returns under 1 s; a Go test covers start, poll, result and a failed device; `api.md` updated; Vitest for the poll hook.

### G3. D5 split continues

- Pure packages in `cmd/openmanage/<name>/` (no DB, no SSH, table tests, same shape as `autochannel`): address plan, VLAN plan, advisor, Wi-Fi optimize planning. One commit each; handlers only call them. Skip any that a still-open PR touches.
- Done when: moved code has table tests; behaviour unchanged.

## PR B. CSS (web) Branch `ext/dedupe-css-selectors`

### G4. W5: 65 duplicate selectors in `theme.css` and `styles.css`

- Merge by hand. Grouped, media and order-sensitive rules: keep the cascade result identical.
- Done when: `node scripts/ui-dead-css.mjs` clean; layout guard `--quick` unchanged; before/after screenshots of Home, Devices, Wi-Fi, Map, Settings at 1440 and 390 light and dark are pixel-equal.

## PR C. UI finish (web) Branch `ext/ui-finish-raw-controls-phone-dark`

Skills: `ui-build-standard`, `break-ui`. Kit is `web/src/components/ui/`; `scripts/ui-control-gate.sh` ratchets down: run `--update` only after the count falls.

### U1. Raw controls out of Dashboard, Usage, Users, NetworkPlan, GuestWifiQR

- Where: `web/src/components/Dashboard.tsx`, `Usage.tsx`, `UsersSection.tsx`, NetworkPlan and GuestWifiQR components. Baseline `scripts/ui-control-baseline.txt`: raw_button 55, raw_input 12, raw_textarea 7, raw_table 9, inline_style 41.
- Fix: replace with kit `Button`, `Input`, `Textarea`, `Table`, no inline style (tokens in CSS). No wording change.
- Done when: baseline numbers drop; tests, layout guard green; screens look the same as before.

### U2. UX5/UX11/UX12 rest

- UX12: one banner per page, title inside its card, wording pass (`ui/labels.ts`) on Settings People and Appearance, Login and Updates list; audit 5.2 P3 leftovers in [ui-v3-audit](../reviews/ui-v3-audit-2026-11-17.md).
- UX5: Addresses own page leftovers (one tab row, URL kept).
- UX11 (connections UI) stays HOLD: do not start.
- Done when: guard "one banner", "title in card", "repeated sentences" rules pass; mockup | build for each page, empty "Differs from mockup".

### U3. UX14 workspace (small backend)

- Pin devices and pages in the sidebar (Expert), reorder or hide Home cards, choose table columns. Saved per user in `ui_prefs`.
- Where: `cmd/openmanage/ui_prefs.go` (allow the three keys, size and shape limits, unknown keys still rejected; Go test), `useUIPrefs.ts`, `Sidebar.tsx`, `Home.tsx`, `DeviceTable.tsx`.
- Done when: prefs survive reload and another browser; keyboard works (move up/down buttons, not drag only); Simple mode unchanged; `device-data.md` "no change" or the prefs row updated.

### U4. UX15 phone and dark pass

- Walk every route in `scripts/ui-mockup-map.json` at 390 and in dark (`localStorage om_theme`); fix overflow, 44 px targets, contrast; axe has no serious or critical finding.
- Done when: layout-guard baseline falls (run its `--update` only when it does); screenshots path in the report; `ui.md` describes v3 and drops built-plan parts of the redesign doc where the work is finished.

## Method for PR B and PR C (every task, in order)

1. Start: `cd web && npm ci && VITE_DEMO=1 npm run dev`. Open the page with `?stress` too. Theme: `localStorage.om_theme = "dark"` or `"light"`. Mode: Simple and Expert.
2. Before: take screenshots at 1440 and 390 (light and dark) of every page the task touches. Keep them as the "before" set.
3. Mockup: find the page's mockup in `scripts/ui-mockup-map.json` (PNG in `docs/mockups/ui-v3/`). Where none exists (U1 pages), compare before and after only and say so.
4. Change the code. Build the demo: `VITE_DEMO=1 npm run build`.
5. After: same screenshots. Make a side-by-side image per page (mockup or before on the left, build on the right) in `/mnt/project-files/designs/ui-v3/round9/<task>/`. List "Differs from mockup" in the PR body; fix every difference.
6. Guards, all green before each commit: `npx tsc -b`, `npm run lint`, `npm run format:check`, `npm test`, `bash scripts/ui-control-gate.sh` (numbers only fall; run `--update` after they fall), `node scripts/ui-layout-guard.mjs --serve web/dist --quick` (do not add findings), `node scripts/ui-dead-css.mjs`. Phone targets 44 px, one primary action per card, axe clean.
7. G4 (CSS) is accepted only when before and after screenshots are pixel-equal for the listed pages.
8. Report per task: commit, screenshot folder, guard output lines, "Differs from mockup" list.

## Not in this round

nrsyncd source button (done in #757), Map M1-M6 (round 8), E5, L3+, C1-C9, B3, IPAM v2 (HOLD).

## Report

Per task: commit hash, screenshots path, "Differs from mockup" (empty), guard output, tests added.
