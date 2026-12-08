# Faster routing (hardware offload)

Detect and toggle hardware or software flow offload (NSS, SFE, PPE, WED, flow offload) per device, with a suggestion and a rollback. No firmware or module install. User page: none yet.

## Rules

- Offload is an option, never silent. Opt-in per device and per kind (wired, Wi-Fi). Default off. Setup never turns it on.
- A recommendation is a suggestion with a plain reason. It is never an action.
- OpenManage never installs a kernel module or different firmware. A missing build is said plainly, with no install button.
- Recommendations read only the stored record.
- Offload changes only by the user's ticked choice, never by the system. This supersedes the offload line in [bandwidth.md](bandwidth.md).
- Offload and SQM shaping on the same traffic are refused, with a reason.
- Wi-Fi offload re-attaches clients on that radio, so it needs the disconnect tick.
- The change must not cut the path OpenManage uses to reach the device.

## How it works

Engines:

| Engine | Covers | Cost |
|---|---|---|
| NSS and ECM (Qualcomm IPQ) | Wired routing and NAT in hardware; optional Wi-Fi | Needs an NSS build. Hides flows from conntrack and nlbwmon. |
| SFE | Wired fast path in software | Same blind spots. Release dependent. |
| MediaTek PPE and WED (MT7621, MT798x) | Wired flow offload; Wi-Fi to SoC | Hides flows. Some firewall and VLAN setups fall back. |
| Software flow offload | Any recent kernel | Bypasses shapers and per-device counters. |

Chip and package names are a starting list. The lab confirms each release (24.10 opkg, 25.12 apk) before any text claims it.

- Detect (`offload_detect`, read-only, stock tools): board, chip, engine modules, firewall flags, SQM state. Stored as one `system / offload` record per device on the existing poll.
- Recommend (pure function over the record): `recommend_on`, `recommend_off` or `not_available`, with a reason. AP devices show the Wi-Fi row only.
- Preview lists the trade-offs before the tick: SQM stops shaping offloaded traffic; per-device numbers get less accurate; some firewall and policy rules may not see the traffic; a brief forwarding pause on apply.
- Apply uses the settings batch engine (`offload.go`): flow offload flags for wired, and a per-chip recipe for NSS, SFE and WED. A recipe row is enabled only after the lab proves it. Unknown chip: text only, no Apply.
- Result: read-back of engine state and offloaded flows, plus throughput before and after when a speed test exists. Otherwise "applied, not measured". Undo reverses the same flow.
- Card: "Faster routing", on the router Overview and the AP radios, with two ticks: Wired routing and Wi-Fi. The recommended tick is pre-set only when `on`.

Slices:

| Slice | Status | Notes |
|---|---|---|
| NO0 | Built | Detect operation and record. |
| NO1 | Built | Recommendation and guards (SQM, unsupported board, disconnect ack). |
| NO2 | Built | Card in Settings > Firewall. |
| NO3 | Built, lab pending | Staged apply for `flow_offloading` and verified PPE; Usage hook. |
| NO4 | Open | NSS and SFE recipes per chip; NSS Wi-Fi and WED toggle. |

## Open work

| id | Item | Needs |
|---|---|---|
| NO3 | Lab: on, off, undo; SQM and unsupported refused | Lab run |
| NO4 | NSS and SFE recipes per chip; NSS Wi-Fi and WED toggle | A borrowed or bought NSS (IPQ) or MT798x board |

## Decisions

- Two ticks, wired and Wi-Fi: yes.
- The recommended tick is pre-set, but nothing applies without pressing Apply: yes.
- Offload is refused while SQM is active, and the reverse, with a reason: yes.
- No install of NSS builds or modules. Detect and toggle only: yes.
