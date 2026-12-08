# One-button setup: first AP, next APs, fresh router, SQM, Wi-Fi link

Design. Status: slices OB0 to OB6 built (most dark or lab-proof pending); MJ1 built and dark; MJ2 and MJ3 planned. Built parts are summarised. Rules, decisions, open lab checks and the slice table stay here.

Contents: [Rules](#rules-that-hold-everywhere) · [Engine](#engine-reuse-do-not-rebuild) · [First contact](#first-contact) · [First AP and next AP](#first-ap-and-next-ap) · [Fresh router](#fresh-router) · [SQM](#sqm) · [Wi-Fi link](#wi-fi-link-between-aps) · [Mesh security](#mesh-security) · [Slices](#slices) · [Decisions](#decisions)

## Goal

One button per job, a few plain questions, best settings pre-filled, every write safe and undoable.

- First AP: "Set up this access point".
- Next AP: same button, no questions. Copies the network from the store.
- Fresh router: "Set up this router". Hard part is first contact.
- SQM: offer on the router card. Needs CPU check and flow-offload trade-off.
- SQM tuner: later, own module. Ask by default.
- Wi-Fi link (mesh): separate button, riskiest. Never preferred over a cable.

Wired first always. A cabled AP set is one Wi-Fi network with roaming. The Wi-Fi link is only for an AP with no cable.

## Rules that hold everywhere

- Plain words in the UI. Raw terms only under "Details".
- Generic defaults from rules and what the store knows about this network. Never one home's values.
- Never change an existing SSID or password. A target with live Wi-Fi is in **adopt mode**: keep, add only what is missing.
- Never disconnect clients without a ticked opt-in.
- Every write uses the Section 3 path: preview, pinned encrypted backup, apply with automatic rollback, fresh read-back, audit. No new write path.
- Secrets (Wi-Fi keys, PPPoE login, mesh key) use the sealed path. Never in a plan, audit, log or API answer.
- Reads come from the device-data store. Live reads only for "Check again", which also ingests.
- Firmware is never touched. Packages install only after a visible "needs package X" line and a click.
- Nothing runs alone except the SQM tuner in opt-in Auto mode (default Ask). Setup never turns Auto on.
- Security: a fresh device is enrolled only inside an open setup flow, after the user confirms it is theirs. Host key pinned then. No secret sent until the first plain apply reads back. Speed-test hosts: HTTPS only; private, loopback and link-local refused at dial time. Device password shown once, never stored.
- Setup writes need the same safety as the settings editor (hold-off, double verify, service health, management check). No setup write before the settings-full safety slices are merged.
- One owner per fact: Wi-Fi name and password belong to Wi-Fi > Networks, SQM options to the SQM page, addresses to Addresses. Setup fills the owner; it is not a second copy.
- Device commands use only stock OpenWrt tools (shell builtins and default BusyBox applets), or name the package they need. Each command has a word-list test.
- Every flow runs in the guided flow shell (`FlowShell`). Simple shows one sentence per plan group; Expert opens "More choices".
- A setup run is a stored record. Closed tab or restart resumes at the same step.

## Engine: reuse, do not rebuild

| Need | Reuse |
| --- | --- |
| Fresh-device enrol | add-AP wizard (`enrollment.go`) |
| Plan list with ticks, apply order, pinned backup, sealed passphrase copy | Slice T (`device_template.go`). Its batch limits (12 options, 4 sections) are too small; setup needs L3 limits or ordered batches |
| Typed writes, disruption ack, 60 s rollback | settings batch engine (`config_change_batch.go`, `staged_apply.go`) |
| Roaming options | roaming profile ([wifi](wifi.md)) |
| One Wi-Fi network on every AP | shared Wi-Fi (fleet F2-F4) |
| Other secrets (PPPoE, mesh key) | general sealed path (L5). Today only Wi-Fi uses it (`wifi_secret.go`) |
| Device password | L11: shown once, never stored |
| Channels | auto channel and radio plan ([wifi](wifi.md)) |
| Management address | IPAM address plan ([addresses](addresses.md)) |
| Packages | `package_install.go` (opkg and apk) |

New code: one pure planner `buildSetupPlan(role, store, answers)` with a rules table (`setup_profiles.go`). Its items feed Slice T's apply. No second planner, no second apply path.

## First contact

A fresh OpenWrt device sits at `192.168.1.1`, runs its own DHCP, and has no root password. It must never join a live LAN before it has its own address.

- **Path A (v1, decided 2026-11-17): prepare helper.** Pick role and planned address from IPAM. Cable the new device to the PC only. Either paste one SSH line (sets LAN address and gateway, DHCP off, SSH on) or paste the block into LuCI via a per-version click path. Then plug into the network and enrol at that address. Same block replaces a router, address kept.
- **Path B: dropped (2026-11-17).** IPv6 link-local discovery needs host networking, which breaks the Windows installer.
- **Path C: later.** First-boot image from self-hosted ASU (DHCP client, DHCP off, SSH key preinstalled).
- **PC on the home subnet:** disconnect the PC from the home network while cabled to the fresh device.
- **AP-only follow mode (AE1, dark):** AP default `address_mode` is `follow`. The command turns DHCP and IPv6 handout off, installs a per-run setup key, sets hostname `OM-AP-xxxxxx`, makes LAN a DHCP client. AE2 finds it on the LAN.
- Checks: wizard confirms the device answers at the planned address, DHCP is off, SSH is on, before enrolling. Click-path table test per supported version.
- Exact commands are shown before they run. Nothing is downloaded and piped to a shell.
- Still open in the lab: whether 24.10 and 25.12 accept the empty-password SSH login.

## First AP and next AP

Built: OB1 (first AP, lab-proven 2026-11-21) and OB2 (next AP copies network, lab proof pending for a third device).

Questions (max five, one card at a time): country (pre-filled from timezone, must be confirmed, never applied silently), Wi-Fi name, Wi-Fi password (generated and shown once, or typed), AP name (becomes hostname and room label). Skipped in adopt mode.

Best values (each with a "why"):

| Area | Value | Why |
| --- | --- | --- |
| Security | WPA2-PSK `psk2+ccmp`, PMF optional | Works on old and new clients. WPA3-only and required PMF break some. WPA3 mixed under "More" |
| 2.4 GHz | channel 1, 6 or 11, 20 MHz | 40 MHz hurts neighbours |
| 5 GHz | non-DFS, 80 MHz; 40 MHz where only one 80 MHz block is allowed and another AP is near | DFS is opt-in until timings exist |
| 6 GHz | left off in v1 | Needs WPA3 only |
| Roaming | 11k and 11v on if the package supports; 11r off on a single AP | 11r does nothing alone |
| DHCP and DNS | role AP: DHCP off, DNS to router, IPv6 handout off (`ra`, `dhcpv6`, `ndp`) | An AP handing out IPv6 breaks clients |
| Gateway | router in the AP's own subnet, never another subnet's | Needed for time sync and package installs |
| Uplink | cable must be in a LAN port; in WAN port, stop and ask to move it | WAN port makes a second router |
| Address | IPAM plan, role `ap`; never move a connected device | |
| Not touched | existing SSIDs, passwords, mesh and sta interfaces, VLANs, firewall | |

If `wpad` is basic or mini, the plan says what it unlocks and offers the package upgrade as a separate click.

After apply: best-practice checks, "All good" or findings. "Find this device" blinks its light.

Next AP (OB2):
- Network profile from the store, not live. A shared Wi-Fi profile wins if it exists. The store holds only a digest of passwords; the password is copied AP to AP at apply through the sealed path.
- Source APs refreshed once before the plan.
- Channel picked from the radio plan (spread 1/6/11; 5 GHz non-DFS).
- Fast roaming on the other AP is a separate card with its own preview and disconnect warning. Never automatic.
- Networks marked "never add roaming" keep the mark.

## Fresh router

Built: OB3, dark (`router_setup_gate.go`). Probe is stored config plus one TCP connect, no login. Apply covers WAN type detection, sealed PPPoE login, LAN from IPAM, packet steering, flow offload, generated root password shown once. A router in use is refused without the typed device name and a verified backup.

- Internet type: auto, PPPoE (login and password), or fixed. Pre-selected by a read-only WAN check.
- ISP VLAN tag under "More".
- Wi-Fi name and password only if the device has radios.
- Address range from IPAM. DHCP pool from the pool suggestion.
- Defaults: DNS left to ISP or user choice, never forced. Packet steering on for multi-core. Flow offload on unless SQM is chosen. SSH on LAN only. No WAN exposure.
- After apply: WAN up check. PPPoE can take longer than 60 s, so "internet not up yet" is its own result with "Check the login" and Undo. Never silent rollback, never false "all good".
- Private WAN address (ISP box in front): one plain line only.
- Lab VM first, then a real replace with the owner's OK.

## SQM

Built: OB4 (offer, speed test, apply, before/after grade) and OB5 (tuner), both dark (`sqm_gate.go`). SQM Auto stays off.

Offer text: "Keep your internet smooth when it is busy." Needs a quick speed test (about 30 s). Trades about 10% top speed for steady speed. Not now is remembered.

Speed test runs from the app host, not the router: multi-stream test to a list of public hosts (first that answers wins). App host must be wired and behind this router; refuse otherwise. Metered line: ask first, one capped run, no schedules.

Settings (one table, shared by the SQM page and the offer):
- Packages: `sqm-scripts`, `kmod-sched-cake` (via package install; shown before click).
- Interface: the WAN device carrying traffic (`pppoe-wan` on PPPoE). Read from stored config.
- Qdisc and script: `cake`, `piece_of_cake.qos`.
- Rates: 90 % of measured (85 % when runs vary more than 10 %).
- Overhead: `ethernet` 44 bytes default; PPPoE or cable refine.
- Flow offload must be off for shaped traffic. A ticked item, never silent.
- CPU check from stored facts. Weak CPUs get a lower target.
- Applying restarts SQM (a few seconds of pause; Wi-Fi stays up). Through the normal rollback path.
- Queue section: first `queue` section, or create one (undo deletes it). Undo restores byte-identical config.

Tuner (OB5): inputs from the store (speed-test history, loaded latency, WAN byte counters by hour, `tc -s qdisc` stats). Rules: raise after three tests at least 10 % above set rate; lower 5 % after two lagging tests or heavy drops. Bounds 50 to 95 % of best measured speed. Auto runs only off-peak, after six hours idle, never on a metered line or while busy.

Lab checks open: shaping verified with `tc`; grade moves on a loaded link.

## Wi-Fi link between APs

Built: OB6 (dark, `wifi_link_gate.go`), with its precheck, preview, apply, verify and link-health pieces. Lab two-node matrix pending.

Decision: the wireless link is a separate button, not part of AP setup. Reasons: wired is best; the test needs the AP at its final place; it needs the other APs to exist; a wrong link can strand a device.

What it builds: an 802.11s mesh point on an AP with no cable, joined to a parent (directly or via a chain). Client networks stay. Mesh interface is bridged into the LAN. Needs full `wpad-mesh-*`.

Facts and limits:
- One shared channel for the mesh group. Non-DFS 5 GHz. Setting it changes APs with clients: needs the disconnect tick.
- Link radio: 5 GHz first. At -65 dBm or better, use 5 GHz. If 5 GHz is too weak and 2.4 GHz is -70 dBm or better, offer "Link on 2.4 GHz (slower)" with a warning, and suggest moving closer or adding a cable. Both weak: refuse. One radio per link, never both.
- 2.4 GHz link on channel 1, 6 or 11, 20 MHz.
- **Client Wi-Fi stays on both radios** of a Wi-Fi-linked AP (owner rule 2026-11-17). The link never removes a client network; the done check reads that every client network is still up.
- Mesh airtime halves per hop: prefer one hop, warn on two or more.
- VLAN tags do not run over Wi-Fi links.
- 802.11r works across mesh APs with over-the-air FT and local key generation.
- Loops: STP enabled on bridges at both ends. Check C1d flags "has cable and mesh".

Flow:
1. Precheck (read-only, ingested): scan from final place, signal to each candidate parent on both radios, radios, wpad variant, flash, mesh gate.
2. Plan with diff. No key in the plan.
3. Apply with cable still plugged in. Rollback window 5 minutes for this step only (named exception to the 60 s rule; set as an engine parameter). STP enabled first as its own staged step; wait until a port forwards. Then mesh apply. Verify peer is established, authenticated and authorized, stable, and a probe frame crosses. A cable-only pass is not enough. If a later node fails, earlier nodes restore in reverse order.
4. App undo: each applied node's old state sealed in `mesh_apply_undo` (migration 114). `POST /api/network/mesh/undo` restores newest open record per node. Setups before migration 114 answer 409.
5. "Unplug the cable now" prompt is computed from a re-probe of every node after the last one applies, with up to four retries 5 s apart.
6. Store as `network_links` (evidence kind `mesh`). Link-health card when peer drops or signal falls below -75 dBm.
7. No-cable mode (MC1): for an AP reached only over Wi-Fi. Owner types the mesh ID. At least one selected AP keeps its cable. Every node armed with its own 5-minute rpcd timer, no-cable nodes first; nothing confirmed until all pass; any failure before the first confirm rolls all back. Cable mode stays the default.

## Mesh security

Planning rules; the two-AP lab run proves each line before build. Partly built (package check).

- **SAE only** (WPA3-SAE, PMF on). No open mesh, no WPA2 fallback. A link that cannot do SAE is refused with a plain reason.
- **Same full `wpad-mesh-*` on every node**, same name and version. Mixed builds broke the SAE data path in the lab (2026-11-21). `meshWpadCheck` is read-only from stored package records: classifies `ok`, `basic_or_mini`, `mixed_build`, `unknown`. Never auto-picks across SSL libraries.
- **Mesh ID and key:** random mesh ID (not the client SSID) and a random 32-char key generated on the server. Written once through the sealed path. The store holds only a digest and `security: sae`. Key not shown. "Change mesh key" rewrites all members in one batch and rolls all back on one failure.
- **Limit said plainly:** all members share one key. A stolen member means "Change mesh key". No per-member keys planned.
- **Open or foreign mesh check:** any unencrypted mesh interface, or foreign mesh with the same ID, raises an attention card. Nothing changes automatically.
- **Lab matrix:** right key joins; wrong key refused; partial key change rolls back; basic wpad refused; peer survives parent reboot; 802.11r across the link; unplug or forced failure restores wired config; no key text in DB or logs (grep).

## Slices

Each slice: one PR, plan.md updated in it.

| Slice | Status | Notes / lab proof pending |
| --- | --- | --- |
| OB0 | built | `buildSetupPlan`, fresh-device check, network-profile derivation, read-only plan endpoint. Pure code and fixtures |
| OB0b | built, no device write | First-contact plan and TCP check. Click paths marked unverified until lab |
| OB1 | built, lab-proven 2026-11-21 | First AP setup and apply. Not built: end of add-AP wizard button, shown-once root password |
| OB2 | built | Next AP copies network. Lab with a third device pending |
| OB3 | built, dark | Fresh router. Lab VM, then real replace with owner's OK |
| OB4 | built, dark | SQM offer, speed test, apply. Shared option table with `sqm` catalog page |
| OB5 | built, dark | SQM tuner (Ask, Auto opt-in) |
| OB6a | part built | Mesh package check built 2026-11-21. Two-node lab matrix pending |
| OB6 | built, dark | Wi-Fi link precheck, plan, 5-minute apply, verify, unplug flow, link health. Lab: link up, unplug, survive; forced failure restore; two-node failure; re-probe |
| MJ1 | built, dark, open 2026-12-03 | Mesh group record and plan. Routes locked behind `meshJoinUnlocked` |
| MJ2 | planned | Add wizard step for join or new, wired or wifi, partner pick. Depends on MJ1, O4 |
| MJ3 | planned | Wi-Fi page Mesh card and Home card. Depends on MJ2 |

UI parts sit in ui.md section 12 and the UI v3 plan. Build UX0, UX1 and UX8 before OB1 so the flow is built once.

Test device: Archer AX23 (192.168.1.3), factory-reset before each run. Writes only on the owner's go-ahead. Router and mesh slices need the lab router or a second device.

Not built here: switch setup, RADIUS, VLAN-carrying links, guest zone on APs, batman-adv multi-hop, time-of-day SQM rates.

## Decisions

Answered 2026-11-16 and 2026-11-17:

1. Default WPA2 with optional PMF; WPA3 under "More".
2. Speed test from the app host, 4-host fallback list, asked once.
3. First contact: path A (prepare helper). First-boot image later.
4. SQM tuner default Ask; Auto opt-in and never set by setup.
5. Mesh on 5 GHz first, one hop recommended. Wi-Fi-linked AP keeps client Wi-Fi on both radios.
6. Path B dropped (no host networking).
7. Device password shown once, never stored.
8. 6 GHz off in v1.
9. Metered line: one capped speed test, no schedules.
10. 5-minute window for the Wi-Fi link step, after L0d.
11. Uplink in WAN port: stop and ask to move the cable. No automatic bridging.
12. Mesh group choice (MJ) dark behind `meshJoinUnlocked`. Wizard writes no Wi-Fi setting.

Still open (need a lab):
- Empty-password SSH login on 24.10 and 25.12.
- Whether a staged batch can create sections a fresh AP lacks.
- CPU limits for cake per chip.
- 802.11s forwarding choice (HWMP or batman-adv): decided by the lab run.
- Two-AP mesh matrix (OB6 and 8.4).
