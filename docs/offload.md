# Faster routing (hardware offload): NSS, SFE, PPE, flow offload

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map)

Design, 2026-11-20. **Built:** NO0–NO3 (`offload.go`, `FasterRoutingCard.tsx`, Firewall settings panel, `Usage.tsx` offload note). **Remaining:** NO4 waits for a physical NSS / MT798x lab run. Slices in [section 6](#6-slices).

Contents: [1. Goal](#1-goal) · [2. What exists](#2-what-exists-plain) · [3. Detect](#3-detect-read-only) · [4. Recommend](#4-recommend-per-device) · [5. Apply](#5-apply-opt-in-undoable) · [6. Slices](#6-slices) · [7. Questions](#7-questions)

## 1. Goal

Many OpenWrt devices can move traffic faster with less CPU when an offload engine is on. It is a trade: speed against features that need to see every packet. OpenManage offers it as an **option, never silent**, with a **recommendation from the device's own hardware**, for both **wired routing** and **Wi-Fi**. Generic for any network and any chip; nothing tuned to one home. His ask 2026-11-20.

Rules:

- Opt-in per device and per kind (wired, Wi-Fi). Default off. Setup ([one-button-setup](one-button-setup.md)) never turns it on by itself.
- The recommendation is a suggestion with a plain reason, not an action. One card at a time, like every other guided card.
- OpenManage never installs a kernel module or a different firmware for this. It detects, recommends, and toggles settings the device already supports. A missing build is said plainly ("this firmware has no NSS support"), with no install button.
- Everything learned goes into the store ([device-data](device-data.md) rule); the recommendation reads only from the store.
- Supersedes "OpenManage never changes offload" in [bandwidth](bandwidth.md) decision 5: it never changes offload **by itself**; the user's ticked choice may.

## 2. What exists (plain)

| Engine | Chips (examples, to be confirmed in the lab) | Covers | Cost |
|---|---|---|---|
| **NSS + ECM** (Qualcomm network subsystem) | IPQ807x, IPQ60xx, IPQ50xx class | Wired routing, bridging and NAT in hardware; optional Wi-Fi offload to the NSS cores | Needs an NSS-enabled build (not stock on most devices). Hides flows from conntrack and nlbwmon. Does not run with SQM shaping on the same traffic. |
| **SFE** (shortcut forwarding engine) | Qualcomm and some others | Wired routing fast path in software | Same blind spots; older packages, depends on release. |
| **MediaTek PPE / WED** | MT7621 (flow offload hardware), MT798x class | Wired routing in hardware (`flow_offloading_hw`); WED offloads Wi-Fi to the SoC | Hides flows; some firewall and VLAN setups fall back to software. |
| **Software flow offload** (`flow_offloading`) | any device with a recent kernel | Wired routing, the cheapest speed-up | Bypasses shapers (SQM) and per-device counters ([bandwidth](bandwidth.md) "Offloading and accuracy"). |

The table is a starting list. The lab confirms chips, package names and behaviour per release (24.10 opkg, 25.12 apk) before any text claims it.

## 3. Detect (read-only)

One read-only operation, stock tools only, word-list test per command (one-button-setup rule F16). Reads: board and chip name (`/etc/board.json`, device-tree compatible), loaded modules and packages for each engine (NSS driver, ECM, SFE, PPE, WED), the firewall flags `flow_offloading` and `flow_offloading_hw`, and whether SQM is installed and active. No write.

Stored as one typed `system / offload` record per device ([device-data](device-data.md) Facts bucket): `{engines_present[], engine_active[], flow_offloading, flow_offloading_hw, wifi_offload, build_supports[], sqm_active, read_at}`. Part of the existing facts poll; no extra connections. Unknown chips store `engines_present: []` plus the raw chip name, so nothing is dropped.

## 4. Recommend (per device)

Pure function over the stored record and facts (CPU class from board facts, WAN speed from the speed-test history when present, [one-button-setup](one-button-setup.md) 7.2). Output per kind: `recommend_on`, `recommend_off`, `not_available`, with a plain reason line.

| Situation | Wired | Wi-Fi |
|---|---|---|
| Hardware engine present and supported by the build (NSS+ECM, PPE) | **On**: "this chip can route in hardware" | NSS Wi-Fi offload or WED present: **On**, with the trade-offs below |
| Only software flow offload possible, weak CPU, fast line, no shaping | **On** (software offload) | not available |
| SQM active or wanted, or the user turned on per-device stats | **Off**: "smart queue and per-device numbers need to see every packet" | not available or off |
| Engine present in hardware but the build lacks it | not available: says what is missing | not available |
| No router role (plain AP) | not available | per Wi-Fi rows only |

An access point only has the Wi-Fi row. A device with no engine shows "Nothing to speed up here" and no toggle.

Trade-offs shown before the tick, in plain words:

1. **Smart queue (SQM) stops shaping offloaded traffic.** Both on is refused with the reason.
2. **Per-device traffic numbers get less accurate** ([bandwidth](bandwidth.md) B0 finding: totals can miss up to nearly everything); the Usage page shows "offloading hides X%" when on.
3. **Some firewall tricks, per-client rules and policy routing may not see the traffic.** Shown only when the stored firewall has such rules.
4. **Wi-Fi offload may disable features per radio** (some roaming helpers, monitor mode, certain encryption modes). Exact list comes from the lab, per chip.
5. **A brief forwarding pause** when applied (seconds). Wi-Fi clients stay connected for wired offload; the Wi-Fi kind may re-attach clients on that radio and needs the disconnect tick (never disconnects clients without opt-in).

## 5. Apply (opt-in, undoable)

- A guided card "Faster routing" on the router's Overview and on the Wi-Fi radios of an AP, in Settings > Services for Expert. Two separate ticks: **Wired routing** and **Wi-Fi**. Recommended one pre-ticked only when the recommendation is `on`; the user still presses Apply. Preview lists the exact setting changes.
- Writes are normal settings batches through the engine ([settings-full](settings-full.md) L0-L6): `firewall` defaults flags for flow offload; for NSS, SFE and WED the per-chip recipe table (chip, release, exact option or service). The table lives in code with a test per row, and a row is only enabled after the lab proved it. An unknown chip gets recommendation text but no Apply.
- Rollback: the normal automatic rollback window and **Undo** button restore the old flags. Turn-off is the same flow in reverse.
- Result: a read-back (engine active, flows seen offloaded) and a before/after throughput line from the existing speed test when the user has one; otherwise "applied, not measured".
- Management check ([settings-full](settings-full.md) L4): the change must not cut the path OpenManage uses to reach the device. SQM and offload conflicts are checked against the stored config, not live.
- Audited; the opt-in choice is stored in the User layer, so the next poll can show "you turned this on" and the outside-change check flags a change made elsewhere.

## 6. Slices

Each slice: own thread, Sonnet, one PR, plan.md line updated in it. All wait for the lab ([hold rule](../plan.md)).

| Slice | What | Done when | Needs first |
|---|---|---|---|
| NO0 (**built**) | Detect op (`offload_detect`, stock tools only) + `system / offload` record + fixture tests (NSS box, MT7621/MT798x, plain software, no engine, garbage output). Rides existing poll/refresh/health SSH sessions. | Store row per device; word-list test; no write path. | S-slices (done) |
| NO1 (**built**) | Pure `recommendOffload` + plain reasons + SQM, stats, unsupported-board, and Wi-Fi disconnect-ack refusal guards. | Section 4 table and `400`/`409` guards covered by unit tests. | NO0 |
| NO2 (**built**) | UI: `FasterRoutingCard` in Device Settings > Firewall (Simple and Expert); Wired & Wi-Fi toggles disabled when `not_available`, trade-offs list, disconnect opt-in tick, preview/apply/status, and demo states (supported, unsupported, SQM conflict). | `ui-control-gate.sh` and Vitest green. | NO1 |
| NO3 (**built**, lab pending) | `GET/POST /api/devices/{id}/offload`: store-only read; `runStagedApply` (60 s rollback, read-back) for `flow_offloading` / verified PPE `flow_offloading_hw`; `user_facts` (`offload`) + audit + Usage `offloading hides ~X%` hook. | Lab: on, off, undo; SQM/unsupported refused. | NO2 |
| NO4 | NSS and SFE recipes per chip and release; NSS Wi-Fi and WED toggle with the disconnect tick. | Lab on a real NSS device and an MT798x device; each recipe row proved before enabled. | NO3, a device with NSS (borrowed or bought) |

Order: NO0, NO1, NO2, NO3, NO4. NO0 and NO1 need no device.

## 7. Questions

All with defaults; he can change them.

1. Wired and Wi-Fi as two separate ticks? [Yes, his ask 2026-11-20.]
2. Pre-tick the recommended one? [Yes, but never apply without the Apply press.]
3. Refuse offload while SQM is active (and the reverse)? [Yes, with a plain reason.]
4. No install of NSS builds or modules? [Yes; detect and toggle only.]
