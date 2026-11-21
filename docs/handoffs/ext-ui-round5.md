# Tasks for an outside agent, round 5: UI page polish, Home art, FlowShell parts

Written 2026-11-21 against `main` after round 4 (K1-K4, W1-W3, L1-L2 merged). Nine tasks in **three PRs** (Nishant's rule: one PR per area, one commit per task, in order; each commit builds and passes tests alone). Rules, format and "Differs from mockup" handling are the same as [ext-ui-leftovers.md](ext-ui-leftovers.md) ("Rules for this round" 1-8) with these changes:

- Web only. No Go, no migration, no new route, no dependency. Still never: `permissions.go`, firmware, VLAN, backup/restore, `.github/`, `go.mod`, `package.json`, lockfiles, `LICENSE`, `AGENTS.md`.
- Open each PR **against `main`**, draft, `[ext]` title. Do not stack PRs: if a later PR needs an earlier one, wait for its merge.
- Claude fixes CI failures and merge conflicts itself; you only need to push your branch and write the report.
- Where no mockup exists, show before | after and say "new, not in mockup". An empty "Differs from mockup" list is the goal.
- Every UI task: 1440 and 390, light and dark (set the theme with `localStorage om_theme`, not the browser colour scheme), Simple and Expert, normal and `?stress`. Pictures go to the Library folder `designs/ui-v3/<slice>/`.
- Layout guard "no new findings"; remove cured lines from `scripts/ui-layout-baseline.txt`. One tab row per page, kit components only (`scripts/ui-control-gate.sh`).
- Docs in place, same PR: [ui-redesign](../ui-redesign.md) slice row, [ui.md](../ui.md) page paragraph, [device-data.md](../device-data.md) ("no change" for all of these), `plan.md` one line inside the UI redesign bullet.
- Words: "device", not "router", in generic text; plain words.

Sources: [UI audit](../reviews/ui-v3-audit-2026-11-17.md) section 5 (P13-P16), [ui-redesign](../ui-redesign.md) UX4, UX5, UX8, UX15, mockups `docs/mockups/ui-v3/`.

## Before each task

Run `gh pr list --state all --limit 40`. Stop if an open PR touches the same file. **Verify in the running demo (`VITE_DEMO=1 npm run dev`) that the problem still exists**; if already fixed, say so in the PR body, mark the audit row "done" in place and skip the code.

## PR A. Page polish (UX12 leftovers: audit P13-P16)

Branch `ext/updates-guest-activity-polish`.

### N1. Updates page opens with device cards (P13)
- Where: `web/src/components/` Updates page (`PageRouter.tsx` route `/firmware`), `UpgradePlan.tsx` only for its entry.
- Fix: the page opens with one card per device (kit `DeviceArt`, name, model, one `Pill`: Latest, Update ready, Old; from existing store data, no new fetch). Choosing a card opens the existing single-device flow unchanged. Phone: one column.
- Done when: demo with 3 devices shows 3 cards; empty fleet shows the empty state with picture; keyboard: one focusable control per card; guard clean on `/firmware`.

### N2. Software and Extra packages on the kit (P13)
- Where: `Software.tsx`, `ExtraPackages.tsx` (find with `grep -rn "Extra packages" web/src`).
- Fix: old dot-header cards become kit `Card` headers; textareas use the kit `TextArea` (no resize handle); native file input becomes the kit file control; the grey caps-label summary block becomes a kit key/value list. No behaviour change.
- Done when: `scripts/ui-control-gate.sh` passes with no new baseline lines; both pages clean in the guard.

### N3. Guest Wi-Fi: one way to share (P14)
- Where: `GuestWifiPage.tsx`, `guest/*`.
- Fix: one QR card with a network picker and one "Send to chat" action; remove the second "Share guest Wi-Fi" button that duplicates "Show QR"/"Send to chat"; flatten the three nested cards to two levels; the two plain "No guest passes yet." texts become one empty state with picture and one action.
- Done when: every network has exactly one share path; the palette "share guest Wi-Fi" still lands on the QR; guard clean on `/guest-wifi`.

### N4. Activity: icon per kind and "Changed outside" filter (P15)
- Where: `AuditLog.tsx`, `ActivityWindow.tsx`.
- Fix: replace the "DE" avatar on every row with a kind icon (backup, firmware, Wi-Fi, people, device; same icons as Home Recent activity); "What changed" stops being a second card and becomes a filter chip row (All, Changed outside, ...) above the one list.
- Done when: one list, chips filter it, URL keeps the filter (`?filter=`); Vitest for the filter helper; guard clean on `/activity`.

### N5. Settings > Integrations how-tos (P16)
- Where: `HomeAssistantSettings.tsx`, `HomeAssistantPlacement.tsx`.
- Fix: the 5-step and 3-step how-tos are closed when the integration is configured and open when not; the TLS warning strip sits inside the card padding.
- Done when: guard rule (c) clean on `/preferences?tab=integrations`; both states in the demo.

## PR B. Home guided-card art and FlowShell step parts (UX4, UX8)

Branch `ext/home-art-flowshell-parts`.

### H1. Guided card art and "Next:" line (UX4 leftovers)
- Where: `components/attention/*`, kit `GuidedCard`, `Home.tsx`.
- Fix: the Simple-mode guided "Needs you" card shows the device art of the device it is about (kit `DeviceArt`, small, LED state from the item) and, under the sentence, one muted line "Next: <the one after this>" when more items wait; none when it is the last one. No new fetch.
- Done when: zero, one and many items look right at 1440 and 390; Vitest for the "next line" helper (0, 1, N items, long names); Home guard clean.

### H2. FlowShell step parts: tabbed copy block, numbered sub-steps, Check button (UX8, OB0b)
- Where: `components/ui/FlowShell.tsx` and new small parts beside it (`CopyBlock.tsx`, `SubSteps.tsx`, `CheckButton.tsx`, each under 120 lines); demo gallery `/kit`.
- Parts (presentation only, **no step logic, no device call**): `CopyBlock` (tabs for variants, e.g. "One command" and "LuCI paste"; copy button; `aria-live` "Copied"); `SubSteps` (numbered list with done / current / todo marks); `CheckButton` (async callback prop, shows running, a plain per-step reason on failure, "Check again"). Existing flows keep working unchanged; the new parts are used by later slices (OB1, first contact).
- Done when: all three parts in `/kit` in both themes at 390; Vitest renders each (tab switch, copy callback called once, check pending/ok/failed); existing `ui-add-ap-test.mjs` and `ui-backups-test.mjs` unchanged and passing (CI); UX8 row says "parts built, not yet used".

## PR C. Devices view switch and CSS cleanup (UX5, UX15)

Branch `ext/devices-view-css-cleanup`.

### D1. Devices: Cards or Table switch (UX5)
- Where: `Devices.tsx` and its list parts.
- Verify first. If missing: a `Segmented` Cards | Table switch in the list header, kept in the URL (`?view=`), default Cards on phone, Table on wide screens; both show the same filtered rows and chips. Table columns: name, model, role, status, clients, last seen. Phone never scrolls sideways.
- Done when: both views at 1440 and 390 with `?stress` (30-character names); Vitest for the view helper; guard clean on `/devices`.

### D2. Remove dead CSS (UX15)
- Where: `web/src/styles.css`, `parts.css`, `motion.css`.
- Fix: write `scripts/ui-dead-css.mjs` (read-only report: class selectors in the CSS files that no `web/src/**/*.{ts,tsx}` string mentions, counting template-literal prefixes as used). Remove only selectors it lists **and** you confirmed by `grep` are unused; keep anything built from a dynamic prefix. Put the script's output in the PR body.
- Done when: build size drops or stays equal, layout guard and all Vitest unchanged, screenshots of Home, Devices, Map and Wi-Fi identical before | after (say how you checked).

### D3. Accessibility pass (UX15)
- Fix: run axe (already in the guard or `scripts/`, find with `grep -rn axe scripts`) on every route in both themes; fix every serious or critical finding in the kit or the page (labels, contrast with tokens only, focus order). Do not silence rules.
- Done when: zero serious or critical axe findings on all routes; the PR lists each finding and its fix.

## Not for this agent

Anything needing the lab or device traffic, Go or SQL changes, UX14 workspace prefs (needs a small backend change), Device page Status/Tools/Software tabs (new routes), AO0+, E5, L3+, C1-C9, B3, IPAM v2 (all on hold until lab tests).

## Review before merge (Claude)

Same as [ext-ui-leftovers.md](ext-ui-leftovers.md) "Review before merge". Claude also checks that every task started with the "verify it still exists" step.
