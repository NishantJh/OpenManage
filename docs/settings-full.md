# Full device settings: make LuCI redundant

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map) · builds on [settings](settings.md) and [device-data](device-data.md)

Updated 2026-11-24 against main `aab6b92d` (+ lab findings `lab-proof-2026-11-21`, `lab-item4-2026-11-23`, #785, #786). **Built:** L0a-L0e, L1, L2, L3 section ops, L14 security choices subset, L22 Status tab and L23 Tools tab (unit + demo; lab pending), UX9 UI kit shell. **Planned (designed here):** L4, L9-L21 remaining slices, L24.
Updated 2026-11-24 against main `aab6b92d` (+ lab findings `lab-proof-2026-11-21`, `lab-item4-2026-11-23`, #785, #786). **Built:** L0a-L0e, L1, L2, L3 section ops (unit + fake-router), L14 security choices subset, L16 routes and rules, L18 port forwards, UX9 UI kit shell. **Planned (designed here):** L4, L9-L24 remaining slices.

Contents: [1. Goal](#1-goal) · [2. Where we are](#2-where-we-are) · [3. Coverage](#3-coverage) · [4. UX](#4-ux) · [5. Safety model](#5-safety-model) · [6. Data model](#6-data-model) · [7. Slices](#7-slices) · [8. Decisions](#8-decisions-his-answers-2026-11-16)

## 1. Goal

His rule (2026-11-16): **LuCI must become redundant. No one should need to log into a device, by web or SSH, for anything.**

So the target is not "more settings fields". It is every job LuCI does, for one device, from OpenManage:

1. **Settings:** every option LuCI can edit, and any option of any installed package.
2. **Status:** what LuCI shows (logs, routes, connections, processes, leases, Wi-Fi stations).
3. **Tools:** what LuCI runs (ping, traceroute, name lookup, start or stop a service, reboot).
4. **Files and accounts:** device password, SSH keys, scheduled tasks, startup script.

And it must stay safer and simpler than LuCI: a newcomer sees a few plain cards; everything else sits under Advanced.

"Done" test for the whole plan: a parity checklist (section 7, L24) walks every LuCI menu entry on OpenWrt 24.10 and 25.12 and each one is ticked "can be done in OpenManage" with the screen named.

## 2. Where we are

Built (see [settings.md](settings.md#what-is-built)): L0a–L0e safety fixes, L1 catalog package (`settingscatalog/*.go`), L2 store-backed read (`GET /api/devices/{id}/settings` reads `stateConfigOf`, zero SSH on open) + 10 typed records, L14 security choices (`psk2`, `sae`, `sae-mixed`, `owe` gated on full `wpad`), UX9 kit layout (`DeviceSettings.tsx`), `management_address.go` (including 25.12 CIDR), and sealed Wi-Fi passphrases (`wifi_secret.go`).

Remaining gaps for L3–L24:

| Gap | Why L3–L24 needed |
|---|---|
| No batch `add_section`, `delete_section`, `reorder` by real ID | L3 adds section ops + inverses using `cfg*` IDs (deleting anonymous `@...[n]` shifts indices). |
| Per-field `riskManagement` misses new packages | L4 replaces it with `managementImpact` over bridge/VLAN/CIDR/PPPoE/Wi-Fi/firewall/dropbear paths. |
| Sealed secrets limited to `wireless.*.key` | L5 generalizes `wifi_secret.go` -> `secret_change.go` for PPPoE, WireGuard, DDNS, 802.11r, RADIUS-ready fields, TLS key, SNMP. |
| Single-change hostname path + legacy panels left | L6–L8 split `DeviceSettings.tsx` into `web/src/settings/`, drop `ChangeSettingPanel.tsx` / `ConfigModal.tsx` / old route, add generic `SectionForm`/`SectionList` + Simple one-card flows. |
| LuCI pages outside initial 60 options + non-UCI | L9–L24 add full packages, `init.d`, `passwd`, SSH keys, HTTPS cert, cron/`rc.local`/`firewall.user`, logs/tools/LED locate, and parity checklist. |

Order: safety fixes (Phase 0, done) -> generic engine (Phase 1: L3–L5) -> Simple/Advanced shell (Phase 2: L6–L8) -> one LuCI area per PR (Phase 3: L9–L24).

## 3. Coverage

Three levels. Every option on a device is reachable at one of them.

| Level | Who | What | How it is built |
|---|---|---|---|
| **Simple** | Everyone | About 15 settings as plain cards | Hand-picked from the catalog |
| **Advanced** | Simple mode off | LuCI parity, grouped like LuCI | Generic forms drawn from a catalog (section 6.2) |
| **Expert** | Admin, inside Advanced | "All settings": any package, section, option, including packages OpenManage has no form for | Raw editor on the same engine |

### 3.1 LuCI menu → OpenManage

"Owner" is the one place that edits the fact. The editor links there; it never builds a second form for it (store rule: one owner per fact).

| LuCI | OpenManage place | Today | Level | Slice |
|---|---|---|---|---|
| **Status** > Overview | Device page Overview | Built | Simple | – |
| Status > Routing, Firewall, Connections | Device page **Status** tab: Routes, Firewall counters, Connections | Routes stored (S12); rest missing | Advanced | L22 |
| Status > System log, Kernel log | Status tab: Logs (search, level filter, download) | Missing | Advanced | L22 |
| Status > Processes | Status tab: Processes (list only; no kill) | Missing | Advanced | L22 |
| Status > Channel analysis | Wi-Fi > Channels | Built | Simple | – |
| Status > Realtime graphs | Usage | Built (B0-B2); live view planned B3 | Simple | bandwidth |
| **System** > System: general, time | Settings > Name and time | Built (hostname, zone, NTP client) | Simple | L10 |
| System > System: logging, NTP server, description | Settings > System | Missing | Advanced | L10 |
| System > Administration: password | Settings > Access: "Device password" | Missing | Advanced | L11 |
| System > Administration: SSH access, SSH keys | Settings > Access | Read-only, 3 fields | Advanced | L11 |
| System > Administration: HTTP(S) access (uhttpd) | Settings > Access: "Device web page" (on, off, HTTPS only) and optional "Trusted certificate" (own certificate, or free one by ACME) | Missing | Advanced | L11 |
| System > Software | Device **Software** tab | Built | Advanced | – |
| System > Startup (services) | Settings > Services: on at boot, start, stop, restart; "Restart if the internet is gone" (watchcat, opt-in) | Three fixed restarts (`maintenance_ops.go`) | Advanced | L19 |
| System > Startup: local startup (`rc.local`) | Settings > Services: "Startup script" | Missing | Expert | L20 |
| System > Scheduled tasks (crontab) | Settings > Services: "Scheduled tasks" | Missing | Expert | L20 |
| System > Mount points | Settings > Storage | Missing | Advanced | L19 |
| System > LED configuration | Settings > Lights (incl. "Status light" on/off) | Missing | Advanced | L19 |
| System > Backup / Flash firmware | Backups, Firmware | Built | Simple | – |
| System > Reboot | Device page | Built | Simple | – |
| **Network** > Interfaces | Settings > Interfaces | Partly: 8 options, static address move only | Advanced; "Internet" and "Local network" cards in Simple | L12 |
| Network > Interfaces > Devices (bridges, MTU, MAC) | Settings > Interfaces > Ports and bridges | Missing | Advanced | L13 |
| Network > Interfaces > bridge VLAN filtering; Switch | **Network > VLANs** (owner) | Built for DSA; swconfig planned | – | vlans |
| Network > Interfaces > Global options | Settings > Interfaces | Missing | Advanced | L13 |
| Network > Wireless: radio | Settings > Wireless | Country, width, power | Advanced; Simple uses Auto channel | L14 |
| Network > Wireless: network | Settings > Wireless | 12 options; no add or delete | Advanced | L14 |
| Wi-Fi name and password | **Wi-Fi > Networks** (owner; keeps every AP the same) | Built | Simple | – |
| Network > DHCP and DNS: all tabs | Settings > DHCP and DNS | Partly | Advanced | L15 |
| Network > DHCP: static leases | **Addresses** (owner) | Built | Simple | – |
| Network > Hostnames, DNS records | Settings > DHCP and DNS > Names | Missing | Advanced | L15 |
| Network > Static routes, rules | Settings > Routes | Missing | Advanced | L16 |
| Network > Firewall: zones, forwards, rules, NAT, IP sets | Settings > Firewall (`FasterRoutingCard` built at top for both modes) | 6 zone options + Faster routing offload card | Advanced; "Open a port" card (planned) and "Faster routing" card (built) in Simple | L17, L18, NO2 |
| Network > Diagnostics | Device page **Tools**: ping, traceroute, name lookup with a typed target | Fixed triage checks only | Advanced | L23 |
| (no LuCI page) Find this device | Device page header menu and Tools: "Find this device" blinks its light | Missing | Simple | L23 |
| Network > SQM, DDNS, UPnP, WireGuard (only VPN; no OpenVPN or Tailscale), others | Settings > Services, shown only when the package is installed; else an "Install" card | Missing | Advanced | L21 |
| Any other package (adblock, mwan3, statistics …) | Expert > All settings | Read-only | Expert | L9 |

### 3.2 Simple cards (the whole Simple level)

One card open at a time, plain question, recommended value filled in.

| Card | Shown on | Settings |
|---|---|---|
| Name and time | every device | device name, time zone, keep the clock right (NTP) |
| Internet | router | connection type (automatic, PPPoE with name and password, fixed address), DNS servers |
| Local network | router | device address, address range for clients, how long an address is kept |
| This device's address | AP | automatic or fixed address (the built move flow) |
| Wi-Fi | devices with radios | links to Wi-Fi > Networks and Auto channel; radio on/off (D4: one way to change Wi-Fi) |
| Open a port | router | list of port forwards: name, port, to which client (picked from Addresses) |
| Access | every device | device password, "allow password login over SSH" |

### 3.3 Not copied from LuCI

- LuCI language and theme, and LuCI's own packages. Not needed.
- Hardware recovery, fleet flashing: out by earlier decision.
- Killing processes, a free command box, a free file editor: never (principle "typed operations only").

## 4. UX

Screens go on the device page per [ui.md section 8](ui.md#8-room-for-future-features): tabs **Settings**, **Status**, **Tools**. Built with kit components only; phone layouts as cards.

1. **Opens at once.** The page draws from the store with the line "Updated 3 min ago, from a backup" and starts a background "Read the device now". No spinner wall, and it still opens when the device is offline (read-only, "Last seen 14:02").
2. **Simple mode:** the cards in 3.2 and nothing else. A quiet "More settings" link turns on Advanced for this page.
3. **Advanced:** left list grouped like LuCI so an OpenWrt user finds things where they expect: System (Name and time, System, Access, Services, Storage, Lights) · Network (Interfaces, Wireless, DHCP and DNS, Routes, Firewall) · Services (installed ones) · Expert (All settings).
4. **Search.** One box over every setting on the device, by plain label, help text and UCI name ("dns", "lease", "mtu"). Result jumps to the field. LuCI has nothing like it.
5. **One basket.** Edits on any sub-page collect in a bar at the bottom: "3 changes · Review". Nothing is lost on a page switch (fixes review U5). Leaving with changes asks once.
6. **Review in plain words.** "Address kept for: 12 hours → 1 day". "New port forward: Game server, port 25565 to Nishant-PC". Technical details (UCI path, raw value) under a disclosure. Warnings are sentences with one tickbox each: "Wi-Fi restarts on this device. Clients reconnect in about 10 seconds." Management changes ask for the device name.
7. **Apply shows steps:** Backup taken → Sent → Waiting for the device to reload → Checking we can still reach it → Kept. On failure: "We could not reach the device after the change, so it put the old settings back. Nothing is broken." Undo button on the result and in history.
8. **Every field:** plain label, value in plain words (WPA2, 80 MHz, On/Off worded per field), "Default" as an explicit choice (removes the option), `?` help, and a "New" mark when it changed outside OpenManage (from `device_changes`).
9. **Locked fields say why and where:** "Change the Wi-Fi password in Wi-Fi > Networks so every access point stays the same." with a link.
10. **Lists** (rules, forwards, routes, interfaces, networks): table on desktop, cards on phone; Add opens a drawer; Delete goes in the basket like any edit; order changes with Up/Down buttons.
11. **Missing package:** "Smooth internet (SQM) is not installed on this device. Install" card (the existing install-package pattern), never an error.
12. **Expert > All settings:** package → section → option tree with search, each option editable as text, Add option, Add section, Delete. A banner says this bypasses the helpful checks but not the safety ones.

Wording rules: no "UCI", "batch", "rollback" in Simple; say "device"; one primary button per view.

## 5. Safety model

One engine for everything (`staged_apply.go`). No new apply path. Rules the catalog and the raw editor both pass through:

### 5.1 Every write & hard rules

Hard rules (all slices L3–L24):
- **No unopted disconnect:** never change settings that drop connected clients without server-checked opt-in ack.
- **Keep existing Wi-Fi intact:** never alter existing SSID names or passwords; secret edits are explicit, user-triggered, sealed.
- **RADIUS off:** RADIUS options stay disabled/excluded in L0–L24 until pillar 10.
- **Refuse DFS (dark gate):** while the compile-time `dfsUnlocked` gate is false (built dark, [ext-dfs](handoffs/ext-dfs.md)) the editor always refuses 5 GHz DFS channels (52–144, plus live `iw phy` regdomain flags when read). With the gate open, the auto-channel "Allow DFS channels" switch governs the editor too: weather 120–128, `unavailable` or unreadable channels, and a width that does not fit stay refused, and the normal client-drop acknowledgement is required.
- **Any network:** zero hardcoded lab IPs/SSIDs/subnets (`192.168.1.x`, `192.168.2.x`, switch models); works on any OpenWrt 23.05–25.12 router/AP.
- **No GPL, no CDN:** stock OpenWrt + MIT/Apache/Go stdlib only; no external fonts/CDNs.

Write pipeline:
1. Admin only; typed ops only (keys, section IDs, values; never shell text). Empty/no-op batches rejected before `uci apply` (rpcd rejects empty apply).
2. Store feeds UI reads; preview does one live read + `ingest`. Stale config returns HTTP 409; preserve user draft, offer reload.
3. Validate twice (preview + apply): field check -> `managementImpact` -> slice guards -> reject IPs colliding with enrolled devices/server/stored ARP/leases in store.
4. Baseline snapshot always; **pinned encrypted backup** when management-class or Expert.
5. Stage + re-read + `uci apply` with 60 s rollback timer (`Rollback` spec param).
6. Hold-off (5 s) + fresh SSH verify twice (12 s) for `network`, `wireless`, `firewall`, `dropbear` (`staged_apply.go` L0d).
7. **Pre-confirm health check (`apply_health.go`, L0e + lab fixes):** fresh SSH dial; verify every pre-existing `hostapd` BSS is actually `ENABLED` in `ubus` (uci apply `ok` alone does not catch broken hostapd on `wpad-basic`); treat AP `dnsmasq` with `ignore=1` and unloaded `fw4` as normal; if rollback runs, explicitly restart critical services (`dnsmasq`, etc.) that were running pre-apply.
8. Confirm inside deadline -> `ingest` follow-up snapshot -> audit -> Undo (carrying required client-impact ack when disruptive; management moves & secrets stay replace-only).

### 5.2 Never lock out

Replace per-field `riskManagement` with `managementImpact(liveConfig, changes, target)`:

- Traces management path: interface holding management IP (supports both `ipaddr`+`netmask` and OpenWrt 25.12 `ip/prefix` CIDR; refuse multi-IP lists), bridge/device/VLAN, firewall zone (by `name`, never index), dropbear instance/port, wireless client/mesh uplink, gateway/route.
- Touching any section on path -> management-class (typed device name, pinned backup, double verify). Uncataloged packages in Expert -> management-class.
- **Hard refusals (no tickbox bypasses):** delete/disable management interface, device, or bridge; route overriding server reachability; firewall leaving server SSH rejected; off last dropbear listener; delete OpenManage SSH key; disable `rpcd`, `dropbear`, `network`, or `firewall` at boot; DFS channels (5 GHz 52–144) while the DFS gate is closed (when it is open, the auto-channel switch governs DFS as in 5.1).
- Final proof: fresh SSH dial + auth must pass before `uci confirm`.

### 5.3 Clients & `wpad` capability gate

- Client-impact opt-in required whenever `wireless` reloads or `network` restarts an interface with active/stored clients, or on disruptive `dnsmasq` lease edits (and carries through Undo when disruptive).
- Existing SSIDs and passwords never change automatically; when an SSID spans multiple APs, link to **Wi-Fi > Networks** rather than silently drifting one AP.
- `wpad` capability checks (`S14` + firmware inventory) **fail closed**: if `wpad_variant` is unknown, hide/refuse SAE/OWE/802.11v/fast-roaming options with "Run package check first". On `wpad-basic*`, omit/delete `bss_transition` when off (never write `bss_transition=0`, which breaks `hostapd` start in lab).
- On router/DHCP host, address moves re-run pool vs subnet guard and warn before pool shift.

### 5.4 Secrets

One sealed path for every secret option, grown from `wifi_secret.go`: PPPoE password, RADIUS secret, WireGuard keys, DDNS password, 802.11r keys. Write-only: the UI shows "Set" or "Not set" and Replace. Never in previews, history, audit, logs or the store (the store keeps a digest only, as today). Expert shows secret options as locked and edits them through the same path. The redaction pattern gains `pin`, `r0kh`, `r1kh`, `community` (review P2-9).

### 5.5 Things outside UCI

These have no `uci apply` rollback, so each gets its own typed operation with its own undo:

| Thing | How | Guard |
|---|---|---|
| Device password | Typed op, value on stdin, never stored. Generated or typed, shown once, "I saved it" tick. | OpenManage logs in by key, so it cannot lock itself out. |
| SSH keys | Add, remove. | OpenManage's own key cannot be removed. Verified by a fresh login. |
| Service on at boot / start / stop / restart | Typed op per service name from the device's own list. | Refusal list in 5.2. Stop of a needed service asks the reconnect tick. |
| Scheduled tasks, startup script, custom firewall include | Whole-file replace (`L20`): encrypted backup before write, text diff preview, typed device name, password+TOTP recheck (P1), audit digest only. Forbid `#` inside BusyBox cron commands (crond truncates lines at `#` even inside quotes; lab #786). | Size limit; Admin + Expert only; tagged Wi-Fi schedule block read-only/locked. |
| Find this device | Typed op: write the `timer` trigger to the LED picked from board facts (S14) for 30 s, then write back the trigger read just before. Not UCI, no config change, no rollback needed; a reboot also restores it. | Operator may run; refused while the device is busy (flash, restore); a second click stops it early. |
| Diagnostics | Typed ops with one validated argument (hostname or IP; no spaces or shell characters), fixed timeouts, output capped. | Operator role may run; no device write. |
| Logs, processes, connections | Read-only typed ops, output capped and secret-scrubbed. | – |

### 5.6 Limits

- Editor batches rise from 12 options / 4 sections to 64 / 16 (one firewall page can be saved at once). Fleet runs keep their own limits.
- One apply per device at a time (existing claim), serialised with restore, firmware, packages, VLAN work.
- Rollback window stays 60 s. Changes that cannot settle in 60 s (some PPPoE redials) are refused for now. A DFS channel change (only when the gate is open) gets its own named window (start 180 s, tuned after the lab) and a radar-check-aware health step ([ext-dfs](handoffs/ext-dfs.md)); L0d made the window a spec parameter (`Rollback`), so a longer window for radio-only changes is possible without refusing DFS for good (goal review decision 4, 2026-11-17).

### 5.7 Security rules for these slices (security review 2026-11-16, P1-P12)

Each rule is part of the slice's "Done when". Full reasons: [security review](reviews/security-review-2026-11-16.md) section 4.

- **L20** scheduled tasks, startup script, firewall include (P1): password re-check on every save (and two-step code when the user has it on), typed device name, text kept in history, attention card on every change.
- **L11** SSH keys and device password (P2, P9): password re-check on add; every key that is not OpenManage's is listed on the device page; the device password is shown once and never stored, logged or cached.
- **L9** raw writes (P3): changes that open SSH or the device web page to the internet side are on the hard-refusal or typed-name list.
- **L22** logs (P4): Admin only by default, a setting opens them to Operator; scrubbed on the way in, best effort.
- **L23** ping, traceroute, name lookup (P5): Operator allowed, rate-limited per user, target audited, arguments checked, never a shell string.
- **API tokens** (P10): stored hashed, shown once, scoped, expiry required, read-only first; no token reaches an endpoint that reveals a secret.
- **Install paths** (P11): first-run setup works only while no admin exists; the generated key is shown once with "save this" and backed-up guidance.
- **UI prefs** (P12): allow-list of keys; unknown keys refused.
- **Two-step login (TOTP)** is optional: off by default, turned on per user (decided 2026-11-17).

### 5.8 Optional device HTTPS certificate (L11)

Optional, off by default; the device keeps its self-made certificate until the user asks. Two ways, both Expert, both shown as one "Trusted certificate" card on Settings > Access.

- **Own certificate:** paste or upload certificate and private key. The key goes through the sealed secret path (5.4): write-only, never in previews, history, audit, logs or the store. A key that does not match the certificate, a chain that is expired, or a name that is not the device's address or name is refused before any write.
- **Free certificate (ACME):** needs the `acme` package, a public name and the device reachable from the internet on port 80 or a DNS challenge. Shown only when those hold; otherwise the card says what is missing. The package install is its own explicit step. Renewal is the package's job; OpenManage reads the expiry and raises one attention card 14 days before it.
- Safety: backup first, rollback restores the old certificate and uhttpd settings, the done-check opens the device web page over HTTPS and (when set) over HTTP. OpenManage's own link to the device is SSH, so a bad certificate never cuts management. "HTTPS only" is offered only after the check passes. Done when (lab): a self-made test certificate is installed, the page loads, a wrong key is refused, and rollback brings the old one back.

### 5.9 Restart if the internet is gone (watchcat, L19)

Opt-in switch on the router's Services card, **off by default**. Uses the `watchcat` package (an "Install" card when missing). Plain words: "If this device cannot reach the internet for N minutes, restart it."

- Fields: ping address (default: the stored gateway, then a public address the user can change), check every (default 1 min), wait before restart (default 30 min), and a limit of 3 restarts in 24 h after which it only raises an attention card and stops restarting (no reboot loop). Values are bounded; the minimum wait is 10 min.
- Only on a device with a WAN or an upstream address to ping. Not offered on an AP-only network device that has no upstream beyond its own router; there the ping address must be the router.
- Never triggers while a firmware flash, restore or rollout is running (the claim in 5.1 holds; the switch pauses and resumes).
- Every restart it causes is recorded as a change (source "watchcat") and raises an attention card on the next poll, so an outage is never hidden.
- Written through the usual preview, backup and undo. Done when (lab): block the ping target on the lab router, it restarts after the wait; the limit stops a third repeat; turning the switch off removes the config.

### 5.10 IGMP snooping (L13)

A bridge option (`igmp_snooping`) that sends multicast streams only to ports that asked for them, instead of every port and every Wi-Fi client. Off by default in OpenManage's own writes; a per-bridge opt-in switch in Settings > Network (Expert), with a recommendation card only where it helps.

- **When recommended:** the store shows heavy multicast: an IPTV set-top box or IPTV VLAN, or measured multicast counters on Wi-Fi bridges that crowd the air. Otherwise the card is not shown (a typical home gains nothing).
- **Known issues, shown before Apply:** (1) the bridge needs an IGMP querier, else lists time out after a few minutes and streams or discovery stop; one device per network should be querier (the router by default, `multicast_querier`), and OpenManage names which. (2) Discovery by multicast (mDNS: AirPlay, Chromecast, printers; SSDP) can fail for devices that do not send IGMP joins, mostly on Wi-Fi, so the switch is refused when the store shows such devices on that bridge unless the user accepts the warning. (3) Some Wi-Fi drivers or older switch chips drop or flood multicast anyway; the lab check decides per board (S14). (4) With the Wi-Fi option "multicast to unicast" (L14) on, much of the Wi-Fi benefit already exists, so the card prefers that first.
- Safety: preview, backup and rollback as usual; the done-check reads the option back and the health step confirms the device is still reachable. Undo restores the old value.
- Done when (lab): switch on for a lab bridge, a multicast test stream reaches only the joined port, a mDNS test device keeps working with the querier on, undo restores flooding.

## 6. Data model

### 6.1 Reads come from the store

- The Settings, Status and Tools tabs read `devicestate` accessors (`devicestate.go`), not SSH. `GET /api/devices/{id}/settings` is rebuilt on `stateConfigOf` and returns `read_at` and `read_source`; opening the page also calls the existing `POST /api/devices/{id}/refresh`.
- The only live reads left are the preview and apply safety checks, and they ingest (already true since S4).
- Version tokens (`packageSettingsVersion`) are computed from the stored config; preview compares them with the live read.
- New typed records so nothing the catalog knows sits in `other / uci section`: `system / ssh access` (dropbear), `system / web access` (uhttpd), `system / time`, `system / led`, `system / mount`, `addresses / dns service` (dnsmasq), `network / device`, `network / globals`, `firewall / defaults`, `firewall / ipset`, `services / <package>`. Guard test: every catalog section type maps to a real category.
- New volatile records for Status: `device / log tail` is **not** stored (logs can hold secrets and are large; shown once like triage, on the S13 allow-list with that reason); `network / connection count`, `device / process summary`, `services / service` (enabled, running) are stored.
- Non-UCI facts get records: `system / ssh key` (fingerprint, comment, "OpenManage" flag; never the key), `system / scheduled task` and `system / startup script` (digest and line count only).

### 6.2 The catalog

A pure Go package `cmd/openmanage/settingscatalog/` (same shape as the D5 planner split; no DB, no SSH), one file per UCI package. It replaces the constructors in `settings_schema.go`.

```go
type Section struct {
    Package, Type string      // "firewall", "redirect"
    Label, Help   string      // "Port forward"
    Singular      bool        // one per device (system, dnsmasq defaults)
    CanAdd, CanDelete, Ordered bool
    TitleFrom     string      // option shown as the row title ("name", "ssid")
    Record        [2]string   // typed-record category and entity
    Options       []Option
    Requires      Requires    // package installed, release range, role
}
type Option struct {
    Name   string
    Kind   Kind               // text, bool, int, enum, ipv4, ipv6, cidr, mac, host, port, portRange,
                              // duration, list of any of these, secret, ref
    Ref    string             // "network/interface", "firewall/zone": choices come from live sections
    Label, Help string
    Words  map[string]string  // value → plain words ("psk2" → "WPA2")
    Level  Level              // simple, advanced
    Default string            // shown as "Default (…)"; choosing it removes the option
    Depends []Cond            // only shown and checked when e.g. proto = static
    Restart Restart           // none, service, wifi, interface: drives the reconnect tick
    Check  func(v string, c Ctx) string // Ctx: live config, facts (radio channel list, role)
}
```

Rules:

- Sections are found by type and named by content (`name`, `ssid`), never by position. Writes address a section by its real id (`cfg0a1b2c` from `ubus call uci get`), so an add or delete in the same batch cannot shift the target. **Confirm in lab** that staged adds return a usable id inside the rpcd session.
- `/api/config-schema` serves the catalog (labels, kinds, words, depends, level). Validators stay in Go; the browser gets rule names for instant row errors, the server stays the authority.
- The web has **one** generic renderer (`SectionForm`, `SectionList`); adding a LuCI page is a catalog file, fixtures and demo data, not a new screen.
- Guard tests: every option has a label, help, kind and restart class; every exported option in the AX23, R5S and stock-VM fixtures for a covered package is either in the catalog or on a short "Expert only" list with a reason. That list is the honest coverage report.

**L1 as built:** `cmd/openmanage/settingscatalog/` holds today's `Field` model (kinds, risk, validators, fixed pages, and the per-device builders for Wi-Fi, interfaces, firewall zones and DHCP) with `Lookup(key)`. It has no database, SSH or live-config code. `settings_schema.go` is the adapter (live configuration to fields, schema API, batch-edit rule); `settings_catalog_alias.go` keeps the old names. Behaviour and API output are unchanged. The richer `Section`/`Option` shape above arrives with L3, when the first new LuCI page needs sections and `Depends`. Guard tests in `catalog_test.go`: every field has label, help, kind, risk, validator and a key under its package; `Lookup` finds fixed and built fields.

**L2 as built:** `GET /api/devices/{id}/settings` is `buildDeviceSettings` over `stateConfigOf` (no SSH, no `ingestLiveExport`; guard test `TestGetDeviceSettingsOpensNoSSH`), with `read_at` and `read_source`. The page shows the stored read first, then calls the refresh endpoint in the background and swaps in the fresh read without touching typed edits; offline devices keep their stored settings. Typed records added for the catalog's section types (device-data.md); the records for non-UCI facts and Status wait for L11, L19, L20, L22 where their readers arrive.

### 6.3 Changes

- `config_changes.batch_changes` items support `op` (`""`/`set`, `unset`, `add_section`, `delete_section`, `reorder`), `config`, `section`, `section_type`, `values`, `order`, `old_order`, and `created_section` (**L3 built**; JSON only, no migration). Undo stores/computes the inverse of each.
- `secret_changes`: `wifi_secret_changes` gains additive columns `config` (default `wireless`), `option_name`, and `secret_digest` (migration 096), so one table and one startup/expiry recovery path serve every secret option.
- `device_file_changes` (new, additive): id, device, kind (password, ssh_key, cron, startup, service), digest before and after, status, who, when. No content.
- `config_changes.applied_at` (safety plan PR A).
- Per-device edits are not "wanted state": the device is the truth, and the apply comes back through `ingest`. Fleet profiles stay as they are.

## 7. Slices

One PR each, sequential unless marked. Sonnet builds; an Opus review for L4 and any slice that changes the apply path. Each updates the plan.md line, [api.md](api.md), demo data, and for screens gets 1440 and 390 px shots in both themes. Paths are under `cmd/openmanage/` unless they start with `web/`. "Lab" means `scripts/openwrt-lab-test.sh` on the VM; "radio" needs the spare-router lab or the AX23.

### Phase 0: make today's editor safe (from the 2026-11-12 plan)

| Slice | Scope | Files | Done when |
|---|---|---|---|
| L0a **done** | PR A: stuck `applying` rows; recovery before the listener starts; `applied_at`; one age-bounded busy check per table | `shared_wifi.go`, `wifi_secret.go`, `config_change_batch.go`, `config_changes.go`, `dhcp_reservation_changes.go`, new migration | DB tests in the safety plan pass; no row is `applying` after a restart. No device needed. |
| L0b **done** | PR C: lease-time, country, channel/width-vs-band validators; Wi-Fi `network` and interface `device` become choices; drop `dhcp.lan.interface` | `settings_schema.go`, `settings_guards.go` | Unit tests in the safety plan. No device needed. |
| L0c **done** | P2-8 firewall fields by zone name; P2-9 redaction; P2-7 router move guard; P3-2 apply detached from the request | `settings_schema.go`, `uci.go`, `settings_guards.go`, `config_change_batch.go` | Fixture with zones in another order shows right names; redaction tests; closing the tab mid-apply still ends `applied`. |
| L0d **built** (lab-proven 2026-11-21) | PR B: hold-off (5 s) and second verify (12 s after apply, fresh connection, only for network, wireless, firewall, dropbear) inside `runStagedApply`, so every caller gets it; confirm deadline = window minus 15 s; the window is the spec `Rollback` parameter. Unit tests with a fake clock. | `staged_apply.go`, `config_changes.go` (constants), lab script | Lab first: timings recorded. Lab: wrong netmask on the management interface ends `rolled_back`; hostname batch `applied` under 30 s. |
| L0e **built** (lab-proven 2026-11-21) | PR D: live channel list per radio at preview and apply (existing `acInfoOperation`; disabled and "no IR" channels count as not allowed; unreadable list refuses; a batch that also changes the country is not judged against the old list), service health inside `runStagedApply` (dnsmasq and radios that were up before must be up again, polled to the confirm deadline), DFS refused at the editor preview (5 GHz 52-144; auto channel with its DFS switch applies through the same engine, so a batch that sets a DFS channel skips the service health check instead of being refused). | `staged_apply.go`, new `apply_health.go`, `settings_guards.go` | Lab: batch that stops dnsmasq is `rolled_back`. Radio: bad channel refused at preview; radio-down rolled back. |

### Phase 1: engine

| Slice | Spec (UCI keys · Store bucket · Guards · Simple vs Expert · Lab test · Done when) |
|---|---|
| **L1 done** | `settingscatalog/*.go` Adapter over existing fields (`settings_schema.go`, `settings_view.go`). **Store:** same `stateConfigOf`. **Guards:** existing schema + batch rules. **UI:** unchanged. **Done:** catalog guard tests in CI pass. |
| **L2 done** | Read-only store path (`settings_view.go`, `devicestate_parse.go`, `devicestate.go`). **UCI/Records:** 10 typed records (`§6.1`). **Store:** reads `Config` (`config_snapshots`) + `Facts` only (`read_at`, `read_source`); zero SSH on GET; background refresh. **Done:** `TestGetDeviceSettingsOpensNoSSH` + offline render + `ingest_guard_test.go`. |
| **L3 built** (unit + fake-router tests; Docker/AX23 confirm remains) | **UCI keys:** `op=add_section`, `delete_section`, `reorder` on any catalog `Section` + full `Section`/`Option`/`Depends` catalog (`64` options / `16` sections max); real `cfg*` IDs from `ubus call uci get` (never `@type[n]`, which shifts on delete). **Store:** reads `Config` (`config_snapshots`) + `Facts`; preview validates live section IDs and ingests. **Guards:** refuse no-op/empty batch before `uci apply`; refuse locked owner sections (`dhcp` static hosts, `bridge-vlan`); preview computes exact inverse ops; apply runs 60 s `runStagedApply`; read-back matches real IDs + option values (or reordered sequence); rollback auto via 60 s timer or fresh SSH; Undo replays inverse ops (forwards `acknowledge_reconnect` when disruptive). **Simple vs Expert:** engine only; no UI swap yet. **Lab:** add firewall rule then Undo; delete middle of 3 anonymous rules and confirm right one stays gone; confirm rpcd staged `add_section` returns usable ID inside session. **Done when:** unit plan/inverse tests + container lab add/delete/reorder/undo green. |
| **L4** | **UCI keys:** inspects `network` (`interface`, `device`, `route*`, `rule*`), `firewall` (`defaults`, `zone`, `forwarding`, `rule`), `dropbear`, `wireless` (`wifi-iface`/`wifi-device` uplink), `system`/init services. **Store:** reads `Config`, `Facts` (`device / board`, S14), `Links` (uplink/mesh path), `Observations` (ARP/leases for collision check). **Guards:** replaces `riskManagement` with `managementImpact(liveConfig, changes, target)`: parses `ipaddr`+`netmask` AND 25.12 `ip/prefix` CIDR (refuse multi-IP lists); **hard refuse** removing/disabling management interface/bridge/VLAN, firewall dropping server SSH, turning off last dropbear listener, deleting OpenManage key, disabling `rpcd`/`dropbear`/`network`/`firewall` boot, DFS channels; preview rejects IPs matching enrolled devices/server/stored leases; computed client-reconnect tick; apply 60 s rollback + double fresh-SSH verify (L0d); management moves stay replace-only (no 1-click Undo). **Simple vs Expert:** sets management class (typed name + pinned backup) + client tick across all modes. **Lab:** fixture tests (AX23, R5S, VM: bridge, VLAN, PPPoE, CIDR, Wi-Fi uplink); lab rejects SSH-drop rule at preview; batch passing analyzer that cuts SSH rolls back cleanly in 60 s. **Done when:** Opus review + fixture matrix + lab lockout-rollback pass. |
| **L5 built** | **UCI keys:** allow-listed secret options in `secret_change.go` + migration `096_secret_changes.sql` (`wireless` `key`/`sae_password`/`r0kh`/`r1kh`, `network` PPPoE `password` and WireGuard `private_key`/`preshared_key`, `ddns` `password`, `uhttpd` `key`, `snmpd` `community`; RADIUS `auth_secret`/`acct_secret` refused); `POST/GET /api/devices/{id}/secrets`, `POST .../apply`. **Store:** `wifi_secret_changes` gains `config`, `option_name`, HMAC-SHA256 `secret_digest`; writes digest only, never plaintext. **Guards:** Admin only + typed device name + disconnect ack for `wireless`/`network` + password re-check for TLS/roaming/VPN keys; each flow expires only its own previews; preview rejects bad format/mismatch without logging value; apply stages sealed secret and wipes ciphertext on every end state + startup; read-back verifies new value; rollback restores snapshot; **no 1-click Undo** (replace-only). **Simple vs Expert:** `WifiPassphraseCard.tsx` unchanged; `/secrets*` serves non-Wi-Fi secrets. **Lab:** DB wipe/recovery + raw-bytes zero-leak tests (`secret_change_test.go`); PPPoE password change on VM WAN pending lab run. |

### Phase 2: shell

| Slice | Spec (UCI keys · Store bucket · Guards · Simple vs Expert · Lab test · Done when) |
|---|---|
| **L6 built** | **UCI keys:** `system.@system[0].hostname` moves into the batch engine; retired `ChangeSettingPanel.tsx`, `ConfigModal.tsx` (replaced by `ConfigDriftModal.tsx`), and the single-change routes in `config_changes.go`; split `DeviceSettings.tsx` into `web/src/settings/`. **Store:** reads `Config` via `GET /api/devices/{id}/settings` (`stateConfigOf`); background `refresh` and stale-409 reloads never wipe unsaved basket drafts. **Guards:** stale-config 409 banner keeps drafts & offers reload; preview drawer summarizes every cross-page edit in plain words (U3 negative-bool labels) + aggregates ticks; apply renders live steps (`Backup -> Sent -> Waiting -> Reachable -> Kept`) with detached history polling, rollback reason, and inline Undo (no `window.confirm()`, U6); `Technical details` gated to Expert/Raw UCI (U4); leave-with-unsaved-changes `beforeunload` guard & cross-page unlock retention (U5). **Simple vs Expert:** shared basket, review drawer, and apply progress across all modes. **Lab:** `scripts/openwrt-lab-test.sh` updated to batch hostname + forced rollback (`lab-applied`/`lab-outside`), multi-subpage VM verification pending lab run. **Done when:** zero callers of old single route (`TestLegacySingleConfigChangeRoutesRemoved`), U3-U6 closed, Vitest `settingsHelpers`/`settingsBasket` pass. |
| **L7 built** | **UCI keys:** `/api/config-schema` serves catalog `sections` (`CatalogSection`/`CatalogOption`/`Depends`/`Ref`/`OwnerLink` in `settingscatalog/sections.go`), starting with `firewall/rule` plus owner links for `dhcp/host` (`/addresses`), `wireless/wifi-iface` (`/wifi`), and `network/bridge-vlan` (`/network/plan`). **Store:** reads `Config` + stored section IDs from `devicestate`; owner tables link out cleanly. **Guards:** `SectionForm` enforces `Depends` visibility and per-row syntax (`portRange`, `required`, etc.) in the browser, re-validated server-side in `ValidateSectionValues` (`settings_section_ops.go`); `Ref` dropdowns populate from stored `packages` (`firewall/zone`, `network/interface`); Add drawer / Delete / Up-Down reorder queue L3 real-ID section ops into the L6 basket (preventing mixing reorder with add/delete for the same type). **Simple vs Expert:** left catalog adds `Services` group (`System · Network · Services · Expert`); top search matches plain label OR UCI package/type/option names; Expert shows technical key badges (`pkg.type.option` and real section IDs). **Lab:** demo firewall rules (`cfg010001`/`cfg010002`) add/reorder/save in `web/src/demo.ts`; live VM round-trip pending lab run. **Done when:** catalog sections render via `SectionList`/`SectionForm` with zero custom TSX, Vitest `sectionUtils.test.ts` + Go `sections_test.go` pass. |
| **L8** | **UCI keys:** **Name and time** (`system.hostname`, `zonename`, `timezone`, `timeserver`), **This device's address** (`network.lan` static IPv4/`ipaddr` CIDR or `netmask`, gateway, DNS), **Wi-Fi** (radio `wireless.<radio>.disabled` on/off + links to `Wi-Fi > Networks`), **Access** (`dropbear` `PasswordAuth` toggle). (Internet / Local network / Open a port wait for L12/L15/L18.) **Store:** reads `Config`, `Facts` (`device / board`), `Observations` (router pool/ARP for IP check). **Guards:** same L4 preview/refusal/CIDR/IP-clash/reconnect guards; zero unopted client drops; DFS refused; no SSID/password edits here. **Simple vs Expert:** Simple shows one guided card open at a time, plain words only (zero UCI names); "More settings" switches to Advanced; Expert reveals full left list. **Lab:** edit all 4 Simple cards on VM router & AP; scan Simple DOM for UCI words. **Done when:** Vitest DOM scan asserts zero UCI jargon in Simple + VM router/AP Simple smoke passes. |

### Phase 3: coverage (one LuCI area per PR: catalog file, store records, fixtures, lab test, demo data)

| Slice | Spec (UCI keys / ops · Store bucket · Guards · Simple vs Expert · Lab test · Done when) |
|---|---|
| **L9** | **UCI keys:** unrestricted raw write (`package`, `section`, `option`, `set`/`unset`/`add_section`/`delete_section`/`reorder`) for any UCI package without catalog UI. **Store:** reads `Config` + fallback `other / uci section` records; writes trigger `ingest`. **Guards:** always management-class (typed name + pinned backup + double verify); L4 hard refusals (WAN SSH/`uhttpd` open, `rpcd`/`dropbear`/`network`/`firewall` boot off, DFS channels 52–144); secrets locked onto L5 dialog; empty batch refused; fresh-SSH read-back + 60 s rollback + inverse Undo. **Simple vs Expert:** hidden in Simple & Advanced; **Expert + Admin only** under `Settings > Expert > All settings`. **Lab:** set & undo option on uncataloged package (`snmpd`/test pkg); verify WAN SSH/uhttpd refusal + secret lock. **Done when:** lab raw set/undo + P3 WAN-exposure refusal tests pass. |
| **L10** | **UCI keys:** `system.@system[0].*` (`hostname`, `zonename`, `timezone`, `description`, `notes`, `log_ip`, `log_port`, `log_proto`, `log_size`, `conloglevel`, `cronloglevel`, `ttylogin`) + `system.ntp.*` (`enabled`, `enable_server`, `server`, `interface`). **Store:** reads `Config` + `Facts` -> `system / settings`, `system / time`. **Guards:** reject loopback/non-IP/invalid syslog port (`1-65535`); warn NTP off if Wi-Fi schedules exist; `sysntpd` + `logd` service-health check before confirm; 60 s rollback; Undo restores old values. **Simple vs Expert:** Simple **"Name and time"** card shows name, timezone, NTP only; Advanced **`System > System`** exposes logging ("Send logs to another computer") + all `system` keys; Expert adds raw UCI names. **Lab:** apply syslog target + NTP server on VM router, verify forced bad-config rollback restores previous settings. **Done when:** VM apply + syslog + forced rollback pass. |
| **L11** | **UCI keys / ops:** `dropbear.*` (`Port`, `PasswordAuth`, `RootPasswordAuth`, `Interface`, `GatewayPorts`), `uhttpd.*` (`listen_http`, `listen_https`, `redirect_https`, `cert`, `key`, `rfc1918_filter`) + typed non-UCI stdin `passwd`, `/etc/dropbear/authorized_keys` add/remove, cert/key upload + optional `acme` UCI/install (`§5.8`). **Store:** reads `Config` + `Facts` (`system / ssh access`, `system / web access`, `system / ssh key` fingerprints+comments+`openmanage` flag, `system / device certificate` expiry/issuer — **never** key/password); audits digest-only to `device_file_changes` + `secret_changes`. **Guards:** P2/P9 admin password re-check on key add or device password change; **hard refuse** removing OpenManage key, disabling last SSH listener, or opening SSH/uhttpd to WAN without explicit P3 block; cert validator rejects expired/mismatched/wrong-SAN certs pre-write; apply verifies **fresh SSH login at new port/key** or **HTTPS GET** before confirm ("HTTPS only" gated on HTTPS check passing); rollback restores `dropbear`/`uhttpd` + old cert; password/key changes non-undoable (replace-only). **Simple vs Expert:** Simple **"Access"** card shows device password (shown once) + SSH password toggle only; Advanced **`Access`** shows dropbear, web access, SSH keys; Expert shows **"Trusted certificate"** (own upload + ACME). **Lab:** SSH port change verified on new port; OpenManage key removal refused; password change leaves key login working; self-made TLS cert install/HTTPS check/rollback pass. **Done when:** P2/P9 security checks + all 4 lab tests pass. |
| **L12** | **UCI keys:** `network` `interface` for all LuCI core protos (`static`, `dhcp`, `pppoe`, `dhcpv6`, `none` unmanaged): `proto`, `device`, `ipaddr` (CIDR or IP), `netmask`, `gateway`, `dns`, `peerdns`, `username`, `password` (L5 secret), `metric`, `mtu`, `disabled`, `ip6assign`, `ip6hint`, `reqaddress`, `reqprefix`; add/delete non-mgmt interface + `firewall` zone assignment. **Store:** reads `Config`, `Facts` (`device / board`), `Observations` (ARP/leases/routes), `Addresses` (`addresses / subnet`). **Guards:** **hard refuse** delete/disable management interface; handle both 25.12 CIDR and `ipaddr`+`netmask` (#785); reject IPs clashing with enrolled/server/stored ARP/leases in preview; router LAN IP move re-runs DHCP pool guard; PPPoE secret strictly L5; client-reconnect tick if active clients in store; pre-confirm health requires WAN/new interface up + fresh SSH; 60 s rollback; non-mgmt edits undoable (mgmt move replace-only). **Simple vs Expert:** Simple adds **"Internet"** (WAN proto + PPPoE) + **"Local network"** (with L15); Advanced **`Network > Interfaces`** lists all interfaces, add/delete, zone link, IPv6 fields (decision 7: no IPv6 in Simple); Expert adds MTU/metric/raw UCI. **Lab:** VM WAN static <-> DHCP + L5 PPPoE password + management delete refusal; live main router LAN test only at owner's desk. **Done when:** VM WAN/PPPoE/refusal + CIDR tests pass. |
| **L13** | **UCI keys:** `network` `device` (`type=bridge`, `name`, `ports`, `mtu`, `macaddr`, `igmp_snooping`, `multicast_querier`, `ipv6`) & `globals` (`ula_prefix`, `packet_steering`). (Bridge VLANs stay in `Connections > VLANs` — link out.) **Store:** reads `Config`, `Facts` (`device / board` physical ports, S14), `Network` (`network / bridge multicast`, links) -> `network / device`, `network / globals`. **Guards:** L4 checks if edited bridge/port is on management path (typed name + pinned backup; refuse dropping last mgmt port); **IGMP snooping** (`§5.10`) off by default, requires querier check + mDNS-device warning override tick when store shows mDNS clients on bridge; read-back + fresh SSH health + 60 s rollback + Undo. **Simple vs Expert:** hidden in Simple (Home `GuidedCard` appears only when multicast/IPTV heavy); Advanced **`Network > Ports & bridges`** edits MTU/bridge members/globals; Expert unlocks `igmp_snooping` / `multicast_querier` / `packet_steering`. **Lab:** MTU + member change on non-mgmt bridge; IGMP snooping multicast + mDNS + querier + undo test. **Done when:** bridge MTU/member + IGMP snooping lab checks pass. |
| **L14** | **UCI keys:** `wireless` `wifi-device` (`channel`, `htmode`, `band`, `country`, `txpower`, `disabled`, `legacy_rates`) & `wifi-iface` (`device`, `mode`, `network`, `ssid`, `encryption`, `key`, `disabled`, `isolate`, `hidden`, `dtim_period`, `maxassoc`, `macfilter`, `maclist`, `multicast_to_unicast`, `min_signal`/`signal_connect`, `min_rate`/`basic_rate`/`supported_rates`, `bss_transition`, `wnm_sleep_mode`, `proxy_arp`). (**Built subset:** security picker `psk2`, `sae`, `sae-mixed`, `owe`.) RADIUS options (`auth_server`, `auth_secret`, `acct_*`, `nasid`) stay off/excluded. **Store:** reads `Config`, `Facts` (`device / board` radios, S14 `wpad_variant`), `Clients` (`wifi / client on AP` signals/caps for compatibility & kick previews), `Radio` (`wifi / DFS channel`). **Guards:** **DFS always refused** (5 GHz 52–144 + reconcile live `iw phy` regdomain); **fail closed** when `wpad` package inventory unknown (`wpad_variant == unknown`); on `wpad-basic*` **omit/delete** default-off options like `bss_transition` (never write `=0`, prevents lab #786 radio crash); fleet SSIDs link to `Wi-Fi > Networks`; existing SSID/password edits never auto-run; password edits use L5; client-reconnect ack always required; min-signal/min-rate preview lists weak stored clients who would drop; pre-confirm health checks `hostapd.*` BSS **`ENABLED`** in `ubus` (not just UCI ok); 60 s rollback + Undo (carries reconnect ack). **Simple vs Expert:** Simple **"Wi-Fi"** card shows radio on/off + link to `Wi-Fi > Networks` (D4); Advanced **`Wireless`** exposes security picker (compatibility warning callout), plain-labelled tuning + S14 feature-hide ("Why?"), add/delete SSID; Expert adds raw options + MAC filter (`maclist` shared with AP-only Block shortcut L18). **Lab:** on AX23/test SSID (`OM-Test` only): add SSID, client joins, delete; test WPA3-mixed & OWE join; test `wpad-basic` omits `bss_transition=0` & verifies `hostapd` BSS up; verify DFS refusal & min-signal preview. **Done when:** AX23/radio tests pass across `wpad-full` and `wpad-basic`. |
| **L15** | **UCI keys:** `dhcp` `dnsmasq` (`domainneeded`, `boguspriv`, `local`, `domain`, `expandhosts`, `authoritative`, `cachesize`, `localservice`, `server`, `noresolv`, `rebind_protection`, `leasefile`), `dhcp` pool (`start`, `limit`, `leasetime`, `ignore`, `dhcpv4`, `dhcpv6`, `ra`, `dhcp_option`), `odhcpd`, `domain`, `cname`, `srvhost`, `mxhost`, `hostrecord`. (Static `dhcp.host` leases link to `Addresses` — decision 5.) **Store:** reads `Config`, `Addresses` (`addresses / dns service`, `addresses / subnet`, `addresses / reservation`), `Clients`/`Observations` (`detectDNSService`). **Guards:** validate pool range inside subnet & excluding router/reserved IPs; refuse enabling DHCP pool on AP (`ignore=1` normal on AP); validate upstream `server` IPs & DNS domain syntax; client ack when disruptive (`leasetime`/authoritative); `apply_health.go` verifies `dnsmasq` running on routers (treats AP `ignore=1` as normal) and **explicitly restarts `dnsmasq` on rollback** (`lab-proof` L0e); Undo carries disruptive ack. **Simple vs Expert:** Simple **"Local network"** (with L12: LAN IP/pool/lease time); Advanced **`Network > DHCP & DNS`** + **`Names`** (`domain`/`cname`/`hostrecord`, IPv6 `odhcpd`); Expert adds raw `dnsmasq` tuning. **Lab:** add `domain` hostname + resolve from lab client; inject bad dnsmasq option -> rolled back cleanly and `dnsmasq` restarted. **Done when:** VM resolve + bad-option rollback + AP `ignore=1` health tests pass. |
| **L16** | **Built 2026-11-24 (unit + fake-router; lab pending).** **UCI keys:** `network` `route` (`interface`, `target`, `netmask`, `gateway`, `metric`, `mtu`, `table`, `disabled`), `route6`, `rule` (`in`, `out`, `src`, `dest`, `lookup`, `priority`), `rule6`. **Store:** reads `Config`, `Observations` (`network / route` live routes), `Network` (`network / interface`). **Guards:** refuse valid-CIDR/mask mismatch, missing `interface` ref, or static route/rule overriding server management subnet / default gateway away from SSH reachability (L4); read-back + fresh SSH health + 60 s rollback + inverse Undo. **Simple vs Expert:** hidden in Simple; Advanced **`Network > Routes`** shows the IPv4 and IPv6 route lists plus policy `rule`/`rule6`, with add/edit/delete/reorder via L3 (no extra Expert-only page). **Lab:** add static route on VM, verify it appears in stored `network / route` observations, Undo removes it. **Done when:** L4 lockout-route refusal unit test + VM add/read-back/undo pass. |
| **L17** | **UCI keys:** `firewall` `defaults` (`input`, `output`, `forward`, `synflood_protect`, `flow_offloading` linked to Offload), `zone` (`name`, `network`, `input`, `output`, `forward`, `masq`, `mtu_fix`), `forwarding` (`src`, `dest`, `enabled`). **Store:** reads `Config`, `Network` (`network / interface`) -> `firewall / defaults`, `firewall / zone, forwarding, rule`. **Guards:** **always lookup zones by `name`** (never `@zone[0]`); L4 analyzer evaluates management zone `input` + forwarding rules and **hard-refuses** any change leaving OpenManage server SSH rejected; health verifies `fw4`/`firewall` loaded only when firewall enabled (`lab-proof` #724); 60 s rollback + inverse Undo. **Simple vs Expert:** hidden in Simple; Advanced **`Network > Firewall`** defaults/zones/forwardings; Expert adds `synflood_protect`, `masq_src`/`dest`. **Lab:** edit non-management zone on VM; test L4 preview refusal when dropping LAN/mgmt SSH; test non-loaded fw skip. **Done when:** zone-order fixture test + L4 refusal + VM non-mgmt zone apply pass. |
| **L18** | **Built 2026-11-24 (port forwards; unit + fake-router, lab pending). Client block is not built.** **UCI keys:** `firewall` `redirect` (port forward: `name`, `src`, `src_dport`, `dest`, `dest_ip`, `dest_port`, `proto`, `enabled`), `rule` (traffic rule), `nat`, `ipset` + client-block action (named tagged `firewall.rule` reject by MAC on router, or `wireless.*.maclist` deny L14 on AP-only). **Store:** reads `Config`, `Addresses` (`addresses / address` client picker), `Firewall` (`firewall / rule`, `firewall / ipset`, `firewall / client block or pause`). **Guards:** **hard refuse / P3 typed confirm** when forwarding WAN port `22`, `80`, `443`, or OpenManage port; port-range & IP validation; **Block client** lands in basket with plain wording, requires user action (never silent), tagged so Undo deletes exact `cfg*` rule; ordered rules use L3 `reorder` real IDs; `fw4` health + 60 s rollback. **Simple vs Expert:** Simple router-only **"Open a port"** card + client row **"Block this device"** action; Advanced **`Network > Firewall`** lists for forwards/rules + Add/Delete/Reorder; Expert adds NAT + IP sets. **Lab:** forward WAN port to lab client + verify traffic; reorder 2 rules; block & unblock lab client via basket + Undo. **Done when:** WAN forward + reorder + client block/unblock lab pass. |
| **L19** | **UCI keys / ops:** non-UCI `init.d` enable/disable/start/stop/restart (`sysinit` list); `fstab` `mount` & `swap` (`target`, `device`, `uuid`, `fstype`, `options`, `enabled`); `system` `led` (`name`, `sysfs`, `trigger`, `default`, `disabled` -> **"Status light"** on/off); `watchcat` (`mode`, `period`, `pinghosts`, `pingperiod`, `forcedelay`, `mm_iface` `§5.9`). **Store:** reads `Facts` (`device / package` for `watchcat`, `device / led` S14, `services / service`) -> updates `services / service`, `system / mount`, `system / led`, `services / watchcat`; non-UCI audited in `device_file_changes`. **Guards:** **hard refuse** boot-disable/stop on `rpcd`, `dropbear`, `network`, `firewall`; stopping active service asks client-reconnect tick; watchcat gated to WAN/upstream, **off by default**, min 10 min wait, 3-reboot/24 h breaker -> attention card, pauses while flash/restore/rollout lock held; `fstab` checks mount target safe; LED writes persist across reboot via UCI `system.led` + read-back; Undo restores service/UCI state. **Simple vs Expert:** Simple hides services/storage/watchcat (Status light on/off reachable via device overview/Lights); Advanced **`System > Services`**, **`Storage`**, **`Lights`**; Expert unlocks **"Restart if the internet is gone"** (`watchcat`) card on Services. **Lab:** start/stop harmless service; test refusal list; status light off survives reboot; block ping on lab router -> watchcat reboots once, 3-limit stops loop, off removes config. **Done when:** all 4 subsystem lab tests pass. |
| **L20** | **UCI keys / ops:** typed whole-file replace ops (`runWriteRaw` with diff + digest): `/etc/crontabs/root`, `/etc/rc.local`, `/etc/firewall.user` (`fw4` custom include). Tagged R10 Wi-Fi schedule block (`om_wifi_*` / `ompause_*`) parsed & shown locked. **Store:** reads `Facts` (`system / scheduled task`, `system / startup script`, `wifi / schedule` R10) -> stores **digest + line count only** (`§6.1`), baseline file kept in encrypted backup; writes `device_file_changes` audit. **Guards:** **P1 rule (`§5.7`):** Admin + Expert only, password re-check (+ TOTP when enabled) on every save, typed device name, plain text-diff preview, size cap; **forbid `#` inside BusyBox cron commands** (crond truncates at `#` even inside quotes, lab #786); locked Wi-Fi schedule tags cannot be edited/deleted here; restore-from-backup rollback on failure + Undo restores prior encrypted backup copy. **Simple vs Expert:** hidden in Simple & Advanced; **Expert + Admin only**. **Lab:** add harmless cron line, verify execution, Undo restores file; try editing locked R10 block -> refused; test `#` rejection in cron command validator. **Done when:** P1 auth check + cron `#` guard + locked-block test + VM execution/undo pass. |
| **L21** | **UCI keys / ops:** installed-service pages only (if missing, show **"Install"** card gated on package inventory): `sqm` (`queue`: `enabled`, `interface`, `download`, `upload`, `qdisc`, `script`, `linklayer`, `overhead` — identical to OB4); `ddns` (`service`: `enabled`, `service_name`, `lookup_host`, `domain`, `username`, `password` [L5], `ip_source`, `use_https`); `upnpd` (`config`/`perm_rule`); `network` `wireguard` interface + `wireguard_<iface>` peers (`private_key`/`preshared_key` [L5], `public_key`, `allowed_ips`, `endpoint_host`, `endpoint_port`, `persistent_keepalive`). **Store:** reads `Config`, `Facts` (`device / package`) -> writes `services / <package>`, `services / WireGuard interface` (endpoint/handshake/peer count; keys digest-only). **Guards:** L5 sealed path for DDNS password & WireGuard keys; validate peer endpoints/CIDRs (prevent `0.0.0.0/0` hijacking management route unless explicit); OB4 & `Settings > Services > SQM` share one schema function; read-back + service health + 60 s rollback + Undo (excluding keys). **Simple vs Expert:** Simple hides (`SQM` gets one Home/Overview card via OB4); Advanced **`Settings > Services > <Package>`** shows enabled package forms or Install card; Expert shows WireGuard keys (sealed) & raw per-peer/qdisc fields. **Lab:** apply SQM & verify shared options with OB4; apply DDNS + WireGuard on VM (keys via L5, handshake read back). **Done when:** per-package VM apply + WireGuard handshake read + OB4/SQM parity test pass. |
| **L22 built** (backend and Status tab, 2026-11-24; lab pending) | **UCI keys / ops:** read-only typed ops (no writes): `logread` + `dmesg`, `ip route`/`ip -6 route`, `/proc/net/nf_conntrack` summary, `nft list counters` (or `iptables -vnL`), `ps` summary. **Store:** `network / route`, `network / connection count`, `network / firewall counter`, `device / process summary` stored as volatile Status records; **`device / log tail` NEVER stored** (`§6.1` S13 allow-listed with reason: may hold secrets/large). **Guards:** **P4 rule (`§5.7`):** logs Admin-only by default (explicit preference opens logs to Operator); routes/connections/processes open to Operator; output size capped + best-effort secret-scrubbed (`secret_change` tokens/passwords redacted); **no process kill**, no arbitrary flags. **Simple vs Expert:** tab hidden in Simple; **Expert-only** Device **`Status`** tab with sub-views (Logs · Routes · Connections · Counters · Processes). **Lab:** plant fake token in `logger`, confirm scrubber masks it; confirm Operator denied logs until toggle on, allowed for routes/processes. **Done when:** scrub + RBAC tests + VM live output pass. |
| **L23 built** (Tools tab and Find this device, 2026-11-24; AX23 blink not lab-checked) | **UCI keys / ops:** typed diagnostic ops (no shell string): `ping`, `traceroute`, `nslookup` (`host` IP/DNS only); **"Find this device"** writes `timer` trigger to S14 `Locate` LED sysfs for 30 s, then restores previous trigger (`§5.5`). **Store:** reads `Facts` (`device / led`, `device / board` S14); audits diagnostic target host + `"device.locate"` (`device_file_changes`). **Guards:** **P5 rule (`§5.7`):** Operator allowed, per-user rate limit, target strictly regex-checked (hostname or IP literal, zero spaces/quotes/metacharacters), fixed timeout & capped output; **"Find this device"** refused while busy (flash/restore lock), second click stops early, 30 s hardware timer / reboot safe (no UCI change). **Simple vs Expert:** **"Find this device"** sits in Device header `⋯` menu (both modes), setup done card, & command palette; network diagnostics (`ping`/`traceroute`/`nslookup`) sit in Expert-only **`Tools`** tab. **Lab:** injection unit tests (shell metachars rejected); VM ping/traceroute/nslookup; real AX23 LED blinks 30 s then restores original trigger. **Done when:** injection + rate-limit tests + VM diagnostics + AX23 LED blink/restore pass. |
| **L24 built** (checklist doc 2026-11-24; device walk pending) | **Scope:** build & verify [luci-parity](luci-parity.md) mapping every OpenWrt 24.10 and 25.12 LuCI menu entry (`Status`, `System`, `Network`, `Services`, `VPN`/`WireGuard`) -> OpenManage screen (Simple/Advanced/Expert), API/slice, or explicit `"not copied"` reason (`§3.3`). **Store:** cross-checks all `§10.2` buckets. **Guards:** none new; verifies zero broken safety checks across L0–L23. **Simple vs Expert:** documents exact mode visibility for every LuCI workflow. **Lab:** live walk of every row on **main router (25.12)** and **AX23 AP (24.10/25.12)** (only after earlier hardware/lab proofs pass). **Done when:** 100% of LuCI 24.10 & 25.12 entries ticked `"in OpenManage"` or `"not copied"` with reason; only then mark LuCI redundant. |

Order notes:
- L3–L5 must land before any Phase 3 slice adding sections or secrets (L11, L12, L14, L17, L18, L21).
- Phase 3 prioritizes daily LuCI tasks first: L12, L14, L15, L18, plus L9 escape hatch.
- D4 honored: radio edits stay in Advanced (`Settings > Wireless`), never duplicated on Simple cards.

## 8. Decisions (his answers, 2026-11-16)

All nine defaults accepted. The answer is in brackets.

1. **Scheduled tasks, startup script, firewall include.** They are root shell text, so editing them bends "the browser never sends shell commands". Without them LuCI is not fully redundant. [Build them, Expert only, typed device name, diff preview, backup first (L20).]
2. **Expert writes to any package** (L9), including ones OpenManage does not understand. [Yes, always treated as management class.]
3. **Device password change from OpenManage.** [Yes, shown once, never stored.]
4. **Longer rollback window for slow changes** (PPPoE redial, DFS). [Keep 60 s for everything else. DFS: owner wants it before launch (2026-11-25); DFS1 built the one channel list and the editor gate dark behind `dfsUnlocked`; the longer window comes with DFS2, and Claude flips the gate after the lab, see [ext-dfs](handoffs/ext-dfs.md).]
5. **One owner per fact:** static leases stay in Addresses, VLANs in Network > VLANs, Wi-Fi name and password in Wi-Fi > Networks; the editor links there. [Yes.]
6. **Safety phase first:** no new coverage until L0a-L0e are merged. [Yes.]
7. **IPv6:** in Advanced only, no Simple card. [Yes.]
8. **First service pages:** SQM, then DDNS, UPnP, WireGuard. [Yes.]
9. **Status and Tools for the Operator role** (read-only and diagnostics), settings for Admin only. [Yes. Changed 2026-11-17 for logs only: Admin by default, a setting opens them to Operator.]
10. **WPA3 and OWE** in the L14 security picker; WPA2 stays the default. [Yes, 2026-11-20.]
11. **Watchcat** ("Restart if the internet is gone"): opt-in, off by default, reboot limit and back-off (5.9). [Yes, 2026-11-20.]
12. **Device HTTPS certificate:** optional, own certificate or ACME (plan 5.6). [Yes, 2026-11-20.]
13. **VPN: WireGuard only.** No OpenVPN, no Tailscale. [His answer 2026-11-20.]
14. **Not planned:** ad blocking and DNS over HTTPS. [No, 2026-11-20.] Firmware update window, captive portal and Prometheus/SNMP: skipped (his answer 2026-11-20).
15. **IGMP snooping:** opt-in per bridge with a recommendation only where it helps (5.10). [Yes, 2026-11-20.]
16. **802.11k and nrsyncd** stay in the usteer plan (wifi R11). [Yes, 2026-11-20.]

## 9. Nov-20 feature slices

Added 2026-11-24 against main `aab6b92d` (+ `#786` AX23 `nrsyncd` v1.0.5 lab test). Hard rules for every slice below: never disconnect clients without opt-in; never alter existing SSIDs/passwords; RADIUS stays off; editor refuses DFS channels (5 GHz 52–144); WireGuard only VPN; works on any network; plain words, one guided card at a time; no GPL code, no CDN.

| Slice | UCI keys + packages | Store bucket | Editor guards (refuse · preview · apply · read back · rollback · undo) | Boards / firmware | Simple vs Expert | Lab test plan | Done when |
|---|---|---|---|---|---|---|---|
| **Mesh SAE (`OB6` / `OB6a` built)** | `wireless.<mesh>` (`mode='mesh'`, `mesh_id`, `mesh_fwding`, `encryption='sae'`, `key` via L5), `network.br-lan.stp='1'`, `wireless.radio1.channel` (shared non-DFS 5 GHz). Pkgs: matching `wpad-mesh-mbedtls` / `-wolfssl` / `-openssl` on every node (swap = prior step). | Reads `Config`, `Facts` (`device / board` S14, `device / package` `wpad-mesh-*`), `Radio` (scans `-65 dBm` gate), `Links` (`network_links` evidence `mesh`). | **Refuse:** non-SAE/open/WPA2 mesh, mixed `wpad-mesh-*` builds across nodes, DFS channel, unknown `wpad` (`fail closed`), missing cable during stage, signal `<-75 dBm` (<-65 on 5G tries 2.4G). **Preview:** shared 5 GHz channel drop + reconnect ack. **Apply:** wired cable in, 5-min window (`Rollback=300`, `mesh_sae.go`). **Read back:** mesh peer + wireless frames verified -> unplug prompt. **Rollback/Undo:** reverts `wireless` + restores prior channel/STP. | Any multi-AP OpenWrt 23.05–25.12 router/AP with `wpad-mesh-*` matching build. **Blocked** on `wpad-basic`/`mini`. | **Simple:** `"Link by Wi-Fi"` card (`LinkByWifiCard` on Connections: unplug prompt + SAE auto-key; never shows key). **Expert:** `wpad-mesh` swap step, channel/band picker, peer signal, STP flag. | Extend OB6a (`MeshWpadCard`): swap two test nodes to matching `wpad-mesh-*`, run staged apply with 5-min timer, verify wireless probe & cable unplug; test mixed-build refusal. | OB6a check + `LinkByWifiCard` (`mesh_sae.go`) unit tests done; live multi-node cable-unplug test in lab. |
| **NSS / hardware offload (`NO0–NO4`)** | `firewall.@defaults[0].flow_offloading`, `flow_offloading_hw`; per-chip ECM/SFE/WED UCI/init recipe (chip table enabled only when lab-proved). **Zero package/kmod installs** (detect/toggle only). | Reads `Facts` (`device / board`, `device / package`, `system / offload`), `Traffic`, `Services` (SQM state). Writes User layer opt-in + `system / offload`. | **Refuse:** `flow_offloading`/NSS when SQM active (both on refused); unknown chip/missing build (notice only, no apply); dropping management path (L4); unopted Wi-Fi offload kick. **Preview:** trade-offs (SQM off, counter drop %, firewall visibility, brief pause). **Apply:** 60 s `runStagedApply` + L4 verify. **Read back:** engine active + flows offloaded; throughput line if speed-test exists. **Rollback/Undo:** restores old flags cleanly. | Any router/AP for `NO0` read; `flow_offloading` on modern kernels; `flow_offloading_hw` on MT7621/MT798x PPE/WED; ECM/NSS+SFE only on builds shipping NSS/ECM (`IPQ807x/60xx/50xx`); plain AP sees Wi-Fi row only. | **Simple:** `"Faster routing"` card (router wired / AP Wi-Fi), pre-ticks recommended, needs Apply press. **Expert:** `Settings > Services` chip name, flags, per-device counter warning. | `NO0–NO3` on VM/MT7621/R5S (on, off, undo, SQM refusal); `NO4` held until borrowed real NSS (`IPQ*`) & `MT798x` hardware lab run. | NO0–NO3 pass on VM/lab router; NO4 enabled only per proved board row. |
| **WPA3 / OWE (`L14` subset built)** | `wireless.<sec>.encryption` (`psk2`, `sae-mixed`, `sae`, `owe`), `ieee80211w` (`0`/`1`/`2`), optional `owe_transition_ssid`. Omit/delete `bss_transition` when off on `wpad-basic*`. Existing SSIDs/keys untouched unless user replaces via L5. | Reads `Config`, `Facts` (`device / package` `wpad_variant`), `Clients` (`wifi / client` caps for compatibility warning). | **Refuse:** DFS channels; missing `wpad` package inventory (**fix fail-open gap `#786`: fail closed when `wpad_variant == unknown`**); pre-selecting `sae` or `ieee80211w=2`; missing client-reconnect ack. **Preview:** client-compat callout (legacy IoT / Echo EM3). **Apply:** 60 s `runStagedApply`. **Read back (`#786` fix):** verify `hostapd.*` BSS **`ENABLED`** in `ubus` (not UCI ok alone). **Rollback/Undo:** encryption swap is non-undoable by design -> 60 s rollback on fail, manual/SSH or guided reset on post-confirm swap. | OpenWrt 23.05–25.12 AP/router. `sae`/`sae-mixed`/`owe` require full `wpad*` (mbedtls/wolfssl/openssl); `wpad-basic*` refuses SAE (note AX23 `#786`: `wpad-basic` started OWE hostapd BSS `ENABLED`, but strict gate waits until client-join proof). | **Simple:** radio/security choices live in **Wi-Fi > Networks** (`psk2` default), one card/drawer at a time. **Expert:** `Settings > Wireless` picker + S14 capability hide-reason. | On test SSID (`OM-Test`): verify `unknown` `wpad_variant` fails closed; verify `sae-mixed` & `owe` accept test client on full `wpad`; confirm AX23 `hostapd` BSS `ENABLED` guard. | Fail-closed inventory test + test client joins WPA3-mixed & OWE cleanly. |
| **Watchcat (`L19` / §5.9) — built** | `watchcat.@watchcat[0].mode='ping_reboot'`, `period`, `pinghosts`, `pingperiod`, `forcedelay` (`watchcat.go`). Pkg: `watchcat`. | Reads `Facts` (`device / package`), `Network` (WAN/gateway). Stores `services / watchcat` (`recordClass` `"watchcat/watchcat"`) + `device_changes` (`source='watchcat'`) + `attention_sources.go` (`attentionWatchcatItems`). | **Refuse:** AP with no upstream/router target (`AP-only` must ping router local IP); wait `<10 min`; missing `watchcat` pkg; **blocked** during flash/restore/rollout lock (`claimDevice`). **Apply:** 60 s `runStagedApply`, cap `3` restarts / `24 h` (halts re-enable -> raises attention card). **Read back:** UCI + snapshot. **Rollback/Undo:** off / delete section. | OpenWrt 23.05–25.12 router with WAN/upstream (24.10 `opkg` / 25.12 `apk` `watchcat`). Off by default. | **Simple:** hidden (no unrequested reboot risk). **Expert:** `Device > Settings > System` card `"Restart if the internet is gone"` (`WatchcatCard.tsx`), bounded fields, 1 attention card per restart. | Block ping target on lab router -> restarts once after wait -> 3rd trigger stopped by 24 h breaker -> toggle off cleans config & restarts cleanly. | Lab router blocked-ping reboot + 3-reboot cap + clean disable pass. |
| **Device HTTPS cert (`L11` / §5.8) — built** | `uhttpd.main.listen_https`, `redirect_https` (`"HTTPS only"`), `/etc/uhttpd.crt`, `/etc/uhttpd.key` (`https_cert.go`, custom cert/key files); optional `acme` pkg + `acme.*` (`enabled`, `domains`, `validation_method`). | Reads `Config`, `Facts` (`device / package` `acme`, `system / device certificate` subject/issuer/expiry/source — **never key**), audits `device.https_cert` / `device.https_acme`. | **Refuse:** mismatched cert/key pair (`tls.X509KeyPair`), expired cert, SAN/CN mismatch vs device name/IP, ACME when pkg/public FQDN missing. `"HTTPS only"` refused until TLS probe on port 443 succeeds. **Preview:** typed name + password recheck (P2). **Apply:** pinned backup + 60 s device restore timer (`opCertArm`/`opCertRestore`, SSH untouched). **Read back:** server TLS probe on port 443 + `attentionHTTPSCertItems` 14-day warning. **Rollback:** restores old cert + key + `uhttpd`. | Any OpenWrt 23.05–25.12 device running `uhttpd` (+ `acme` for Let's Encrypt). Self-signed stays default. | **Simple:** hidden (Access shows device password + SSH toggle only). **Expert:** `Device > Settings > System` `"Trusted certificate"` card (`TrustedCertCard.tsx`, Own / ACME tabs) + 14-day expiry attention card. | Lab VM: install test self-signed cert -> HTTPS GET passes; mismatched key refused pre-write; forced bad `uhttpd` config rolls back cleanly to old cert. | Lab cert swap, wrong-key refusal, HTTPS check, & rollback pass. |
| **802.11k + `nrsyncd` (`#757` built; lab `#786`)** | `usteer` (`usteer.@usteer[0].*` `network`, `roam_scan_snr`, `roam_trigger_snr`, `min_snr`, `band_steering`, `load_balancing`), `wireless.<iface>.ieee80211k='1'`, `bss_transition='1'` (**only on full `wpad`**, never write `bss_transition=0` on `wpad-basic`), `nrsyncd` service + `umdns`. Pkgs: `usteer` (feed) + `nrsyncd` (`1.0.5` — absent in stock 25.12 feed -> `partial` warning until feed/package source added). | Reads `Config`, `Facts` (`device / package`), `Clients`, `Services` -> writes `wifi_usteer_settings`, `wifi_usteer_setup`, `services / usteer setup`, `wifi / neighbour sync`, `wifi_usteer_tuning_history`. | **Refuse:** `hard_kick` without explicit ack; `ieee80211k`/`v` writes without opt-in toggle; writing `bss_transition` on `wpad-basic*`; unopted client kicks in auto-tune (`auto_tune` never enables `hard_kick`). **Apply:** APs before router, `ingest` `/etc/config/usteer` (no outside-change drift), verify `ubus call usteer get_clients` + `nrsyncd` running. **Read back (`#786`):** AX23 `nrsyncd` v1.0.5 + `umdns` assembled 2 SSID entries cleanly without touching `wireless`. **Undo:** per-step tuning Undo + Retry on `partial`. | OpenWrt 23.05–25.12 AP/router with `usteer`. Full 11v hints need full `wpad*`; AX23 (`wpad-basic` + `nrsyncd` v1.0.5) ran cleanly on `#786` single AP without `--fix-wireless`, warning `bss_transition=1` absent. Multi-AP sync + package feed still open. | **Simple:** one master switch `"802.11k neighbour sharing and usteer steering"` + `"Fix roaming automatically"` Suggestions card. **Expert:** `Wi-Fi > Roaming` thresholds, per-AP Retry/partial table, tuning history + Undo. | **Done (`#786` single AP AX23):** `usteer` setup, `nrsyncd` v1.0.5 + `umdns` started & assembled 2 SSIDs (`partial` noted for feed). **Remaining:** two-AP multi-node neighbour sync + real client 11k roam + 25.12 `nrsyncd` package-source install. | Single-AP AX23 passed (`#786`); final done when 2-AP sync + feed install verified. |
| **IGMP snooping (`L13` / §5.10) — built** | `network.<bridge>.igmp_snooping='1'`, `multicast_querier='1'` (default on router bridge, `0` on APs; `igmp_snooping.go`). No extra package required (bridge/kernel built-in). | Reads `Config`, `Network` (`network / device` bridge), `Clients` (`wifi_clients` mDNS/IPTV detection). | **Off by default.** **Refuse / Warn:** non-bridge sections; AP without active router querier; **refuse** when store shows mDNS/SSDP Wi-Fi devices (AirPlay/Chromecast/printer) unless user explicitly accepts `acknowledge_mdns`. Card recommends Wi-Fi `"multicast to unicast"` first. **Apply:** 60 s `runStagedApply`. **Read back:** fresh UCI export + snapshot. **Undo:** restores `igmp_snooping` + `multicast_querier`. | Any OpenWrt 23.05–25.12 router/AP bridge (`br-lan`, etc.). Driver/switch-chip multicast quirks checked per board (S14). | **Simple:** shown **only** as one Home attention card (`attentionIGMPItems`) when store detects IPTV/heavy multicast; never cluttering typical home UI. **Expert:** per-bridge switch in `Settings > Interfaces` (`IGMPSnoopingCard.tsx`) with known-issues preview. | Lab bridge: enable `igmp_snooping` + router `multicast_querier`, verify multicast stream reaches joined port only, mDNS test client stays discoverable with querier on, Undo restores flooding. | Lab multicast isolation + mDNS + Undo pass; board caveats logged in S14. |
