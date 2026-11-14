# OpenManage update plan — guided network care for non-experts

Status: draft for review, 2026-11-12. Roadmap entry: pillar 11, Section 17 in [plan.md](../plan.md).
Owner: Nishant. Implementers: any coding agent following [AGENTS.md](../AGENTS.md) and, for any UI work,
[UIDesignPrinciples.md](../UIDesignPrinciples.md).
Target: after the current VLAN verification work, delivered in small PRs from Section 6.

> **Building a slice?** Use [updateplan-build.md](updateplan-build.md): step-by-step PR slices
> (files, signatures, tests, done-when, STOP rules) and the decisions still open.
>
> **How to use this file.** It is the implementation contract for pillar 11: read Sections 2-3
> before proposing a shortcut, and keep the per-workstream data model, API and acceptance criteria
> in sync with what is built. Update the status table at the end of this file and the pillar row in
> `plan.md` as PRs land. Nothing here overrides `AGENTS.md`.

---

## 0. How to read this document

- **Section 2** is the current-state inventory the plan is built on; do not duplicate those features.
- **Section 3** is the feasibility verdict per idea, with the exact files/tables to reuse.
- **Section 5** is the implementation spec, one workstream per user outcome. Names G1-G9 are local to this pillar; pillar 7 uses W1-W4. Each workstream lists data model, API, server/UI files, jobs, safety, tests and acceptance criteria.
- **Section 6** is the delivery order: small, single-purpose PRs with dependencies.
- Anything marked **P0/P1/P2** is priority; **S/M/L** is effort.
- The plan assumes the existing rules in `AGENTS.md`: typed operations only, no arbitrary shell, user-started changes, secrets never logged, additive migrations, real-device evidence before claiming a device feature verified.

## 1. Problem and goal

LuCI is a per-device configuration surface for someone who already knows which knob to turn. The app already manages the fleet and the safe-change layer, but the **advice is scattered** across Wi-Fi, Map, Checks, Addresses and Firmware, and it is written in expert terms. A newbie still has to understand roaming, channels, power, VLANs and DHCP to act on it.

Goal: **the app owns the expertise**. The default path is an outcome ("make my Wi-Fi faster and more stable"), with one plain-language explanation, one confirmation, measurable verification and an easy undo. Experts keep every knob, but behind an explicit advanced path.

Success looks like:

- A non-expert can answer "is anything wrong?", "what will this change do to my devices?", and "did it help?" without opening LuCI or a wiki.
- No new lockout class: nothing in this plan changes SSIDs, passphrases, management addresses, firewall or VLANs automatically.
- Every automatic action is opt-in, bounded, audited and reversible.

## 2. Current-state inventory (reuse, do not rebuild)

| Area | Already built | Evidence |
|---|---|---|
| Safe change engine | preview, stale guard, baseline snapshot, 60 s rollback, fresh read-back, confirm, undo, audit | `vlan_apply.go`, `dhcp_reservation_changes.go`, `/api/devices/{id}/config-change-batches` |
| Per-client data | client identity, per-AP signals, placement confidence, room, roam/connect/disconnect events, hourly signal summaries | `wifi_clients`, `wifi_client_state`, `wifi_client_signals`, `wifi_client_events`, `wifi_signal_hourly` |
| Room calibration | per-room fingerprints (device → smoothed dBm), ready state, client room estimate | `wifi_room_samples`, `wifi_calibration.go` |
| Wi-Fi advisor | sticky clients, weak coverage, AP overlap, ping-pong, channel clash; evidence with figures | `wifi_advisor.go`, `GET /api/wifi/advisor` |
| Advisor apply | radio plan (power/channel) built from advisor output | `wifi_advisor_apply.go`, `GET /api/wifi/advisor/radio-plan` |
| Auto channel | opt-in, acknowledgement, quiet hours, stability memory, cost before/after, change history, revert, hourly cycle via the monitoring loop | `wifi_auto_channel_settings`, `wifi_channel_state`, `wifi_channel_changes`, `auto_channel_run.go` |
| Roaming / profiles | roaming profile, learned roaming, shared Wi-Fi keys, passphrase writes | `roaming_profile*.go`, `shared_settings*`, `shared_wifi_*` |
| Best-practice checks | findings, dismissals, one-click fixes, undo | `best_practice*.go`, `best_practice_dismissals` |
| Monitoring and alerts | device health poll, snapshots, backups, ntfy/Gotify/chat destinations | `monitoring.go`, `alert_webhook.go`, `chat_destinations` |
| Floor plan | rooms, placements, image, calibration, client dots | `floor_plan`, `floor_plan_image`, Map page |
| Guest | QR for existing guest network, pass keys, bot, guest pattern | `guest_wifi_qr.go`, `guest_pass_keys.go`, `guest_bot.go` |
| VLAN applies | guest preset plan, router/AP/SSID applies with undo | `vlan_plan.go`, `vlan_apply.go`, `vlan_ap_apply.go`, `vlan_ssid.go` |
| Search | top bar covers pages and devices only | `GlobalSearch.tsx` |
| Preferences | UI theme client-side; no per-user server preferences | `web/src`, `users` table |
| Periodic jobs | monitoring loop is the scheduler; DB slot claiming prevents double runs | `main.go` (`monitorLoop`), `maybeRunAutoChannel` |

Known gaps this plan addresses (verified in code; the app has no per-device write lock beyond the device refusing a second apply): no unified attention feed, no combined optimize flow, no trial/evaluate/revert loop beyond the 60 s apply, no per-room coverage verdict, no guest-network creation UI, no client verdict endpoint, no symptom runbooks, no simple mode, no per-user preferences, no i18n.

## 3. Feasibility summary

| # | Idea | Verdict | Reuse | New pieces | Effort | Risk |
|---|---|---|---|---|---|---|
| G1 | Attention feed + Home | Feasible now | health, drift, best practice, firmware, IPAM, advisor, monitoring | `GET /api/attention`, dismissals, Home card | S–M | Low |
| G2 | Combined "Make my Wi-Fi better" | Feasible now | advisor + radio plan, roaming profile, auto-channel preview, best practice, batch engine | run/items tables, orchestration endpoint, apply UI | M | Medium (multi-device orchestration) |
| G3 | Trial-and-keep | Feasible; highest complexity | auto-channel change/revert, batches, `wifi_signal_hourly`, `wifi_client_events` | trials table, evaluation job, thresholds, UI | M–L | Medium (metric noise) |
| G4 | Autopilot + weekly digest | Feasible after G3 | auto-channel settings/loop, `ipam_auto_rules` pattern, alert destinations | rule table, more actions, digest settings/job | M–L | Medium–high (autonomy) |
| G5 | Coverage and placement | Feasible now, read-only | `wifi_room_samples` fingerprints, `wifi_client_state`, floor plan rooms/placements | aggregation endpoint, map overlay, hints | M | Low |
| G6 | Guest Wi-Fi wizard | Feasible with limits | V2 guest plan, V4/V5a/V5b applies, sealed passphrases, guest pattern | wizard run/step tables, composite preview/apply, readiness gates | M | Medium (isolation, AP wiring) |
| G7 | Client verdict + runbooks | Feasible now | client data, leases/usage, IPAM, topology, typed device ops | diagnosis endpoint, 3 runbooks, UI | M–L | Medium (typed checks) |
| G8 | Simple mode + outcome wording | Feasible now | nav model, risk flags, existing help text | per-user pref, nav filtering, copy pass | S–M | Low |
| G9 | Whole-home presets, replace/retire | Feasible | plan models, template copy, address moves, backups | preset composer, replace/retire run | M | Medium |
| — | i18n | Feasible but large | none | string extraction + library + server message keys | L | Low risk, high cost |

Recommended order: G1 → G8 (simple mode) → G2 → G3 → G5 → G6 → G7 → G4 → G9 → i18n.

---

## 4. Principles and non-goals

**Principles**

1. Outcomes over knobs: every proposal says what the user will notice, not which UCI option changes.
2. Evidence or silence: no recommendation without the data behind it, a time window and a confidence.
3. Safe by construction: reuse the Section 3 workflow; no new write path; every automatic action is opt-in, bounded, audited, reversible.
4. Never touch identity or reachability automatically: no SSID, encryption, passphrase, management address, firewall zone, VLAN or firmware change in G2–G4.
5. Built features stay: simple mode hides, it does not remove.
6. Experts are not punished: every hidden page is reachable via Advanced, and every preview can show the exact UCI diff.

**Non-goals**

- No client kicks or forced disconnects; steering stays advisory (power/roaming helpers only).
- No captive portal, cloud dependency, device agent, or arbitrary shell/Ansible-style automation.
- No parental controls / internet pause in this pillar (separate product decision).
- No coverage heatmap interpolation in v1; per-room verdicts first.
- No guarantee for wireless-backhaul APs in the guest wizard (V10 remains a prerequisite).

---

## 5. Workstreams

### G1. Attention feed and Home (P0, S–M)

**Outcome.** One ranked list answers "is anything wrong?" across the fleet, in plain words, with a fix or a link.

**Scope**

- New `attention` package: compute suggestions from stored data only (no live SSH), one item per problem.
- Home card replaces the current list (Home.tsx builds issues from devices, shows six); the existing items become sources.
- Dismiss/restore per item, with an expiry (for "note" items only).
- Best-practice items keep using `best_practice_dismissals` (per device, global; migration 040), so the feed does not hide or un-hide them separately.
- Filter sources by role: best-practice findings need the config-export role today, so read-only users must not see them.
- Sources that need opt-in data (monitoring, snapshots, client tracking) show "can't check yet, turn on X" above the list, not "Nothing needs you".

**Sources (each maps to an existing query)**

| Source | Check | Severity |
|---|---|---|
| devices | offline / degraded / never reached | warning |
| drift | `config_drift` (snapshots) | warning |
| best practice | findings not dismissed | warning/note |
| firmware | release available vs device firmware | note |
| IPAM | conflicts, pool exhausted, stale reservations rule paused | warning |
| advisor | sticky clients, AP overlap, ping-pong | warning/note |
| backups | no recent backup / stale | warning |
| trials | trial awaiting decision (G3) | warning |
| autopilot | paused after a failure (G4) | warning |
| setup | encryption key missing, no router role, monitoring off | note |

**Data model** (migration `075_attention.sql`; adjust number to the current max)

```sql
CREATE TABLE IF NOT EXISTS attention_dismissals (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    item_key TEXT NOT NULL CHECK (char_length(item_key) BETWEEN 1 AND 200),
    dismissed_until TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, item_key)
);
```

**API**

- `GET /api/attention` — admin/operator/read-only; returns items sorted by severity, then age:
  `{items:[{key,severity,source,title,detail,devices:[{id,name}],evidence:{from,to,figures},action:{kind:"navigate"|"preview",path},dismissible}]}`.
  Cache in memory for 30 s keyed by nothing (same for all users); dismissed filtering is per user.
- `POST /api/attention/{key}/dismiss` body `{days:1..30}`; `DELETE` restores. Admin/operator.

**Server files:** `attention.go`, `attention_sources.go`, `attention_test.go`, route lines in `main.go`.
**UI:** `Home.tsx` uses the endpoint; new `AttentionCard.tsx`; empty state "Nothing needs you right now."

**Safety:** read-only. No secrets in item text; MACs masked; do not include configuration values that redaction would hide.

**Tests:** unit tests for ranking and dismissal expiry; DB test for per-user dismissals; `ui-nav-test.mjs` still passes; Home demo fixture in `web/src/demo.ts`.

**Acceptance:** with a test fleet (one offline, one drifted, one outdated, one IPAM conflict), the feed shows exactly those four, in the order severity then age (so the IPAM conflict and the offline device, both warnings, come before the outdated firmware note), each with a working action; dismissing hides one for that user only.

---

### G2. Combined "Make my Wi-Fi better" (P0, M)

**Outcome.** One action collects low-risk Wi-Fi advice, explains it in outcomes, and applies it device by device with the normal rollback.

**Scope**

- Compose existing sources: advisor radio plan (channel; power only where a fixed value exists, see note), roaming profile changes, auto-channel preview (channel). No existing source yields width; it is new logic and is out of v1.
- Power note: OpenWrt's default is automatic power (`txpower` unset or 0). The advisor skips such radios, so power advice is empty on a default fleet. Read live power (typed read) before proposing it.
- Never include SSID/passphrase, VLAN, firewall, management address or firmware.
- Every item restarts a radio and drops its clients, so every item is `disconnect` risk. Nothing is pre-selected. One reconnect acknowledgement covers the run, as roaming runs already do (`roaming_profile_runs.go`).

**Data model** (migration `076_wifi_optimize.sql`)

```sql
CREATE TABLE IF NOT EXISTS wifi_optimize_runs (
    id BIGSERIAL PRIMARY KEY,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    status TEXT NOT NULL CHECK (status IN ('previewed','applying','applied','partially_applied','failed','undone','expired')),
    options JSONB NOT NULL DEFAULT '{}',      -- include[], allow_dfs, devices[]
    summary TEXT NOT NULL DEFAULT '' CHECK (char_length(summary) <= 4000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    applied_at TIMESTAMPTZ,
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 4000)
);
CREATE TABLE IF NOT EXISTS wifi_optimize_items (
    id BIGSERIAL PRIMARY KEY,
    run_id BIGINT NOT NULL REFERENCES wifi_optimize_runs(id) ON DELETE CASCADE,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('power','channel','width','roaming')),
    title TEXT NOT NULL,
    changes JSONB NOT NULL,                    -- configChange[] (no secrets)
    batch_id BIGINT,                           -- existing config-change batch, if previewed
    status TEXT NOT NULL CHECK (status IN ('planned','applying','applied','failed','skipped','undone')),
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 1024),
    UNIQUE (run_id, device_id, kind)
);
```

**API**

- `POST /api/wifi/optimize/preview` body `{devices?:[uuid], include?:["power","roaming","channel","width"], allow_dfs?:bool}` → creates a run `previewed`, returns per-item outcome text, risk (always `disconnect` for wireless items; the code marks every wireless field disruptive), evidence and the exact `configChange[]`; expires in 10 min.
- `POST /api/wifi/optimize/{id}/apply` body `{items?:[id], acknowledge_disruption:true}` → applies one AP at a time, stop on first failure; each item uses the existing batch engine; records per-item status.
- `GET /api/wifi/optimize` / `GET /api/wifi/optimize/{id}` — history and status.
- `POST /api/wifi/optimize/{id}/undo` — reverses applied items in reverse order using each batch's undo.

**Orchestration rules**

- Before the first write, re-read every selected device and check its digest. If any changed since preview, refuse the whole run. After the first write, the run no longer refuses: a changed or unreachable device is `skipped`, an apply failure stops the run.
- All items for one device are one batch; split when the batch engine's four-section cap would be exceeded, sequentially.
- Apply one AP at a time for any wireless change, and wait for it to return and clients to reconnect before the next. Two restarting together can take most of a home offline.
- There is no app-wide per-device lock today. Add a one-live index for optimize runs (as in migration 067) and rely on the device refusing a second apply.

**UI:** `OptimizeWifi.tsx` panel on Wi-Fi page and a card on Home ("Make my Wi-Fi better"); item checkboxes with outcome text; result view with per-device status and Undo.

**Tests:** unit tests for item selection and risk labelling; `wifi_optimize_test.go` for ordering/stop rules; DB test for run state; lab scenario for orchestration, stop rules and undo through the rollback shim (the lab OpenWrt has no radio, see `scripts/openwrt-lab-test.sh`); radio effects on the hardware lab (spare router plus AX23); demo data.

**Acceptance:** with the rollback shim (orchestration) and on the hardware lab (radio effect), a preview lists channel, roaming and fixed-value power proposals with evidence, none pre-ticked; applying changes only the ticked items, one AP at a time; a mid-run failure leaves earlier devices applied with per-device undo, later devices untouched; undo restores the original values.

---

### G3. Trial-and-keep (P0, M–L)

**Outcome.** A tuning change is applied as a timed experiment: measure, keep if it helps, revert automatically if it does not, and say which happened.

**Scope (v1)**

- Kinds: `channel` (reuse the auto-channel change/revert machinery) and `power` (single AP, one radio).
- One active trial per device and radio; at most two concurrent trials fleet-wide.
- Trial length 24 h, minimum about 50 connected client-hours before judging; one 24 h extension if data is thin. Figures are provisional until a lab week of data confirms the thresholds (open decision 1).
- No trial of SSID/passphrase/VLAN/firewall/management/firmware/width in v1.

**Measurement (existing data only)**

Storage has no per-radio history: `wifi_signal_hourly` and `wifi_client_events` are keyed by client and device only, and `wifi_client_signals` keeps only the latest value. v1 therefore judges the whole home, per client, and needs a band/radio column (own migration) before a per-radio verdict. Compare the trial window with the same clock hours on earlier days (24 h+ trial), not the 6 h before apply, because evening and night load differ.

- `bad_client_hours`: connected client-hours with smoothed signal below `-72 dBm` (from `wifi_signal_hourly` histogram / `wifi_client_signals`).
- `roams` and `ping_pong` roams (from `wifi_client_events`, using the advisor's window).
- `disconnects` per connected client-hour. Count a disconnect only if the client reappears within a few minutes; a phone asleep or out of the house is not a disconnect. Ignore the first poll after each apply and revert.
- Optional throughput delta from `usage_client_hourly` when tracking is on; never required.

Composite score per 100 client-hours: `+1.0 * bad_client_hours% + 0.5 * ping_pong_per_100ch + 0.5 * disconnects_per_100ch`.
Verdict rules: improve if score drops ≥8% and absolute bad-hours drop; worsen if it rises ≥10%; otherwise neutral. Auto-revert costs a second drop of every client, so revert only on a clear worsening. Inconclusive after extension → **keep** (avoid churn) and label "no clear change".

**Data model** (migration `077_wifi_trials.sql`)

```sql
CREATE TABLE IF NOT EXISTS wifi_trials (
    id BIGSERIAL PRIMARY KEY,
    run_id BIGINT REFERENCES wifi_optimize_runs(id) ON DELETE SET NULL,
    device_id UUID NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    radio TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('channel','power')),
    from_value TEXT NOT NULL,
    to_value TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('running','kept','reverted','failed','cancelled')),
    baseline JSONB NOT NULL DEFAULT '{}',
    result JSONB NOT NULL DEFAULT '{}',
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    evaluate_at TIMESTAMPTZ NOT NULL,
    extended BOOLEAN NOT NULL DEFAULT FALSE,
    finished_at TIMESTAMPTZ,
    revert_ref BIGINT,                          -- wifi_channel_changes.id or config batch id
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 1024)
);
CREATE UNIQUE INDEX IF NOT EXISTS wifi_trials_one_live
    ON wifi_trials (device_id, radio) WHERE status='running';
```

**API**

- `POST /api/wifi/trials` body `{run_id, item_id}` or `{device_id, radio, kind, value, acknowledge_disruption}` — starts a trial; the apply uses the existing path.
- `GET /api/wifi/trials` (+ `/{id}`) — active and recent, with baseline/trial figures.
- `POST /api/wifi/trials/{id}/keep` and `.../revert` — manual early decision; admin.
- `POST /api/wifi/trials/{id}/cancel` — revert and mark cancelled.

**Job:** `maybeEvaluateTrials` called from `monitorLoop` each pass; claim the due trial in SQL (`UPDATE ... WHERE status='running' AND evaluate_at<=NOW() ... RETURNING`) so a second instance cannot double-evaluate; run the revert in the background with the normal timeout budget.

**Safety**

- The trial stores the exact inverse before applying; a failed apply marks the trial failed and leaves the device as the normal rollback left it.
- Auto-revert uses the same typed path and is audited as `wifi.trial.revert`.
- If the trialled option changed outside OpenManage during the trial (compare that option only, not the whole device), do not revert; mark failed with a plain explanation.
- Auto channel and autopilot skip any radio that has a running trial.
- No trial while another change or trial is running on the device.

**UI:** `TrialBanner.tsx` at the top of Wi-Fi/Home: "Trying channel 44 on Living room AP — improves? keeping until 18:30" with Keep now / Revert. Trial history table with before/after charts (reuse Usage chart primitives if suitable).

**Tests:** unit tests for the score and verdict thresholds (synthetic rows); DB test for one-live-trial index and claiming; orchestration in the lab with the shim; a real radio trial on the hardware lab, since the lab has no radio; clock-injection for `evaluate_at`.

**Acceptance:** starting a channel trial (power only on a radio with a fixed value) records the inverse, the UI shows it, a deliberately worse synthetic result auto-reverts and the device returns to the old value, a better result keeps it, and no trial can start while another write is running.

---

### G4. Opt-in Wi-Fi autopilot and weekly digest (P1, M–L; after G3)

**Outcome.** "Keep my Wi-Fi healthy" runs the same bounded actions on a schedule, with quiet hours, caps, a pause switch and a weekly plain-language report.

**Scope**

- Rule kinds: `channel` (existing auto-channel settings, not a new table), `power` (reduce only, floor 6 dBm, total cut capped at 6 dB from the starting value, step back up allowed, requires advisor overlap evidence), `notify` (digest-only). `roaming_refresh` is notify-only: the user applies it, because it restarts radios and can fight a manual change.
- Hard limits: max two device writes per cycle, at most one radio change per radio per 24 h, quiet hours, no action while any change runs, pause on any failed apply, daily cap, audit every action.
- No SSID/passphrase/VLAN/firewall/management firmware in autopilot, ever.
- Quiet hours and the digest hour use the server's `TZ`. Compose does not set it, so the default is UTC; document `TZ` and show the server time next to these settings.
- Weekly digest goes to the configured alert destination (ntfy/Gotify/chat); plain text only, no secrets.

**Data model** (migration `078_wifi_autopilot.sql`)

```sql
CREATE TABLE IF NOT EXISTS wifi_auto_rules (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('power','notify')),  -- channel stays in wifi_auto_channel_settings
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    scope JSONB NOT NULL DEFAULT '{}',        -- device ids, roles, bands
    limits JSONB NOT NULL DEFAULT '{}',       -- max_per_day, min_evidence_hours, cooldown_hours
    acknowledged_by UUID REFERENCES users(id) ON DELETE SET NULL,
    acknowledged_at TIMESTAMPTZ,
    last_run_at TIMESTAMPTZ,
    paused_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE monitoring_settings
    ADD COLUMN IF NOT EXISTS digest_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS digest_weekday SMALLINT NOT NULL DEFAULT 1 CHECK (digest_weekday BETWEEN 0 AND 6),
    ADD COLUMN IF NOT EXISTS digest_hour SMALLINT NOT NULL DEFAULT 8 CHECK (digest_hour BETWEEN 0 AND 23),
    ADD COLUMN IF NOT EXISTS digest_last_sent_at TIMESTAMPTZ;
```

**API**

- `GET/PUT /api/wifi/autopilot` — settings + rules + acknowledgement (single admin view).
- `POST /api/wifi/autopilot/pause` / `resume` — kill switch.
- `GET /api/wifi/autopilot/history` — actions with outcome and links to trial/change rows.
- `GET/PUT /api/monitoring/settings` gains the digest fields (same handler).

**Job:** `maybeRunAutopilot` in `monitorLoop`, after auto-channel; claim per rule in SQL; reuse `runAutoChannelCycle` for channel and the G3 trial evaluator for power (a power action with a built-in trial is the safe default). Digest: `maybeSendDigest` weekly, claims `digest_last_sent_at`, composes from attention + trials + autopilot + firmware + monitoring.

**UI:** `AutopilotSettings.tsx` on Wi-Fi page with explicit acknowledgement text, quiet hours, caps, pause; digest settings on Settings → Monitoring.

**Safety:** pause on any failure; every action stores its inverse; no action while a user change is running; rate limits enforced in SQL, not memory.

**Tests:** rule claiming and caps; digest composition snapshot; lab run with autopilot off by default; test that enabling without acknowledgement is refused; test that a failed apply pauses the rule.

**Acceptance:** with autopilot on and a synthetic congestion case, at most one channel change happens per radio per day, quiet hours are respected, a forced failure pauses the rule and shows why, and the digest arrives once per week with the actions and any decisions needed.

---

### G5. Coverage and placement (P0, M, read-only)

**Outcome.** A non-expert can see which rooms are well covered and whether to move or add an AP, without reading signal tables.

**Scope**

- Per-room verdict from calibration fingerprints and live client signals; no interpolation heatmap in v1.
- Placement hints: rooms with no AP above a threshold; APs that are the sole weak cover for many rooms; camera/IoT clients pinned far from their AP.
- Uses existing floor plan rooms and AP placements.

**Inputs**

- `wifi_room_samples.signals` (deviceID → smoothed dBm per calibration sample).
- `wifi_client_state` (`est_device_id`, `est_room_id`, confidence) and `wifi_clients`.
- `wifi_signal_hourly` for recency/volume.
- `floor_plan.layout` rooms and placements.

**Algorithm (v1)**

1. For each room, aggregate the latest up to 20 calibration samples per AP: median dBm per AP.
2. Verdict per room: good ≥ -60, fair -60..-67, weak -67..-75, none < -75 or no AP.
3. Room coverage uses the best AP; "no strong AP" when the best is weak. A missing reading is unknown, not weak: an AP that heard nothing from the calibrating phone is not a coverage gap.
4. Hints: a room weak from every AP → "consider an AP near <room>"; an AP that is best for ≥N rooms but weak in most → "move closer"; rooms with no samples → "calibrate this room" (link to Room calibration).
5. Never claims precision: show "based on N samples from <date>". Samples are what each AP hears from the calibrating phone, which is weaker than the reverse and mixes bands. Label "estimate from <phone>". Do not advise "add an AP" from one phone's samples.

**API**

- `GET /api/wifi/coverage` — admin/operator/read-only; returns rooms with verdicts, per-AP dBm, sample counts, hints, and a `stale` flag.
- No writes, no table changes.

**UI:** coverage toggle on the Map page; rooms tinted by verdict (theme variables, not raw colors), legend, side panel per room with the numbers behind the verdict and a "Calibrate" link.

**Tests:** unit tests for aggregation/verdict thresholds with synthetic samples; empty/stale states; Map page smoke test; demo coverage data.

**Acceptance:** on the lab floor plan with calibration samples, each room shows a verdict and the numbers behind it; a room with no samples says so and links to calibration; no network call writes anything.

---

### G6. Guest Wi-Fi creation wizard (P1, M)

**Outcome.** "Create guest Wi-Fi" produces an isolated guest network with one QR code, without the user learning VLANs or firewall zones.

**Scope and readiness gates**

- Requires a router role and a VLAN-capable router (V1/V2); otherwise the wizard refuses and links to the existing VLAN guest plan with an explanation.
- The steps are router, path test, APs, SSIDs. The path test (V3) runs before any SSID is created.
- Per AP, decide from the live V1 topology read (`device_uplinks.kind` is only auto/router/switch and does not say wired or wireless): AP on the router: continue. AP behind a switch: stop and show the tested switch steps (#416), then require a passed path test (V3) before its SSID step. Wireless-backhaul AP: skip and list it (V10 needed).
- Reuses: V2 guest preset plan, V4 router apply, V5a AP apply, V5b SSID apply, sealed passphrase handling, guest QR.
- Does not modify existing SSIDs or passphrases; does not remove anything on failure.

**Data model** (migration `079_guest_wizard.sql`). The passphrase column is wiped when the run reaches `applied`, `failed` or `expired`.

```sql
CREATE TABLE IF NOT EXISTS guest_network_runs (
    id BIGSERIAL PRIMARY KEY,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    status TEXT NOT NULL CHECK (status IN ('previewed','applying','applied','partially_applied','failed','undone','expired')),
    vlan_id INTEGER NOT NULL,
    ssid TEXT NOT NULL,
    passphrase_sealed BYTEA,                   -- sealed; never returned after creation
    steps JSONB NOT NULL,                      -- [{kind,device_id,ref,status,detail}]
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ,
    detail TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 4000)
);
```

**API**

- `POST /api/guest-network/preview` body `{ssid?, passphrase?, include_aps?:[uuid]}` → readiness findings + ordered steps, each with the underlying preview (`vlan_apply`, `vlan_ap_apply`, `vlan_ssid`) and the generated passphrase shown **once** if generated.
- `POST /api/guest-network/{id}/apply` body `{acknowledge_disruption:true}` → applies steps in order (router → APs → SSIDs), stops on first failure, records per-step status.
- `POST /api/guest-network/{id}/undo` → reverse order.
- `GET /api/guest-network` / `{id}` — status/history (no passphrase).

**Isolation check (must be automated):** the router preview must create the guest zone with no forwarding to LAN/admin and the plan's pinholes only; the wizard must refuse to proceed if the plan does not include a separated interface/zone. Also check: the guest SSID has client isolation on; guests cannot reach the router admin page or OpenManage; DNS reaches the chosen resolver (a LAN AdGuard needs a pinhole or the router's DNS).

**Tests:** unit tests for readiness refusals (no router, wireless AP, existing guest); DB test for run state and secret wipe; hardware-lab end-to-end: create, join from a test client, verify internet works and LAN/OpenManage do not, undo and verify removal; assert no passphrase in logs/audit/DB outside the sealed column.

**Acceptance:** on the hardware lab (a wired AX23 behind the router, plus a path-test pass), the wizard creates the guest network in one flow, the QR works, a guest cannot reach the LAN, and undo removes every step with a clear report.

---

### G7. Client verdict and symptom runbooks (P1, M–L)

**Outcome.** "Why is this device slow / why won't it connect?" gives a plain verdict with evidence, and three common symptoms get guided checks.

**G7a. Client diagnosis (read-only)**

- `GET /api/clients/{id}/diagnosis` (id = the opaque `WifiClient.id`) returns:
  - current AP, room, signal, placement confidence, connected since;
  - 24 h and 7 d roams, ping-pong count, disconnects;
  - lease/reservation state when the client IP is known (from the latest router poll; never a live read);
  - network/VLAN/zone hints from stored plans/snapshots where available;
  - usage bytes if tracking is on;
  - verdicts `[{code,severity,text,evidence,action}]` and one recommended next step.
- Rules are deterministic and tested: far AP while a stronger one was in range; many disconnects; no lease; guest isolation; known sticky type; weak signal for most of the window.
- UI: "Why?" on each client row opens a drawer with the verdict; links to the AP, room and relevant preview.

**G7b. Runbooks**

- `GET /api/triage/runbooks` and `POST /api/triage/{id}/run` (admin only, matching the roles section below), one at a time.
- Runbooks: `internet_down`, `wifi_drops`, `device_missing`. `internet_down` finds the default-route interface from `network.interface dump`, not a fixed `wan` name, and judges on public ping plus DNS together; a failed gateway ping alone is not a verdict, since many PPPoE ISP gateways do not answer ping. Access points have no WAN.
- Checks are typed and bounded: server-side TCP/HTTP to the router, device-side `ubus call network.interface.wan status`, `ubus call system info`, ping to the WAN gateway and one fixed public address with `-c 3 -W 2`, DNS lookup of a fixed name via the device resolver, neighbour/lease tables. No arbitrary targets; validate private IPs; timeout 5–10 s per check.
- Results are shown step by step (SSE or polling like the path test) and end in a verdict plus one safe action (open preview, re-enroll, check the modem).
- Store only an audit event (`triage.run` with runbook id and verdict code), not raw command output.

**Tests:** unit tests for verdict rules with fixture rows; DB test for the diagnosis endpoint; typed-check tests with a fake device; lab run of `device_missing` and `internet_down`; UI smoke for the drawer.

**Acceptance:** a client connected to the far AP gets a verdict naming the closer AP and the evidence; pulling the lab AP's cable makes `device_missing` end with "the device is not answering; check power/port" rather than a raw error; no raw command output is stored.

---

### G8. Simple mode and outcome wording (P0, S–M)

**Outcome.** A new user sees outcomes, not protocol names; an expert can switch to the full UI.

**Scope**

- Per-user server preference `ui_prefs JSONB NOT NULL DEFAULT '{}'` on `users` (migration `080_user_ui_prefs.sql`), API `GET/PUT /api/preferences/ui` body `{simple_mode:bool}`.
- Default: **off** for existing users; the first-run/onboarding can turn it on.
- Nav marks advanced pages (`/network/plan`, `/network/path-test`, `/firmware/software`, `/firmware/packages`, `/firmware/rollouts`) and hides them in simple mode behind "Advanced" in Settings; the device Settings sub-tab "Raw UCI" is hidden but reachable.
- Outcome wording pass: previews and acknowledgement text lead with what the user will notice ("phones reconnect for about 20 seconds"), with the technical detail one click away. Central helpers, no duplicated strings.
- A glossary tooltip for terms that remain (VLAN, DHCP, DFS).

**Not in v1:** i18n (separate, large). Keep strings central so it is feasible later.

**Tests:** API test for the preference; UI test that simple mode hides advanced nav and Advanced restores it; smoke test for the outcome text on the management-address and Wi-Fi previews.

**Acceptance:** enabling simple mode hides the advanced pages but leaves every page reachable via Advanced; no default-path screen shows raw UCI names except inside "Technical details".

---

### G9. Conveniences (P2, M)

**G9a. Whole-home presets.** `POST /api/presets/preview` with `{preset:"apartment"|"house"|"custom", keep_ssids:true}` composes existing models (S1/F1 keys, roaming profile, advisor power, channel width, optional guest) into one preview with per-item opt-in and the normal apply. Reuses G2 run/items tables rather than a new engine.

**G9b. Replace/retire a device.** `POST /api/devices/{id}/replace/preview` (enroll target, template copy, move name/role/room/labels/uplink) and `/apply`; `POST /api/devices/{id}/retire` (revoke credential, mark retired, keep audit). Revoke needs the device reachable; a dead device is retired without a revoke, and the step says so. New `device_replacements` table; never moves the management address silently (uses the pillar 7 W1 address-move flow with typed name).

**Acceptance:** replace an AP on the lab, keep clients working, then retire the old one; logs/audit contain no keys or passphrases.

---

## 6. Delivery order and PR slicing

Build slices and current order (read-only first): [updateplan-build.md](updateplan-build.md) Section 2. The table below is the original design order. Each row is one PR unless marked. Pillar 11 items are numbered G1-G9 here. "Depends" is hard; do not start a PR before its dependency is merged.

| Order | PR | Scope | Depends | Effort |
|---|---|---|---|---|
| 1 | Attention API + tests | `attention.go`, migration, `GET /api/attention`, dismissals | — | S–M |
| 2 | Home attention card | `AttentionCard.tsx`, `Home.tsx`, demo | 1 | S |
| 3 | Simple mode | migration, API, nav filter, Settings toggle | — | S–M |
| 4 | Outcome wording pass | preview/ack strings, glossary | 3 | M |
| 5 | Optimize preview (read-only) | run/items tables, preview endpoint, item selection tests | 1 | M |
| 6 | Optimize apply + undo | apply/undo endpoints, per-device orchestration, UI | 5 | M |
| 7 | Trial backend | trials table, score, evaluation job, keep/revert APIs | 6 | M–L |
| 8 | Trial UI | banner, history, charts | 7 | M |
| 9 | Coverage endpoint | aggregation + hints + tests | — | S–M |
| 10 | Coverage map overlay | Map toggle, room panel | 9 | M |
| 11 | Guest wizard preview | readiness gates, composite preview, run/step tables | — | M |
| 12 | Guest wizard apply/undo | step execution, QR handoff, lab test | 11 | M |
| 13 | Client diagnosis API | diagnosis rules + endpoint + tests | — | M |
| 14 | Client diagnosis UI | drawer + "Why?" links | 13 | S–M |
| 15 | Runbooks v1 | 3 runbooks, typed checks, progress UI | 13 | M–L |
| 16 | Autopilot rules | rule table, cycle, caps, pause | 7 | M–L |
| 17 | Weekly digest | settings columns, digest job, message | 1, 7, 16 | S–M |
| 18 | Presets | composer using optimize runs | 6 | M |
| 19 | Replace/retire | flows + table + lab test | — | M |

Rules for every PR: build real UI (no dead buttons), add demo data, update `docs/api.md` and the relevant doc page, run the lab scenario or say explicitly what was not run, and include the caveat text for server-side-only features.

## 7. Cross-cutting requirements

**Data and migrations**

- Additive, idempotent, numbered after the current maximum (074 at the time of writing; check before branching). Duplicate numbers already exist (031, 063, 066, 068); do not add more.
- Every migration documents old/new app behaviour and what a rollback loses. New tables are unused by an old app; new columns default safely.
- No secret in a new table except sealed values; no MAC in plain text; reuse the keyed client hash.

**Security and privacy**

- Diagnosis/coverage/attention are read-only and must not expose raw MACs, passphrases, keys or raw UCI.
- Trial/optimize/autopilot store only configuration changes, never secrets; audit details carry run ids, device ids, item kinds and outcome codes.
- Runbook checks are typed commands with fixed targets and timeouts; never interpolate user input into a command; validate private addresses; no output persisted.
- Roles: read-only can view attention/coverage/diagnosis; operator can dismiss and run read-only runbooks; admin-only for optimize/trial/autopilot/guest. Runbooks are admin-only (G7b); operator is not allowed to run them.

**Reliability**

- Periodic work is claimed in SQL (`UPDATE ... WHERE due RETURNING`) like `maybeRunAutoChannel`; no in-memory-only scheduling.
- Long requests extend the write deadline like `isAutoChannelLong`; heavy work runs in a goroutine with a bounded context.
- One change per device: reuse the existing locks; never parallelize writes on the same device.

**Product**

- Every automatic action has an acknowledgement, a quiet-hours window where relevant, a cap, a pause, and an undo.
- The first version of each feature must work with tracking off: say what data is missing and link to enable it, rather than showing an empty chart.
- Demo mode must show every new surface with believable data.
- New UI follows [UIDesignPrinciples.md](../UIDesignPrinciples.md): page header and one primary action, progressive disclosure for technical detail, explicit empty/error/loading states, focus handling, and theme tokens only.

**Testing**

- Unit tests for every threshold/verdict; DB tests for state machines and claiming; lab suite scenario for each write feature; UI smoke for each new page; `npm run build`, `go test ./...`, `go vet`, `staticcheck`, `gofmt` as in AGENTS.md.
- Real-device evidence is required before marking a device-facing feature verified; record it in the PR.

## 8. Risks and mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| Trial metrics are noisy; a wrong verdict churns channels | Clients reconnect for no reason | Conservative thresholds, minimum data, default keep on inconclusive, one trial per radio, cooldown |
| Autopilot reduces power into a coverage hole | Weak rooms get worse | Floor 6 dBm, only with advisor overlap evidence, trial-evaluate, auto-revert, weekly digest |
| Combined optimize applies too much at once | Hard to attribute a failure | Per-item opt-in, one AP at a time, stop on first failure, per-device undo, never identity settings |
| Guest wizard creates an isolated-looking but reachable network | Guest can reach the LAN | Automated isolation gate on the plan; refuse without a separated zone; lab assertion from the guest side |
| Runbooks become a shell by the back door | Security review failure | Fixed runbook ids, fixed checks, validated private targets, no output storage |
| Simple mode hides what an expert needs | Support burden | Advanced switch always available, deep links unaffected, docs |
| Coverage verdicts overstate precision | Wrong placement advice | Show sample counts and dates; label "estimate"; no heatmap claims |

## 9. Open decisions

Answered 2026-11-13 (D1-D7 in [updateplan-build.md](updateplan-build.md) Section 1): 2 no power autopilot in v1; 3 VLAN-only wizard plus a separate share-QR flow; 4 on for new installs, existing users can switch it on. 1 waits for a week of home-score data.

1. Trial length and thresholds (24 h+, same clock hours on earlier days, about 50 client-hours) — confirm after one week of the read-only home score (build guide S3a).
2. Should power autopilot be allowed at all, or only trial-and-keep? (Recommend trial only in v1, autopilot later.)
3. Guest wizard: create a guest **VLAN** only, or also support an existing guest zone without VLANs? (Recommend VLAN-only, refuse otherwise.)
4. Simple mode default for brand-new installs (recommend on) vs existing users (recommend off).
5. Does the weekly digest need email, or are ntfy/Gotify enough? (No extra service without a requirement.)
6. i18n timing: after this pillar or in parallel? (Recommend after, with string centralization now.)

## 10. Status tracking

Update this table and the pillar row in `plan.md` when a PR lands. Do not mark a workstream done
without its tests and, for device writes, real-device or lab evidence.

| Workstream | Status | PRs | Evidence / notes |
|---|---|---|---|
| G1 attention feed | Backend + Home card + advisor built | #437, #454, #460 | `GET /api/attention` + per-user dismissals + Home `AttentionCard` + Wi-Fi advisor source; advisor items link to the Wi-Fi page |
| G2 combined optimize | Not started | | |
| G3 trial-and-keep | Not started | | |
| G4 autopilot + digest | Not started | | Blocked by G3 |
| G5 coverage | Not started | | |
| G6 guest wizard | Not started | | Needs VLAN applies verified on hardware |
| G7 client verdict + runbooks | Not started | | |
| G8 simple mode | Simple mode built | #464, #466 | `GET/PUT /api/preferences/ui` + nav filtering, advanced-page notice and Settings toggle; first-run default next |
| G9 presets / replace | Not started | | |

## 11. Definition of done (per workstream)

- [ ] Migration is additive, idempotent, documented for old/new app and rollback loss.
- [ ] API documented in `docs/api.md` with roles and error codes.
- [ ] Unit + DB tests; lab scenario for any device write; UI smoke for new pages.
- [ ] All writes go through the existing change engine; no new direct UCI path.
- [ ] Audit events added; no secret/MAC/raw output in any row, log or response.
- [ ] Feature is off by default (or read-only); acknowledgement, limits, pause and undo exist where it acts.
- [ ] Demo data and empty/missing-data states are implemented.
- [ ] Real-device evidence recorded or explicitly listed as not run.
- [ ] `plan.md` status updated; docs page linked.
