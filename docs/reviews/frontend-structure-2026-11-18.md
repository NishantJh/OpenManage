# Frontend structure review, 2026-11-18

Part of the [plan](../plan.md) · [all reviews](../reviews.md) · companion: [project](project-structure-review-2026-11-18.md), [backend](backend-structure-review-2026-11-18.md)

Read-only structure review of `web/` at commit `703914cc`. No code was changed. Line counts include blank lines.

**Scope:** 254 tracked files (239 under `src/`): 151 `.tsx` (35.7k lines), 50 non-test `.ts` (8.3k lines), 26 test files (231 tests, all logic-only, green in ~1.3 s). Criteria: the QA-of-code "Structuring your project" guidance plus feature-organisation conventions for large React apps (kit/shared layer, feature folders, colocated tests, URL state, error containment).

## 1. Shape

**Build:** Vite 8 + TypeScript 7 (`strict`, `noUnusedLocals/Parameters`), React 19, four runtime deps (react, react-dom, lucide-react, the self-hosted font). No router, state, chart or UI library — everything is hand-rolled or in `components/ui`. `build` = `tsc -b && vite build` into `web/dist`; the copy into `cmd/openmanage/web/dist/` is a CI/Docker step, not a config. No dev proxy — local work runs against `VITE_DEMO=1` fixtures. Lint is oxlint with exactly three rules on (`correctness: off`); format is Prettier at width 100; tests are Vitest in a node environment.

**Shell and routing:** no router library. `App.tsx` is a 3-way auth gate; `nav.ts` (166 lines) is the hand-rolled route table (21 pages, 3 sidebar groups, legacy redirects); `dashboard/PageRouter.tsx` (369 lines, 37 props) statically imports every page and conditionally renders it; `AppShell.tsx` (340) owns the top bar, sidebar rail, phone bar, shortcuts and command-palette items. Simple/Expert is a server-side per-user preference (`useUIPrefs.ts`) that also switches error wording.

**Data layer:** `api.ts` (CSRF header, 401 event, plain-error pipe), `useApi.ts` (declared single owner of timers, pauses when hidden), `networkState.tsx` (`NetworkStateProvider`: version-poll + snapshot), `stateRefresh.ts`, `permissions.ts` (UI visibility only — server enforces), `types.ts` (1791 lines, 203 types, the whole API contract in one file), `demo.ts` (3092 lines, the mock API for demo builds).

**Components:** `components/` root is flat with ~100 files; feature folders exist for the complex areas (`floorplan/` 29, `ui/` 35, `ports/`, `coverage/`, `guest/`, `attention/`, `clients/`, `optimize/`, `runbooks/`); `src/dashboard/` holds the shell plus seven one-job hooks from the W2 split.

**Styling:** five global CSS files loaded in a fixed order (`styles.css` 4815 → `theme.css` 2207 → `ui/ui.css` 2014 → `motion.css` → `parts.css` 1107) plus four colocated feature files. Dark mode is one token file under `data-theme="dark"`, applied pre-render (no flash).

## 2. Assessment against the guidance

- **Reproducible end-to-end:** `npm ci` from a lockfile; type-check is part of `build`; PR CI runs `format:check`, `lint`, `test`, `build`. Gap: the trusted `main` path runs only `build` (project review PS6).
- **Filename conventions:** PascalCase components, `use*.ts` hooks, lowercase pure modules, tests colocated (`foo.ts` + `foo.test.ts`). Consistent and grep-friendly.
- **DAG organisation:** the intended shape is UI → `apiFetch` → API → store → one snapshot provider → pages. It holds for 7 consumers; the six biggest pages still fetch their own data, so freshness differs across the app (FS2). The store is the target; the migration is documented as pending, not denied.
- **Raw inputs / disposable outputs:** no generated files are tracked; `dist` and `tsbuildinfo` ignored; browser storage holds 7 non-secret preference keys, all try/catch-wrapped; sessions live in cookies, never `localStorage`.
- **Modules and packages:** the kit (`components/ui`) is a real design system with a ratchet gate; `floorplan/` is the model feature folder (5 hooks + pure `geometry/units/templates/motion` modules, all with tests). The flat `components/` root at ~100 files is at the size where the folder-per-feature convention should become the default (FS1).
- **Templates and consistency:** `docs/ui.md` rules plus the control-gate ratchet are exactly the "project template" the guidance asks for; the kit is the shared building blocks. Kit discipline is ahead of adoption in places (`Toast`, `BasketBar`, raw `<input>` gap — FS6).
- **Version control:** clean tree, no dead files, no TODO debt, no `console.log` in app code.

## 3. Findings

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| FS1 | Medium | Component sizes far exceed the repo's own written standard (`docs/ui.md` rule 2: 150–200 lines): 61 `.tsx` files > 200 lines, 23 > 400, 12 > 700. Worst: `NetworkPlan.tsx` 1303, `MapPage.tsx` 1179, `DeviceSettings.tsx` 1042, `ChatDestinations.tsx` 949, `FirmwareRollouts.tsx` 914, `Ipam.tsx` 912. The W-review's useState budget (~12 per file) is exceeded by 10 files, up to 42 in `NetworkPlan`. | The standard exists and is enforced for new PRs, but the backlog is untracked. |
| FS2 | Medium | Three data-fetching idioms coexist: `NetworkStateProvider` (7 consumers), the generic `useApi` hook (1 consumer — `ApPollStatus`), and hand-rolled `useEffect + apiJSON + setError` (~40 files, 18 direct `startPoll` calls). Home, Map, Usage, DevicePage, Ipam and WifiPage fetch their own data, so "as of" times differ across pages. | `docs/device-data.md:176` documents the pending migration; the risk is drift in the interim. |
| FS3 | Medium | The DHCP reservation apply protocol (preview → 409 ack-required → typed ack → apply) is implemented four times with near-identical bodies: `IpamReservations.tsx:107-148`, `IpamReservationHistory.tsx:77-116`, `IpamPoolSuggest.tsx:26-53`, `DhcpCheck.tsx:124-150`. | Any server-side change to the ack protocol must be edited in four places. |
| FS4 | Medium | Zero component/render tests: all 26 test files are node-environment logic tests; no jsdom, no Testing Library, no `*.test.tsx`. The six biggest page components have no unit coverage of any kind — their extracted helpers do. | The de-facto component safety net is the Playwright layout guard, click audit, nav test and lab scripts, which run in CI only. This is a defensible trade-off, but it is currently implicit. |
| FS5 | Low | The lint net is three rules (`correctness: off` in `.oxlintrc.json`). Most real checking is TypeScript plus the Playwright gates. | A deliberate choice given typescript-eslint/TS7 incompatibility; worth stating in `docs/development.md` so it does not read as an accident. |
| FS6 | Low | The control-gate ratchet does not count raw `<input>`/`<textarea>` at all, while 61 raw `<button>`, 9 raw `<table>` and 43 inline styles are grandfathered in the baseline, and raw `<input>` appears in `Login.tsx`, `Setup.tsx`, `EnrollModal.tsx`, `DeviceTable.tsx:118`, `DeviceSettings.tsx:844`, `AdminPasswordPrompt.tsx`, `RadiusSetupSteps.tsx`, `SoftwareSources.tsx:304`. | `scripts/ui-control-baseline.txt`; the ratchet can only hold what it measures. |
| FS7 | Low | `demo.ts` is 3092 lines — the largest file in the app, a full mock API router, and the home of all 13 `any` casts. Every new endpoint needs a fixture branch; the parity burden grows silently. | The stress/empty demo profiles that the layout guard relies on live here, so it is load-bearing, not dead. |
| FS8 | Low | Type looseness at two boundaries: `role: string` flows from `App.tsx` and is cast `as Role` 16 times in `PageRouter.tsx`; `apiJSON` returns `data as T` unchecked (`api.ts:87`), so a payload drift is a runtime surprise, not a build error. | Both are one-afternoon fixes: type `role` once at the source; consider a schema check at the `apiJSON` boundary later. |
| FS9 | Low | No app-root error boundary: `WidgetBoundary` isolates 10 widgets on Home/Wi-Fi, but a render crash anywhere else blanks the app. | One small component in `App.tsx`. |
| FS10 | Info | Small duplication debts: per-page headings map in `PageRouter.tsx:35-81` duplicating `nav.ts` labels; two parallel legacy-path tables (`nav.ts:104`, `attentionTarget.ts:20`); `software.css` (3 lines, one class); deprecated `navigator.platform` (`AppShell.tsx:197`); kit parts ahead of adoption (`Toast`, `BasketBar`); `styles.css` still carries 213 legacy `--gray-*` references and 34 hex literals; `settings.css` predates tokens entirely; the `coverage/` feature folder name collides with tool output (`.gitignore:8-9` negation). | Each is harmless alone; listed so they are tracked in one place. |

## 4. What is already strong (facts)

- Strict TypeScript with zero `any` outside `demo.ts`, no orphaned files, no TODO/FIXME markers, no `console.log` in app code.
- The kit + `docs/ui.md` + ratchet gates are a real design system: one job, one component, enforced where it counts.
- URL-as-state discipline (tabs, focus ids, map deep-links) matches the repo's own rule 3.
- `floorplan/` is the model feature folder: container split from hooks, pure geometry/units/templates/motion modules, every one tested.
- No secrets in browser storage; sessions are cookies; the Simple/Expert depth switch is server-persisted with rollback.
- The Playwright guard suite (layout at 390/1000/1440 × light/dark × stress/empty, click audit, nav test, lab scripts) is a stronger structural safety net than most apps of this size have.

## 5. Recommendations (incremental, "when touched", no rewrite)

1. **Make the size backlog visible, not fixed in bulk:** add the 61 over-budget files to a tracked list (a short section in the next code-cleanup review) and split each when its feature is next touched — the repo's own doctrine. Start with `MapPage.tsx` (32 useState) since UX10 touches it anyway.
2. **Finish the data-layer migration where it hurts:** move `MapPage`'s and `Home`'s fetches onto `NetworkStateProvider`/`useApi` when those pages are next touched, so freshness stops differing between panels.
3. **Extract one `useReservationChange` hook** for the four duplicated ack flows (FS3) — one PR, removes a whole class of future drift.
4. **Close the ratchet hole:** teach `scripts/ui-control-gate.sh` to count raw `<input>`/`<textarea>` and set the baseline at today's numbers.
5. **Add an app-root error boundary** (FS9) and type `role` once at `App.tsx` (FS8).
6. **State the testing trade-off in `docs/development.md`:** logic tests in `npm test`, component verification via the Playwright suite in CI — so the absence of `*.test.tsx` is a documented decision, not a gap nobody decided on.
7. **When the `coverage/` feature folder is next touched** (PS5 from the project review): rename it (e.g. `components/signalcoverage/`) and drop the `.gitignore:8-9` negation; until then the negation stays as-is. Filed here by owner decision, 2026-11-18: no action now.
