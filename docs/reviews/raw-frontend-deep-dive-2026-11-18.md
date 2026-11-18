# RAW frontend deep-dive report — 2026-11-18 (verbatim subagent output)

Provenance: read-only exploration agent, session `ses_e1096b92affdChNodCcO3R7brb`, repo at commit `703914cc`, branch `ext/radar-line`. Distilled into [frontend-structure-review-2026-11-18.md](frontend-structure-review-2026-11-18.md); this file keeps the full detail.

---

# OpenManage Frontend Structure Review (`web/`)

Scope: `D:\Git Folders\OpenManage\web` (254 tracked files; 239 files under `web/src`; 230 `.ts/.tsx`, of which 151 `.tsx`). All paths below relative to repo root. Line counts measured with PowerShell `Measure-Object -Line`. Working tree was clean during review; nothing was edited.

## 1. Tooling and build

**`web/package.json`**
- `name: openmanage-web`, `"type": "module"`. Scripts: `dev` (`vite --host 0.0.0.0`), `build` (`tsc -b && vite build`), `preview`, `format`/`format:check` (prettier), `lint` (`oxlint .`), `test` (`vitest run`). No separate `typecheck` script; type-checking happens inside `build`.
- Runtime deps (4): `react`/`react-dom` **19.3.1**, `lucide-react` 1.73.0, `@fontsource/plus-jakarta-sans` ^5.3.0. No router, no state library, no chart library (SVG is hand-rolled), no test-rendering library.
- Dev deps: `typescript` **~7.0.2** (installed 7.0.2), `vite` ^8.3.8 (installed 8.3.8), `vitest` ^5.1.0, `oxlint` **pinned exact** 1.93.0, `prettier` 3.10.1, `@vitejs/plugin-react` 6.3.0, `@types/react(-dom)` 19.3.x.
- `package-lock.json` present; CI uses `npm ci`.

**`web/vite.config.ts`** — 3 lines. Only the react plugin and `build: { outDir: "dist", emptyOutDir: true }`. Build output goes to `web/dist` (git-ignored via `.gitignore` lines 6–7, 11); the copy into `../cmd/openmanage/web/dist/` is a **CI step, not a Vite config**: `ci.yml:34`, `pr-validation.yml:113`, `dependency-lockfiles.yml:59-60` (`mkdir -p cmd/openmanage/web/dist && cp -a web/dist/. ...`); `security-checks.yml:99` just touches a placeholder `index.html`.
- **No dev proxy.** `server.proxy` is absent, so `npm run dev` cannot talk to the Go backend; local development runs against `VITE_DEMO=1` demo fixtures (`docs/operations.md:365`, `docs/ui.md:5`). There is no `define`, no aliases, no code-splitting config.

**`web/vitest.config.ts`** — `include: ["src/**/*.test.ts"]`, `environment: "node"`, `css: true`. Tests are logic-only; there is **no jsdom, no DOM environment, and no `*.test.tsx`** anywhere. Verified live: `npm test` → 26 files, 231 tests, all pass, ~1.3 s.

**`web/tsconfig.json`** — single config (no project-reference split): `target ES2022`, `moduleResolution: Bundler`, `jsx: react-jsx`, `strict: true`, `noUnusedLocals`/`noUnusedParameters: true`, `isolatedModules`, `noEmit`, `include: ["src"]`.

**Lint/format**
- `.oxlintrc.json`: plugins `typescript`+`react`, **`"correctness": "off"`**, only 3 rules on: `react-hooks/rules-of-hooks`, `no-debugger`, `no-dupe-keys`. The lint net is essentially three rules.
- `.prettierrc.json`: `printWidth: 100` only (defaults otherwise). `npx prettier --check src/App.tsx src/nav.ts` passes.
- Frontend check split across CI: `pr-validation.yml:88-91` runs `format:check`, `lint`, `test`, `build` on PRs; **`ci.yml:31-32` (main pushes) runs only `npm run build`** — lint/format/unit tests do not run on the main CI path.

**Extra UI gates in CI** (relevant to structure): `scripts/ui-control-gate.sh` + `scripts/ui-control-baseline.txt` (ratchet on raw controls outside `components/ui` — baseline: `raw_button 61`, `raw_table 9`, `inline_style 43`, `raw_select 0`, `raw_checkbox 0`, `window_confirm 0`); `scripts/ui-layout-guard.mjs` (Playwright layout/screenshots on a demo build); `scripts/ui-nav-test.mjs`, `scripts/ui-click-audit.mjs`, lab scripts `ui-add-ap-test.mjs`/`ui-backups-test.mjs`.

## 2. App shell and routing

- **`web/src/main.tsx`** (37 lines): mounts `App` in StrictMode; imports the font CSS + `styles.css` → `theme.css` → `ui/ui.css` → `ui/motion.css` → `ui/parts.css`; sets `document.documentElement.dataset.theme` from `localStorage.om_theme` **before render** (no dark flash); `if (VITE_DEMO === "1") installDemo()`; the demo-only `Gallery` is lazy-imported only for `/kit` in demo builds.
- **`web/src/App.tsx`** (97 lines): auth gate. `GET /api/auth/me` → Dashboard; on failure `GET /api/setup/status` → first-run `Setup`; otherwise `Login`. Registers `onUnauthorized` to reset state with a notice. No router library — this is a 3-way conditional.
- **Routing is hand-rolled History API + pathname matching**, `web/src/nav.ts` (166 lines): 21 pages (`pages` const), `advancedPages` (hidden in Simple, reachable by URL), `adminOnlyPages`, 11 sidebar `sections` in 3 groups (overview/network/care); `navigate()` = `pushState` + synthetic `PopStateEvent` + `scrollTo(0,0)`; `usePage()` listens to popstate; `useDeviceRoute()` parses `/devices/:id[/:tab]` and legacy `/settings/:id` → settings tab. Legacy redirects: `/configuration`→`/wifi`, `/monitoring`→`/checks`, `/access`→`activity`, `/firmware/advanced`→`firmwareSoftware`. In-page tabs (`?tab=`) are read via `URLSearchParams` with popstate listeners per page (`WifiPage.tsx:30-33`, `AppSettings.tsx:26-29`, `Ipam.tsx:52-61`).
- **`web/src/dashboard/PageRouter.tsx`** (369 lines, **37 props**): despite the name it is a *conditional renderer*, not a router — it statically imports all 21 page components and switches on `usePage()`. Nothing is lazy-loaded. Also owns the per-page headings map (duplicating labels that exist in `nav.ts`) and the footer.
- **`web/src/dashboard/AppShell.tsx`** (340 lines): topbar (search button, ModeSwitch, theme toggle, bell, account menu), foldable sidebar rail (`om_rail` in localStorage), phone bottom-nav + "More" `BottomSheet`, global keydown shortcuts (`shortcuts.ts`, `g`-chords), and inline construction of the 30+ `paletteItems` for the command palette. Uses deprecated `navigator.platform` (line 197) for the ⌘K hint.
- **`web/src/components/Dashboard.tsx`** (298 lines): the state owner — devices, audit, monitoring, notice, search/filter and all device dialogs; mounts `NetworkStateProvider`; composes 7 dashboard hooks; passes 35+ props down. (Note: the shell lives in `src/dashboard/`, there is no `components/dashboard/` folder.)
- **Simple vs Expert**: `web/src/useUIPrefs.ts` (55 lines) — `simple_mode` is a **server-side per-user preference** (`GET/PUT /api/preferences/ui`), rollback on failed save; toggles `setPlainErrors(simple)` so API errors are rewritten to plain sentences. `components/ui/ModeSwitch.tsx` is the radiogroup control. Simple hides `advancedPages` tabs but PageRouter shows an "advanced page" Callout if visited directly.
- **Command palette**: `components/ui/CommandPalette.tsx` (94 lines) with pure filtering in `ui/palette.ts` (tested in `palette.test.ts`); opened by Ctrl/⌘K, `/`, or topbar button; items built in AppShell (pages, devices, 7 actions). Actions only navigate or toggle — nothing applies a change.
- **Login/first-run**: `components/Login.tsx` (82 lines, raw `<input>` pair, session-cookie based, `csrf: false` on login) and `components/Setup.tsx` (133 lines, two steps: setup code + admin, then recovery key shown once via `SecretOnceCard`).

## 3. Data layer

- **`web/src/api.ts`** (88 lines): `apiFetch` adds `X-CSRF-Token` from the `om_csrf` cookie on every non-GET, dispatches the `om:unauthorized` window event on 401 (except login/me), and pipes failed JSON responses through `plainFailure` → `plainError` (Simple-mode wording); `apiJSON<T>` throws `Error(data.error || fallback)`. Clean and small.
- **`web/src/useApi.ts`** (84 lines): `startPoll` (the declared single owner of timers; pauses when the tab is hidden, catch-up on visible), `usePoll`, and a generic `useApi<T>` GET hook with optional `pollMs`.
  - **Adoption is nearly zero**: `useApi(` is called by exactly **one** component — `components/ApPollStatus.tsx:27`. Meanwhile **18 files call `startPoll(` directly** for hand-rolled polling (`NetworkPlan`, `MapPage`, `FirmwareRollouts`, `SoftwareSources`, `Usage`-adjacent widgets, etc.), and ~40 files hand-roll `useEffect + apiJSON + useState`.
- **`web/src/networkState.tsx`** (87 lines): `NetworkStateProvider` mounted once in `Dashboard.tsx:90`; polls `/api/network-state/version` every 30 s, refetches the whole snapshot only when `versionMoved`, on window focus, or after `STATE_REFRESHED_EVENT` (fired by `stateRefresh.readDevicesNow`). Consumers: only **7** — `WifiClients` (full client list), `StateFreshness`, `UserFactLine`, `ChangesCard`, `ClaimCheckCard`, `TidyUpCard`, `ReloadOnStateChange` (version movement → reload devices/audit/attention).
- **`web/src/stateRefresh.ts`** (82 lines): `readDevicesNow` (POST refresh, one device or fleet), `freshnessText` ("Updated 2 min ago, from a Refresh."), `versionMoved`, `userFactText`. Unit-tested.
- **`web/src/permissions.ts`** (14 lines): module-level `Set` + `can(action)`; `"*"` unlocks everything in demo; server sends the action list with sign-in/session replies. UI-hiding only; server enforces. Tested.
- **`web/src/types.ts`** — **1791 lines, 203 exported types, zero runtime exports**: a single shared type model for every API payload (`Device`, `NetworkState`, all IPAM/Wi-Fi/firmware/usage views). It is the frontend's contract file.
- **`web/src/demo.ts`** — **3092 lines, the largest file in the app**. `installDemo()` (line 3046) replaces `window.fetch` for `/api/*` with an in-memory fixture router; `?aps=`, `?stress`, `?empty`, `/?setup`, `/kit` demo modes; even generates a QR SVG string. Contains **all 13 `any` occurrences in the codebase** (lines 541-544, 598-599, 995-1018, 1133, 3048-3078).
- **`web/src/attentionTarget.ts`** (61 lines): maps attention-item keys to exact page + `?focus=` targets, with its own legacy-path table (duplicate in spirit to `nav.ts:104`).
- **`web/src/activity.ts`** (79 lines): audit verbs → plain sentences + kind classification. Tested.
- Supporting logic modules, all with tests: `focus.ts` (`?focus=` deep-link + flash), `shortcuts.ts`, `plainError.ts`, `outcomes.ts` (radio-restart outcome text + glossary), `guidance.ts`, `timezone.ts`.

## 4. Component organization

File counts (ts/tsx): `components/` root **110 files** (102 non-test source files + 2 css + 6 `*.test.ts`); subfolders: `ui/` 35, `floorplan/` 29, `ports/` 4, `coverage/` 3, `optimize/` 3, `runbooks/` 3, `attention/` 2, `clients/` 2, `guest/` 2. Shell + hooks: `src/dashboard/` 9 files. Totals: 151 `.tsx` (35,723 lines), 50 non-test `.ts` (8,319 lines), 26 test files (1,443 lines).

**Largest source files (lines)**

| Lines | File |
|---|---|
| 3092 | `web/src/demo.ts` (fixtures, not a component) |
| 1791 | `web/src/types.ts` (pure types) |
| 1303 | `web/src/components/NetworkPlan.tsx` |
| 1179 | `web/src/components/floorplan/MapPage.tsx` |
| 1042 | `web/src/components/DeviceSettings.tsx` |
| 949 | `web/src/components/ChatDestinations.tsx` |
| 914 | `web/src/components/FirmwareRollouts.tsx` |
| 912 | `web/src/components/Ipam.tsx` |
| 812 | `web/src/components/NetworkTopology.tsx` |
| 782 | `web/src/components/Usage.tsx` |
| 739 | `web/src/components/SoftwareSources.tsx` |
| 721 | `web/src/components/ui/kit.tsx` |
| 714 | `web/src/components/floorplan/PlanCanvas.tsx` |
| 702 | `web/src/components/DevicePage.tsx` |
| 630 | `web/src/components/WifiSection.tsx` |
| 617 | `web/src/components/FleetSettings.tsx` |
| 588 | `web/src/components/NetworkTopologyGraph.tsx` |
| 558 | `web/src/components/Home.tsx` |
| 542 / 514 / 483 / 464 / 454 | `IpamPlan.tsx`, `IpamAuto.tsx`, `DeviceFirmware.tsx`, `DesiredPackageSet.tsx`, `RoamingProfile.tsx` |

**useState density (top)**: `NetworkPlan` 42, `MapPage` 32, `ChatDestinations` 22, `Ipam` 21, `IpamAuto` 21, `DhcpCheck` 19, `DeviceSettings` 19, `FirmwareRollouts` 18, `AddApWizard` 17, `SoftwareSources` 17.

**Roles**
- **Page-level** (rendered from `PageRouter`): `Home`, `DeviceTable`, `DevicePickerPage` (settings + backups), `DevicePage`, `AppSettings`, `UsersSection`, `WifiPage`, `GuestWifiPage`, `Ipam`, `Usage`, `NetworkTopology`, `NetworkPlan`, `NetworkPathTest`, `floorplan/MapPage`, `RoomPresence` (slot), `ChangesCard`+`AuditLog`+`MonitoringHistory`, `DeviceFirmware` (two views `update`/`advanced`), `FirmwareRollouts`, `SoftwareSources`.
- **Widgets/cards**: ~60 (e.g. `HomeHero`, `NetworkPicture`, `ClaimCheckCard`, `TidyUpCard`, `FinishSetupCard`, `DesiredPackageSet`, `PackageRemovalCard`, `DevicePortsCard`, `DeviceWiringCard`, `DigestCard`, `BestPractice`, `AutoChannel`…).
- **Kit parts** (`components/ui/`, 35 files): `kit.tsx` (Button/Card/Modal/PageHeader/KpiTile/DataTable/Callout/EmptyState/Disclosure/Stepper…), `controls.tsx` (Field/Select/TextInput/SearchInput/Checkbox/Toggle/Chips/Tabs/Menu/Segmented/StatusPill), plus `confirm`, `dialog` (focus trap), `flash`, `media`, `palette`, `time`, `labels`, `chart`, `DeviceArt`, `Illustration`, `Sparkline`, `GuidedCard`, `WidgetBoundary`, `FlowShell`, `SecretOnceCard`, `BasketBar`, `ModeSwitch`, `CommandPalette`, `ShortcutSheet`, `Toast`, `Drawer`, `BottomSheet`, demo-only `Gallery`. Barrel export `ui/index.ts`.
- **Dashboard hooks** (`src/dashboard/use*.ts`, 22–78 lines each): `useDevices`, `useAudit`, `useMonitoring`, `useHealthCheck`, `useEnrollment`, `useAddDevice`, `useRemoveDevice` — the split of the former god-component (docs/reviews/code-review-2026-11-15.md W2). They are consumed only by `Dashboard.tsx`, which still owns modals/notice/filtering.
- **Feature folders with their own hooks** — the best-factored areas: `floorplan/` (29 files: `usePlan`, `usePanZoom`, `useDragEdit`, `useEditorKeys`, `useCalibration`, plus pure `geometry.ts`/`units.ts`/`templates.ts`/`motion.ts` with tests), `guest/useShareGuest.ts`, `attention/useAttention.ts`, `optimize/useOptimizeRun.ts`, `runbooks/useRunbooks.ts`, `coverage/useCoverage.ts`, `clients/useDiagnosis.ts`.

## 5. Styling system

Import order (all global, no CSS modules): `main.tsx` loads `styles.css` → `theme.css` → `components/ui/ui.css` → `components/ui/motion.css` → `components/ui/parts.css`. Feature styles imported by their components: `settings.css` (by `DeviceSettings.tsx:40`), `components/ipam.css` (by `Ipam.tsx:33`), `components/ports/ports.css` (by `PortGrid.tsx:6`), `components/software.css` (by `SoftwareSources.tsx:1`).

| Lines / KB | File | Role |
|---|---|---|
| 4815 / 88.2 | `web/src/styles.css` | page-level CSS for everything; contains a "Polish layer (UI redesign PR 1)" block at line 2418 — accreted, not rewritten |
| 2207 / 49.0 | `web/src/theme.css` | tokens for both themes; dark palette block starts at line 446 (`data-theme="dark"`) |
| 2014 / 37.5 | `web/src/components/ui/ui.css` | kit styles (`ui-btn`, `ui-card`, …) |
| 1107 / 21.9 | `web/src/components/ui/parts.css` | v3 UX1 parts (art, hero, glass, toasts) |
| 747 / 14.6 | `web/src/settings.css` | legacy device-settings page styles |
| 179 / 3.3 | `ports/ports.css` | colocated feature CSS |
| 113 / 2.8 | `ui/motion.css` | motion helper classes |
| 106 / 1.9 | `components/ipam.css` | colocated feature CSS |
| 3 / 0.05 | `components/software.css` | one utility class `.software-gap` — near-dead file |

- Cascade inversion worth noting: `styles.css` loads *before* `theme.css`, so theme rules override page rules at equal specificity — the token file doubles as an override layer.
- Token discipline is mixed: `styles.css` still references legacy `--gray-*` tokens 213 times and 34 hex literals; `settings.css` is entirely legacy tokens (`--gray-*`, `--green-08`); `theme.css` legitimately holds the 592 hex definitions; `parts.css`/`ipam.css` are token-only.
- **Dark mode**: `data-theme="dark"` on `<html>`, set pre-render from `localStorage.om_theme` (`main.tsx:15-20`), toggled in `AppShell.toggleTheme`; `meta[name=theme-color]` updated in an effect. Single `theme.css` defines both palettes under the same names.
- Styles are mostly **not colocated**: only 4 feature CSS files exist; the bulk of page styling lives in the central 4815-line `styles.css` organized by comment sections ("Floor plan and device location map" L943, "Canary-gated firmware rollouts" L2044, "Home (overview)" L2543…).

## 6. State patterns

- **Three fetching styles coexist**: (a) `NetworkStateProvider` snapshot — 7 consumers; (b) `useApi<T>` hook — **1 consumer** (`ApPollStatus.tsx:27`); (c) direct `apiJSON`/`apiFetch` in ~40/~28 files with hand-rolled `useEffect + useState + setError`. The dashboard hooks themselves use raw `apiFetch` + `r.json()` (`useDevices.ts:14`, `useAudit.ts:13`, `useMonitoring.ts:13-14`).
- **Pages that still fetch their own data** (confirms `docs/device-data.md:176` "Left for S9-S13 … Home, Map, Usage, device page and Wi-Fi advisor still fetch their own data"): `Home.tsx:131-135` (`/api/usage?hours=24`), `floorplan/MapPage.tsx:153-176,336` (`wifi-clients`, `client-events`, `monitoring/settings`, `floor-plan`, `usage?hours=1`), `Usage.tsx:383-397` (three usage endpoints), `DevicePage.tsx:152` (`usage?hours=24`), `Ipam.tsx` (view + plan + note endpoints), `WifiPage.tsx:69-87` (`roaming-check`). `WifiClients.tsx` is the one widget on the shared provider.
- **Polling**: `startPoll(` is called from 18 files — the "one timer owner" is a convention, not enforced.
- **localStorage keys (7, no secrets)**: `om_theme`, `om_rail`, `om-finish-setup-dismissed` (`FinishSetupCard.tsx:11`), floorplan unit key (`floorplan/units.ts:9`), roaming dismiss set (`RoamingProfile.tsx:43,164`), `om_last_device` (`ui/flash.ts:19-30`). All wrapped in try/catch. Simple/Expert preference is server-side, not localStorage. No tokens/keys are persisted browser-side (session lives in cookies).
- **Prop drilling vs context**: heavy drilling. Only 2 contexts exist in the entire app (`NetworkStateContext`, `ToastContext`). `Dashboard → PageRouter` passes 37 props; `AppShell` 14; `DevicePage` 11 + `devices[]`. `role` is carried as `string` from `App.tsx` and cast **`as Role` 16 times in `PageRouter.tsx`** (lines 230-351).
- **Error handling**: `apiJSON` throws `Error(server message)`; components catch → local `setError` string → inline error UI; `plainError.ts` rewrites technical messages in Simple mode; `WidgetBoundary` (class ErrorBoundary) isolates 10 widgets on Home and WifiPage; the page-level error banner comes from `Dashboard`'s `useDevices`. **No app-root error boundary** — a crash outside a `WidgetBoundary` blanks the whole app.
- **Toast/confirm/dialog kit**: `useConfirm()` (promise-based, replaces `window.confirm`) is used in **16** components; `useDialog` (Esc/focus-trap/restore) backs Modal, palette, Drawer, BottomSheet. `ToastProvider`/`useToast` exists (`ui/Toast.tsx`) but is **only used by the demo Gallery** — the app's transient messages are per-component `notice` strings auto-cleared via `useAutoClear` (13 usages). `Drawer` has a single real use (`Home.tsx:503`).
- **URL state**: tabs (`?tab=`), focus ids (`?focus=`), map deep-links (`?device=`, `?room=`) are in the URL — consistent with docs/ui.md rule 3. Search/filter on Devices lives in `Dashboard` state, not the URL.

## 7. Structural findings (most important)

1. **Component size outliers vs the written standard.** `docs/ui.md` rule 2: "Keep components under 150-200 lines (and under 12 KB)." Reality: **61 `.tsx` files exceed 200 lines, 23 exceed 400, 12 exceed 700**; the worst are `NetworkPlan.tsx` 1303, `MapPage.tsx` 1179, `DeviceSettings.tsx` 1042, `ChatDestinations.tsx` 949, `FirmwareRollouts.tsx` 914, `Ipam.tsx` 912. The old review's useState budget ("no file with more than about 12 useState calls", `docs/reviews/code-review-2026-11-15.md:171`) is exceeded by 10 files, up to 42 in `NetworkPlan.tsx`.
2. **The data-layer abstraction is aspirational.** `useApi` is a well-designed generic hook with polling — used once. `NetworkStateProvider` is the canonical snapshot — used by 7. Everything else (~50 components) hand-rolls fetch/poll/error. Docs acknowledge the migration is partial (`docs/device-data.md:176`), but the frontend currently has three idioms for the same job, and `PageRouter` still imports every page statically (no lazy loading, single-bundle output).
3. **Duplication risks, confirmed:**
   - **Ipam family (9 files)**: the "preview → 409 `client_impact_ack_required`/`duplicate_name_ack_required` → typed ack → `POST /api/dhcp-reservation-changes/{id}/apply`" protocol is implemented **four separate times** with near-identical bodies — `IpamReservations.tsx:107-148`, `IpamReservationHistory.tsx:77-116`, `IpamPoolSuggest.tsx:26-53`, `DhcpCheck.tsx:124-150`. Any change to the server's ack protocol must be made in four places.
   - **Wifi family (16+ files)**: `WifiPage.tsx` is a decent 249-line tab shell, but `WifiSection.tsx` (630) still embeds advanced settings *and* a RADIUS modal flow; `FleetSettings.tsx` (617) and `SharedWifiSettings.tsx` (422) overlap in fleet-wide apply machinery. `RadiusSetupSteps.tsx` is shared (good).
   - **Device settings stack**: `DeviceSettings.tsx` (1042) + `ChangeSettingPanel.tsx` (230) + `ConfigModal.tsx` (365) + `TemplateCopy.tsx` (289) all handle the same "edit fields → review diff → apply" lifecycle in separate implementations.
4. **Page components fetch their own data** (Home, Map, Usage, DevicePage, Ipam, WifiPage — see section 6), so "as of" times differ across the app; exactly the failure mode the provider was built to fix, and documented as pending (`docs/device-data.md` M8/S9-S13).
5. **Test coverage is logic-only.** 26 test files / 231 tests, all `.test.ts` in node environment. **There are zero component/render tests** — no `jsdom`, no Testing Library, no `*.test.tsx`. The de-facto component safety net is the Playwright layer guard, click audit, nav test and lab scripts (run in CI, not `npm test`). The six biggest page components have no unit coverage of any kind; only their extracted pure helpers do (`ipamFix.ts`, `homeHero`, `radarLine`, `setupPreview`, `finishSetup`, floorplan `geometry/units/templates/motion`, `ui/palette`, `ui/chart`).
6. **TypeScript strictness is good.** `strict: true` + `noUnusedLocals/Parameters`. `any` leakage is confined to `web/src/demo.ts` (13 instances); no `as any` in app code. Remaining looseness: `role: string` flowing from `App.tsx` and cast `as Role` 16× in `PageRouter.tsx`; `apiJSON` returns `data as T` unchecked (`api.ts:87`), so payload drift fails silently at runtime rather than at a boundary.
7. **Visible deviations from `docs/ui.md` rules**: rule 2 size (finding 1); rule 0 raw controls — the ratchet grandfathered 61 raw `<button>`, 9 raw `<table>`, 43 inline styles (`scripts/ui-control-baseline.txt`), and raw `<input>` appears in `Login.tsx`, `Setup.tsx`, `EnrollModal.tsx`, `DeviceTable.tsx:118`, `DeviceSettings.tsx:844`, `AdminPasswordPrompt.tsx`, `RadiusSetupSteps.tsx`, `SoftwareSources.tsx:304` — note **the control gate does not count raw `<input>`/`<textarea>` at all**, a hole in the ratchet; rule 1 tokens — `styles.css` (213 legacy `--gray-*` refs, 34 hex) and all of `settings.css` predate the token system; `Toast` kit documented "not used by pages yet" (`docs/ui.md:235`) — still true.

## 8. Anomalies

- **`components/software.css`**: 3 lines, one margin utility class — leftover-grade file imported by `SoftwareSources.tsx:1`.
- **`demo.ts` at 3092 lines** is the largest file in the app and doubles as a full mock API router; it is also the only place with `any`. It is a permanent parity burden: every new endpoint needs a fixture branch.
- **`navigator.platform`** (deprecated) used in `AppShell.tsx:197`.
- **`Gallery.tsx`** is a demo-only page component shipped in `components/ui/` (lazy-loaded only when `VITE_DEMO=1 && /kit`); intentional, but it means the ui/ folder count includes a non-production component.
- **`Toast`, `GuidedCard`, `BasketBar`, `Sparkline`, `SecretOnceCard` usage**: `GuidedCard`/`SecretOnceCard`/`Sparkline` have 1-2 real uses; `BasketBar` is demo-gallery-only. Kit surface is slightly ahead of adoption.
- **Two parallel legacy-path tables** (`nav.ts:104` and `attentionTarget.ts:20`) both map `/configuration`, `/monitoring` — drift risk.
- **Headings map duplicated**: `PageRouter.tsx:35-81` re-states every page's label/subtitle while `nav.ts` already owns labels.
- **`.gitignore` special-case** (lines 8-9): `coverage/` must be negated with `!web/src/components/coverage/` because a *feature folder is named `coverage`* — a naming collision with tooling output.
- **No dead code found**: every `components/*.tsx` file is imported somewhere (spot-checked imports for all suspicious candidates; no orphans). No `TODO`/`FIXME`/`XXX`/`HACK` comments anywhere in `web/src`. No `console.log` (only `console.error` in `WidgetBoundary.componentDidCatch`). Git status clean; `web/dist` and `*.tsbuildinfo` properly ignored.
- **Main-branch CI gap**: `ci.yml` runs only `npm run build` for the frontend; format/lint/vitest run only in `pr-validation.yml`. A direct trusted push to main can land frontend code that never ran `npm test` or `oxlint` on CI.
