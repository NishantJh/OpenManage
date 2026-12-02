# Tasks for Neon, launch round (2026-11-25)

Written against `main` (fcee1e5). Only planned work with a spec; nothing invented. Full settings (LuCI parity L0-L24) is **paused** by the owner: do not start any settings-full slice. Rules, report format and PR hygiene: [ext-round-12.md](ext-round-12.md) "Base rules" 1-9 apply, plus the list below.

## Extra rules
1. Check open AND merged (last 5 days) PRs before each task. Stop if an open PR touches the same file. Open PRs now: none from ext agents.
2. Branch `ext/<function>`, draft, title `[ext] ...`, never self-merge, never mark ready. Ask the "Merge open external agent PRs" thread for a CI slot only after all local gates pass.
3. Local gates before asking for CI (each red CI run costs ~20 min): web `npm run format`, lint, `npm test`, `npm run build`; UI also `VITE_DEMO=1 npx vite build --outDir /tmp/d && node scripts/ui-layout-guard.mjs --serve /tmp/d /tmp/lg` and `bash scripts/ui-control-gate.sh` (kit `Button`, no raw `<button>`); Go `gofmt -l`, `go vet`, `go test ./cmd/openmanage/...` with local Postgres 16, staticcheck, deadcode. Docs-only PRs skip test suites.
4. Docs in place, same PR (never appended): the feature doc, `docs/ui.md`, `docs/ui-redesign.md`, `docs/device-data.md` ("no change" is fine), `docs/api.md` for new routes, `plan.md` one line.
5. Hard rules: no client disconnect without opt-in; SSIDs and passwords untouched; RADIUS off; no DFS; WireGuard only VPN; no GPL, no CDN; plain words in Simple; reads come from the store, no SSH in GET handlers.
6. UI PRs: real side-by-side mockup | build (1440 and 390, light and dark, Simple and Expert, `?stress`) in Library `designs/ui-v3/<slice>/`, empty "Differs from mockup" list. Mockup diffs are fixed, not accepted. If no mockup exists, make it first (own commit, same style as `designs/ui-redesign/`), then build to it.

## N1. Fleet-run helper clean-up (Go, no behaviour change) [code-review C4 steps 2-3]
- Already done, skip: auto-channel preview as background run (migration 095, `auto_channel_preview.go`).
- Where: helpers already live in `cmd/openmanage/fleet_run.go` (`reapFleetRuns` :60, `finishFleetRun` :147, `failFleetRunRow` :168, `claimFleetPreview` :185, `findFleetUndoSource` :215, `loadFleetRuns` :241). Own copies still in `shared_wifi.go` (`finishSharedWifiRun` :725, list at :548), `device_template.go` (`finishTemplateResults` :545, list :884), `wifi_optimize_apply.go` (`finishWifiOptimizeRun` :484, `undoWifiOptimizeItem` :580).
- Fix: move only truly duplicated reap, undo-source, finish and list logic onto `fleet_run.go`. Keep each feature's own row shape. One commit per feature file.
- Done when: one copy of each helper; existing tests pass unchanged; `go vet`, deadcode clean; no route or JSON diff (paste a before/after of one response per feature).
- Not in this task: W5 duplicate CSS selectors (owner has not decided; see [ext-round-12](ext-round-12.md) T6 G4 note).

## N2. Wi-Fi quality word on Home (QS3) and Expert "Why?" drawer (QS4)
- Start only after DeepSeek's QS1 PR (D3) is merged. QS4 only after QS3.
- Spec: [guided-care.md](../guided-care.md) section "QS. Wi-Fi quality score on Home". Parts and weights (coverage 40, stability 40, speed 10, retries 10) come from the server; the browser derives nothing.
- Where: `web/src/components/Home.tsx` (Wi-Fi clients tile, hero fact line), attention source for one "Needs you" item with primary "Make Wi-Fi better" (opens the Wi-Fi Suggestions card; trials stay blocked), Wi-Fi page "Wi-Fi score (test)" table becomes the Expert detail. Read the score from the network-state snapshot or the existing `GET /api/wifi/score`; add no new poll.
- Rules: partial score says "based on coverage and stability"; poor score shows once, not every poll; Simple shows the word and one reason only; Expert drawer lists four parts, numbers, time window. Cut-offs are not yours to invent: use the single thresholds file from QS1.
- Done when: Vitest for word, partial, no-data states; layout guard + control gate green; mockup | build in `designs/ui-v3/wifi-quality/`, empty "Differs from mockup" list; `ui.md`, `ui-redesign.md` updated in place.

## N3. Connections Expert: manual "Check connections" probe + conflict table (C3p UI, UX11 Expert part)
- Start only after DeepSeek's C3p PR (D4) is merged.
- Spec: [connections.md](../connections.md) section 8 and UX11 row in [ui-redesign.md](../ui-redesign.md). Where: `web/src/components/NetworkTopology*.tsx` and the Connections page.
- Fix: Expert-only button "Check connections" (disabled while busy, shows the 5-minute limit in plain words), per-device result lines (probed, not probed + reason), a small conflict table of links with `conflict` status. Simple shows nothing new. A probe result never shows as "You set this".
- Done when: Vitest for button states and result lines; mockup | build in `designs/ui-v3/connections-probe/`; layout guard + control gate green; docs in place.

## Order
Status 2026-12-02: N1 (fleet-run), QS1 (#845), QS2 (#880) and C3p backend (commit bbbb2e5b) are merged. Open: **N2 and N3 only**. N2 can start now. N3 should start after LB3 (C3p sender, [ext-lab-bugs-2026-11-29](ext-lab-bugs-2026-11-29.md)) merges; until then the probe reports "no sender" on stock 25.12.

## Report
Per task: branch, PR number, commit hash, screenshot folder (UI), guard output lines, "Differs from mockup" list, and what you checked as already merged.
