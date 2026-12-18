# One-button setup

Guided setup for access points and routers: first AP, next AP, fresh router, SQM, Wi-Fi link, mesh groups. User pages: [devices](../../features/devices.md), [mesh](../../features/mesh.md), [smart queue](../../features/smart-queue.md).

Status: live (gates open): OB0, OB0b, OB1, OB2, OB4, OB5, OB6, OB6a, MJ1. Closed: OB3 (`routerSetupUnlocked` is false; the router route is absent). Planned: MJ2, MJ3.

## Rules

- One planner: `buildSetupPlan(role, store, answers)` in `setup_profiles.go`. Its items feed the settings batch apply (`device_template.go`, `config_change_batch.go`, `staged_apply.go`). No second planner or apply path.
- Adopt mode: a device with enabled Wi-Fi keeps every SSID and password. Setup adds only what is missing.
- No client is disconnected without a ticked opt-in.
- Every write follows the safe change workflow in [plan.md](../../../plan.md) section 3. Setup writes also have the settings editor's safety: hold-off, double verify, service health, management check.
- Secrets (Wi-Fi keys, PPPoE login, mesh key, device password) use the sealed path. Never in a plan, audit, log, or API answer.
- Reads come from the store ([device-data](../device-data.md)). A live read happens only for "Check again", and it ingests.
- Firmware is never changed. Packages install only after a visible "needs package X" line and a click. Device commands use stock OpenWrt tools only, or name the package; each has a word-list test.
- One owner per fact: Wi-Fi name and password in Wi-Fi > Networks, SQM options on the SQM page, addresses in Addresses. Setup fills the owner.
- Flows run in `FlowShell`. Simple shows one sentence per plan group; Expert opens "More choices". A setup run is stored, so a closed tab or restart resumes at the same step.
- Wired first. The Wi-Fi link is only for an AP with no cable.
- A fresh device joins only inside an open setup flow, after the user confirms it is theirs. Host key pinned then. No secret is sent until the first plain apply reads back. Speed-test hosts: HTTPS only; private, loopback, link-local refused at dial time. Device password shown once, never stored.

## 3 Engine: reuse, do not rebuild

Reused: add-AP wizard (`enrollment.go`); Slice T plan and pinned backup (`device_template.go`; its limits of 12 options and 4 sections are too small, so setup needs the L3 limits or ordered batches); the settings batch engine with disruption ack and 60 s rollback; roaming profile and radio plan ([wifi](wifi.md)); shared Wi-Fi F2-F4 (`shared_wifi.go`); IPAM addresses ([addresses](addresses.md)); `package_install.go`. Sealed PPPoE and mesh secrets need L5; only Wi-Fi uses the sealed path today (`wifi_secret.go`). The device password follows L11.

## 4 First AP (OB1)

Questions: country (from timezone; confirmed, never applied silently), AP name (hostname and room label), Wi-Fi name. The password is generated at apply and shown once. Skipped in adopt mode.

| Area | Value |
| --- | --- |
| Security | WPA2-PSK `psk2+ccmp`, PMF optional; WPA3 mixed under "More" |
| 2.4 GHz | Channel 1, 6 or 11, 20 MHz |
| 5 GHz | Non-DFS, 80 MHz (40 MHz where only one 80 MHz block is allowed and another AP is near) |
| 6 GHz | Off |
| Roaming | 11k and 11v on if supported; 11r off on a single AP |
| DHCP, IPv6 | AP DHCP off, DNS to the router, `ra`, `dhcpv6`, `ndp` off |
| Gateway, uplink | Router in the AP's own subnet. Cable in a LAN port; in the WAN port, stop and ask the user to move it |
| Not touched | Existing SSIDs and passwords, mesh and sta interfaces, VLANs, firewall |

If `wpad` is basic or mini, the plan says what it unlocks; the upgrade is a separate click. After apply: best-practice checks. "Find this device" blinks the light.

## 5 Next AP (OB2)

- Network profile from the store, not live. A shared Wi-Fi profile wins when it exists. The store keeps only a digest of each password; the password is copied AP to AP through the sealed path at apply.
- Source APs are refreshed once before the plan. Channel from the radio plan (spread 1, 6, 11).
- Fast roaming on the other AP is a separate card with its own preview and warning. Never automatic.
- Networks marked "never add roaming" keep the mark.

## 6 Fresh router (OB3, closed)

Built, not available. The route is absent while `routerSetupUnlocked` is false.

- Probe: stored config and one TCP connect, no login. Apply: WAN type detection, sealed PPPoE login, LAN from IPAM, packet steering, flow offload, generated root password shown once.
- A router in use is refused without the typed device name and a verified backup.
- Internet type: automatic, PPPoE, or fixed; ISP VLAN tag under "More". Defaults: DNS left to ISP or user; packet steering on for multi-core; flow offload on unless SQM is chosen; SSH on LAN only; no WAN exposure.
- PPPoE can take longer than 60 s. "Internet not up yet" is its own result, with "Check the login" and Undo. Never a silent rollback or a false "all good".

### 6.1 First contact (path A)

- A fresh OpenWrt device answers at `192.168.1.1`, runs DHCP, has no root password. It never joins a live LAN before it has its own address.
- Path A (v1): "Prepare a new device". Pick role and address from IPAM. Cable the device to the PC only. Paste one SSH line (sets LAN address and gateway, DHCP off, SSH on) or the LuCI block by the click path for that version. Plug in and enrol at that address. Replacing a router uses the same block with the address kept.
- Checks before enrolling: device answers at the planned address, DHCP off, SSH on. A failed step is named. Commands are shown before they run; nothing is piped to a shell.
- Fresh-device fingerprint (OB0): hostname `OpenWrt`, a LAN address (any: the prepare helper moves it; 25.12 stores it as a CIDR list, parsed with `lanAddress`), default or off Wi-Fi, no user packages. Anything else is adopt mode.
- Enrol with the empty password; the first apply sets a generated device password. AP-only follow mode: [ap-only-mode](ap-only-mode.md) section 6.

## 7 SQM (OB4, OB5)

Live (`sqmUnlocked`). SQM Auto stays off; setup never turns it on.

- Offer on the router card after WAN is up: "Keep your internet smooth when it is busy." Options: turn on, not now (remembered), what does this do. **Check again** runs `POST /sqm/check` and reloads the card. When an existing queue section points at a non-WAN interface, the button says **Fix** and the card names the old and new interface.
- The speed test runs ON THE DEVICE (`sqm_router_speedtest`, `sqm_router_speed.go`): a fixed shell script, only the WAN interface name comes on stdin. Hosts are ordered by the device's own ping; `uclient-fetch` (retry without certificate check if the CA bundle is missing; data is discarded) loops over the file with 6 streams (3 for upload with `--post-file`), 2 s ramp dropped, 8 s window; speed = change of the WAN `rx_bytes`/`tx_bytes`, so other traffic shows up and the busy-line guard stays. Cloudflare files stay at 25 MB (`__down` answers 403 above that). CPU busy over 90% during the window fails the test closed. Metered: 1 stream, 3 s, no upload. Upload: `uclient-fetch` posts chunked and buffers the whole body, and on OpenWrt 25.12 (libustream-openssl) an HTTPS POST over ~64 KB fails on any server (lab router, found 2026-12-17; plain HTTP and curl are fine). So the script tries, in order, `curl`, `uclient-fetch` HTTPS, `uclient-fetch` plain HTTP (zero bytes only, nothing private), `openssl s_client` raw POST; the first whose 1 MB preflight exits 0 and moves the WAN `tx_bytes` by >900 KB is used (3 streams, 2 s ramp, 6 s window; `up_via` names it). If none works `up_mbps` is 0 and callers use the existing not-measured path (upload = share of download or prior ratio). Tuner **Check now** (`/sqm/tuner/run`) runs one such test after the live read (`tunerLiveSpeedTest`; skipped when a night run owns the device or the line is busy; marked shaped when SQM is on; response `speed_test` says ran, busy, night_run or failed). No `uclient-fetch`: fallback to the app host (the result says so; night tune keeps the path check below for that case only). Metered line: one short capped run, no schedule. Otherwise three runs; take a high but stable value.
- One option table, shared with the `sqm` catalog page: packages `sqm-scripts` and `kmod-sched-cake` (shown before the click); interface is the WAN device carrying traffic (`pppoe-wan` on PPPoE); qdisc `cake`, script `piece_of_cake.qos`; rates 90% of measured (85% if runs vary by more than 10%); overhead `ethernet` 44 bytes (PPPoE or cable refines); flow offload off for shaped traffic, as one ticked item; CPU check from stored facts.
- Apply restarts SQM (a few seconds; Wi-Fi stays up) through the normal rollback path. The queue section is the first `queue` section, or a new one that undo deletes. Result: plain A to F grade from loaded latency increase, with the measured download and upload in Mbit/s on the result screen.

### 7.4 Tuner (OB5)

- Inputs from the store: speed-test history, loaded latency, WAN byte counters, `tc -s qdisc` stats (offered only when `sqm-scripts` is installed), time of day.
- Raise after three tests at least 10% above the set rate. Lower 5% after two lagging tests (loaded latency 30 ms or more over idle). Cumulative `tc` drop and overlimit counters never trigger a cut: a healthy cake queue always has both. The set rate is the live queue value (`sqm.<section>.download`), never the offer plan. Speed tests are timed: six download streams for 8 s and four upload streams for 6 s, the first 2 s (TCP ramp-up) dropped, and the rate is the bytes over the rest of the window. Fixed-size transfers end before TCP fills a fast or far line and read low. Metered lines keep one short fixed transfer. Hosts are ordered by ping, nearest first (a 140 ms host such as OVH from India reads low on a short file; his history showed every test on OVH with upload 0 because Cloudflare failed), a 1.5 s probe estimates the speed and the test file is sized from it (Cloudflare byte count, or the smallest file of a host's ladder that lasts the 8 s window; capped at 256 MB), so a slow line never pulls a huge file and the window ends the stream, and a result lists the hosts that failed first (`skipped`). Check it in a virtual lab with `scripts/speedtest-lab.sh` (rate-limited network namespace, 200 Mbit/s, 50 and 150 ms RTT): reads 191 Mbit/s down, 163-197 up. Bounds: 50% to 95% of the best measured speed.
- A set rate below 50% of the best unshaped speed gets a raise suggestion to 90% of it (no history needed). With no unshaped speed measured, the card says so and points to Find best settings.
- Check now reads the device first (full config + SQM probe), then reloads the card; a failed read is an error, never stale numbers.
- Modes: Ask (default); Auto within bounds (opt-in, audited, undoable, changes only the two rates). Auto runs only off-peak (02:00-05:00 UTC), after six hours idle, never on a metered line or while busy.

### 7.5 Find best settings and night tune

- Why: a speed test taken while SQM shapes the line reads the capped rate, and a rate set from it sinks further each round. The real line speed is only known with SQM paused. A test taken with SQM on is stored with `shaped=true` in both the latest record and the history; the tuner's best measured speed ignores shaped tests, and the history shows them as "capped by smart queue". The offer result does not call a shaped test "already smooth".
- One run (`runSQMNight`, `cmd/openmanage/sqm_night.go`): read the live queue (needs an enabled queue section with rates), pause SQM (`enabled=0`), settle, measure up to three times (the median download is the line speed, the lower middle for two; this baseline is stored as the unshaped speed; stops early on a wrong path or busy line), then for 95%, 90% and 85% of the measured line speed set download and upload, settle, run the speed test and record idle and loaded latency. Rates follow OpenWrt SQM guidance: a little under the line rate; script, qdisc, link layer and overhead are left as the owner set them.
- Score: loaded latency at most 15 ms over idle is good; the fastest good rate wins; with none good, the least laggy wins; a rate that could not be tested never wins.
- Every change is a normal settings batch on the device's own queue section (named or anonymous), so it is audited, read back and rolled back on loss of contact. A night run's batches carry the `sqm.night_batch` setting label, so the settings history groups them under one "Smart queue test" row instead of filling with Off/On rows. Any failure, cancel or odd read-back puts the old enabled flag and rates back; if even that fails the run is `restore_failed` and the card says to check the device. A run row is stored first; a `running` row this process does not own (restart mid-run) is restored on the next scheduler tick.
- Find best settings (any time, admin, needs the pause acknowledgement): runs the same steps, puts the old values back, stores a `suggested` run. The card shows the line speed, each tried rate and its lag, and offers Apply (a second acknowledgement). Apply refuses a suggestion older than 24 h or when the rates changed since the run.
- Night tune (Auto mode only, separate opt-in with acknowledgement, per device): start hour (default **Quiet hours**: learned, see below; or a fixed hour) and the browser time zone, three-hour window, at most once every 20 h. Needs: Auto on, not metered, device not busy, WAN idle (under the busy limit, 2 Mbit/s or 3% of the best known line speed, over 20 s on the `tc` counters; unknown counters rely on the window). Keeps the best rate; no confirmation per run. Turning Auto off turns night tune off.
- Path check (app-host fallback only; the on-device test crosses the WAN port by construction): Each probe reads the WAN interface's received bytes (`sqm_iface_bytes`, fixed read op; interface = queue `interface`, else the WAN device) before and after; under 8 MiB for a 64 MiB test means the traffic did not cross this device, the run stops, old values come back and the card says so. The check fails closed: if the interface (queue `interface`, else the WAN device, first one that exists) or its counter cannot be read, the run stops.
- Never touches Wi-Fi or clients. Internet pauses a few seconds per step; the acknowledgement says so.
- Quiet hours (`quiet_hours.go`, `sqm_tuner_settings.night_hour_auto`, default on): the start hour is the quietest three-hour stretch of the local day, from the device's WAN rows in `usage_hourly` (last 21 days, received + sent). Per hour of day the median over days is used, so the app's own tests and one-off downloads do not move it; ties go to the hour nearest 03:00; time zone is the saved one, so any country or shift pattern works. It needs 3 samples for every hour of the day (about 3 days of usage); until then the fixed `night_hour` is used and the UI says it is still learning. Re-learned every scheduler tick; runs still need the WAN-idle check and the 20 h gap.
- Busy limit (Expert mode field, `sqm_tuner_settings.busy_limit_kbps`, 0 = automatic): overrides the automatic limit for this device, 0.1 to 1000 Mbit/s. The GET returns the limit in effect (`busy_limit_kbps`), the learned window (`quiet`) and `effective_hour`.
- Admin checks (a senior admin's habits, `sqm_night.go`): **CPU before** (`sqm_probe` `@@load`): load per core over 0.7 ends the run as `skipped` before anything changes; candidates above the CPU family's shaping ceiling (`sqmCPUCeiling`) are skipped; an unreadable CPU is not a veto. **Recheck after**: when a kept rate differs from the old one by more than 2%, wait, test again with the new rates; a download under 80% of the tested result, lag more than 25 ms worse than tested, or load per core over 0.9 puts the old rates back (`failed`, note says why). A busy line or failed recheck test is inconclusive and keeps the tested rate.
- Plan speed and far host (Expert fields `plan_down_kbps`, `plan_up_kbps`, 0 = not set, migration 129): a baseline above the plan (+5%) is capped at it; a baseline under 70% of the plan, or from a host with idle latency over 120 ms, never lowers the rate on a scheduled run: the old rates come back and the run is `suggested`. Raising is unaffected. Works on any line; with no plan entered only the far-host rule applies.
- Stored: `sqm_tuner_settings.night_*`, `plan_*_kbps`, `sqm_night_runs` (prior and chosen rates, baseline, candidates, note). Routes: `/sqm/night` (GET, PUT), `/sqm/night/run`, `/sqm/night/apply`.
- Rate-lowering audit & guards (2026-12-13):
  - **Tuner (`sqm_tuner.go`)**: lowering counts only the most recent 3 speed tests (at least 2 of 3 with >= 30 ms loaded latency rise) so old pre-SQM lagging tests never trigger repeated 5% cuts, and a single slow sample never lowers the rate. Auto mode stays off (`ask`) by default.
  - **Offer (`sqm.go`)**: refuses applying a shaped speed test as the line rate, and requires explicit plain-words confirmation (`confirm_low_rate`) before setting download below 50% of the best unshaped speed test. `sqmWANInterface` resolves UCI `@iface` aliases and preserves an existing physical SQM queue device rather than falling back to the logical name `wan` when a physical netdev is configured.
  - **Busy line**: before each night-tune probe and each manual test the WAN received rate is sampled for 3 s. The limit is 2 Mbit/s or 3% of the best known line speed, whichever is more (IoT and cameras must not block runs). Night tune stops above it (old rates restored); a manual test is refused above it with the rate in the message; the scheduled test needs the average since the last 5+ min old sample under it. An unreadable counter does not block a manual test.
  - **Night tune (`sqm_night.go`)**: when `keep=true` (Auto) would lower below `priorDown`, requires both baseline probes to succeed (`goodBase >= 2`) and refuses auto-lowering below 50% of `priorDown`; in either case it restores prior settings and stores a `suggested` run for owner confirmation.

## 8 Wi-Fi link (OB6)

Live (`wifiLinkUnlocked`). Two-node lab matrix open. A separate button, not part of AP setup: wired is best, the test needs the AP at its final place, other APs must exist first, and a wrong link can strand a device.

- Builds an 802.11s mesh point on an AP with no cable, joined to a parent (directly or by chain). Client networks stay; the mesh interface is bridged into the LAN. Needs full `wpad-mesh-*`.
- One shared non-DFS 5 GHz channel per mesh group. Changing it on an AP with clients needs the disconnect tick.
- Radio: 5 GHz first at -65 dBm or better. If weaker and 2.4 GHz is -70 dBm or better, offer "Link on 2.4 GHz (slower)" with a warning. Both weak: refuse. One radio per link; 2.4 GHz on channel 1, 6 or 11 at 20 MHz.
- Client Wi-Fi stays on both radios of a Wi-Fi-linked AP. The link never removes a client network; the done check reads that each is up.
- Airtime halves per hop: prefer one hop, warn at two or more. VLAN tags do not run over Wi-Fi links. 802.11r works across mesh APs. STP is enabled on both bridges; the check flags "has cable and mesh" (C1d).

### 8.3 Flow

1. Pre-check (read-only, ingested): scan from the final place; signal to candidate parents on both radios; radios; `wpad` variant; flash; mesh gate.
2. Plan with diff. No key in the plan.
3. Apply with the cable plugged in. Rollback window 5 minutes for this step only: a named exception to 60 s, passed as an engine parameter. STP first as its own staged step, then wait until a port forwards, then the mesh apply. Verify: peer established, authenticated, authorized, stable, and a probe frame crosses. A cable-only pass is not enough. A later node failure restores earlier nodes in reverse order.
4. App undo: each node's old state is sealed in `mesh_apply_undo` (migration 114). `POST /api/network/mesh/undo` restores the newest open record per node and stops at the first failure. Older setups answer 409.
5. "Unplug the cable now": computed from a re-probe of every node after the last applies (up to four retries, 5 s apart). An unreachable node's on-device rollback restores wired config.
6. Stored as `network_links` (medium `mesh`). Link health card when the peer drops or signal falls below -75 dBm.

### 8.4 Mesh security (OB6a)

- SAE only (WPA3-SAE, PMF on). No open, WPA2, or PSK fallback.
- Same full `wpad-mesh-*` (same name and same upstream release; the `-rN` packaging revision may differ, so snapshot and stable builds of one hostapd release match) on every node. `meshWpadCheck` classifies each node `ok`, `basic_or_mini`, `mixed_build`, or `unknown`, from stored package records. It never picks across SSL libraries. Mesh apply waits until two nodes match.
- Random mesh ID; random 32-character key generated on the server and written once through the sealed path. The store keeps a digest and `security: sae`. "Change mesh key" rewrites all members in one batch and rolls back all on one failure.
- Limit: all members share one key; a stolen member means "Change mesh key". An open or foreign mesh raises an attention card; nothing changes automatically.

### 8.5 No-cable mode (MC1)

For an AP the app reaches only over Wi-Fi (`mesh_nocable.go`). The request lists `no_cable_ids` and the typed mesh ID in `confirm_no_cable`; the cable tick is hidden.

- Preflight: at least one selected AP keeps its cable; stored signal known and at least -75 dBm.
- Order: STP step on cabled nodes. A no-cable node stages `stp=1` inside its own armed apply (`foldSTP`; one device timer reverts radio, mesh and bridge together, so no app-side bridge restore is needed after a failure; `undo.STPChanged` is set at confirm). The timer is rpcd `uci apply` rollback, not a shell `timeout`. Each node is armed with its own 5-minute rpcd rollback timer, nothing confirmed. Each is read back over a fresh connection (reconnect up to 120 s), and every node must show a mesh peer with frames. Then cabled nodes are confirmed, then no-cable nodes.
- A failure before the first confirm rolls back everything, actively or by the AP's own timer. A confirm failing after all passed rolls back unconfirmed nodes and undoes confirmed cabled nodes. A confirmed no-cable node keeps the link and is reported. Cable mode stays the default. No stored signal: `meshNoSignalReason` names access points whose radios are all disabled in the stored config, else tells the user to press Check signal (card button, `POST /api/network/mesh/precheck` on the ticked nodes, stores `neighbour AP` rows with `signal`) or use cable mode. Node pill states (`meshNodeLinkState`): Not linked, No wireless peer yet (section set, 0 peers), Linked.

## 12 Mesh groups (MJ1)

Live (`meshJoinUnlocked`). A group is a named set of APs acting as one Wi-Fi network. Wired members use sections 4 and 5 and the roaming profile; wireless members use section 8. The Add-AP wizard only records the choice and hands off. It writes no Wi-Fi setting.

- `mesh_groups` and `mesh_group_members` hold the typed choice.
- `GET /api/network/mesh-groups`: stored groups, plus groups derived from roaming runs and `network_links` rows with `medium='wifi_backhaul'`. Never writes.
- `POST /api/network/mesh-groups/plan`: ordered `ap_setup`, `roaming_profile`, `link_by_wifi` steps with preview routes, blockers, warnings. No key.
- `POST /api/network/mesh-groups/commit`: re-runs the plan; writes only group rows and one `mesh_group.change` audit event. The new member stays `pending`.

## Open work

| id | Item | Needs |
| --- | --- | --- |
| OB0b | Prepare a fresh device by each path on 23.05, 24.10, 25.12; enrol; no clash. Click paths unverified. Empty-password SSH login on 24.10 and 25.12 | Lab devices |
| OB1 | End-of-wizard button on the add-AP flow; shown-once device password | Build |
| OB2 | Third device copies the network; server-side channel pick; fast-roaming card for the other AP | Third lab device |
| OB3 | Lab VM router first, then a real replace with the owner's go-ahead | L5, L11, L12; gate closed |
| OB4 | Shaping verified with `tc`; grade moves on a loaded link; CPU limits for cake per chip | Lab |
| OB5 | Time-of-day rates | Typed cron item |
| OB6 | Link up, unplug, survives; forced-failure restore; two-node failure; re-probe; repeat from `stp=0` | Two lab devices |
| OB6a | Key matrix: right key joins; wrong key refused; partial change rolls back; `wpad-basic` refused; parent reboot; 802.11r; no key text in DB or logs | Two lab APs |
| 8.2 | Forwarding choice: HWMP or batman-adv | Lab run |
| MJ2 | Add-wizard join or new step, partner pick, plan and done cards | Planned. Needs MJ1, O4, AE1-AE4 |
| MJ3 | Wi-Fi page Mesh card; Home card; Expert-only leave | Planned. Needs MJ2 |
| Not built | Switch setup, RADIUS, VLAN-carrying links, AP guest zone, batman-adv multi-hop | Not planned here |

## Decisions

- WPA2-PSK by default, PMF optional; WPA3 under "More".
- First contact is path A. Path B is dropped (no host networking).
- Device password shown once, never stored. 6 GHz off in v1.
- Metered line: one capped speed test, no schedule.
- Wi-Fi link step: 5-minute rollback window. No other exception to 60 s.
- Uplink in the WAN port: stop and ask. No automatic bridging.
- SQM tuner default Ask; Auto is opt-in and setup never turns it on.
- A Wi-Fi-linked AP keeps client Wi-Fi on both radios. Mesh links use 5 GHz first, one hop recommended.
