# Ideas from openUF (review file)

Status: ideas only, nothing scheduled. Review, mark each keep/drop, then slices go into the owning docs. Source reviewed 2026-11-17: public repo `yesrab/openUF` (README, REFERENCE, USAGE, PLUGINS). Read only.

## 1. What openUF is

A Lua daemon on an OpenWrt access point that speaks Ubiquiti's inform protocol, so a UniFi Network controller adopts the AP and manages it. Opposite direction from OpenManage: they make OpenWrt look like UniFi; we manage OpenWrt directly. No overlap in code or goals, but its feature list is a good list of what an AP manager should expose, and it has been proven on real hardware (Archer C5, JioRouter AX6000, Deco M4R, Xiaomi AX3000T).

**Licence rule:** GPL-3.0-or-later. No code, no copied text, no copied tables. This file records ideas and behaviour only; every implementation is our own, written from OpenWrt docs and our own lab tests.

**Overlap check 2026-11-17:** open PRs #639, #640, #641, #470, #21: none touch these ideas.

## 2. Idea list

Value: H/M/L. Effort: S (under a day), M (a slice), L (several slices). Pillar names are plan.md pillars.

| # | Idea | Pillar / slice | Value | Effort |
|---|---|---|---|---|
| 1 | Locate (LED blink) and LED on/off | Device mgmt, settings-full tools slice | H | S |
| 2 | Board profile table | Device mgmt, VLANs, Connections | H | M |
| 3 | Per-SSID Wi-Fi schedule | Guest Wi-Fi, settings-full Wi-Fi page | H | M |
| 4 | Plain-word Wi-Fi tuning switches | Wi-Fi advisor, settings-full Wi-Fi page | H | M |
| 5 | IoT preset per SSID | Wi-Fi roaming, Guest Wi-Fi | M-H | S-M |
| 6 | DFS radar events | Wi-Fi (hole A2: DFS refused) | M-H | M |
| 7 | Client block and speed limit | Bandwidth, People | M | M |
| 8 | Wired hosts per port | Connections C3p | M | M |
| 9 | LLDP chassis-ID gotcha | VLANs V1, Connections | M | S |
| 10 | Installer shape for first contact | One-button OB0b, AP-only AO7 | H | S |
| 11 | Status labels with evidence | Docs, roadmap | M | S |
| 12 | Wi-Fi experience score per client | Guided care | M | M |
| 13 | Small items: remote syslog, client cap, poll cost | settings-full, advisor, development | L-M | S each |

## 3. Details

### 1. Locate and LED on/off
- **openUF:** a "Locate" command blinks the device LED so you can find it; a separate toggle holds the LED on or off and survives reboot. Needs a per-board setting naming an LED that is really wired; Locate remembers the old LED trigger and restores it.
- **OpenManage:** a device-page action "Find this device" (blink 30 s, then restore) and a "Status light" switch. Typed op over SSH: read `/sys/class/leds/*`, pick by board profile (idea 2), write trigger, restore on timeout or on a second click. Fits settings-full tools (L-slice for device tools) and the one-button AP setup (place AP, press Find).
- **Files likely:** new `cmd/openmanage/ledctl.go`, `permissions.go` action, web device page button, `device-data.md` bucket for LED list and prior trigger.
- **Risks:** wrong LED on a board (power LED turns off, harmless but confusing); restore failing leaves LED blinking.
- **Open:** which role may use it (Operator?). Does a device reboot mid-blink matter (no: kernel resets trigger).

### 2. Board profile table
- **openUF:** per-board profiles (radio policy, swconfig vs DSA, which LED, uplink detection); unknown boards get a generic profile or one generated from the running device. Key facts it needs: DSA has one netdev per socket, swconfig has one CPU netdev and a switch ARL table.
- **OpenManage:** one typed capability record per device in the store: switch type (DSA / swconfig / none), port names, LEDs, radios and bands, wpad build. Filled from probes we mostly do already; board-specific overrides in a small checked-in table (our own, by `board_name`). Consumers: VLAN swconfig support (planned), C3p probe, tools, advisor.
- **Files likely:** `device-data.md` new bucket `capabilities`, `vlans.go`, `topology.go`, new table file.
- **Risks:** table rots; mitigate by deriving from probes first and using the table only as override.
- **Open:** do we want an "unknown board" warning card, or silent generic?

### 3. Per-SSID Wi-Fi schedule
- **openUF:** controller pushes on-time blocks per day per WLAN; the AP turns the WLAN off outside them (cron plus hostapd enable/disable).
- **OpenManage:** schedule on the Wi-Fi network (mostly guest and kids). Stored once in shared settings; applied to every AP carrying that SSID via the batch engine. Typed op: `wireless.<iface>.disabled` toggled by cron entries OpenManage writes, tagged so we can list and remove them. Also "Pause guest Wi-Fi now" one-click.
- **Rules:** opt-in only; never runs without the user setting it; warns that connected clients drop at the off time (that is the user's explicit choice, shown on the card).
- **Files likely:** `wifi.md`, `guest-wifi.md`, settings-full Wi-Fi slice, a cron writer (new typed op, needs rollback and read-back like every write).
- **Risks:** device clock wrong (NTP check first, already in best-practice checks); cron on AP survives OpenManage being down (a feature, but must be visible: show "schedule lives on the device").
- **Open:** cron on device vs OpenManage-driven toggling (needs OpenManage always up; rule A6 says no). Recommend cron.

### 4. Plain-word Wi-Fi tuning switches
- **openUF exposes (all standard OpenWrt/hostapd options):** band steering (usteer), minimum RSSI, 802.11v BSS transition, multicast-to-unicast, minimum data rate, DTIM interval, airtime fairness, client isolation, hide SSID, MAC allow/deny list, proxy ARP, per-radio TX power and width.
- **OpenManage:** each becomes a field in the settings catalog (L1 package `settingscatalog`) with plain label, one-line help, validator and a "recommended" mark. The advisor reads stored values and raises a card when a value is risky (e.g. min data rate too high for old clients). Expert mode shows all; Simple shows the advisor card only.
- **Risks:** some need a full `wpad` build and extra packages (usteer); each field must say so and stay hidden when unsupported (capability record, idea 2). Min RSSI and min data rate can strand weak clients: preview must list affected clients from the store.
- **Test:** real AX23 and main router before any is enabled; nothing verified here.
- **Open:** usteer as package source vs not at all; we already have nrsyncd for roaming, avoid two steering systems.

### 5. IoT preset per SSID
- **openUF:** one controller switch bundles known-good IoT settings: 2.4 GHz only, WPA2, PMF and BSS transition off, fixed channel, DTIM 3.
- **OpenManage:** a preset button on a Wi-Fi network: "Make this network friendly for smart-home devices". Pre-fills the fields (idea 4), shows the diff, applies via the normal safe workflow. Pairs with exclude-from-roaming (#582): same network list, one card. Matches the open Echo-EM3 join problem (WPA3/PMF/11r suspects) as a guided test.
- **Risks:** lowers security (WPA2, no PMF); card says so plainly; never applied to an existing network without preview; SSID and password never change (hard rule).
- **Open:** create a new IoT SSID too, or only edit existing? Recommend edit existing first.

### 6. DFS radar events
- **openUF:** reads hostapd's control socket for radar-detected events, reports them with channel; a nightly job resets a DFS-pinned channel back; an option excludes DFS from auto channel.
- **OpenManage:** today the editor refuses DFS (goal review hole A2). Store radar events as typed records (channel, time, device); show "radar seen 3 times this week on 52" on the Wi-Fi page; allow DFS channels in the editor only after events are visible, with a "leave DFS" suggestion after repeated hits. Auto channel planner gets a DFS-aware mode.
- **Files likely:** `autochannel/` package, status poll reader, `device-data.md` bucket `radar_events`, settings editor DFS guard.
- **Risks:** hostapd ctrl socket path differs by build; DFS channel switch causes a 60 s outage on that radio (confirm text); regulatory domain must be correct (check country code first).
- **Open:** do we want DFS at all for home use. Maybe read-only events first.

### 7. Client block and speed limit
- **openUF:** block/unblock by MAC via nftables, persistent across restarts; per-client speed limit (kbps) on a WLAN.
- **OpenManage:** per-client actions on the People/Usage pages. Block = firewall rule written by OpenManage and tagged (also deauth is a user choice, not automatic). Speed limit uses our idea-pool nft policer. Both are explicit, per-client, with undo; no bulk apply.
- **Files likely:** settings-full firewall slice (typed rule with tag), bandwidth doc, People tab.
- **Risks:** rules on APs vs router: block belongs on the router for wired clients and on the AP for Wi-Fi; needs mode awareness (AP-only mode: AP-side only).
- **Open:** is a "parental" schedule per client wanted (ties to idea 3).

### 8. Wired hosts per port
- **openUF:** reports which MAC is behind which physical socket. DSA: the socket's bridge FDB slice. swconfig: the switch ARL table (bridge FDB cannot say).
- **OpenManage:** feeds C3p: our probe reads FDB; add the swconfig ARL read (`swconfig dev switch0 show`) as another fixture shape, plus the DSA per-port reading. Gives "this device is on port 3" evidence for every enrolled device.
- **Files likely:** `connections.md` section 8, topology reader, fixtures per output shape.
- **Risks:** output shape differs per kernel; fixtures from real devices only.

### 9. LLDP chassis-ID gotcha
- **openUF:** documents that `lldpd` picks the wrong interface for its chassis ID unless pointed at the LAN, so the controller shows the wrong parent.
- **OpenManage:** same risk for our LLDP-based discovery (VLANs V1, Connections). Add a check "LLDP chassis ID matches LAN interface" and a guided fix; note in docs. One word-list test for the command (stock BusyBox rule).

### 10. Installer shape for first contact
- **openUF:** one-line `wget | sh` that interviews first (all questions up front), then acts in an order that never leaves the device unreachable, leaves everything installed, and has a one-command undo. Also unattended mode with every answer as a flag.
- **OpenManage:** our decided first contact (one-line SSH command or LuCI paste, with checks) should follow this order: ask all, show plan, apply in reachable order, keep an undo. Review OB0b and AO7 against it. Never pipe an unreviewed remote script: show the exact commands first (our rule P6).
- **Open:** do we want an unattended flag set for experts (enroll by API with answers).

### 11. Status labels with evidence
- **openUF:** each feature row shows working-on-real-hardware, lab-only, or not implemented, with dated evidence.
- **OpenManage:** use the same three labels in `docs/roadmap.md` test checklists and plan "Tests remaining", with date and device. Matches our rule "nothing verified without device evidence". Effort: docs only.

### 12. Wi-Fi experience score per client
- **openUF:** a per-client score from signal, link rate, retries and airtime, shown in the controller.
- **OpenManage:** guided-care "client verdicts": one word per client (good / weak / poor) from stored client polls, with a reason ("far from AP", "2.4 GHz only"). Own formula, tuned on our data, thresholds documented. Feeds the advisor ("move this AP", "add one").
- **Risks:** score looks precise but isn't; show verdict words, hide the number in Simple mode.

### 13. Small items
- **Remote syslog:** setting for a syslog server on a device (settings-full System page). S.
- **Per-radio client cap:** advisor option to cap clients per AP radio; off by default; never kicks without opt-in. S.
- **Poll cost:** openUF measures what a heartbeat costs on the device. We should measure our poll cost (CPU, RAM, bytes) on the AX23 and put the number in `development.md` as proof of "lightweight". S.

## 4. Not taking

- UniFi adoption, inform protocol, fake firmware upgrade acceptance: wrong direction; non-OpenWrt control is not planned.
- Guest captive portal with walled garden: L effort, new attack surface, not planned (QR and temporary keys cover the need). Revisit only if asked.
- Third-party plugin hooks that edit WLAN options: conflicts with "typed operations only".
- Wireless uplink as 4-address WDS: we plan 802.11s (OB6). Revisit only if 11s fails on the AX23.

## 5. Suggested order if all kept

1. Idea 10, 11, 9, 13 (docs and small checks, no device writes).
2. Idea 2 (capability record), then 1 (Locate), 8 (ports).
3. Ideas 4 and 5 with the settings catalog (after L1 merges), lab-tested first.
4. Idea 3 (schedules), 7 (client actions), 6 (DFS), 12 (verdicts).

Nothing here changes the agreed build order (goal review section 6); each item would be a normal slice with its own thread.
