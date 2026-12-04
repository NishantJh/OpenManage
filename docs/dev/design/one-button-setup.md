# One-button setup: first AP, next APs, fresh router, SQM, Wi-Fi link

Design, 2026-11-16. Status: proposed, not built. Planning only; no feature code. Slices in [section 9](#9-slices). Reviewed 2026-11-16 against the store, settings-full and the UI v3 plan (`ui-redesign.md`, PR #617): findings in [section 11](#11-design-review-2026-11-16), already folded into the text.

Contents: [1. Goal](#1-goal-and-verdict) · [2. Rules](#2-rules-that-hold-everywhere) · [3. Engine](#3-engine-reuse-do-not-rebuild) · [4. First AP](#4-first-ap) · [5. Next AP](#5-next-ap-copy-the-network) · [6. Fresh router](#6-fresh-router) · [7. SQM](#7-sqm-newbie-offer-and-tuner) · [8. Wi-Fi link (mesh, security in 8.4)](#8-wi-fi-link-between-aps) · [9. Slices](#9-slices) · [10. Questions](#10-questions-all-answered-2026-11-17) · [11. Review](#11-design-review-2026-11-16) · [12. Mesh choice in Add wizard](#12-mesh-choice-when-adding-a-device)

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
- Reads and answers go through the device-data store (device-data): config, facts and observations are read from it; anything learned (speed test, tc stats, scan, mesh signal) is ingested into a bucket (Probes and tests, Traffic, Radio environment); user answers go through `setUserFact`. Reading live is only for "Check again", and it ingests.
- Firmware is never touched. Packages are installed only after a visible "needs package X" line and a click, via the existing package install path.
- Nothing runs on its own except the opt-in tuner (7.4), which defaults to Ask.
- Security rules (security review P6, P8, P9): a fresh device is enrolled only inside an open setup flow and only after the user confirms it is theirs; its host key is pinned at that moment and no secret is sent until the first plain apply has been read back. Speed-test hosts: HTTPS only, private, loopback and link-local addresses refused at dial time. The device password is shown once; the run record stores "password set", never the value.
- Same safety as the settings editor (settings-full section 5): hold-off and double verify, service health before confirm, the computed management check. So no setup slice writes to a device before L0a-L0e are merged (settings-full decision 6).
- One owner per fact (settings-full decision 5). Setup is a guided way to fill the owner, never a second copy: Wi-Fi name and password belong to Wi-Fi > Networks, SQM options to the SQM settings page (L21), addresses to Addresses.
- Every device command uses only what stock OpenWrt has (shell builtins and default BusyBox applets), or names the package it needs. Each new command gets a word-list test like the config stamp's (`TestConfigStampCommandUsesOnlyStockTools`); `stat` taught us this (store review R1).
- Screens: every flow runs in the guided flow shell (`FlowShell`, UI slice UX8), offers on Home use the guided card. Simple shows one sentence per plan group; Expert opens "More choices" and the item list with tickboxes. Same plan, same safety.
- A setup run is a stored record (role, answers without secrets, plan items, step results), so a closed tab or a restart resumes at the same step and the run is in the audit trail.

## 3. Engine: reuse, do not rebuild

| Need | Reuse |
|---|---|
| Fresh-device enroll (password once, key installed) | add-AP wizard (`enrollment.go`) |
| Plan list the user can untick, apply order, pinned backup, sealed passphrase copy | Slice T (`device_template.go`, [settings](settings.md) "Slice T"). Limits today: it sends one ordinary batch (12 options, 4 sections: `config_change_batch.go:20-21`) and skips every management-class field (`device_template.go:132`). A first-AP plan is larger, so setup needs the L3 limits (64/16) or must split into ordered batches. |
| Typed writes with disruption ack and 60 s rollback | settings editor batch engine (`config_change_batch.go`, `staged_apply.go`) |
| Roaming options (11r, 11k, 11v, mobility domain), consistency | roaming profile ([wifi](wifi.md)); honours "never add roaming" networks (IoT) |
| One Wi-Fi network on every AP | shared Wi-Fi (fleet profiles F2-F4, `shared_wifi.go`): the owner of Wi-Fi name and password |
| Secrets other than Wi-Fi keys (PPPoE login, mesh key) | the general sealed path (settings-full L5). Today's sealed path is Wi-Fi only (`wifi_secret.go`). |
| Device password | settings-full L11 operation: shown once, never stored |
| Channels | auto channel and radio plan ([wifi](wifi.md), W10 radio plan) |
| Management address | IPAM address plan, role `ap` or `router` ([addresses](addresses.md)) |
| Checks after apply | best-practice checks (read-only) |
| Package installs | `package_install.go` (opkg and apk) |
| Wi-Fi package swap | R1 / #470 (draft) |

New code is one thing: a **setup profile**. It is a pure function `buildSetupPlan(role, store, answers) -> plan` with a typed item list shaped like Slice T plan items, so Slice T's apply runs it. Rules live in one table (`setup_profiles.go`) with a name, a reason string for the UI, and a package requirement. No second planner, no second apply path.

## 4. First AP

Starts at the end of the add-AP wizard, or "Set up" on an enrolled AP that has no network profile yet. Shown when the store has no other enrolled AP serving Wi-Fi.

### 4.1 Questions (max five, one card at a time)

1. Country (required by law for radio power and channels; pre-filled from the timezone guess, and the user must confirm it: a guess is never applied silently).
2. Wi-Fi name (SSID). Skipped in adopt mode.
3. Wi-Fi password: generated and shown once, or typed. Skipped in adopt mode.
4. Name of the AP (e.g. "Living room"); pre-filled "AP 1". Becomes hostname and room label.
5. Keep guest/IoT Wi-Fi off? Not asked. Guest/IoT stay with their own features.

### 4.2 Best values (rules, each with a "why" line)

| Area | Value | Why |
|---|---|---|
| Security | WPA2-PSK (`psk2+ccmp`), management frame protection optional (`ieee80211w=1`) | Works on old and new devices. WPA3-only and required PMF break some clients (Echo EM3 case). WPA3 mixed under "More" (settings-full L14 security picker, with the client-compatibility warning; guest networks may use OWE, see [guest-wifi](guest-wifi.md)). |
| 2.4 GHz | channel 1, 6 or 11, 20 MHz | 40 MHz on 2.4 hurts neighbours and speed in busy areas. |
| 5 GHz | non-DFS channel (36-48 or 149-161), 80 MHz. Where the country allows only one non-DFS 80 MHz block (36-48, most of Europe) and another AP is in range: 40 MHz, so two APs do not share one channel. | DFS is opt-in because radar hops drop clients (matches the editor, which refuses DFS until settings-full L0d gives timings). |
| 6 GHz radio (if any) | left off in v1, one line says so | 6 GHz needs WPA3 only, which breaks the WPA2 default. Later: its own network. |
| Power | default; `disassoc_low_ack` on | Lowering power is a later multi-AP tweak. |
| Roaming | 11k and 11v on (if the installed `wpad` supports them); **11r off on a single AP** | 11r does nothing with one AP and breaks some old clients. Turned on across APs in 5. |
| DHCP and DNS | role AP: DHCP off, DNS to the router, **and IPv6 address handout off** (`ra`, `dhcpv6`, `ndp` on `lan`) | Same as Slice T, which today sets only `ignore` (IPv4). An AP that still announces IPv6 breaks clients as badly as a second DHCP server. |
| Gateway | `lan` gets the router in the access point's own subnet (else its own stored gateway; never a router from another subnet) as gateway and DNS | Without it the AP has no time sync and cannot install packages. |
| Uplink port | pre-check: the cable to the network must be in a LAN port. If it is in the WAN port: "Move the cable to a LAN port" and stop. | In the WAN port the device acts as a second router. Bridging the WAN port is a management change; not in v1. |
| Address | IPAM plan proposal for role `ap`; reserved lease kept; a bare address keeps the device's stored prefix | Never move a connected device. |
| System | timezone, NTP, hostname | From answers and the store. |
| Not touched | existing SSIDs, passwords, mesh/sta interfaces, VLANs, firewall | Hard rules. |

If `wpad` is `mini` or `basic`, the plan says what it unlocks and offers the Wi-Fi package upgrade as a separate click; setup still works without.

### 4.3 After apply

Run best-practice checks, show "All good" or the findings; store the result. The AP's config and a "network profile" (section 5) are in the store. The result card offers "Find this device" (blinks its light, settings-full 5.5) so the user can tell which box on the shelf was just set up.

## 5. Next AP: copy the network

No questions except the AP name.

1. **Network profile.** If a shared Wi-Fi profile exists (fleet F2-F4), it is the profile: the new AP is added to its scope and the built fleet path applies it. No second source of truth. If none exists, the profile is derived from the store, not live: the stored configs of the enrolled APs vote on SSIDs, security, roaming options, country, timezone, NTP, DNS target; after the copy the flow offers "Keep all access points the same from now on" (saves it as a shared profile). If APs disagree, show the existing consistency finding and let the user pick a source AP or fix first.
   - Before the plan is shown, the source APs are refreshed once (the store's Refresh; it ingests), so a stale store cannot be copied. Devices with no typed records yet (store review R2) are refreshed the same way.
   - The store holds only a digest of each password. The password itself is copied AP to AP by the sealed path at apply time: the one live read of a secret, never stored.
   - Networks marked "never add roaming" keep that mark on the new AP.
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
| **A. Prepare helper (v1, decided 2026-11-17)** | "Prepare a new device" asks the role and picks the address from the IPAM plan (reserved). Connect the device by cable to your PC only, then one of two ways, each with a copy button: **(1) SSH command:** one line, pasted into a terminal (Windows, macOS and Linux all ship `ssh`); it sets the LAN to the planned address and gateway, turns the DHCP server off and keeps SSH on. The user types nothing but the device password when asked; a fresh device has none. **(2) Paste in LuCI:** for users with no terminal; the wizard shows the full exact click path and the block to paste. The path is kept in a table per OpenWrt version and updated when a new version moves it. Then plug the device into the network; the wizard enrolls it at that address. Replaces a router: same block, address kept. | Nothing new. The pasted line only sets the address; the real setup still runs through OpenManage. |
| **B. Auto, same segment (not built, decided 2026-11-17)** | Find the fresh device by IPv6 link-local and prepare it with no user step. Needs host networking for the app, which breaks a Windows installer, so it is dropped. Revisit only if a way without host networking is found. | Host networking: refused. |
| **C. First-boot image (later)** | OpenManage-built image from self-hosted ASU ([firmware](firmware.md)): LAN is a DHCP client, DHCP server off, SSH key preinstalled, so the device appears by itself and is safe on a live LAN. | ASU mode (planned) and a flash. |

**PC on the home network:** when the home subnet overlaps `192.168.1.0/24`, the PC must be disconnected from it (Wi-Fi off or home cable out) while cabled to the fresh device; the wizard shows the full order (copy, disconnect, run, reconnect, check) and the IPv6 handout goes off with DHCP (4.2 F9). Details: [ap-only-mode](ap-only-mode.md) section 6.

**Main router not OpenWrt:** same path A, address and gateway come from the foreign router's subnet: [ap-only-mode](ap-only-mode.md) section 6.

**AP-only follow mode (AE1, dark behind `apOnlyUnlocked`):** for an AP, the default `address_mode` is `follow`. The command turns the DHCP server and IPv6 handout off, installs a per-run public setup key, sets hostname `OM-AP-xxxxxx` and makes LAN a DHCP client, then restarts in the background. No address, gateway, subnet or reservation question; after the AP is plugged into a LAN port, AE2 finds it with that key and the wizard offers "Add it". `static` keeps path A.

**Replace** the current router (old unplugged, same `192.168.1.0/24`): the device is reachable as is; the wizard probes `192.168.1.1` first.

A fresh OpenWrt device has no root password and accepts an SSH login with an empty one from the LAN. The wizard enrolls with the empty password, installs its key, then sets a generated device password in the first apply. The password is shown once with an "I saved it" tick and never stored (settings-full decision 3; OpenManage logs in by key). **Confirm in lab** that 24.10 and 25.12 still accept the empty-password login.

**Order of the prepare helper** (shape checked against openUF's installer, review idea 10): every question first, then the plan in plain words, then the command; the command changes things in an order that keeps the device reachable on the PC cable to the end (address last); the wizard also shows a one-line undo (DHCP server back on, address back to `192.168.1.1`) for a device that was prepared but never enrolled. Exact commands are shown before they run; nothing is downloaded and piped to a shell (P6).

**Checks for path A.** (1) A test fails when a supported OpenWrt version has no entry in the LuCI click-path table, and adding a version to the support list means checking the path on that version (lab, with a screenshot). (2) The wizard checks the result before it enrolls: device answers at the planned address, its DHCP server is off, SSH is on; if not, it says which step failed. Lab decides the exact SSH line (host-key prompt for a device at `192.168.1.1` the PC has seen before) and the LuCI page used.

**Fresh-device fingerprint** (used by OB0): hostname `OpenWrt`, LAN `192.168.1.1`, no root password, Wi-Fi off or SSID `OpenWrt`, no user-installed packages. Anything else is adopt mode.

### 6.2 Questions (max five)

1. Internet type: Automatic (DHCP), PPPoE (login, password), Fixed address. Auto-detect by a read-only check of the WAN port; the guess is pre-selected.
2. ISP VLAN tag (only under "More", with the usual ISP hints).
3. Network name and password for Wi-Fi if the device has radios; skipped when it has none.
4. Home network address range: pre-filled from IPAM (keep the current range in a replace); DHCP pool from the IPAM pool suggestion.
5. (Not a question.) The device password is generated and shown once at the end. Nobody needs the device page, so nobody is asked to invent a password for it.

### 6.3 Best values

LAN and DHCP range from IPAM; DNS: ISP default or the user's choice (e.g. their own filter), never forced; NTP and timezone from the browser; IPv6 default as shipped; `packet_steering` on for multi-core CPUs; flow offloading on unless SQM is chosen (7.3); firewall defaults untouched; SSH on LAN only; no WAN exposure. Role `router`.

"Replace my router" shortcut: if a stored backup or config of the old router exists, offer "copy settings from the old router" (the planned replace flow, guided-care G9b) instead of rules.

After apply: WAN up read-back, check that the app host still reaches the internet, best-practice checks. A WAN change does not touch the management path, so the 60 s confirm is about reaching the device, not about the internet. PPPoE can take longer than 60 s to come up: "internet not up yet" is shown as a result with "Check the login" and "Put the old settings back" (Undo), never a silent rollback and never a false "all good".

If the WAN gets a private address (an ISP box in front does the routing), say so in one plain line: port forwards and the speed limit work best on the outer box, or with that box in bridge mode. Read-only; nothing is changed for it.

## 7. SQM: newbie offer and tuner

### 7.1 Offer wording (card on the router, after WAN is up)

> **Keep your internet smooth when it is busy.** When someone downloads a lot, video calls and games can lag. This feature keeps lag low. It needs a quick speed test (about 30 seconds, nothing is installed on your phone or PC). It slows the top speed a little (about 10%) in return for steady speed. [Turn it on] [Not now] [What does this do?]

"Details" names SQM, cake, and the speed percentages. "Not now" is remembered (user fact); asked again only if the tuner sees heavy lag.

### 7.2 Speed test (from the app, not the router)

The OpenManage server measures through the router: multi-stream download and upload to a public speed host (a list of 4 hosts tried in order, first one that answers wins: Cloudflare, plus three others chosen at build time such as Hetzner, OVH and Tele2 test files; user may edit the list), plus latency while loaded. Why not on the router: no package, no CPU spent on the device being tuned, works on any model. Limits: the app host must be wired and behind this router; say so, and refuse if the host is on Wi-Fi or the path does not leave through this WAN. The app cannot see its own cable from inside a container, so it uses the store: its MAC must be seen on a wired port (forwarding table), else the card asks once. **Data use:** the first question is "Is your internet limited by data (mobile, metered)?". If yes: one short run with a byte cap, and no scheduled tests ever. It sends the public address to the speed host; the card says so and asks once. Three runs, take a high-but-stable value; each result is ingested (Probes and tests, `speedtest`: down, up, loaded and idle latency, time).

### 7.3 Settings (generic, one table in code)

The option table lives in the settings catalog file for `sqm` (settings-full L1, L21), so the SQM settings page and this offer write the same options through the same owner.

| Item | Value | Why |
|---|---|---|
| Package | `sqm-scripts`, `kmod-sched-cake` (via package install; opkg or apk) | Needed. Shown as a line before the click. |
| Interface | the WAN device that carries the traffic; shape on it (on PPPoE the `pppoe-wan` device) | Mixed up interface is the common bug; read from the stored config. |
| Qdisc and script | `cake`, `piece_of_cake.qos` | Simple and robust. |
| Rates | 90% of measured, start 85% if the runs vary by more than 10% | Leaves headroom so the queue stays on the router. |
| Overhead | `ethernet`, 44 bytes by default; PPPoE or cable type refines it | 44 is safe for most links, costs 1-3% speed. |
| Flow offload | must be off for shaped traffic | Offload bypasses the shaper. The card states the trade-off (lower top routing speed), and it is one ticked item, never silent ([bandwidth](bandwidth.md) rule: never turned off by itself). The opposite choice (offload on, SQM off) is the "Faster routing" option in [offload](offload.md); the two never run together. |
| CPU check | from stored facts: fast enough for the measured speed? | Weak CPU at gigabit gets a plain warning and a lower target. Eg MT7621-class cakes about 400-500 Mbit/s. Values to be measured, not assumed. |

Applying restarts SQM (a few seconds of internet pause, Wi-Fi stays connected). Disclosed, in the preview, through the normal rollback path. Result card: lag before and after as a plain grade (A to F by loaded latency increase), with the numbers under Details.

The queue section is resolved from the stored config: the first `queue` section, named (`sqm.eth1`) or anonymous (`sqm.@queue[0]`). If the device has none, the apply creates one through the section-ops engine (same options, same preview, undo deletes it); the apply batch is flagged `editor_batch`, so Settings > history offers Undo for it (restores byte-identical `/etc/config/sqm`; SQM, interface and offload fields are `Removable`); the preview says "Create smart queue" instead of "Edit smart queue".

### 7.4 Tuner (own module, later)

Inputs, all from the store: speed-test history (scheduled, opt-in, only when WAN has been idle for 5 minutes, off-peak), loaded-latency probes, WAN byte counters by hour (Traffic bucket), `tc -s qdisc` stats (drops, backlog, peak delay; a new read-only op, ingested), and the time of day.

Never runs on a metered line (7.2). `tc` comes with `sqm-scripts`; the stats operation is offered only when that package is installed.

Rules (suggest only):

- Measured top speed 10% or more above the set rate on three tests: suggest raising.
- Loaded latency rising 30 ms or more over idle on two tests, or heavy drops: suggest lowering 5%.
- A clear evening slowdown (cable): suggest a time-based rate later (needs a typed cron item; out of v1).
- Bounds: never below 50% or above 95% of the best measured speed.

One card at a time: "Your internet looks faster than the limit we set. Raise it?" with recommended value filled. Modes: **Ask** (default), **Auto within bounds** (off by default, opt-in, audited, undoable, only changes the two rates). Every change is a normal settings batch. Tuner never runs on a device the busy-claim holds.

## 8. Wi-Fi link between APs

### 8.1 What it builds

An 802.11s mesh point on the 5 GHz radio of an AP with no cable, joined to a parent AP that has a cable (directly or via a chain). The client-serving AP network stays as is; the mesh interface is added next to it and bridged into the LAN. Mesh key: generated, sealed path. Mesh needs a full `wpad-mesh-*` (not `basic`/`mini`); the package swap is a separate prior click.

### 8.2 Facts and limits (plain)

- One shared 5 GHz channel for all mesh members, non-DFS; auto channel already skips radios with a mesh (wifi.md); the link button sets that channel for the group. This undoes the channel spread from section 5 for those APs: the preview says so, and changing the channel of an AP with clients needs the disconnect tick.
- The link changes how OpenManage reaches the device, so it passes the management check (settings-full L4, which knows Wi-Fi uplinks). Turning on STP on the parent is a write on a live AP with its own tick.
- Same-radio AP plus mesh halves airtime per hop. Prefer one hop; warn on two or more.
- **Link radio: 5 GHz first, 2.4 GHz as fallback** (decided 2026-11-17). The pre-check reads the signal to each parent on both radios. 5 GHz at -65 dBm or better: link on 5 GHz. 5 GHz too weak but 2.4 GHz at -70 dBm or better (far APs, thick walls): the card offers "Link on 2.4 GHz (slower)" with a plain warning that speed behind this AP will be low and shared with 2.4 GHz clients, plus "move it closer" and "add a cable" as the better fixes. Both too weak: refuse. One radio per link, never both at once (no gain, double airtime cost). 2.4 GHz link uses channel 1, 6 or 11 at 20 MHz, shared by the group. The 2.4 GHz threshold is a first value; lab sets it. **Client Wi-Fi stays on both radios** of a Wi-Fi-linked AP, so old 2.4 GHz-only devices keep working (his rule 2026-11-17); the link button never removes or turns off a client network, and its done-check reads back that every client network on both radios is still up.
- Tagged VLANs do not run over Wi-Fi links ([vlans](vlans.md) V10); an AP-local guest zone is the later answer.
- 802.11r works across mesh-linked APs when `ft_over_ds` is off (over-the-air) and keys are generated locally, which the roaming profile already does.
- Loops: a mesh-linked AP that later gets a cable creates a loop. STP is enabled on the bridges at both ends as part of the link; the existing C1d check flags "has cable and mesh".
- Fine tuning (HWMP forwarding vs batman-adv) is decided by the lab run, not here. Security rules: 8.4.

### 8.3 Flow (safe against stranding)

1. **Pre-check (read-only, ingested):** the AP scans from its final place and reads the signal to each candidate parent. On 5 GHz it needs at least -65 dBm; below that the 2.4 GHz fallback is offered if its signal allows (8.2), else "too far, move it or add a cable". Also: radios, `wpad` variant, free flash, open guards (existing mesh gate).
2. **Plan:** parent choice, channel, key, STP; preview with diff.
3. **Apply with the cable still plugged in**, with the automatic rollback window raised from 60 s to 5 minutes for this step (an exception to settings-full decision 4, which keeps 60 s; the engine gets the window as a parameter in L0d, and only this flow may raise it); **STP is enabled first as its own staged step** (90 s window), and the bridge rebuild (about 30 s) is waited out until a port is forwarding before the mesh apply starts; verify the mesh peer is established and stable and a probe frame crosses it (the cable alone would hide a broken link, so a cable-only pass is not enough). If a later node fails, the earlier applied nodes are restored in reverse order with the normal staged undo (L12-2). **App undo (2026-12-04):** each applied node keeps its old state sealed in `mesh_apply_undo` (migration 114; the old mesh key stays encrypted). `POST /api/network/mesh/undo` (admin; cable-in and reconnect ticks like the apply; 1 to 3 nodes) restores the newest open record of each node, newest first, with the same staged undo and STP restore, and stops at the first failure. `GET /api/network/mesh` lists `undoable_ids`; the Link by Wi-Fi card shows "Undo Wi-Fi link". Setups made before migration 114 have no saved state and answer 409. Stored mesh-group rows are not touched (use Leave this mesh).
4. Card: "Unplug the cable now." The app waits and reads over the new path. Reachable and stable: confirm, keep. Not reachable: the on-device rollback restores the wired config; plug the cable back and nothing is lost. The unplug prompt is computed from a re-probe of every node after the last one applies, so a node verified before its peer existed does not keep it off (L12-3). The re-probe retries up to 4 times, 5 s apart, while a node shows no peer or frames, and its result replaces the node's earlier "did not come up" text (lab 2026-12-03).
5. Store the link as a typed record (`network_links`, evidence kind `mesh`); "Link health" attention card if the peer drops or the signal falls below -75 dBm. The refresh runs the mesh probe and stores `mesh_peers` and `mesh_seen` in the `wifi / mesh uplink` record, so the link-health card reads the store (L12-4).
6. **No-cable mode (MC1, 2026-12-04, `mesh_nocable.go`).** For an AP the app reaches over Wi-Fi only (also one just added over Wi-Fi). The request lists `no_cable_ids` and the typed mesh ID in `confirm_no_cable`; the card hides the cable tick and shows a warning and the typed field. Stricter preflight: at least one selected AP keeps its cable (the way back to the LAN), stored signal must be known and at least -75 dBm, all other checks as above. Order: STP step on every node (no-cable first); then every node is armed with its own 5-minute rpcd rollback timer, no-cable nodes first, cabled last, nothing confirmed. Each node is read back over a fresh connection (a no-cable node can only answer across the new mesh; reconnect retried 120 s) and every node must show a mesh peer with frames. Then cabled nodes are confirmed, then no-cable nodes. Any failure before the first confirm rolls all back: actively where reachable, otherwise by the AP's own timer, with no cable and no app. If a confirm fails after all passed, unconfirmed nodes roll back and confirmed cabled nodes are undone; a confirmed no-cable node keeps the link and is reported. Cable mode stays the default.

### 8.4 Mesh security

Added 2026-11-20. Planning only; the lab run on two APs proves every line before it is built.

- **SAE only.** The mesh interface uses `encryption sae` (WPA3-SAE, protected management frames on). No open mesh, no WPA2 or PSK fallback, no "try SAE then open". A link that cannot do SAE is refused with a plain reason.
- **Same full wpad-mesh on every node (OB6a package check, built 2026-11-21).** Every node that joins the mesh must run the same full `wpad-mesh-*` package (`wpad-mesh-mbedtls`, `wpad-mesh-wolfssl`, or `wpad-mesh-openssl`), same name and same version (lab 2026-11-21: mixed builds broke the SAE data path). The read-only `meshWpadCheck` reads the stored `device/package` records (never contacts a device, never installs) and classifies each node as `ok`, `basic_or_mini`, `mixed_build` or `unknown`; it never auto-picks across SSL libraries (exposes `target_choices` instead). The setup plan field `mesh_wpad` and a blocking reason stop any mesh apply until at least two nodes match. Swaps still go through the Wi-Fi package upgrade ([firmware](firmware.md) section on swaps), and radio support ("mesh point" in `iw list`) is read from facts, not assumed.
- **Mesh name and key.** A random mesh ID per network (not the client SSID) and a random 32-character key generated on the server. Both are written once through the sealed path (L5, never in a plan, audit, log or API answer); the store holds only a digest and the fact `security: sae`. The key is not shown; "Change mesh key" later rewrites all members in one batch, with the 5 minute window, and rolls all back if one member fails.
- **One shared channel on one radio**, as in 8.2: non-DFS 5 GHz (2.4 GHz fallback channels 1, 6, 11 at 20 MHz). The group channel is set in the same batch; the preview names the APs whose clients are affected.
- **Verify before "unplug the cable".** The peer is `established`, `authenticated` and `authorized` (mesh station dump), stable for a minute, and a probe frame crosses it. A peer that is up but not authorized counts as failed.
- **Open or foreign mesh check.** Any stored mesh interface with no encryption on any managed device, or a foreign mesh with the same ID in the scan, raises an attention card "Open or unknown mesh". Nothing is changed by that card; fixes are separate ticks.
- **Limit said plainly:** every member shares one key, so a stolen member means "Change mesh key". RADIUS-style per-member keys are not planned.
- **Lab matrix (two APs first, then three):** right key joins; wrong key refused; key mismatch after a partial change rolls back; `wpad-basic` refused; peer survives a parent reboot (SAE re-auth); 802.11r across the link; unplug and forced failure restore the wired config; no key text in DB or logs (grep).
- **Store:** the link is a `network_links` row with evidence kind `mesh` and `security: sae`; link-health and "open mesh" results are ordinary probe records (device-data Probes bucket).

## 9. Slices

Each slice: own thread, Sonnet, one PR, plan.md updated in it. Sequential unless noted. They use store slices S0-S10 (done) and need the store fixes R2, R6 and R8 first (records for every device, no double ingest, no secret in records).

| Slice | What | Done when | Needs first |
|---|---|---|---|
| OB0 **built** | `setup_profiles.go`: rule table, `buildSetupPlan` for roles ap/router, fresh-device fingerprint, network-profile derivation from the store. Pure code and tests; no UI, no writes. | As built: `buildSetupPlan` (ap and router), `isFreshDevice`, `deriveNetworkProfile`, read-only `POST /api/devices/{id}/setup-plan` (`setup_plan_api.go`); the plan is not stored yet (OB1 stores the run). Fixture tests: fresh AX23, adopt mode, two APs disagreeing, no `wpad` support, band missing. A test that no secret reaches a plan. | R2, R6, R8 |
| OB0b **built** (no device write; lab proof pending) | `first_contact.go`, `PrepareDevice.tsx`. First contact (6.1 path A): address from IPAM; one-line SSH command and LuCI paste with exact click path per OpenWrt version; result check; wizard prefill. Before OB1 so a fresh AP is reachable. | Built: `POST /api/first-contact/plan` (address from the address plan, or typed with the router address when nothing is stored; one SSH line, the lines for the device web page, click path per version in `luciClickPaths`, undo line, PC warning) and `POST /api/first-contact/check` (one TCP connect to port 22, private IPv4 only). Not yet: the DHCP-off check (needs a login, comes with enrolment), the click paths are marked unverified until the lab checks them. Lab: fresh device prepared by each way on 23.05, 24.10 and 25.12, enrolled, no clash, no lease handed out by it; click-path table test in CI; a failed step is named. | OB0 |
| OB1 **built** (lab-proven 2026-11-21) | `SetupPreview.tsx` on the device overview (admin, device read): three questions (country, name, Wi-Fi name; no password field), then the plan from OB0 grouped, each item with its reason and a tick, notes, blockers and missing answers; password items read "asked when applying"; the Apply button is off with a plain line saying why. Apply built (`setup_apply.go`, `POST /api/devices/{id}/setup-apply`, table `setup_runs`): the server rebuilds the plan from the live device and applies stages through the batch engine: device and radios, Wi-Fi networks with the generated password staged in the same apply (a network never comes up open; an unticked password drops the whole network), the management address last (typed device name), then a check that rebuilds the plan and expects it empty. The password is shown once and never stored. Also fixed: the plan used `ieee80211v`, the UCI option is `bss_transition`; new catalog fields `dhcp.*.ra`, `dhcpv6`, `ndp`; network `dns` counts as an address option (management interface only). Not built: the end of the add-AP wizard and the device-page button (the card is on the overview), shown-once device (root) password. | Lab: fresh AP set up in one run; grep of DB and logs finds no passphrase; rollback test. | L0a-L0e, L3 limits (or split batches), UX8 |
| OB2 **built** (lab proof pending: needs a third lab device) | Same `SetupPreview.tsx`: when the other access points agree on a country (profile from `deriveNetworkProfile`), only this device's name is asked; country and Wi-Fi name are copied and a callout says their settings and passwords are not touched; a "Fast roaming" note says that is a separate choice for the other access points and is not changed here. Apply is the same run as OB1 and writes this device only. Not built: channel pick by the server, the "fast roaming for the other AP" action card. Next AP: copy from store, channel pick, IPAM address, separate "fast roaming for the other AP" card. | Lab: second AP copies; SSIDs and passwords of AP 1 unchanged; no client dropped. | OB1 |
| OB3 **built, dark** (`router_setup_gate.go`) | Fresh router: first-contact probe, device password shown once (never stored), WAN type detect, PPPoE sealed login, LAN from IPAM, checks. As built: `POST /api/devices/{id}/router-setup-probe` (stored config + one TCP connect, no login) and the router path of `setup-apply` (WAN type, sealed `wan_password`, LAN/netmask/DHCP from the address plan, packet steering and flow offload, then a generated root password shown once). A router already in use is refused without the typed device name and a verified backup. While locked, the probe route is absent and a router apply keeps today's refusal. | Lab VM router, then real replace with his OK. | L5 (PPPoE login), L11 (device password), L12 (internet type fields) |
| OB4 **built, dark** (`sqm_gate.go`) | SQM offer: app-side speed test (store), CPU check, package install, apply, before/after grade, offload item. As built: `GET /api/devices/{id}/sqm` (stored state only), `POST .../sqm/check` (one read-only probe: CPU, SQM config, `tc -s qdisc`), `POST .../sqm/speedtest` (app host, HTTPS only, private/loopback/link-local refused at dial time, metered cap), `POST .../sqm/preview`, `POST .../sqm/apply` (official packages then the normal settings batch), `POST .../sqm/not-now` (user fact). The `sqm` catalog page and the offer share one option table. SQM Auto stays off. | Lab shaping verified with `tc`; grade moves on a loaded link; "Not now" remembered. | L1 + `sqm` catalog file (L21) |
| OB5 **built, dark** (same `sqm_gate.go`) | SQM tuner: `tc` stats op, idle scheduled tests, rules, one card, Ask and Auto modes. As built: the `tc -s qdisc` parser and the read-only SQM check feed `probe / sqm_stats`; `sqm_tuner_settings` stores Ask (default) or Auto and the opt-in scheduled tests; the rules raise only after three tests at least 10% above the set rate and lower after two lagging tests or drops, always inside 50-95% of the best measured speed; Auto never runs while the device is busy or on a metered line, and scheduled tests run only off-peak (02:00-05:00 UTC) after six hours. | Fixture tests for each rule and bounds; never runs while busy. | OB4; store fixes R15, R16 (poll cost) |
| OB6a **part built** (wpad-mesh package check built 2026-11-21; lab two-node matrix pending OB6) | Mesh security (8.4): same full `wpad-mesh-*` on all nodes (`meshWpadCheck`, `mesh_wpad` plan field + apply block, `MeshWpadCard` in `/kit`; lab 2026-11-21: mixed builds broke the SAE data path); remaining: SAE-only plan, key and mesh-ID rules, authorized-peer verify, open-mesh check. Pure code and fixtures first; apply with OB6. | Fixture tests: basic wpad refused, mixed SSL/versions refused, open mesh refused, key never in plan. Lab: two-AP matrix from 8.4. | L5, OB6 lab |
| OB6 **built, dark** (`wifi_link_gate.go`) | Wi-Fi link: pre-check scan, plan, 5 minute rollback window, verify, unplug flow, link health card. As built: `POST /api/network/mesh/precheck` (read-only `iw scan` from each AP, ingested as neighbour-AP evidence), `POST /api/network/mesh/preview` (the plan, no key, no apply), the existing SAE-only apply with the 5-minute window and peer/frame verify, and `link_health` in `GET /api/network/mesh` (ok, weak, down, unknown). STP is its own staged step before the mesh apply (L12-1: the bridge rebuild is waited out until a port is forwarding). If a later node fails, the earlier applied nodes are restored in reverse order (L12-2). The unplug prompt is computed from a re-probe of every node after the last one applies (L12-3). The refresh runs the mesh probe and stores the peer count, so the link-health card reads the store (L12-4). The pre-check and preview routes are absent while locked; the existing apply stays registered because the Link by Wi-Fi card ships on main, and the read-only view stays so the UI can say "not supported yet". | Lab: link up, unplug, survive; forced failure restores wired config; repeat from `stp=0` without setting STP by hand; a two-node run with node 2 failing leaves node 1 on its old config; a node that saw no peer at its own verify still allows the unplug after the re-probe; refresh after a mesh peer makes link health `ok`, and no mesh keeps "No Wi-Fi link has been set up yet." | L0d (window parameter), L4, a lab run with two devices |
| MJ1 **built, open 2026-12-03** (`wifi_link_gate.go` `meshJoinUnlocked`) | Mesh group record and plan: `mesh_groups` / `mesh_group_members`; `GET /api/network/mesh-groups` (stored groups plus groups derived from applied roaming runs and `network_links` rows with `medium='wifi_backhaul'`; never writes); `POST .../plan` (ordered `ap_setup`, `roaming_profile`, `link_by_wifi` steps with each preview route, blockers and warnings, no key); `POST .../commit` (re-runs the plan, writes only the group rows and one `mesh_group.change` audit event, returns the steps; the new member stays `pending`). | Golden locked route test; table tests for join wired/wifi, new needs a partner, no second AP, wpad mismatch, 2.4 GHz fallback, two-hop, channel spread, no secret; read derives groups without writing. | OB6a, OB6, L12 lab |
| MJ2 **planned** (Neon, after MJ1 and #884 O4) | Add wizard step: join/new, wired/wifi, partner pick, plan card, done card; reuses the Link by Wi-Fi cards. | Vitest gate off/on, no other AP, join wired/wifi, new, blockers, resume, wpad refusal. | MJ1, O4, AE1-AE4 |
| MJ3 **planned** (Neon, after MJ2) | Wi-Fi page Mesh card and Home "Finish setting up" card; list groups, backhaul, link health; actions open existing flows; Expert-only leave. | Vitest list, pending, leave; mockup | MJ2 |

Order: OB0, OB0b, OB1, OB2, OB3, OB4, OB5, OB6a, OB6, MJ1, MJ2, MJ3. OB0 is pure code and can start once R2 is in. OB4 can start after OB0 and the `sqm` catalog file. UI parts of each slice are listed in ui.md section 12 and placed by the UI v3 plan (section 1.4 there): build UX0, UX1 and UX8 before OB1 so the flow is built once. Place in the whole roadmap: goal review section 6.

**Tests without a second lab device:** OB2 can run with the AX23 as the "next AP" copying from the store of the live APs; it writes only to the AX23 (the "fast roaming on the other AP" card is skipped). OB6 needs a parent AP that is written to (STP, channel), so it waits for the lab router with a radio or his OK on one live AP.

**Test device:** the Archer AX23 (192.168.1.3). Nishant factory-resets it before each test run, so every run starts from a fresh device (also exercises the 6.1 prepare helper). Writes only on his go-ahead; run sessions ask before any device or backup write. Router and mesh slices need the lab router or a second device.

Not built here: switch setup, RADIUS, VLAN-carrying links, guest zone on APs, batman-adv multi-hop, time-of-day SQM rates.

## 10. Questions (all answered 2026-11-17)

1. Default Wi-Fi security WPA2 with optional PMF, WPA3 under "More"? [Yes, decided 2026-11-16.]
2. Speed test from the app host with a 4-host fallback list, asked once? [Yes, decided 2026-11-16.]
3. First contact for a clashing 192.168.1.1: v1 = prepare helper (6.1 A), first-boot image later? [Yes, decided 2026-11-17; link-local path dropped, see 6.]
4. SQM tuner default mode Ask, Auto opt-in? [Yes, decided 2026-11-16. Confirmed 2026-11-17: Auto is off until the user turns it on; setup never turns it on.]
5. Mesh only on the 5 GHz radio, one hop recommended? [His rule 2026-11-17: old devices must not break, so a Wi-Fi-linked AP keeps its client Wi-Fi on both radios (2.4 and 5 GHz). The link uses 5 GHz when reachable and falls back to 2.4 GHz with a "slower" warning when it is not (far APs), see 8.]
6. First contact: path B (IPv6 link-local, no login) as the v1 default? [No, decided 2026-11-17: no host networking, it breaks a Windows installer. Path A with a one-line SSH command and an exact LuCI click path.]
7. Device password: shown once, never stored (replaces "stored sealed")? [Yes, decided 2026-11-17.]
8. 6 GHz radios left off in v1? [Yes, decided 2026-11-17.]
9. Metered lines: one capped speed test, no scheduled tests? [Yes, decided 2026-11-17.]
10. The 5 minute window for the Wi-Fi link step as the one exception to the 60 s rule? [Yes, after L0d; decided 2026-11-17.]
11. Uplink in the WAN port: stop and ask to move the cable (v1), no automatic bridging? [Yes, decided 2026-11-17.]

## 11. Design review, 2026-11-16

Checked this design against device-data and the store review, settings-full, the UI v3 plan (PR #617) and the code on main `18a97fc`. Docs only; nothing run on a device. Each finding is already folded into the section named.

| # | Finding | Was | Now | Section |
|---|---|---|---|---|
| F1 | Device password clashed with settings-full decision 3 | "stored sealed" | shown once, never stored | 6.1, 6.2 |
| F2 | Two sources of truth for the Wi-Fi network | profile derived from the store only | shared Wi-Fi profile is the owner when it exists; derived profile offers to become one | 3, 5 |
| F3 | "Store, not live" could not copy a password (store keeps a digest) and could copy stale data | not said | sealed live copy at apply; one Refresh before the plan | 5 |
| F4 | Sealed path is Wi-Fi only today | "sealed S4 path" for PPPoE and mesh keys | needs L5; OB3 and OB6 wait for it | 3, 9 |
| F5 | Slice T cannot carry a full setup plan (12 options, 4 sections, skips management fields) | "Slice T's apply runs it" | needs L3 limits or ordered batches | 3, 9 |
| F6 | Setup ignored the safety phase | no dependency | no device write before L0a-L0e | 2, 9 |
| F7 | 5 minute window clashed with "keep 60 s" | silent | named exception, engine parameter from L0d | 8.3, 10 |
| F8 | First contact needs a device login, against the project goal | path A default | path B proposed, then dropped 2026-11-17 (no host networking); path A made one pasted line | 6.1, 9 |
| F9 | AP still hands out IPv6 | DHCP off (IPv4 only) | `ra`, `dhcpv6`, `ndp` off too | 4.2 |
| F10 | AP with no gateway, cable in the WAN port, 6 GHz radio, single 80 MHz block in Europe | not covered | four rule rows | 4.2 |
| F11 | PPPoE slower than 60 s read as failure or as success | "rollback covers a bad WAN setting" | own result state, Undo offered | 6.3 |
| F12 | ISP box in front (double NAT) | not covered | one plain line, read-only | 6.3 |
| F13 | Speed tests on a metered line could cost money; "host is wired" could not be known | not covered | asked first, capped, no schedule; wired check from the store | 7.2, 7.4 |
| F14 | SQM options had two homes | table in setup code | `sqm` catalog file, shared with the settings page | 7.3 |
| F15 | Mesh needs one channel, AP setup spreads channels | not said | preview says so; disconnect tick; management check | 8.2 |
| F16 | New device commands could repeat the `stat` mistake | no rule | stock tools only, word-list test per command | 2 |
| F17 | No resume, no place in the new UI, Simple and Expert not named | "one card at a time" | stored setup run; FlowShell; two depths | 2 |
| F18 | Slice table out of order; no prerequisites | OB0b listed after OB2 | ordered, "Needs first" column | 9 |

Still open (need a lab): empty-password SSH login on 24.10 and 25.12; whether a staged batch can create the sections a fresh AP lacks; CPU limits for cake per chip; 802.11s forwarding choice.

## 12. Mesh choice when adding a device

Asked 2026-12-01. In the Add access point wizard the user may join an existing mesh group or start a new one, with wired or wireless backhaul. A group is a named set of APs that act as one Wi-Fi network: wired members use sections 4-5 and the roaming profile, wireless members use section 8. The wizard only records the choice and hands off to those flows (cable first, always); it writes no Wi-Fi setting. Dark behind `meshJoinUnlocked`. Slices MJ1 (group record and plan, backend), MJ2 (wizard step), MJ3 (group view). Handoff: ext-add-device-mesh.

MJ1 as built: `mesh_groups` / `mesh_group_members` hold the typed choice; `GET /api/network/mesh-groups` returns stored groups plus groups derived from applied roaming runs and `network_links` rows with `medium='wifi_backhaul'` (read-only, never writes); `POST /api/network/mesh-groups/plan` returns the ordered `ap_setup`, `roaming_profile` and `link_by_wifi` steps with each preview route, blockers and warnings, and no key; `POST /api/network/mesh-groups/commit` re-runs the plan, writes only the group rows and one `mesh_group.change` audit event, and leaves the new member `pending` until the steps run. The routes are absent while `meshJoinUnlocked` is false.

