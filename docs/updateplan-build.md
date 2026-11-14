# Pillar 11 build guide (step by step, for any coding model)

Date 2026-11-13. Checked against main `7ee8c6a`. Design and reasons: [updateplan.md](updateplan.md).
Audit folded in: project file `reviews/pillar11-audit-2026-11-12.md` (items quoted as "A1".."A35").
This file says **how** to build each slice. If this file and updateplan.md disagree, this file wins
for build steps; updateplan.md wins for product intent. If a step is unclear, STOP and ask.

---

## 0. Read first (every slice)

### 0.1 Hard rules (never break, no exceptions)

1. Never disconnect clients without the user ticking an acknowledgement in that same flow.
   Every wireless change (channel, power, width, roaming keys) restarts the radio and drops its
   clients (`settings_schema.go` marks all of them disruptive). There is no "safe" Wi-Fi change.
2. Never change an SSID, passphrase, encryption, management address, firewall zone, VLAN or
   firmware in G2, G3, G4, G9a.
3. Never pre-tick a change that disconnects. The user ticks each item.
4. All device writes go through the existing engines only:
   `executeConfigChangeBatch` (`config_change_batch.go:541`), roaming runs
   (`roaming_profile_runs.go:408` apply, `:588` undo), auto channel
   (`auto_channel_run.go`), VLAN applies (`vlan_apply.go`, `vlan_ap_apply.go`, `vlan_ssid.go`).
   No new SSH/UCI write path. No shell strings built from input.
5. One AP at a time for any wireless change. Never two radios restarting together.
6. Read-only endpoints never open SSH. They read the database only.
7. No secret, raw MAC, raw UCI dump or raw command output in any row, log, audit detail or
   response. Use the opaque client id and `mac_hint` like `wifi_clients.go:698`.
8. Roles: `admin`, `operator`, `readonly` (spelled exactly so; `migrations/002_auth_audit.sql`).
9. No new Go module, npm package, service, worker or Redis. Need one? STOP.

### 0.2 Per-PR checklist (copy into the PR body)

1. Check open PRs for the same slice id. One exists? STOP.
2. `git fetch origin && git checkout -b <branch> origin/main`. Branch name = function
   (example `feat/attention-advisor`). Never the word "claude".
3. Open only the files the slice names. No drive-by refactors.
4. Migration? Number = highest in `cmd/openmanage/migrations/` + 1 (076 at time of writing;
   recheck). Never reuse a number (031, 063, 066, 068 already have duplicates). Header comment:
   what it adds, old app behaviour, rollback loss. Use `IF NOT EXISTS`.
5. Backend checks: `gofmt -l cmd/openmanage/*.go` (empty), `go vet ./...`, `staticcheck ./...`,
   `go test ./...`. DB tests need `OPENMANAGE_TEST_DATABASE_URL` (Postgres 16 local is fine) and
   an empty `cmd/openmanage/web/dist/index.html`. DB tests use `newWifiTestApp(t)` like
   `attention_db_test.go:16`.
6. Frontend checks: `cd web && npm ci && npx tsc -b && npm run build`; `scripts/ui-control-gate.sh`
   (once PR #443 is merged; it must print only `ok`).
7. UI slice: also do Section 0.3.
8. API change: add the endpoint to `docs/api.md` (method, path, roles, body, errors).
9. Update the status table in `updateplan.md` Section 10 and the pillar 11 line in `plan.md`.
10. Open a draft PR, then mark ready. Wait for every CI run on the final head to be green.
    Never merge a code PR; Nishant OKs each. PR body: summary, slice id, rationale, security,
    tests run (exact commands + results), operational impact, rollback/data loss, what was not run.
11. Independent review (read-only subagent on the exact diff, per AGENTS.md "Reviews") is
    required for slices marked **[review]**: any device write, orchestration, migration with a
    state machine, or a new typed device read.

### 0.3 UI rules (every UI slice)

Follow [UIDesignPrinciples.md](../UIDesignPrinciples.md) and the UI build standard (the
"ui-build-standard" rules; summary in `docs/reviews/ui-review-2026-11-13.md` S0 and S0-HOWTO,
PR #442). Short form:

- Use kit components from `web/src/components/ui/` only. Today the kit (`kit.tsx`) has
  `Button`, `Card`, `PageHeader`, `KpiTile`, `StatusPill`, `Toggle`, `Tabs`, `Chips`, `ListRow`,
  `Disclosure`, `Callout`, `EmptyState`, `Modal`, `DataTable`, `DevicePicker`, `RefreshButton`.
  Needed but missing: `Skeleton`, `Checkbox`, `ConfirmDialog`, `WidgetBoundary`, `Select`, `Segmented`. Add one only with
  the signature in ui-review S0-HOWTO, in its own small commit. If a UI-review slice PR adding it
  is open, wait for it or STOP.
- No raw `<button>`, `<select>`, `<table>`, `type="checkbox"`, `style={{`, `window.confirm`,
  hex colours, px font sizes, z-index numbers. Tokens from `theme.css` only.
- Four states on every data view: `Skeleton` loading, `EmptyState` with one button, error text +
  Retry inside `WidgetBoundary`, populated with ellipsis on long names.
- State is one discriminated union, e.g.
  `type Load<T> = {phase:"loading"} | {phase:"error"; message:string} | {phase:"ready"; data:T}`.
  Tabs, filters, ranges go in the URL (`?tab=`).
- One primary button per card. Busy + disabled while saving; say what happened after.
- Plain words first, jargon second: "Phones on this access point reconnect (about 20 seconds)".
  Same word for the same thing. Dates: `timeAgo` in lists, `fullTime` on hover (`ui/time.ts`).
- Keyboard: every control reachable, `:focus-visible` ring, `aria-label` on icon-only buttons,
  status never by colour alone.
- Files under 200 lines / 12 KB. API calls in a hook (`useThing.ts`), view takes props.
  `FloorPlan.tsx` and others are already over: add new code in new files, do not grow them.
- Demo data in `web/src/demo.ts` `route()` (line 62) for every new endpoint.
- Screenshots 1440x900 and 390x844, light and dark, deviceScaleFactor 2, via `VITE_DEMO=1 npm run dev`.
  At 390 px no sideways scroll. axe-core: zero violations on the changed page.
- Paste the ui-build-standard Step 11 checklist in the PR body, ticked or with exceptions.

### 0.4 STOP rules (stop, report, wait)

- A decision in Section 1 is still open for your slice.
- A test would need a real device but the slice says "shim only", or the reverse.
- You need a new package, a new device command, or to remove/move a built feature.
- An existing function named here has a different signature or no longer exists.
- Any change would touch an SSID, passphrase, VLAN, firewall or management address outside G6.
- CI fails twice for a reason you cannot explain.

---

## 1. Decisions (answered by Nishant 2026-11-13)

| # | Decision | Applies to |
|---|---|---|
| D1 | Simple mode is on for brand-new installs. Every existing user keeps their current view but can turn simple mode on (or off) at any time from Settings. | S8b, S8c |
| D2 | Between APs: wait until the device answers, then a fixed 90 s settle. No live client poll in v1. | S2b |
| D3 | An AP may restart twice in one run (roaming, then radio) in v1; the tick text says "up to twice". | S2b, S2c |
| D4 | Build the read-only home score (S3a) first and watch it for a week. No trial code before that. | S3a-S3d |
| D5 | No power autopilot in v1. G4 = weekly digest + notify only; channel autopilot stays the existing auto channel. | S4a, S4b |
| D6 | Guest wizard creates a guest VLAN only (refuses otherwise). Also a second, separate flow to set up and share new guest QR codes on an existing guest network (S6c). | S6a-S6c |
| D7 | Runbooks may add 3 typed read-only device checks (route dump, ping a fixed address, DNS lookup of a fixed name). Admin-only, review required. | S7c |

---|---|---|---|
| D1 | Simple mode default for brand-new installs | On for new installs, off for existing users | S8c only (first-run toggle) |
| D2 | G2 wait between APs: fixed settle time or wait until clients come back? | Fixed: device answers + 90 s settle. Waiting for clients needs a live client poll per AP; later | S2b |
| D3 | G2: an AP can restart twice (roaming run, then radio batch). OK for v1, or merge into one batch per AP first? | OK for v1, say "up to twice" in the tick text | S2b |
| D4 | G3 trials: build a read-only "home score" first and watch it for a week before any trial code? | Yes (slice S3a). No trial code until the score is stable | S3b-S3d |
| D5 | Power autopilot at all? | No in v1. Channel autopilot already exists; G4 adds digest + notify only | S4b |
| D6 | Guest wizard VLAN-only, refuse otherwise? | Yes | S6a-S6b |
| D7 | Runbooks need 3 new typed device reads (route dump, ping fixed target, DNS lookup fixed name). OK to add? | Yes, admin-only, fixed targets, review required | S7c |

Nothing else in this guide needs a decision. Defaults above are not to be built until he answers.

---

## 2. Order

Read-only first (most value, no risk), then writes. Slice ids are local to this file.

| Order | Slice | What | Depends | Status |
|---|---|---|---|---|
| 1 | S1a | Attention: advisor source | - | built (#460) |
| 2 | S1b | Home attention card | S1a | built (#454) |
| 3 | S8a | UI preference API (simple mode flag) | - | built (#464) |
| 4 | S8b | Simple mode nav + Settings toggle | S8a | built (#466) |
| 5 | S8c | First-run default (new installs on) | S8b | built (#509) |
| 6 | S8d | Outcome wording helpers | S8b | built (#510) |
| 7 | S7a | Client diagnosis API | - | built (#511) |
| 8 | S7b | "Why?" drawer | S7a | built (#511) |
| 9 | S5a | Coverage API | - | built (#512) |
| 10 | S5b | Coverage on the Map | S5a | built (#512) |
| 11 | S2a | Optimize run: preview on the server | S1a | built (#513) |
| 12 | S2b | Optimize apply + undo, one AP at a time | S2a | built (#519) |
| 13 | S2c | Wi-Fi page uses optimize runs | S2b | built (#522) |
| 14 | S7c | Runbooks backend | S7a | built (#524) |
| 15 | S7d | Runbooks UI | S7c | built (this PR) |
| 16 | S3a | Home score (read-only) | - | built (#514) |
| 17 | S3b-S3d | Trials | S3a + a week of data reviewed by Nishant | BLOCKED |
| 18 | S4a | Weekly digest | S1a | built (this PR) |
| 19 | S4b | Autopilot notify rules (no power, D5) | S3d | BLOCKED |
| 20 | S6a-S6b | Guest VLAN wizard | VLAN applies verified on hardware lab | BLOCKED |
| 21 | S6c | Share guest QR codes (existing guest network) | - | built (this PR) |
| 22 | S9 | Presets, replace/retire | S2c | later |

---

## S1a. Attention: advisor source (backend)

**Goal.** The feed shows Wi-Fi advisor warnings (sticky clients, AP overlap, ping-pong, channel clash).
**Branch** `feat/attention-advisor`. **Files** `cmd/openmanage/attention_sources.go`,
`cmd/openmanage/attention.go`, `cmd/openmanage/attention_test.go`.

Steps:
1. In `attention_sources.go` add
   `func (a *app) attentionAdvisorItems(ctx context.Context, now time.Time) ([]attentionItem, error)`.
   - `in, err := a.loadAdvisorInput(ctx, now)` (`wifi_advisor_api.go:39`); `rep := analyzeAdvisor(in, now)` (`wifi_advisor.go:227`).
   - One item per suggestion with `kind == "setting"` and code in
     `sticky_clients`, `ap_overlap`, `ping_pong`, `channel_clash`. Skip `physical` (S5 covers it).
   - `Key: "advisor:" + code + ":" + attentionKeyPart(<sorted device names joined by ",">)`.
   - `Severity`: the suggestion's severity (`warning` or `note`). `Source: "advisor"`.
   - `Title`/`Detail`: the suggestion's title/detail as is (already plain words, no MACs).
   - `Evidence`: from/to + figures copied (convert to `attentionFigure`). Never copy `clients`.
   - `Action: attentionAction{Kind: "navigate", Path: "/configuration", Label: "Open Wi-Fi advice"}`.
     The Wi-Fi page keeps its tab in React state only (`WifiPage.tsx:36`, advice sits under the
     `roaming` tab). Once UI-review slice S5.4 puts the tab in the URL, change the path to
     `/configuration?tab=roaming` (one-line follow-up).
   - `Since`: `rep.From`. `Dismissible: Severity == "note"`.
   - If client tracking is off, return no items and no error (setup source already says so).
2. Register in `buildAttention` source list (`attention.go:301-308`): `{"advisor", a.attentionAdvisorItems}`.
3. Advisor is computed per request; the 30 s cache in `cachedAttention` covers it. Do not add another cache.

Tests (`attention_test.go`, no DB): build an `advisorReport` with one of each code + one physical;
assert 4 items, keys stable for reordered device names, physical skipped, no `clients` data in JSON.

Done when: tests pass; `GET /api/attention` in demo/lab shows advisor items; `docs/api.md` lists the new source.

---

## S1b. Home attention card (UI)

**Goal.** Home shows the ranked feed instead of the device-only issue list (`Home.tsx:39-46`).
**Branch** `feat/home-attention-card`. **Files** new `web/src/components/attention/useAttention.ts`,
new `web/src/components/attention/AttentionCard.tsx`, `web/src/components/Home.tsx`,
`web/src/types.ts`, `web/src/demo.ts`.

Types (`types.ts`), mirror `attention.go:27-76` exactly:
```ts
export type AttentionSeverity = "problem" | "warning" | "note";
export type AttentionItem = { key:string; severity:AttentionSeverity; source:string; title:string; detail:string;
  devices?:{id?:string;name:string}[]; evidence:{from?:string;to?:string;figures?:{label:string;value:number;unit?:string}[]};
  action:{kind:"navigate"|"preview";path:string;label?:string}; since:string; dismissible:boolean };
export type AttentionView = { items:AttentionItem[]; dismissed:(AttentionItem&{dismissed_until:string})[]; unavailable?:string[]; generated_at:string };
```

Hook `useAttention()` returns `{state: Load<AttentionView>, reload(), dismiss(key, days), restore(key)}`.
Calls: `GET /api/attention`, `POST /api/attention/{key}/dismiss` `{days}`, `DELETE /api/attention/{key}`.
Use `apiJSON` from `web/src/api.ts`. `encodeURIComponent(key)`.

Card (`AttentionCard.tsx`, < 150 lines), props `{view:AttentionView; role:Role; onDismiss; onRestore}`:
1. `Card` title "Needs you", one line subtitle.
2. Items with `source === "setup"` go first in one `Callout tone="info"` titled "Can't check everything yet",
   one `ListRow` each with its action button (A18). They never count as "things need you".
3. Other items: `ListRow` per item. Severity shown as `StatusPill` with text ("Problem", "Warning", "Note"),
   not colour only. Action = `Button size="sm"` with `action.label ?? "Open"`, calls `navigate(action.path)`.
4. Dismiss: only when `item.dismissible && role !== "readonly"`. Put it in the row's secondary
   spot as a `Button size="sm"` "Hide for 7 days". Busy while saving. Then "Hidden. Restore" text.
5. `unavailable` non-empty: small `Callout tone="warn"`: "Some checks could not run: <names>." + Retry.
6. No items and no setup items: `EmptyState` "Nothing needs you right now." (no button needed;
   if rule requires one, "Open checks" → `/monitoring`).
7. Dismissed list in a `Disclosure` "Hidden (n)" with Restore per row.
8. Show at most 6 rows, then a `Button` "Show all (n)" that expands in place.

Home: replace the `issues` block (`Home.tsx:39-46` and where it renders) with `<AttentionCard/>`
inside `WidgetBoundary`, loading = `Skeleton rows={3}`. Header subtitle count = non-setup items.
Keep the drift "Review" flow: the drift item's action path must open the same review as
`onReviewChanges` today; if the server path cannot do that, keep the old drift button in the row
and say so in the PR.

Demo: add `/api/attention` to `demo.ts` route() with one problem, one warning, one note, one setup item.

Done when: build + gate pass; screenshots (empty, loaded, error, phone); readonly demo user sees no Hide;
UI checklist ticked.

---

## S8a. UI preference API

**Branch** `feat/ui-prefs`. **Files** migration `0NN_user_ui_prefs.sql`, new `cmd/openmanage/ui_prefs.go`,
`ui_prefs_db_test.go`, `main.go` routes.

Migration: `ALTER TABLE users ADD COLUMN IF NOT EXISTS ui_prefs JSONB NOT NULL DEFAULT '{}'::jsonb
CHECK (jsonb_typeof(ui_prefs)='object');` Header: old app ignores it; rollback loses only the preference.

Go:
```go
type uiPrefs struct { SimpleMode bool `json:"simple_mode"` }
func (a *app) getUIPrefs(w http.ResponseWriter, r *http.Request)   // GET /api/preferences/ui, readOnlyRoles
func (a *app) putUIPrefs(w http.ResponseWriter, r *http.Request)   // PUT /api/preferences/ui, readOnlyRoles (own row only)
```
PUT: decode with `DisallowUnknownFields`, max 1 KB body, write `jsonb_build_object('simple_mode',$1)`
merged into `ui_prefs` for `user.ID` only. No audit row needed (own UI setting); log nothing.

Tests: DB test: default false; PUT true then GET true; user B unaffected; unknown field → 400.
Done when: tests pass, `docs/api.md` updated.

---

## S8b. Simple mode nav + Settings toggle

**Branch** `feat/simple-mode`. **Files** `web/src/nav.ts`, `web/src/components/Sidebar.tsx`,
`web/src/components/SectionTabs.tsx`, `web/src/components/AppSettings.tsx`, new `web/src/useUIPrefs.ts`, `demo.ts`.

1. `nav.ts`: add `export const advancedPages: PageKey[] = ["networkPlan","networkPathTest","firmwareSoftware","firmwarePackages","firmwareRollouts"];`
2. `useUIPrefs()` hook: loads `/api/preferences/ui` once, exposes `{simple:boolean; setSimple(v)}`.
3. Sidebar and section tabs: when `simple`, filter out advanced pages from tabs. A section whose
   pages are all advanced is not hidden (none today). **Deep links still work** (A26): `currentPage()`
   is untouched, so `/network/plan` linked from G6 or anywhere still opens.
4. On an advanced page while simple mode is on, show a `Callout tone="info"`: "This is an advanced page."
   No redirect.
5. `AppSettings.tsx` general tab: `Toggle` "Simple mode", stateText "Hides advanced pages. You can
   still open them from here." Below it, in a `Disclosure` "Advanced pages", one link per advanced page.
6. Device Settings "Raw UCI" sub-tab: hide its tab in simple mode, keep its route.

Done when: toggle persists across reload; hidden tabs return when off; deep link opens; screenshots;
UI checklist. Never remove a page.

---

## S8c. First-run default (D1)

In the first-admin creation path (fresh install only), set `ui_prefs = '{"simple_mode":true}'`.
Users created later by an admin also start with simple mode on. Existing users are untouched
(`{}` = off) and can switch it on from Settings (S8b toggle is for every role, including `readonly`).
DB tests: fresh first admin = on; existing user row = off; toggle works for a readonly user.

---

## S8d. Outcome wording helpers

**Branch** `feat/outcome-wording`. **Files** new `web/src/outcomes.ts`, the acknowledgement text in
`WifiAdvisor.tsx` and `RoamingProfile.tsx` only (no other files in this PR).

```ts
export type Outcome = { notice: string; technical: string };   // notice = what the user feels
export function radioRestartOutcome(apNames: string[], seconds = 20): Outcome
export function roamingOutcome(ssid: string, apCount: number): Outcome
```
Text pattern: notice first ("Phones and laptops on Upstairs AP drop Wi-Fi for about 20 seconds,
then reconnect."), technical in a `Disclosure` "Technical details" (UCI keys, old → new).
Add a `Glossary` lookup `glossary: Record<"VLAN"|"DHCP"|"DFS"|"802.11r"|"802.11k"|"802.11v", string>`
shown as a `title` + visible "(?)" text button with `aria-label`. No other files: later slices import it.

Done when: both screens lead with the notice line; build + gate; screenshots.

---

## S7a. Client diagnosis API (read-only)

**Branch** `feat/client-diagnosis`. **Files** new `cmd/openmanage/client_diagnosis.go`,
`client_diagnosis_test.go`, `client_diagnosis_db_test.go`, `main.go` route.

Route `GET /api/wifi-clients/{id}/diagnosis` (next to `main.go:434-437`), `readOnlyRoles`.
`{id}` = the opaque id from `wifiClientView.ID`; resolve it the same way `updateWifiClient` does.

Response:
```go
type diagVerdict struct { Code, Severity, Text string; Evidence attentionEvidence; Action *attentionAction }
type clientDiagnosis struct {
    ClientID, Label, MACHint string
    DeviceID, DeviceName, RoomName string   // current AP and room, "" if unknown
    SignalDBM *int; Confidence string; ConnectedSince *time.Time
    Roams24h, PingPong24h, Disconnects24h, Roams7d int
    LeaseKnown bool                          // from stored poll only, never live
    Verdicts []diagVerdict                    // ordered by severity
    Next *diagVerdict                         // first verdict with an action
}
```
Pure function `func diagnoseClient(in diagInput, now time.Time) []diagVerdict` with these rules
(thresholds as named consts):
- `far_ap` warning: in the last 24 h, ≥ 3 hours where another AP heard the client ≥ 10 dB stronger
  (same logic as advisor sticky; reuse its helper if exported, else copy the comparison only).
- `weak_signal` warning: connected hours with median < -72 dBm are > 50 % of connected hours.
- `many_drops` warning: > 6 disconnects in 24 h, counting only disconnects where the client
  reconnected within 5 min (A5b: a phone leaving home is not a drop).
- `ping_pong` note: ≥ 4 back-and-forth roams in 24 h.
- `no_lease` note: no lease in the last router poll while connected.
- `ok` note: none of the above → "No problem found in the last 24 hours."
Data: `wifi_client_state`, `wifi_signal_hourly`, `wifi_client_events`, stored leases. No SSH.

Tests: one unit test per rule with synthetic rows; DB test that an unknown id → 404 and that no
MAC appears in the JSON (`strings.Contains` on the raw MAC fails the test).
Done when: tests pass; `docs/api.md`.

---

## S7b. "Why?" drawer (UI)

**Branch** `feat/client-why`. **Files** new `web/src/components/clients/WhyDrawer.tsx`,
new `web/src/components/clients/useDiagnosis.ts`, `WifiClients.tsx` (one button per row only), `types.ts`, `demo.ts`.

- Row action `Button size="sm"` "Why?" with `aria-label="Why: <label>"`.
- Drawer = kit `Modal` (focus trap via `ui/dialog.ts`). Title = client label. First line = `Next.text`
  in a `Callout`, its action as the one primary button. Then a `DataTable` of facts (AP, room, signal,
  roams, drops). Verdicts list with `StatusPill` text. Evidence figures in a `Disclosure`.
- Four states. Escape closes, focus returns to the "Why?" button.

Done when: screenshots desktop + phone; keyboard path works; UI checklist.

---

## S5a. Coverage API (read-only)

**Branch** `feat/coverage-api`. **Files** new `cmd/openmanage/coverage.go`, `coverage_test.go`, `main.go`.

Route `GET /api/wifi/coverage`, `readOnlyRoles`. Inputs: `a.loadRoomSamples(ctx)` (`wifi_calibration.go:120`),
`a.loadFloorLayout(ctx)` (`room_presence.go:251`), device names.

```go
type coverageAP struct { DeviceID, Name string; MedianDBM *int; Samples int }   // nil = AP heard nothing → unknown
type coverageRoom struct { ID, Name, Verdict string; Best *coverageAP; APs []coverageAP; Samples int; LastSample *time.Time; Stale bool }
type coverageHint struct { Code, Text string; RoomID, DeviceID string }
type coverageView struct { Rooms []coverageRoom; Hints []coverageHint; Source string } // Source: "Estimate from calibration samples"
func buildCoverage(layout floorLayout, samples []roomSample, names map[string]string, now time.Time) coverageView
```
Rules (A21):
1. Per room, last ≤ 20 samples. Per AP, median of the readings that exist. An AP with no reading in
   any sample: `MedianDBM=nil` = unknown, never "weak".
2. Verdict from the best known AP: `good` ≥ -60, `fair` ≥ -67, `weak` ≥ -75, else `none`.
   No samples → `uncalibrated`. All APs unknown → `unknown`.
3. `Stale` when the newest sample is > 30 days old.
4. Hints: `calibrate` (uncalibrated room, link `/floor-plan?calibrate=<room>`; check real param);
   `move_closer` (AP best in ≥ 2 rooms but `weak` in most). **No "add an AP" hint in v1** (one phone's
   samples cannot prove it).
5. Text says "Estimate from calibration samples (<n>, last <date>)". Never claim precision.

Tests: table tests for thresholds, unknown vs weak, stale, no hints from empty data.
Done when: tests pass; no write; `docs/api.md`.

---

## S5b. Coverage on the Map (UI)

**Branch** `feat/coverage-map`. **Files** new `web/src/components/coverage/CoverageLayer.tsx`,
`coverage/CoveragePanel.tsx`, `coverage/useCoverage.ts`; `FloorPlan.tsx` gets only a toggle + mount
(it is over the size limit: add ≤ 10 lines there).

- `Toggle` "Show coverage" on the Map; state in URL `?layer=coverage`.
- Rooms tinted via new theme tokens `--cov-good`, `--cov-fair`, `--cov-weak`, `--cov-none`,
  `--cov-unknown` added to `theme.css` for light and dark (contrast ≥ 3:1 on the plan background).
  Every room also shows its verdict word (not colour only).
- Legend row under the plan. Click/Enter on a room opens `CoveragePanel` with the numbers, sample
  count, date, and one primary button ("Calibrate this room" or none).
- Empty (no rooms): `EmptyState` "Draw your rooms first" → Map edit.

Done when: screenshots both themes and phone; axe clean; UI checklist.

---

## S2a. Optimize run: preview on the server [review]

**Why.** Today `WifiAdvisor.tsx:58-125` applies roaming runs and radio batches in a browser loop:
closing the tab stops it half way, there is no run record, and it does not wait between APs.
G2 moves this to the server. The existing button keeps working until S2c switches it.

**Branch** `feat/wifi-optimize-preview`. **Files** migration `0NN_wifi_optimize.sql`,
new `cmd/openmanage/wifi_optimize.go`, `wifi_optimize_test.go`, `wifi_optimize_db_test.go`, `main.go`.

Migration (fixes the updateplan schema: roaming items are per SSID, not per device):
```sql
CREATE TABLE IF NOT EXISTS wifi_optimize_runs (
    id BIGSERIAL PRIMARY KEY,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    status TEXT NOT NULL CHECK (status IN ('previewing','previewed','applying','applied','partially_applied','failed','undoing','undone','expired')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ,
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 4000)
);
CREATE UNIQUE INDEX IF NOT EXISTS wifi_optimize_runs_one_live
    ON wifi_optimize_runs ((true)) WHERE status IN ('applying','undoing');
CREATE TABLE IF NOT EXISTS wifi_optimize_items (
    id BIGSERIAL PRIMARY KEY,
    run_id BIGINT NOT NULL REFERENCES wifi_optimize_runs(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('roaming','channel','power')),
    device_id UUID REFERENCES devices(id) ON DELETE CASCADE,  -- NULL for roaming (per SSID)
    ssid TEXT,                                                 -- roaming only
    roaming_run_id BIGINT,                                     -- existing roaming run
    changes JSONB NOT NULL DEFAULT '[]',                       -- configBatchInput[], no secrets
    batch_id BIGINT,                                           -- config_changes id once previewed
    status TEXT NOT NULL CHECK (status IN ('planned','applying','applied','failed','skipped','undone')),
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 1024),
    UNIQUE (run_id, position)
);
```
Header: one-live index like `067_vlan_apply_one_live.sql` (A32); old app ignores the tables; rollback loses run history only.

Go:
```go
type optimizeItemView struct { ID int64; Kind, Title, Notice, DeviceName, SSID string; Changes []advisorRadioItem; Risk string /* always "disconnect" */; Selected bool /* always false */ }
type optimizeRunView struct { ID int64; Status string; ExpiresAt time.Time; Items []optimizeItemView; Skipped []advisorRadioSkip; Notes []string }
func (a *app) previewWifiOptimize(w, r)   // POST /api/wifi/optimize/preview, admin
func (a *app) getWifiOptimize(w, r)       // GET /api/wifi/optimize/{id}, admin
func (a *app) listWifiOptimize(w, r)      // GET /api/wifi/optimize, admin
```
Preview steps:
1. Insert run `previewing`, `expires_at = NOW()+10 min`.
2. Roaming: for each SSID in the roaming status, create a roaming preview through the same Go
   functions `previewRoamingProfile` uses (`newRoamingRun` + `buildRoamingPreview`, `roaming_profile_runs.go:236,305`).
   Do it in the background; the run stays `previewing` until all are `previewed`/`nothing_to_do`/`failed`.
   `nothing_to_do` → no item. `failed` → run `failed` with that detail.
3. Radio: `buildAdvisorRadioPlan` (`wifi_advisor_apply.go:96`). One item per device per kind:
   channel changes → kind `channel`; txpower → kind `power`. Power exists only where the radio has
   a fixed value (A2; the advisor already skips automatic power and lists it in `Skipped`). Keep that.
4. Positions: roaming items first, then per AP (router last, `roleOrder`), channel before power.
5. Every item `Risk:"disconnect"`, `Selected:false` (A1, rule 0.1.3). `Notice` from server text:
   "<AP> drops Wi-Fi for about 20 seconds." (Same wording as S8d.)
6. Status `previewed`. Expired runs: reap on read like `reapRoamingRuns`.

Tests: unit: positions/order, every item disconnect + unselected, automatic power stays skipped;
DB: one-live index refuses a second `applying` row; expired run reads `expired`.
Done when: tests pass; review done; `docs/api.md`. No apply code in this PR.

---

## S2b. Optimize apply + undo [review] (D2, D3)

**Branch** `feat/wifi-optimize-apply`. **Files** `wifi_optimize.go` (+ `wifi_optimize_apply.go` if > 400 lines), tests, `main.go`.

```go
// POST /api/wifi/optimize/{id}/apply  body {items:[int64], acknowledge_disconnect:true}  admin
// POST /api/wifi/optimize/{id}/undo   admin
// GET is S2a.
```
Apply rules (A8, A9):
1. Refuse 400 if `acknowledge_disconnect` is not true or `items` empty. Unknown item id → 400.
2. Claim: `UPDATE wifi_optimize_runs SET status='applying' WHERE id=$1 AND status='previewed' AND expires_at>NOW()`;
   0 rows → 409. Unique-index violation → 409 "another Wi-Fi change is running".
3. **Before the first write**: for every selected radio item, read the device settings versions
   (`settingsVersionMap`, as the preview did) and compare. Any mismatch → whole run `failed`,
   detail "Settings on <AP> changed since the preview. Preview again." Nothing written.
4. Return 202; run the rest in a goroutine with `context.WithTimeout(context.Background(), 30*time.Minute)`.
5. In position order, one item at a time:
   - roaming: call the same path as `applyRoamingProfile` uses internally (`claimRoamingRun` +
     `runRoamingRun`), with the ack recorded. Wait for the roaming run to finish (poll its row
     every 5 s, max 15 min). It already goes one AP at a time.
   - channel/power: `insertConfigBatchPreview(..., ack=true)` then
     `executeConfigChangeBatch(ctx, deviceID, changeID, userID)` (`config_change_batch.go:384,541`).
   - Unreachable or changed device after the first write → item `skipped`, continue.
   - Apply failure → item `failed`, run `partially_applied` (or `failed` if nothing applied), stop.
   - After each AP write: wait until the device answers again, then a fixed 90 s settle (D2) before the next AP. Never start the next AP early.
6. Audit `wifi.optimize.apply` with run id, item ids, kinds, outcome codes. No values.
7. Undo: reverse position order; config batches via the existing undo
   (`/config-change-batches/{change}/undo` handler logic), roaming via `startRoamingUndo`.
   Same one-AP-at-a-time + settle. Audit `wifi.optimize.undo`.
8. Auto channel must skip while a run is `applying`/`undoing`: add that check to `acPreflight`
   callers in `maybeRunAutoChannel` (`auto_channel_run.go:518`).

Tests: unit with fake apply funcs (inject like `vlanPathDeps` in `main.go:88`): stop on first failure,
skip on changed device after first write, refuse whole run on digest mismatch before writes, settle
called between APs, undo order. DB: claim race. Lab: orchestration with the rollback shim
(`scripts/openwrt-lab-test.sh`, the lab has no radio, A7). Real radio effect: hardware lab only,
list as "not run" until done.

Done when: all tests; review findings fixed; PR lists lab result and "hardware lab: not run".

---

## S2c. Wi-Fi page uses optimize runs

**Branch** `feat/optimize-ui`. **Files** new `web/src/components/optimize/OptimizePanel.tsx`,
`optimize/useOptimizeRun.ts`, `optimize/OptimizeResult.tsx`; `WifiAdvisor.tsx` (replace the
`applyAll` loop with the panel); Home card link; `demo.ts`.

Flow (one guided card at a time):
1. "Make my Wi-Fi better" primary button → preview (busy state; poll run every 2 s while `previewing`).
2. List items with `Checkbox` each, all unticked. Each row: notice line, `Disclosure` with the exact changes.
   Skipped items in a `Disclosure` "Not changed (n)" with reasons.
3. One acknowledgement `Checkbox`: "I understand the ticked access points drop Wi-Fi for about
   20 seconds each, one after another (up to twice for an AP that also gets roaming changes)."
4. Primary "Apply n changes" disabled until ≥ 1 item and the ack are ticked.
5. Progress: `Stepper` per item from the run row (poll 3 s). Closing the page does not stop it.
6. End: per-item result + one "Undo all" button (`ConfirmDialog` first). Closure line: "Done. Check
   again tomorrow." Partial: say what stopped and that earlier changes stay with their own undo.
Keep the old advisor content; only the apply loop changes. Do not remove the feature.

Done when: screenshots each step, phone; axe; UI checklist; manual lab click-through noted.

---

## S7c. Runbooks backend [review] (D7 approved)

**Files** new `cmd/openmanage/triage.go`, `triage_checks.go`, tests, `main.go`.
- `GET /api/triage/runbooks` (admin), `POST /api/triage/runbooks/{id}/run` (admin, one run at a time,
  `keyedMutex` per router) returning a run id; `GET /api/triage/runs/{id}` for progress (memory only,
  expires after 10 min; audit `triage.run` with runbook id + verdict code only).
- Runbook ids: `internet_down`, `wifi_drops`, `device_missing`.
- Typed checks (each a Go func with fixed command and `context.WithTimeout` 10 s; no input in the command):
  `routeDump` (`ubus call network.interface dump`, pick the interface with the default route, A22),
  `pingFixed` (fixed public address, `-c 3 -W 2`), `dnsFixed` (fixed name via device resolver),
  `tcpReach(addr)` server side to an inventory address (validated private IP).
- `internet_down` verdict: public ping + DNS together. A failed gateway ping alone is not a verdict
  (PPPoE gateways often drop ping). APs have no WAN: run only on role `router`.
- `device_missing`: TCP to the device; "not answering, check power and cable" in plain words.
- `wifi_drops`: reuse S7a rules over the whole home.
Never store raw output. Tests with a fake device session.

## S7d. Runbooks UI

"Something's wrong?" on Home → pick symptom (kit `Segmented`, see 0.3) → steps
appear one by one (`Stepper`) → verdict `Callout` + one action. UI rules 0.3.

---

## S3a. Home score (read-only, data study)

**Why.** A3-A5: storage has no per-radio history; 6 h before/after is noise. Before any trial,
watch a whole-home score for a week.
**Files** new `cmd/openmanage/wifi_score.go`, tests, `main.go`.
`GET /api/wifi/score?days=14` (admin, operator): one row per day:
```go
type dayScore struct { Day time.Time; ClientHours float64; BadHoursPct, PingPongPer100, DropsPer100, Score float64; Enough bool }
```
- `bad hours` = connected client-hours with median < -72 dBm (from `wifi_signal_hourly` histogram).
- drops counted only when the client returns within 5 min; ping-pong as the advisor counts it.
- `Score = 1.0*BadHoursPct + 0.5*PingPongPer100 + 0.5*DropsPer100`. `Enough = ClientHours >= 50`.
- Per home, not per radio. No writes.
UI: a small `DataTable` in a `Disclosure` "Wi-Fi score (test)" on the Wi-Fi page. Nothing else.
Done when: tests on synthetic rows; one week of his real data reviewed by Nishant (D4) before S3b.

## S3b-S3d. Trials — BLOCKED (D4, a week of S3a data)

Build only after D4. Use updateplan G3 with these fixes already decided:
channel first (power only for fixed-value radios); compare the same clock hours on earlier days;
trial ≥ 24 h; ≥ 50 client-hours; ignore the first poll after apply and after revert; revert only on
a clear worsening (≥ 10 %), else keep; compare only the trialled option for "changed elsewhere" (A14);
auto channel and optimize skip a radio under trial (A13). Slices: S3b table + job + keep/revert API
[review]; S3c start-from-optimize-item; S3d banner + history UI. Write a fresh slice spec in this
file before S3b starts.

---

## S4a. Weekly digest

**Files** migration (digest columns on `monitoring_settings`, as updateplan G4), new `digest.go`,
tests; Settings → Checks UI: `Toggle` + weekday and hour pickers (kit `Select`, see 0.3).
- `maybeSendDigest(ctx)` called from `monitoring.go` next to `maybeRunAutoChannel` (`:283`);
  claim with `UPDATE ... SET digest_last_sent_at=NOW() WHERE digest_enabled AND (digest_last_sent_at IS NULL OR digest_last_sent_at < NOW()-INTERVAL '6 days') AND <weekday/hour match> RETURNING`.
- Text from the attention feed (top 5 non-setup items), optimize runs of the week, auto-channel
  changes. Plain text, no secrets, sent to the configured alert destination.
- Hour uses the server clock. Show "Server time now: <time> (<TZ>)" next to the setting; document
  `TZ` in `.env.example` and compose docs (A16).

## S4b. Autopilot notify rules — BLOCKED (S3d)

Notify only (D5): rules raise attention items and digest lines; they never write to a device.

---

## S6a-S6b. Guest VLAN wizard — BLOCKED

Blocked until VLAN router/AP/SSID applies pass on the hardware lab (spare router + AX23,
`docs/lab-setup.md`). VLAN-only (D6): no VLAN-capable router → refuse and offer S6c instead. Spec fixes to carry (A6, A24, A25):
- Steps: router → path test (V3) → each AP → SSIDs. No SSID step before a passed path test.
- Per AP from the live topology read: on the router → go; behind a switch → stop, show the
  lab-tested switch steps (#416), require a passed path test; wireless backhaul → skip and list it.
  `device_uplinks.kind` is auto/router/switch only; do not invent `uplink_kind`.
- Isolation gate: separate zone, no forward to LAN, SSID `isolate=1`, guest cannot reach router
  admin or OpenManage, DNS reaches the chosen resolver (LAN AdGuard needs a pinhole).
- Passphrase sealed; wiped on `applied`, `failed`, `expired`.
Write the full slice spec here before S6a starts.

## S6c. Share guest QR codes (existing guest network)

**Goal (D6).** A newbie with a guest network already on the APs can set up and share a new guest
QR code in one flow, without VLANs. Reuses built features only: guest network list
(`GET /api/guest-wifi`), per-guest pass keys (`/api/devices/{id}/guest-pass-keys`), QR
(`/guest-wifi/{section}/qr.svg`) and send (`/guest-wifi/{section}/send`), routes `main.go:337-362`.
No new backend unless a step below says so. No SSID or main passphrase change.

**Branch** `feat/guest-share-flow`. **Files** new `web/src/components/guest/ShareGuestFlow.tsx`,
`guest/useShareGuest.ts`; `GuestWifiPage.tsx` gets one primary button "Share guest Wi-Fi" + mount only.

Flow (one card per step, `Stepper` on top):
1. Pick network: guest groups from `/api/guest-wifi`. None → `EmptyState` "No guest network yet" with
   "Create guest network" (S6a when built; until then link to `/network/plan`, deep link works in simple mode).
2. Choose what to share: `Segmented` "Shared password" (existing QR, no device write) or
   "Personal pass" (new guest pass key, has an expiry `Select`: 1 day, 7 days, 30 days).
   A personal pass reloads the guest radio's key file: show the disconnect notice from `outcomes.ts`
   and require the ack `Checkbox` only if the existing pass-key API says the change reloads the radio
   (check its response/handler before building; if unclear, STOP and ask).
3. Show the QR (`qr.svg`) large, with SSID text under it and "Print" / "Download" buttons.
4. Send (optional): pick a configured chat destination and send via the existing send endpoint.
   No destination → `Callout` "Add a chat destination in Settings to send codes" with link.
5. Done: closure line "Shared. Guests scan the code to join." Personal pass shows its expiry and a
   "Remove pass" action in a `Menu` (`ConfirmDialog` first).
Never show a passphrase in text after creation except inside the QR and once at creation.
Four states per step; UI rules 0.3; demo data for every call.

Done when: screenshots per step (desktop + phone, both themes); axe clean; UI checklist; manual run
on the demo, and on the AX23 guest network only after Nishant OKs that test (it writes a pass key).

## S9. Presets, replace/retire — later

Not specified yet. Retire must say "credential not revoked" when the device is unreachable (A27).
