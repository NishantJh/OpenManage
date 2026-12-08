# Faster routing (hardware offload): NSS, SFE, PPE, flow offload

Part of the plan · all docs

Design, 2026-11-20. **Built:** NO0 to NO3 (`offload.go`, `FasterRoutingCard.tsx`, Firewall settings panel, Usage offload note). **Remaining:** NO4 waits for a physical NSS or MT798x lab run.

## Rules that hold

- Offload is an option, never silent. Opt-in per device and per kind (wired, Wi-Fi). Default off. Setup never turns it on.
- Recommendation comes from the device's own hardware and is a suggestion with a plain reason. Never an action.
- OpenManage never installs a kernel module or different firmware for this. A missing build is said plainly, with no install button.
- Learned facts go to the store. The recommendation reads only the store.
- It never changes offload by itself. The user's ticked choice may. This supersedes the "never changes offload" line in [bandwidth](bandwidth.md).
- Both on (offload and SQM shaping) is refused with a reason.
- Wi-Fi offload changes re-attach clients on that radio, so they need the disconnect tick.
- Management check: the change must not cut the path OpenManage uses to reach the device.

## Engines

| Engine | Covers | Cost |
| --- | --- | --- |
| NSS and ECM (Qualcomm IPQ class) | Wired routing and NAT in hardware, optional Wi-Fi offload | Needs NSS build. Hides flows from conntrack and nlbwmon. Not with SQM on the same traffic |
| SFE (shortcut forwarding engine) | Wired fast path in software | Same blind spots. Release dependent |
| MediaTek PPE and WED (MT7621, MT798x) | Wired hardware flow offload, Wi-Fi offload to SoC | Hides flows. Some firewall and VLAN setups fall back |
| Software flow offload | Any recent kernel | Bypasses shapers and per-device counters |

Chips and package names are a starting list. The lab confirms each per release (24.10 opkg, 25.12 apk) before any text claims it.

## Detect and recommend

- Detect (`offload_detect`, read-only, stock tools only): board and chip, loaded engine modules, firewall flags, SQM state. Stored as one `system / offload` record per device. Rides the existing poll. Unknown chips store the raw name.
- Recommend (pure function over the record and facts): `recommend_on`, `recommend_off`, `not_available`, with a reason.
  - Wired: on when a hardware engine is present and built in; on (software) for a weak CPU, fast line and no shaping; off when SQM is active or per-device stats are wanted; not available when the build lacks the engine.
  - Wi-Fi: on when NSS Wi-Fi or WED is present; otherwise not available.
  - AP: Wi-Fi row only. No engine: "Nothing to speed up here", no toggle.
- Trade-offs shown before the tick: SQM stops shaping offloaded traffic; per-device numbers get less accurate (Usage shows "offloading hides X%"); some firewall, per-client and policy rules may not see the traffic; some Wi-Fi features may be disabled per radio (exact list from the lab); a brief forwarding pause on apply.

## Apply

- Card "Faster routing" on the router Overview and radios of an AP. Two ticks: Wired routing and Wi-Fi. Recommended tick pre-set only when `on`. Preview lists exact changes.
- Writes use the normal settings batch engine. Flow offload flags for wired. Per-chip recipe table for NSS, SFE and WED. A row is only enabled after the lab proves it. Unknown chip: text, no Apply.
- Automatic rollback window and Undo. Turn-off is the same flow reversed.
- Result: read-back (engine active, flows offloaded), before and after throughput from the speed test when present, else "applied, not measured".
- Audited. The opt-in is stored in the user layer, so an outside change is flagged.

## Slices

| Slice | Status | Notes |
| --- | --- | --- |
| NO0 | built | Detect op and record, fixture tests, no write path |
| NO1 | built | Recommendation and guards (SQM, unsupported board, disconnect-ack) |
| NO2 | built | Card in Device Settings > Firewall, Simple and Expert; demo states |
| NO3 | built, lab pending | Store-only GET, staged apply for `flow_offloading` and verified PPE, audit, Usage hook. Lab: on, off, undo; SQM and unsupported refused |
| NO4 | open | NSS and SFE recipes per chip and release; NSS Wi-Fi and WED toggle. Needs an NSS or MT798x device (borrowed or bought) |

## Decisions (owner defaults)

- Wired and Wi-Fi as two ticks: yes (owner ask 2026-11-20).
- Recommended tick pre-set, but never applied without pressing Apply: yes.
- Refuse offload while SQM is active, and the reverse: yes, with a reason.
- No install of NSS builds or modules. Detect and toggle only: yes.
