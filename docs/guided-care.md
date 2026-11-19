# Guided network care (pillar 11)

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map)

Design and step-by-step build guide.

Contents:

- [OpenManage update plan — guided network care for non-experts](#openmanage-update-plan--guided-network-care-for-non-experts)
- [Pillar 11 build guide (step by step, for any coding model)](#pillar-11-build-guide-step-by-step-for-any-coding-model)


## OpenManage update plan — guided network care for non-experts

Status: draft for review, 2026-11-12. Roadmap entry: pillar 11, Section 17 in [plan.md](../plan.md).
Owner: Nishant. Implementers: any coding agent following [AGENTS.md](../AGENTS.md) and, for any UI work,
[docs/ui.md](ui.md#development-rules-for-large-complex-ui).
Target: after the current VLAN verification work, delivered in small PRs from Section 6.

> **Building a slice?** Use [the build guide](#pillar-11-build-guide-step-by-step-for-any-coding-model): step-by-step PR slices
> (files, signatures, tests, done-when, STOP rules) and the decisions still open.
>
> **How to use this file.** It is the implementation contract for pillar 11: read Sections 2-3
> before proposing a shortcut, and keep the per-workstream data model, API and acceptance criteria
> in sync with what is built. Update the status table at the end of this file and the pillar row in
> `plan.md` as PRs land. Nothing here overrides `AGENTS.md`.

---

### 0. How to read this document

- **Section 2** is the current-state inventory the plan is built on; do not duplicate those features.
- **Section 3** is the feasibility verdict per idea, with the exact files/tables to reuse.
- **Section 5** is the implementation spec, one workstream per user outcome. Names G1-G9 are local to this pillar; pillar 7 uses W1-W4. Each workstream lists data model, API, server/UI files, jobs, safety, tests and acceptance criteria.
- **Section 6** is the delivery order: small, single-purpose PRs with dependencies.
- Anything marked **P0/P1/P2** is priority; **S/M/L** is effort.
- The plan assumes the existing rules in `AGENTS.md`: typed operations only, no arbitrary shell, user-started changes, secrets never logged, additive migrations, real-device evidence before claiming a device feature verified.

### 1. Problem and goal

LuCI is a per-device configuration surface for someone who already knows which knob to turn. The app already manages the fleet and the safe-change layer, but the **advice is scattered** across Wi-Fi, Map, Checks, Addresses and Firmware, and it is written in expert terms. A newbie still has to understand roaming, channels, power, VLANs and DHCP to act on it.

Goal: **the app owns the expertise**. The default path is an outcome ("make my Wi-Fi faster and more stable"), with one plain-language explanation, one confirmation, measurable verification and an easy undo. Experts keep every knob, but behind an explicit advanced path.

Success looks like:

- A non-expert can answer "is anything wrong?", "what will this change do to my devices?", and "did it help?" without opening LuCI or a wiki.
- No new lockout class: nothing in this plan changes SSIDs, passphrases, management addresses, firewall or VLANs automatically.
- Every automatic action is opt-in, bounded, audited and reversible.

### 2. Current-state inventory (reuse, do not rebuild)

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

### 3. Feasibility summary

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

### 4. Principles and non-goals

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

### 5. Workstreams

#### G1. Attention feed and Home (P0, S–M)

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

#### G2. Combined "Make my Wi-Fi better" (P0, M)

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

#### G3. Trial-and-keep (P0, M–L)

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

#### G4. Opt-in Wi-Fi autopilot and weekly digest (P1, M–L; after G3)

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

#### G5. Coverage and placement (P0, M, read-only)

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

#### G6. Guest Wi-Fi creation wizard (P1, M)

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

#### G7. Client verdict and symptom runbooks (P1, M–L)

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
- **Quality word (planned).** One word per client, good, fair or poor, with the main reason ("far from its access point", "2.4 GHz only", "many retries"), from stored signal, link rates and retries. Retries and rates need `iw dev <if> station dump` added to the client poll and stored in the Clients bucket. Derived, not stored ([device-data](device-data.md) 9.2 rule 5); own formula, thresholds in one place with tests. Simple shows the word only, Expert adds the numbers. Feeds G5 coverage advice. Idea from the [openUF review](ideas/openuf-ideas.md).

**G7b. Runbooks**

- `GET /api/triage/runbooks` and `POST /api/triage/{id}/run` (admin only, matching the roles section below), one at a time.
- Runbooks: `internet_down`, `wifi_drops`, `device_missing`. `internet_down` finds the default-route interface from `network.interface dump`, not a fixed `wan` name, and judges on public ping plus DNS together; a failed gateway ping alone is not a verdict, since many PPPoE ISP gateways do not answer ping. Access points have no WAN.
- Checks are typed and bounded: server-side TCP/HTTP to the router, device-side `ubus call network.interface.wan status`, `ubus call system info`, ping to the WAN gateway and one fixed public address with `-c 3 -W 2`, DNS lookup of a fixed name via the device resolver, neighbour/lease tables. No arbitrary targets; validate private IPs; timeout 5–10 s per check.
- Results are shown step by step (SSE or polling like the path test) and end in a verdict plus one safe action (open preview, re-enroll, check the modem).
- Store only an audit event (`triage.run` with runbook id and verdict code), not raw command output.

**Tests:** unit tests for verdict rules with fixture rows; DB test for the diagnosis endpoint; typed-check tests with a fake device; lab run of `device_missing` and `internet_down`; UI smoke for the drawer.

**Acceptance:** a client connected to the far AP gets a verdict naming the closer AP and the evidence; pulling the lab AP's cable makes `device_missing` end with "the device is not answering; check power/port" rather than a raw error; no raw command output is stored.

---

#### G8. Simple mode and outcome wording (P0, S–M)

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

#### G9. Conveniences (P2, M)

**G9a. Whole-home presets.** `POST /api/presets/preview` with `{preset:"apartment"|"house"|"custom", keep_ssids:true}` composes existing models (S1/F1 keys, roaming profile, advisor power, channel width, optional guest) into one preview with per-item opt-in and the normal apply. Reuses G2 run/items tables rather than a new engine.

**G9b. Replace/retire a device.** `POST /api/devices/{id}/replace/preview` (enroll target, template copy, move name/role/room/labels/uplink) and `/apply`; `POST /api/devices/{id}/retire` (revoke credential, mark retired, keep audit). Revoke needs the device reachable; a dead device is retired without a revoke, and the step says so. New `device_replacements` table; never moves the management address silently (uses the pillar 7 W1 address-move flow with typed name).

**Acceptance:** replace an AP on the lab, keep clients working, then retire the old one; logs/audit contain no keys or passphrases.

---

### 6. Delivery order and PR slicing

Build slices and current order (read-only first): [the build guide](#pillar-11-build-guide-step-by-step-for-any-coding-model) Section 2. The table below is the original design order. Each row is one PR unless marked. Pillar 11 items are numbered G1-G9 here. "Depends" is hard; do not start a PR before its dependency is merged.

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

### 7. Cross-cutting requirements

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
- New UI follows [docs/ui.md](ui.md#development-rules-for-large-complex-ui): page header and one primary action, progressive disclosure for technical detail, explicit empty/error/loading states, focus handling, and theme tokens only.

**Testing**

- Unit tests for every threshold/verdict; DB tests for state machines and claiming; lab suite scenario for each write feature; UI smoke for each new page; `npm run build`, `go test ./...`, `go vet`, `staticcheck`, `gofmt` as in AGENTS.md.
- Real-device evidence is required before marking a device-facing feature verified; record it in the PR.

### 8. Risks and mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| Trial metrics are noisy; a wrong verdict churns channels | Clients reconnect for no reason | Conservative thresholds, minimum data, default keep on inconclusive, one trial per radio, cooldown |
| Autopilot reduces power into a coverage hole | Weak rooms get worse | Floor 6 dBm, only with advisor overlap evidence, trial-evaluate, auto-revert, weekly digest |
| Combined optimize applies too much at once | Hard to attribute a failure | Per-item opt-in, one AP at a time, stop on first failure, per-device undo, never identity settings |
| Guest wizard creates an isolated-looking but reachable network | Guest can reach the LAN | Automated isolation gate on the plan; refuse without a separated zone; lab assertion from the guest side |
| Runbooks become a shell by the back door | Security review failure | Fixed runbook ids, fixed checks, validated private targets, no output storage |
| Simple mode hides what an expert needs | Support burden | Advanced switch always available, deep links unaffected, docs |
| Coverage verdicts overstate precision | Wrong placement advice | Show sample counts and dates; label "estimate"; no heatmap claims |

### 9. Open decisions

Answered 2026-11-13 (D1-D7 in [the build guide](#pillar-11-build-guide-step-by-step-for-any-coding-model) Section 1): 2 no power autopilot in v1; 3 VLAN-only wizard plus a separate share-QR flow; 4 on for new installs, existing users can switch it on. 1 waits for a week of home-score data.

1. Trial length and thresholds (24 h+, same clock hours on earlier days, about 50 client-hours) — confirm after one week of the read-only home score (build guide S3a).
2. Should power autopilot be allowed at all, or only trial-and-keep? (Recommend trial only in v1, autopilot later.)
3. Guest wizard: create a guest **VLAN** only, or also support an existing guest zone without VLANs? (Recommend VLAN-only, refuse otherwise.)
4. Simple mode default for brand-new installs (recommend on) vs existing users (recommend off).
5. Does the weekly digest need email, or are ntfy/Gotify enough? (No extra service without a requirement.)
6. i18n timing: after this pillar or in parallel? (Recommend after, with string centralization now.)

### 10. Status tracking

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

### 11. Definition of done (per workstream)

- [ ] Migration is additive, idempotent, documented for old/new app and rollback loss.
- [ ] API documented in `docs/api.md` with roles and error codes.
- [ ] Unit + DB tests; lab scenario for any device write; UI smoke for new pages.
- [ ] All writes go through the existing change engine; no new direct UCI path.
- [ ] Audit events added; no secret/MAC/raw output in any row, log or response.
- [ ] Feature is off by default (or read-only); acknowledgement, limits, pause and undo exist where it acts.
- [ ] Demo data and empty/missing-data states are implemented.
- [ ] Real-device evidence recorded or explicitly listed as not run.
- [ ] `plan.md` status updated; docs page linked.

## Pillar 11 build guide (step by step, for any coding model)

Date 2026-11-13. Checked against main `7ee8c6a`. Design and reasons: [the design section](#openmanage-update-plan--guided-network-care-for-non-experts).
Audit folded in: `reviews/pillar11-audit-2026-11-12.md` (owner's project library, not in this repo; items quoted as "A1".."A35").
This file says **how** to build each slice. If the build guide and the design section of this file disagree, the build guide wins
for build steps; the design section wins for product intent. If a step is unclear, STOP and ask.

---

### 0. Read first (every slice)

#### 0.1 Hard rules (never break, no exceptions)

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

#### 0.2 Per-PR checklist (copy into the PR body)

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
9. Update the status table in this file (Section 10) and the pillar 11 line in `plan.md`.
10. Open a draft PR, then mark ready. Wait for every CI run on the final head to be green.
    Never merge a code PR; Nishant OKs each. PR body: summary, slice id, rationale, security,
    tests run (exact commands + results), operational impact, rollback/data loss, what was not run.
11. Independent review (read-only subagent on the exact diff, per AGENTS.md "Reviews") is
    required for slices marked **[review]**: any device write, orchestration, migration with a
    state machine, or a new typed device read.

#### 0.3 UI rules (every UI slice)

Follow [docs/ui.md](ui.md#development-rules-for-large-complex-ui) and the UI build standard (the
"ui-build-standard" rules; in [docs/ui.md](ui.md#ui-build-standard-was-s0) and its how-to,
PR #442). Short form:

- Use kit components from `web/src/components/ui/` only. Today the kit (`kit.tsx`) has
  `Button`, `Card`, `PageHeader`, `KpiTile`, `StatusPill`, `Toggle`, `Tabs`, `Chips`, `ListRow`,
  `Disclosure`, `Callout`, `EmptyState`, `Modal`, `DataTable`, `DevicePicker`, `RefreshButton`.
  Needed but missing: `Skeleton`, `Checkbox`, `ConfirmDialog`, `WidgetBoundary`, `Select`, `Segmented`. Add one only with
  the signature in the [UI how-to](ui.md#ui-change-how-to-was-s0-howto), in its own small commit. If a UI-review slice PR adding it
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

#### 0.4 STOP rules (stop, report, wait)

- A decision in Section 1 is still open for your slice.
- A test would need a real device but the slice says "shim only", or the reverse.
- You need a new package, a new device command, or to remove/move a built feature.
- An existing function named here has a different signature or no longer exists.
- Any change would touch an SSID, passphrase, VLAN, firewall or management address outside G6.
- CI fails twice for a reason you cannot explain.

---

### 1. Decisions (answered by Nishant 2026-11-13)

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

### 2. Order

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
| 15 | S7d | Runbooks UI | S7c | built (#528) |
| 16 | S3a | Home score (read-only) | - | built (#514) |
| 17 | S3b-S3d | Trials | S3a + a week of data reviewed by Nishant | BLOCKED |
| 18 | S4a | Weekly digest | S1a | built (#530) |
| 19 | S4b | Autopilot notify rules (no power, D5) | S3d | BLOCKED |
| 20 | S6a-S6b | Guest VLAN wizard | VLAN applies verified on hardware lab | BLOCKED |
| 21 | S6c | Share guest QR codes (existing guest network) | - | built (#531) |
| 22 | S9 | Presets, replace/retire | S2c | later |

---

### S1a. Attention: advisor source (backend)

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

### S1b. Home attention card (UI)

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

### S8a. UI preference API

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

### S8b. Simple mode nav + Settings toggle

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

### S8c. First-run default (D1)

In the first-admin creation path (fresh install only), set `ui_prefs = '{"simple_mode":true}'`.
Users created later by an admin also start with simple mode on. Existing users are untouched
(`{}` = off) and can switch it on from Settings (S8b toggle is for every role, including `readonly`).
DB tests: fresh first admin = on; existing user row = off; toggle works for a readonly user.

---

### S8d. Outcome wording helpers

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

### S7a. Client diagnosis API (read-only)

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

### S7b. "Why?" drawer (UI)

**Branch** `feat/client-why`. **Files** new `web/src/components/clients/WhyDrawer.tsx`,
new `web/src/components/clients/useDiagnosis.ts`, `WifiClients.tsx` (one button per row only), `types.ts`, `demo.ts`.

- Row action `Button size="sm"` "Why?" with `aria-label="Why: <label>"`.
- Drawer = kit `Modal` (focus trap via `ui/dialog.ts`). Title = client label. First line = `Next.text`
  in a `Callout`, its action as the one primary button. Then a `DataTable` of facts (AP, room, signal,
  roams, drops). Verdicts list with `StatusPill` text. Evidence figures in a `Disclosure`.
- Four states. Escape closes, focus returns to the "Why?" button.

Done when: screenshots desktop + phone; keyboard path works; UI checklist.

---

### S5a. Coverage API (read-only)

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

### S5b. Coverage on the Map (UI)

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

### S2a. Optimize run: preview on the server [review]

**Why.** Today `WifiAdvisor.tsx:58-125` applies roaming runs and radio batches in a browser loop:
closing the tab stops it half way, there is no run record, and it does not wait between APs.
G2 moves this to the server. The existing button keeps working until S2c switches it.

**Branch** `feat/wifi-optimize-preview`. **Files** migration `0NN_wifi_optimize.sql`,
new `cmd/openmanage/wifi_optimize.go`, `wifi_optimize_test.go`, `wifi_optimize_db_test.go`, `main.go`.

Migration (fixes the design-section schema: roaming items are per SSID, not per device):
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

### S2b. Optimize apply + undo [review] (D2, D3)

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

### S2c. Wi-Fi page uses optimize runs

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

### S7c. Runbooks backend [review] (D7 approved)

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

### S7d. Runbooks UI

"Something's wrong?" on Home → pick symptom (kit `Segmented`, see 0.3) → steps
appear one by one (`Stepper`) → verdict `Callout` + one action. UI rules 0.3.

---

### S3a. Home score (read-only, data study)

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

### S3b-S3d. Trials — BLOCKED (D4, a week of S3a data)

Build only after D4. Use design-section G3 with these fixes already decided:
channel first (power only for fixed-value radios); compare the same clock hours on earlier days;
trial ≥ 24 h; ≥ 50 client-hours; ignore the first poll after apply and after revert; revert only on
a clear worsening (≥ 10 %), else keep; compare only the trialled option for "changed elsewhere" (A14);
auto channel and optimize skip a radio under trial (A13). Slices: S3b table + job + keep/revert API
[review]; S3c start-from-optimize-item; S3d banner + history UI. Write a fresh slice spec in this
file before S3b starts.

---

### S4a. Weekly digest

**Files** migration (digest columns on `monitoring_settings`, as design-section G4), new `digest.go`,
tests; Settings → Checks UI: `Toggle` + weekday and hour pickers (kit `Select`, see 0.3).
- `maybeSendDigest(ctx)` called from `monitoring.go` next to `maybeRunAutoChannel` (`:283`);
  claim with `UPDATE ... SET digest_last_sent_at=NOW() WHERE digest_enabled AND (digest_last_sent_at IS NULL OR digest_last_sent_at < NOW()-INTERVAL '6 days') AND <weekday/hour match> RETURNING`.
- Text from the attention feed (top 5 non-setup items), optimize runs of the week, auto-channel
  changes. Plain text, no secrets, sent to the configured alert destination.
- Hour uses the server clock. Show "Server time now: <time> (<TZ>)" next to the setting; document
  `TZ` in `.env.example` and compose docs (A16).

### S4b. Autopilot notify rules — BLOCKED (S3d)

Notify only (D5): rules raise attention items and digest lines; they never write to a device.

---

### S6a-S6b. Guest VLAN wizard — BLOCKED

Blocked until VLAN router/AP/SSID applies pass on the hardware lab (spare router + AX23,
`docs/development.md`). VLAN-only (D6): no VLAN-capable router → refuse and offer S6c instead. Spec fixes to carry (A6, A24, A25):
- Steps: router → path test (V3) → each AP → SSIDs. No SSID step before a passed path test.
- Per AP from the live topology read: on the router → go; behind a switch → stop, show the
  lab-tested switch steps (#416), require a passed path test; wireless backhaul → skip and list it.
  `device_uplinks.kind` is auto/router/switch only; do not invent `uplink_kind`.
- Isolation gate: separate zone, no forward to LAN, SSID `isolate=1`, guest cannot reach router
  admin or OpenManage, DNS reaches the chosen resolver (LAN AdGuard needs a pinhole).
- Passphrase sealed; wiped on `applied`, `failed`, `expired`.
Write the full slice spec here before S6a starts.

### S6c. Share guest QR codes (existing guest network)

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

### S9. Presets, replace/retire — later

Not specified yet. Retire must say "credential not revoked" when the device is unreachable (A27).
