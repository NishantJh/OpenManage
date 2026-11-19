# Tasks for an outside agent (GLM 4.3), round 1

Written 2026-11-18 against `main` at `3dae563`. Eleven UI tasks (H1-H10 small fixes, H11 guard rules) from the full-page audit ([ui-v3-audit](../reviews/ui-v3-audit-2026-11-17.md) section 5, P-list). All web only, none need a device or the lab, none touch device art. One task per PR, any order, do not combine. Gemini keeps G11/G12/G15 (#683, #684, #685); not here.

**Status 2026-11-19: H1-H4 merged (#688 #693 #698 #699). H5-H10 are open ext PRs (#700-#705, in review); H11 is open as #706.**

## Global rules (break one = stop and report, do not guess)

1. Branch `ext/<function>` from latest `main` (e.g. `ext/usage-card-grid`). No "claude", "glm", "ai", "agent" in the name. Never commit to `main`, never force-push.
2. Before starting: `gh pr list` + recent merged. Stop if an open PR touches the same file. Open now: #684, #685 (Go + Wi-Fi card). Do not touch `components/Home*`, `Setup*`, `ui/FlowShell*`, `ui/GuidedCard*`, `AutoChannel.tsx`, `radarLine*`.
3. DRAFT PR, title `[ext] ...`, never mark ready, never merge. Claude reviews and merges clean ones.
4. Never touch: `permissions.go`, firmware, VLAN, backup/restore writers, migrations, `.github/` (H11 only: the UI layout guard step), `go.mod`, `package.json`, lockfiles, `LICENSE`, `AGENTS.md`. Web only. No new dependency, no CDN. No code copied from GPL projects (LuCI, untangled, openUF).
5. Kit rules: use kit parts from `web/src/components/ui/` (`Card`, `Pill`, `Button`, `Table`, `Field`, `FieldRow`, `Callout`, ...). No raw `<button>`/`<select>`/`<input>` outside `ui/` (`scripts/ui-control-gate.sh` must pass; if a count drops, lower `scripts/ui-control-baseline.txt` with `--update` and say so). Tokens only, no hex colours. Words: say "device", never "router", in generic text. Plain words, no jargon.
6. Web checks (paste tails in PR body): `cd web && npm ci && npx tsc -b && npm test && npm run lint && npm run format && npm run build` (format must leave no diff), then `bash scripts/ui-control-gate.sh`.
7. Layout guard: build with `VITE_DEMO=1 npm run build`, run `node scripts/ui-layout-guard.mjs --serve web/dist <outdir>` (same call CI makes; read the script header). Remove from `scripts/ui-layout-baseline.txt` every line your fix cures (it is a ratchet: lines only go away, never add). Guard result must be "no new findings".
8. MOCKUP RULE (every UI PR): side-by-side image mockup | build at 1440 and 390 px, light and dark, Simple and Expert, with the stress demo (`?stress`: 5 APs, long names). Mockups are in the repo: `docs/mockups/ui-v3/` (PNG, see its README; only Home, Devices, Device, Map, Wi-Fi, Settings, Setup have one). No mockup for the page (Usage, Connections, Roaming, ...): show before | after and say so. Put images in the PR body (or attach) and add a "Differs from mockup" list. Empty list = can auto-merge; non-empty = Claude asks Nishant.
9. DOCS SYNC (every PR, in place, never appended at file end): `docs/ui-redesign.md` (the row for that gap/slice), `docs/ui.md` (the page paragraph), and `docs/device-data.md` only if stored data changes (these tasks: no, say "device-data: no change"). Mark the matching P-row in `docs/reviews/ui-v3-audit-2026-11-17.md` section 5.2 as DONE with date, in place. `plan.md`: at most one line, in the existing UI redesign bullet, no new bullet.
10. CI green on the exact final head (`validate`, `static-analysis`, `go-vulnerability-scan`, `frontend-dependency-audit`; ignore only CodeQL "not enabled"). Red or cancelled: read the log, fix the cause yourself, never blind re-run, never skip or weaken a test or guard rule.
11. PR body starts with exactly:
    `<!-- claude-projects-attribution: {"github_login":"NishantJh"} -->`
    `_Requested by **Nishant** · [project thread](https://claude.ai/code/project/chan_018zqtLmZgdbNAMPn1BXabqE?thread=cmsg_018zqtLmZgdbNAMPn1BXabqE7PXkuHLeQ2o59i98MPokwn)_`
    Then: task id, files, check tails, images, "Differs from mockup", docs touched.
12. Report format (terse): `Hn: PR link, checks green/red, notes`.
13. Tests: add a Vitest test only where you extract a pure helper (copy style of `web/src/outcomes.test.ts`). Otherwise the guard + screenshots are the evidence.

## Review before merge (Claude, not the external agent)

`git diff --stat` shows only files named in the task plus docs; checks green on final head; guard "no new findings"; images present; "Differs from mockup" empty; no skipped tests. Else comment what to fix.

## Usage page (P7)

### H1. Usage device cards: even grid (DONE 2026-11-19, #688)
- Where: `web/src/styles.css:3190-3210` (`.usage-devices` flex-wrap, `.usage-device-card` width `clamp(340px, calc(var(--port-cols, 4) * 90px + 56px), 100%)`), `Usage.tsx:617`.
- Fix: `.usage-devices` becomes `display:grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap:16px; align-items:start`. Card `width:auto`, drop the `--port-cols` width rule (keep the variable if the port strip uses it).
- Done when: cards fill rows evenly at 1000 and 1440 with 2 and 5 devices, same width each, no empty right half; 390 shows one column. Guard clean.

### H2. Usage device meta: no overlap, full text on hover (DONE 2026-11-19, #693)
- Where: `styles.css:3227` (`.usage-device-meta`), `Usage.tsx:298-312`.
- Fix: `.usage-device-title{min-width:0}`, meta `overflow:hidden; text-overflow:ellipsis; white-space:nowrap; min-width:0`; build the meta string once and set `title={meta}` on the span. Pill keeps `flex:none`.
- Done when: guard lines `usage: overlap ... usage-device-meta x Online` and `usage: ellipsis without title` are gone from `scripts/ui-layout-baseline.txt` (remove them) and guard passes.

### H3. Usage names: kit link button (DONE 2026-11-19, #698)
- Where: `Usage.tsx:189,338,710,769` (`className="usage-link"` raw `<button>`), `styles.css` `.usage-link`.
- Fix: replace with the kit link-style button (look in `ui/` for a `variant="link"`/`LinkButton`; if none, add one small `variant="link"` to the kit `Button` with its CSS in `ui/ui.css`, tokens only). Names wrap or ellipsis with `title`; no raw bordered button look.
- Done when: `usage-link` class and CSS removed, control gate count for `Usage.tsx` drops (lower baseline), guard line `usage: narrow wrap ... usage-link` gone.

### H4. Usage empty and stress states (DONE 2026-11-19, #699)
- Where: `Usage.tsx` (empty branches), demo `web/src/demo.ts` (`?empty`, `?stress`).
- Fix: with `?empty` the page shows one empty state (picture or icon + one sentence + one action, kit `EmptyState`/`Illustration` as used on Devices); with `?stress` all 5 APs show with long names, meta truncated, nothing clipped.
- Done when: screenshots of both profiles at 1440/390 attached; no sentence twice; guard clean on `/usage`.

## Connections page (P12)

### H5. Topology switch rows: no narrow wrap
- Where: `NetworkTopology.tsx:465-486` (`network-switch-row`, two `<small>` lines: `Living room AP · port #, Bas...`), its CSS.
- Fix: AP list as one `<small>` per AP (or kit `Pill` list) instead of one comma-joined string; row text column `min-width:0`, each line may wrap at spaces only.
- Done when: baseline lines `connections ... narrow wrap: small"Living room AP"` removed and guard passes at 390.

### H6. Path test: callout inside a card
- Where: `NetworkPathTest.tsx:352-355` (`Callout` "Temporary by design." sits outside any card).
- Fix: move it inside the test `Card` (top of the card body, above the form), standard card gap between cards.
- Done when: callout inside card padding at 390/1440; two cards never touch; guard clean on the Path test tab.

### H7. Path test form: full width rows
- Where: `NetworkPathTest.tsx` form (uses `ui-controls-row`), `ui/ui.css:156`, `ui/parts.css:373`.
- Fix (kit parts only, no new CSS hacks): fields use `FieldRow`/stacked `Field` so the form uses the whole card (not 2/3), button aligned to the control bottom; phone stacks to one column.
- Done when: no label wrapped to 2+ lines at 390, no clipped select value; guard clean.

### H8. VLAN plan form: full width, card gap
- Where: `NetworkPlan.tsx:590-600` (`network-plan-fields`), `NetworkPlan.tsx:595`, CSS `network-plan-fields`.
- Fix: same as H7 for the plan form; standard gap between the form card and the list card below it; help text under the field, never overlapping the next label.
- Done when: guard clean on `/network/plan` at 390/1000/1440 in both modes; screenshots attached.

## Wi-Fi roaming and settings

### H9. Roaming tab: one primary at the top
- Where: `WifiRoaming.tsx:60-75` (Refresh is secondary but the advisor button "Make my Wi-Fi better" lives in its own tinted card at 2/3 width), `WifiAdvisor.tsx:50-60`, `LearnedRoaming.tsx:150,194-205` (primary inside nested card).
- Fix: the roaming tab has ONE primary button (the advisor's main action) in the tab header row, full natural width, not inside a tinted card; Refresh stays secondary; row-level buttons in Learned roaming become secondary (primary only for the single forward action). Max two card levels (card > row); chips use kit `Pill`.
- Done when: exactly one `variant="primary"` visible per view on the Roaming tab (Simple and Expert); no card in a card in a card; audit P9 marked DONE; screenshots 1440/390.

### H10. Settings: drop the Simple mode card
- Where: `AppSettings.tsx:45-70` (card "Simple mode" with Toggle, repeats the top-bar switch), props `simple`/`onSimpleChange` at `:41,103,113,128,152`.
- Fix: remove that card and its toggle; keep the "Advanced pages" disclosure (own heading, plain sentence: "Pages shown in Expert mode."); the top bar `ModeSwitch` stays the one place to switch. Remove props that become unused and fix callers inside `AppSettings.tsx`/`App` only. Keep behaviour for every role identical (mode is still changeable by every role via the top bar).
- Done when: `/preferences` General has no Simple mode toggle; mode set in one place; audit P3 marked DONE; control gate and tsc green; screenshots.

## UI tests (all built pages)

### H11. Guard rules for what the mockups say (extend, do not duplicate)
- Why: Nishant's ask 2026-11-18: UI tests so every page built so far is checked against the v3 design and a mismatch fails CI. The layout guard (`scripts/ui-layout-guard.mjs`, run in `.github/workflows/pr-validation.yml:92`) already walks every route and tab, 3 widths, light/dark, Simple/Expert, normal and `?stress`, and ratchets findings in `scripts/ui-layout-baseline.txt`. Do NOT write a second runner or a second baseline; add rules to the guard.
- Read first: the guard's rule list (header of `ui-layout-guard.mjs`, the `check*` functions), [ui-redesign](../ui-redesign.md) 1.3 rules and section 3.4 (guard rules), [ui.md](../ui.md) "Hierarchy (P3)" and section 8 rules, audit 3.4.
- Done already by Claude (2026-11-18, rule `side padding` + all `<details>` opened before inspect): do not redo; build on it. Add these other rules (each a small function, each with a one-line message and its own self-test fixture page under `scripts/ui-layout-fixtures/` or an inline HTML string in a new `scripts/ui-layout-guard.test.mjs` run by `node --test`; a rule is only done when a fixture proves it fires and a clean fixture proves it stays quiet):
  1. More than one visible `.ui-btn-primary` (kit primary) inside one card or one page header area.
  2. Raw `<button>`, `<select>`, `<input type=file>` or `<textarea>` outside `.ui-` kit wrappers (visible DOM, complements the source gate).
  3. A card nested more than two levels deep (`.ui-card` inside `.ui-card` inside `.ui-card`).
  4. Heading outside a card on pages the plan puts inside (A15): `h2` whose parent is the page root.
  5. Same sentence twice in one view (text nodes over 25 chars, trimmed, case-insensitive; ignore table cells and nav).
  6. Two tab rows on one page (more than one `[role=tablist]` at the same level).
  7. Interactive target under 44x44 px at 390 width (phone touch rule, ui-redesign phone section).
  8. Page has no `h1`/page title, or the title is not the sidebar item name (phone top bar shows the page name).
- Existing pages will fail some of these. For every new finding that is real, do NOT fix it here: add it to `scripts/ui-layout-baseline.txt` with `--update-baseline`'s ratchet format AND list each class with a count in the PR body so Claude can plan fixes. Never baseline a finding on a page you can fix in under 10 lines; fix those (one small commit each, only files named in the finding).
- Mockup tie: add `scripts/ui-mockup-map.json` mapping each route to its mockup image under `docs/mockups/ui-v3/` (or `null` with reason when none exists), and a doc line in `docs/ui-redesign.md` section 3.4 saying a page without a mockup entry fails the guard (rule 9: a new route must be added to the map). The guard checks the map covers every route it walks. No pixel diff against the mockups (fonts and data differ; Nishant reviews the side-by-side images, rule 8).
- Runtime: the guard job must stay under its current time plus 30 percent; use `--quick` paths already in the script, no extra browser launches per rule.
- Docs in place: `ui-redesign.md` 3.4 (rule list), `ui.md` (the guard paragraph), `docs/development.md` (how to run the new unit test), `plan.md` one line only in the existing UI bullet.
- Done when: `node --test scripts/ui-layout-guard.test.mjs` passes in CI (add it to the existing "UI layout guard" step only; no new workflow file; `.github/` edit limited to that step); the guard reports "no new findings" on `main`'s demo build; a PR that adds a second primary button to a card fails the guard (show the red run in the PR body, then revert that line).

## NOT for this agent

Device art or picker cards, Updates/Software pages (P13), Guest Wi-Fi (P14), Activity (P15), Home, Map (P19), anything needing a device or the lab, `permissions.go`, wiring of G10/G11/G12 parsers (Claude does it).
