# One-button setup: first AP, next APs, fresh router, SQM, Wi-Fi link

Design, 2026-11-16. Status: proposed, not built. Planning only; no feature code. Slices in [section 9](#9-slices).

Contents: [1. Goal](#1-goal-and-verdict) · [2. Rules](#2-rules-that-hold-everywhere) · [3. Engine](#3-engine-reuse-do-not-rebuild) · [4. First AP](#4-first-ap) · [5. Next AP](#5-next-ap-copy-the-network) · [6. Fresh router](#6-fresh-router) · [7. SQM](#7-sqm-newbie-offer-and-tuner) · [8. Wi-Fi link (mesh)](#8-wi-fi-link-between-aps) · [9. Slices](#9-slices) · [10. Questions](#10-questions-defaults-in-brackets)

## 1. Goal and verdict

One button per job, a few plain questions, best settings pre-filled, every write safe and undoable:

| Job | Button | Verdict |
|---|---|---|
| First AP | "Set up this access point" | Feasible. Mostly built parts (enroll wizard, template planner, batch engine, sealed secrets, roaming profile, auto channel, IPAM plan). New: rule set for "best" values, plan builder, one card. |
| Next AP | same button, no questions | Feasible. Copy from the stored config of the existing APs (store, not live). Change only what must differ. |
| Fresh router | "Set up this router" | Feasible if the app can reach the device. Hard part is first contact (default address clash, both roles), see 6.1. |
| SQM | offer on the router card | Feasible on OpenWrt 24.10 (opkg) and 25.12 (apk): `sqm-scripts` + `kmod-sched-cake`. Needs a CPU check and the flow-offload trade-off. |
| SQM tuner | later, own module | Feasible. Data from speed tests, latency probes and `tc -s qdisc`, all stored. |
| Wi-Fi link (mesh) | "Link by Wi-Fi", separate | Feasible, riskiest part. 802.11s needs a full `wpad-mesh-*`, a shared 5 GHz channel and a lab run on two devices first. |

**Wired first, always.** A wired "mesh" (cabled APs, one Wi-Fi network, uniform roaming) is what AP setup builds (sections 4 and 5): same network, 11r/k/v, spread channels, no extra link to create. The Wi-Fi link below is only for an AP that has no cable, never preferred over a cable, and the setup card says "use a cable if you can".

**Decision: the wireless link (802.11s) is a separate button, not part of AP setup.** Why:

1. Wired is best. The existing check C1d already calls mesh on a wired AP wasted airtime. AP setup assumes wired and never creates a mesh.
2. A wireless link must be tested from the AP's final place (signal to a parent AP), so the AP must be enrolled and configured first, usually by cable at a desk.
3. It needs the other APs to exist (parent, shared channel, same roaming network), so it comes after "all devices added".
4. A wrong link can strand a device. It needs its own safety flow (8.3).

AP setup still helps: it detects "no cable link" and ends with a card "This access point has no cable. Link it by Wi-Fi?" that opens the same button.

## 2. Rules that hold everywhere

- Newbie words: "Set up my access point", "Make my internet smooth under load (SQM)". Raw terms (UCI, 802.11r, cake) only under "Details".
- Generic: defaults come from rules and from what the store knows about this network, never from one home's values.
- Never change an existing SSID or password. A target that already has enabled Wi-Fi networks is in **adopt mode**: shown, kept, only missing items added.
- Never disconnect clients without a ticked opt-in (same wording as the settings editor). A fresh device usually has none.
- Every write goes through the Section 3 path: preview with diff, pinned encrypted backup, apply with automatic rollback, read-back over a fresh connection, audit. No new write path.
- Secrets (Wi-Fi keys, PPPoE login, mesh key) use the sealed S4 path: never in a plan, audit, log or API answer.
- Reads and answers go through the device-data store ([device-data](device-data.md)): config, facts and observations are read from it; anything learned (speed test, tc stats, scan, mesh signal) is ingested into a bucket (Probes and tests, Traffic, Radio environment); user answers go through `setUserFact`. Reading live is only for "Check again", and it ingests.
- Firmware is never touched. Packages are installed only after a visible "needs package X" line and a click, via the existing package install path.
- Nothing runs on its own except the opt-in tuner (7.4), which defaults to Ask.

## 3. Engine: reuse, do not rebuild

| Need | Reuse |
|---|---|
| Fresh-device enroll (password once, key installed) | add-AP wizard (`enrollment.go`) |
| Plan list the user can untick, apply order, pinned backup, sealed passphrase copy | Slice T (`device_template.go`, [settings](settings.md) "Slice T") |
| Typed writes with disruption ack and 60 s rollback | settings editor batch engine (`config_change_batch.go`, `staged_apply.go`) |
| Roaming options (11r, 11k, 11v, mobility domain), consistency | roaming profile ([wifi](wifi.md)) |
| Channels | auto channel and radio plan ([wifi](wifi.md), W10 radio plan) |
| Management address | IPAM address plan, role `ap` or `router` ([addresses](addresses.md)) |
| Checks after apply | best-practice checks (read-only) |
| Package installs | `package_install.go` (opkg and apk) |
| Wi-Fi package swap | R1 / #470 (draft) |

New code is one thing: a **setup profile**. It is a pure function `buildSetupPlan(role, store, answers) -> plan` with a typed item list shaped like Slice T plan items, so Slice T's apply runs it. Rules live in one table (`setup_profiles.go`) with a name, a reason string for the UI, and a package requirement. No second planner, no second apply path.

## 4. First AP

Starts at the end of the add-AP wizard, or "Set up" on an enrolled AP that has no network profile yet. Shown when the store has no other enrolled AP serving Wi-Fi.

### 4.1 Questions (max five, one card at a time)

1. Country (required by law for radio power and channels; pre-filled from the timezone guess).
2. Wi-Fi name (SSID). Skipped in adopt mode.
3. Wi-Fi password: generated and shown once, or typed. Skipped in adopt mode.
4. Name of the AP (e.g. "Living room"); pre-filled "AP 1". Becomes hostname and room label.
5. Keep guest/IoT Wi-Fi off? Not asked. Guest/IoT stay with their own features.

### 4.2 Best values (rules, each with a "why" line)

| Area | Value | Why |
|---|---|---|
| Security | WPA2-PSK (`psk2+ccmp`), management frame protection optional (`ieee80211w=1`) | Works on old and new devices. WPA3-only and required PMF break some clients (Echo EM3 case). WPA3 mixed under "More". |
| 2.4 GHz | channel 1, 6 or 11, 20 MHz | 40 MHz on 2.4 hurts neighbours and speed in busy areas. |
| 5 GHz | non-DFS channel (36-48 or 149-161), 80 MHz | DFS is opt-in because radar hops drop clients (matches the editor, which refuses DFS). |
| Power | default; `disassoc_low_ack` on | Lowering power is a later multi-AP tweak. |
| Roaming | 11k and 11v on (if the installed `wpad` supports them); **11r off on a single AP** | 11r does nothing with one AP and breaks some old clients. Turned on across APs in 5. |
| DHCP and DNS | role AP: DHCP off, DNS to the router | Same as Slice T. |
| Address | IPAM plan proposal for role `ap`; reserved lease kept | Never move a connected device. |
| System | timezone, NTP, hostname | From answers and the store. |
| Not touched | existing SSIDs, passwords, mesh/sta interfaces, VLANs, firewall | Hard rules. |

If `wpad` is `mini` or `basic`, the plan says what it unlocks and offers the Wi-Fi package upgrade as a separate click; setup still works without.

### 4.3 After apply

Run best-practice checks, show "All good" or the findings; store the result. The AP's config and a "network profile" (section 5) are in the store.

## 5. Next AP: copy the network

No questions except the AP name.

1. **Network profile** is derived from the store, not live: the stored configs of the enrolled APs vote on SSIDs, security, passphrase-by-reference, roaming options, country, timezone, NTP, DNS target. If APs disagree, show the existing consistency finding and let the user pick a source AP or fix first.
2. **Copy** the profile through Slice T (passphrases over the sealed path). Never copy: hostname, MACs, radio paths, IPs, mesh/sta interfaces, keys, anything secret-shaped.
3. **Change** what must differ:
   - Channels: pick from the radio plan using stored scans and the other APs' channels (spread 1/6/11; 5 GHz non-DFS, avoid a neighbour AP's channel).
   - Address: next from the IPAM plan.
   - Hostname and room label from the answer.
4. **Fast roaming:** the new AP is the second AP, so 802.11r becomes useful. The plan includes it for the new AP. Turning it on for the existing AP is a change on a live device, so it appears as one separate card "Turn on fast roaming on [AP 1] too?" opening the existing roaming profile preview with its disconnect warning and opt-in. Not auto.
5. Checks and store update as in 4.3.

## 6. Fresh router

### 6.1 First contact (applies to APs and routers)

A fresh OpenWrt device sits at `192.168.1.1`, runs its own DHCP server, and has no root password. Plugged into a live LAN it clashes with the router and hands out rogue leases. So it must never be plugged into the live network before it has its own address. Paths, best first:

| Path | How | Needs |
|---|---|---|
| **A. Prepare helper (v1, default)** | "Prepare a new device" asks the role and picks the address from the IPAM plan (reserved). It shows 3 steps with a copy button: connect the device by cable to your PC only, open its page or SSH at 192.168.1.1, paste the short block (LAN set to the planned address and gateway, DHCP server off, SSH on), then plug it into the network. The wizard then enrolls it at that address. Replaces a router: same block, address kept. | Nothing new. A pasted block here only sets the address; the real setup still runs through OpenManage. |
| **B. Auto, same segment** | The app finds the fresh device by IPv6 link-local (all-nodes ping, unknown MAC with SSH open), connects over it (the IPv4 clash does not matter), sets the planned address and DHCP off, then continues. Safe only if the device is plugged into an isolated port or switch first, because of the rogue DHCP. | Host networking for the app (not default Docker bridge), same L2 segment. Later slice. |
| **C. First-boot image (later)** | OpenManage-built image from self-hosted ASU ([firmware](firmware.md)): LAN is a DHCP client, DHCP server off, SSH key preinstalled, so the device appears by itself and is safe on a live LAN. | ASU mode (planned) and a flash. |

**Replace** the current router (old unplugged, same `192.168.1.0/24`): the device is reachable as is; the wizard probes `192.168.1.1` first.

If the device has no root password, OpenManage sets a generated one stored sealed (shown once, same Reveal rules as other secrets) as part of the first apply, since the wizard needs a password once.

### 6.2 Questions (max five)

1. Internet type: Automatic (DHCP), PPPoE (login, password), Fixed address. Auto-detect by a read-only check of the WAN port; the guess is pre-selected.
2. ISP VLAN tag (only under "More", with the usual ISP hints).
3. Network name and password for Wi-Fi if the device has radios; skipped when it has none.
4. Home network address range: pre-filled from IPAM (keep the current range in a replace); DHCP pool from the IPAM pool suggestion.
5. Admin password for the device page (generated, shown once).

### 6.3 Best values

LAN and DHCP range from IPAM; DNS: ISP default or the user's choice (e.g. their own filter), never forced; NTP and timezone from the browser; IPv6 default as shipped; `packet_steering` on for multi-core CPUs; flow offloading on unless SQM is chosen (7.3); firewall defaults untouched; SSH on LAN only; no WAN exposure. Role `router`.

"Replace my router" shortcut: if a stored backup or config of the old router exists, offer "copy settings from the old router" (the planned replace flow, [guided-care](guided-care.md) G9b) instead of rules.

After apply: WAN up read-back, check that the app host still reaches the internet, best-practice checks. Automatic rollback covers a bad WAN setting.

## 7. SQM: newbie offer and tuner

### 7.1 Offer wording (card on the router, after WAN is up)

> **Keep your internet smooth when it is busy.** When someone downloads a lot, video calls and games can lag. This feature keeps lag low. It needs a quick speed test (about 30 seconds, nothing is installed on your phone or PC). It slows the top speed a little (about 10%) in return for steady speed. [Turn it on] [Not now] [What does this do?]

"Details" names SQM, cake, and the speed percentages. "Not now" is remembered (user fact); asked again only if the tuner sees heavy lag.

### 7.2 Speed test (from the app, not the router)

The OpenManage server measures through the router: multi-stream download and upload to a public speed host (a list of 4 hosts tried in order, first one that answers wins: Cloudflare, plus three others chosen at build time such as Hetzner, OVH and Tele2 test files; user may edit the list), plus latency while loaded. Why not on the router: no package, no CPU spent on the device being tuned, works on any model. Limits: the app host must be wired and behind this router; say so, and refuse if the host is on Wi-Fi or the path does not leave through this WAN. It sends the public address to the speed host; the card says so and asks once. Three runs, take a high-but-stable value; each result is ingested (Probes and tests, `speedtest`: down, up, loaded and idle latency, time).

### 7.3 Settings (generic, one table in code)

| Item | Value | Why |
|---|---|---|
| Package | `sqm-scripts`, `kmod-sched-cake` (via package install; opkg or apk) | Needed. Shown as a line before the click. |
| Interface | the WAN device that carries the traffic; shape on it (on PPPoE the `pppoe-wan` device) | Mixed up interface is the common bug; read from the stored config. |
| Qdisc and script | `cake`, `piece_of_cake.qos` | Simple and robust. |
| Rates | 90% of measured, start 85% if the runs vary by more than 10% | Leaves headroom so the queue stays on the router. |
| Overhead | `ethernet`, 44 bytes by default; PPPoE or cable type refines it | 44 is safe for most links, costs 1-3% speed. |
| Flow offload | must be off for shaped traffic | Offload bypasses the shaper. The card states the trade-off (lower top routing speed), and it is one ticked item, never silent ([bandwidth](bandwidth.md) rule: never turned off by itself). |
| CPU check | from stored facts: fast enough for the measured speed? | Weak CPU at gigabit gets a plain warning and a lower target. Eg MT7621-class cakes about 400-500 Mbit/s. Values to be measured, not assumed. |

Applying restarts SQM (a few seconds of internet pause, Wi-Fi stays connected). Disclosed, in the preview, through the normal rollback path. Result card: lag before and after as a plain grade (A to F by loaded latency increase), with the numbers under Details.

### 7.4 Tuner (own module, later)

Inputs, all from the store: speed-test history (scheduled, opt-in, only when WAN has been idle for 5 minutes, off-peak), loaded-latency probes, WAN byte counters by hour (Traffic bucket), `tc -s qdisc` stats (drops, backlog, peak delay; a new read-only op, ingested), and the time of day.

Rules (suggest only):

- Measured top speed 10% or more above the set rate on three tests: suggest raising.
- Loaded latency rising 30 ms or more over idle on two tests, or heavy drops: suggest lowering 5%.
- A clear evening slowdown (cable): suggest a time-based rate later (needs a typed cron item; out of v1).
- Bounds: never below 50% or above 95% of the best measured speed.

One card at a time: "Your internet looks faster than the limit we set. Raise it?" with recommended value filled. Modes: **Ask** (default), **Auto within bounds** (opt-in, audited, undoable, only changes the two rates). Every change is a normal settings batch. Tuner never runs on a device the busy-claim holds.

## 8. Wi-Fi link between APs

### 8.1 What it builds

An 802.11s mesh point on the 5 GHz radio of an AP with no cable, joined to a parent AP that has a cable (directly or via a chain). The client-serving AP network stays as is; the mesh interface is added next to it and bridged into the LAN. Mesh key: generated, sealed path. Mesh needs a full `wpad-mesh-*` (not `basic`/`mini`); the package swap is a separate prior click.

### 8.2 Facts and limits (plain)

- One shared 5 GHz channel for all mesh members, non-DFS; auto channel already skips radios with a mesh (wifi.md); the link button sets that channel for the group.
- Same-radio AP plus mesh halves airtime per hop. Prefer one hop; warn on two or more.
- 2.4 GHz is never used for the link.
- Tagged VLANs do not run over Wi-Fi links ([vlans](vlans.md) V10); an AP-local guest zone is the later answer.
- 802.11r works across mesh-linked APs when `ft_over_ds` is off (over-the-air) and keys are generated locally, which the roaming profile already does.
- Loops: a mesh-linked AP that later gets a cable creates a loop. STP is enabled on the bridges at both ends as part of the link; the existing C1d check flags "has cable and mesh".
- Fine tuning (HWMP forwarding vs batman-adv) is decided by the lab run, not here.

### 8.3 Flow (safe against stranding)

1. **Pre-check (read-only, ingested):** the AP scans from its final place and reads the signal to each candidate parent. Needs at least -65 dBm, else "too far, move it or add a cable". Also: radios, `wpad` variant, free flash, open guards (existing mesh gate).
2. **Plan:** parent choice, channel, key, STP; preview with diff.
3. **Apply with the cable still plugged in**, with the automatic rollback window raised from 60 s to 5 minutes for this step; verify the mesh peer is established and stable and a probe frame crosses it (the cable alone would hide a broken link, so a cable-only pass is not enough).
4. Card: "Unplug the cable now." The app waits and reads over the new path. Reachable and stable: confirm, keep. Not reachable: the on-device rollback restores the wired config; plug the cable back and nothing is lost.
5. Store the link as a typed record (`network_links`, evidence kind `mesh`); "Link health" attention card if the peer drops or the signal falls below -75 dBm.

## 9. Slices

Each slice: own thread, Sonnet, one PR, plan.md updated in it. Sequential unless noted. They use store slices S0-S10 (done); no S11+ dependency.

| Slice | What | Done when |
|---|---|---|
| OB0 | `setup_profiles.go`: rule table, `buildSetupPlan` for roles ap/router, fresh-device fingerprint, network-profile derivation from the store. Pure code and tests; no UI, no writes. | Fixture tests: fresh AX23, adopt mode, two APs disagreeing, no `wpad` support, band missing. A test that no secret reaches a plan. |
| OB1 | First AP: questions card, apply through Slice T and batch engine, checks, "Set up this AP" in the add-AP wizard end and on the device page. | Lab: fresh AP set up in one run; grep of DB and logs finds no passphrase; rollback test. |
| OB2 | Next AP: copy from store, channel pick, IPAM address, separate "fast roaming for the other AP" card. | Lab: second AP copies; SSIDs and passwords of AP 1 unchanged; no client dropped. |
| OB0b | Prepare helper (6.1 A): address from IPAM, copy block, wizard prefill. Before OB1 so a fresh AP is reachable. | Lab: fresh device prepared, enrolled, no clash. |
| OB3 | Fresh router: first-contact probe, set root password sealed, WAN type detect, PPPoE sealed login, LAN from IPAM, checks. | Lab VM router, then real replace with his OK. |
| OB4 | SQM offer: app-side speed test (store), CPU check, package install, apply, before/after grade, offload item. | Lab shaping verified with `tc`; grade moves on a loaded link; "Not now" remembered. |
| OB5 | SQM tuner: `tc` stats op, idle scheduled tests, rules, one card, Ask and Auto modes. | Fixture tests for each rule and bounds; never runs while busy. |
| OB6 | Wi-Fi link: pre-check scan, plan, 5 minute rollback window, verify, unplug flow, link health card. Needs a lab run with two devices first. | Lab: link up, unplug, survive; forced failure restores wired config. |

Order: OB0, OB0b, OB1, OB2, OB3, OB4, OB5, OB6. OB4 can start after OB0. UI parts of each slice are listed in [ui.md](ui.md) section 12.

**Test device:** the Archer AX23 (192.168.1.3). Nishant factory-resets it before each test run, so every run starts from a fresh device (also exercises the 6.1 prepare helper). Writes only on his go-ahead; run sessions ask before any device or backup write. Router and mesh slices need the lab router or a second device.

Not built here: switch setup, RADIUS, VLAN-carrying links, guest zone on APs, batman-adv multi-hop, time-of-day SQM rates.

## 10. Questions (defaults in brackets)

1. Default Wi-Fi security WPA2 with optional PMF, WPA3 under "More"? [Yes, decided 2026-11-16.]
2. Speed test from the app host with a 4-host fallback list, asked once? [Yes, decided 2026-11-16.]
3. First contact for a clashing 192.168.1.1: v1 = prepare helper (6.1 A), auto link-local path and first-boot image later? [Yes, proposed 2026-11-16.]
4. SQM tuner default mode Ask, Auto opt-in? [Yes, decided 2026-11-16.]
5. Mesh only on the 5 GHz radio, one hop recommended? [Yes.]
