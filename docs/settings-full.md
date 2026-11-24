# Full device settings: make LuCI redundant

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map) · builds on [settings](settings.md) and [device-data](device-data.md)

Plan only, 2026-11-16. Nothing here is built. Code facts checked against main `b993be7`; nothing was run on a device or in the lab.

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

Built (see [settings.md](settings.md#what-is-built)): a per-device Settings tab with Interfaces, DHCP and DNS, Wireless, System, Firewall and a read-only Raw UCI view; one batch engine (`config_change_batch.go` on `staged_apply.go`); Wi-Fi password writes on a sealed path (`wifi_secret.go`); management-address moves (`management_address.go`).

Why it is not yet a LuCI replacement:

| Gap | Fact in code |
|---|---|
| About 60 options are editable; LuCI core has several hundred | Fields are hand-written Go constructors in `settings_schema.go:234-300` plus three per-package builders. |
| No way to add, delete or reorder a section | The batch engine only sets or removes options (`config_change_batch.go:732`, `batchRemovals :878`). `opUCIAdd` and `opUCIDelete` exist (`config_changes.go:99-100`) but only DHCP reservations and VLAN code use them. So no new firewall rule, port forward, route, interface or Wi-Fi network. |
| Whole areas locked | `batchEditableField` (`settings_schema.go:323`) refuses every `riskManagement` field (SSH, firewall input, protocol) and every secret (PPPoE password, RADIUS secret). |
| Firewall fields can hit the wrong zone | `@zone[0]` is assumed to be LAN (`settings_schema.go:284-289`, review P2-8). |
| Safety fixes A-D not built | No hold-off before confirm (`staged_apply.go` `runStagedApply` opens the verify connection at once), free-text fields can stop a service, stuck `applying` rows. Plan: [safety fix plan](reviews.md#settings-editor-safety-fix-plan-p1-1-p1-2-p1-3-2026-11-12); findings: [review](reviews.md#settings-editor-review-pillar-7-2026-11-11). |
| Page reads the device live on every open | `getDeviceSettings` (`settings_view.go:57`) opens SSH each time. It stores what it reads, but does not read from the store. |
| Batch limit 12 options in 4 sections | `config_change_batch.go:20-21`. One firewall rule is about 8 options. |
| Nothing outside UCI | No device password, SSH keys, startup services, scheduled tasks, logs, or free diagnostics. Triage runs fixed checks only (`triage_checks.go`). |
| UI is jargon | Raw values (`psk2`, `HE80`), "Interface disabled: Enabled", edits on another sub-page silently dropped (review U3-U5). |

**Widening this editor before fixing its safety would multiply the risk.** So the order is: make it safe (phase 0), build an engine that can cover everything (phase 1), build the shell (phase 2), then add coverage one LuCI page per PR (phase 3).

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
| Network > Firewall: zones, forwards, rules, NAT, IP sets | Settings > Firewall | 6 options, unsafe (P2-8) | Advanced; "Open a port" card in Simple (router only) | L17, L18 |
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

### 5.1 Every write

1. Admin only; typed operations only: the browser sends setting keys, section ids and values, never a command.
2. Live read at preview (the one place the editor must read live). If the device differs from what the page showed: "This device changed since you opened the page" and the page reloads from what was just read. That read goes into the store.
3. Validation twice (preview and apply): field validator, then guards that see the live config and device facts.
4. Baseline snapshot; a **pinned encrypted backup** as well when the change is management class or made in Expert.
5. Stage, re-read, apply with the device-side 60 s rollback timer.
6. **Hold-off, then verify over a fresh connection, twice for network, wireless, firewall, dropbear** (safety plan PR B). Confirm only inside the window.
7. **Service health before confirm** (PR D): DHCP/DNS still running, every radio that was up is up, plus per-page checks added with each coverage slice (WAN has its address back, firewall loaded).
8. Confirm, follow-up snapshot through `ingest`, audit, Undo.

If the browser, server or link dies at any step, the device restores itself.

### 5.2 Never lock out

Today "management risk" is a label typed per field. With hundreds of options that will be missed. Replace it with a computed check, `managementImpact(liveConfig, changes, target)`:

- Finds the path OpenManage uses: the interface that holds the management address, its device, bridge and VLAN, the firewall zone that interface is in, the dropbear instance and port, and the Wi-Fi link when the device is reached over Wi-Fi (mesh or client uplink).
- Any change that touches a section on that path is management class, whatever the catalog says: typed device name, pinned backup, double verify.
- **Hard refusals** (no tickbox makes them pass): removing or disabling the interface, device or bridge on the path; a firewall change that leaves SSH from the server's address rejected (evaluated on the planned config); turning off the last SSH listener; removing OpenManage's SSH key; turning off `rpcd`, `dropbear`, `network` or `firewall` at boot; DFS channels (decided 2026-11-12, until the window question is solved).
- Expert edits to a package the analyzer does not understand count as management class.

The final proof is always the same: the server must log in again over a fresh connection before confirm.

### 5.3 Clients

- Any change that restarts Wi-Fi or an interface clients use needs the reconnect tickbox, enforced on the server. Computed from the packages touched (`wireless` always; `network` when the interface has clients in the store), not typed per field.
- SSID, encryption and password stay behind their unlock and on the sealed path; nothing automatic writes them. When the SSID exists on other devices, the editor sends the user to the shared Wi-Fi flow (review U2).
- On the router or DHCP host, an address move gets its own warning and re-runs the pool guard (review P2-7).

### 5.4 Secrets

One sealed path for every secret option, grown from `wifi_secret.go`: PPPoE password, RADIUS secret, WireGuard keys, DDNS password, 802.11r keys. Write-only: the UI shows "Set" or "Not set" and Replace. Never in previews, history, audit, logs or the store (the store keeps a digest only, as today). Expert shows secret options as locked and edits them through the same path. The redaction pattern gains `pin`, `r0kh`, `r1kh`, `community` (review P2-9).

### 5.5 Things outside UCI

These have no `uci apply` rollback, so each gets its own typed operation with its own undo:

| Thing | How | Guard |
|---|---|---|
| Device password | Typed op, value on stdin, never stored. Generated or typed, shown once, "I saved it" tick. | OpenManage logs in by key, so it cannot lock itself out. |
| SSH keys | Add, remove. | OpenManage's own key cannot be removed. Verified by a fresh login. |
| Service on at boot / start / stop / restart | Typed op per service name from the device's own list. | Refusal list in 5.2. Stop of a needed service asks the reconnect tick. |
| Scheduled tasks, startup script, custom firewall include | Decided: build (decision 1). Whole-file replace through a typed op: old file kept in the encrypted backup, preview shows a text diff, typed device name, audit holds a digest (not the text). | Size limit; admin; Expert only. |
| Find this device | Typed op: write the `timer` trigger to the LED picked from board facts (S14) for 30 s, then write back the trigger read just before. Not UCI, no config change, no rollback needed; a reboot also restores it. | Operator may run; refused while the device is busy (flash, restore); a second click stops it early. |
| Diagnostics | Typed ops with one validated argument (hostname or IP; no spaces or shell characters), fixed timeouts, output capped. | Operator role may run; no device write. |
| Logs, processes, connections | Read-only typed ops, output capped and secret-scrubbed. | – |

### 5.6 Limits

- Editor batches rise from 12 options / 4 sections to 64 / 16 (one firewall page can be saved at once). Fleet runs keep their own limits.
- One apply per device at a time (existing claim), serialised with restore, firmware, packages, VLAN work.
- Rollback window stays 60 s. Changes that cannot settle in 60 s (DFS, some PPPoE redials) are refused for now; L0d made the window a spec parameter (`Rollback`), so a longer window for radio-only changes can come later and DFS is not refused for good (goal review decision 4, 2026-11-17).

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

- `config_changes.batch_changes` items gain `op`: `set`, `unset`, `add_section`, `delete_section`, `reorder`. JSON only; no migration. Undo stores the inverse of each.
- `secret_changes`: `wifi_secret_changes` gains additive columns `config` and `option` (default `wireless`), so one table and one recovery path serve every secret.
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

| Slice | Scope | Files | Done when |
|---|---|---|---|
| L1 **done** | Catalog package; today's fields moved into it with no behaviour change; schema API serves it | new `settingscatalog/*.go`, `settings_schema.go` (thin adapter), `settings_view.go` | Existing schema and batch tests pass unchanged; guard tests of 6.2 run in CI. |
| L2 **done** | Settings read from the store; freshness line; typed records of 6.1 | `settings_view.go`, `devicestate_parse.go`, `devicestate.go` | Settings GET opens no SSH (test with a failing dialer); offline device still shows settings; `ingest_guard_test.go` passes. |
| L3 | Batch ops `add_section`, `delete_section`, `reorder`; sections addressed by real id; limits 64/16; undo for each op | `config_change_batch.go`, `settings_undo.go`, `web/src/types.ts` | Unit: plan and inverse for each op. Lab: add then undo a firewall rule; delete the middle of three anonymous rules and the right one is gone. |
| L4 | `managementImpact` analyzer, hard refusals, computed reconnect tick; replaces the per-field `riskManagement` gate in `batchEditableField` | new `management_impact.go`, `settings_guards.go`, `settings_schema.go` | Table tests from AX23, R5S, VM fixtures (bridge, VLAN, PPPoE, Wi-Fi uplink). Lab: firewall batch that would reject SSH is refused at preview; one that passes the analyzer but breaks SSH is rolled back. Opus review. |
| L5 | Sealed path for any secret option | `wifi_secret.go` → `secret_change.go`, migration, `WifiPassphraseCard.tsx` unchanged in look | DB tests: wipe on every end state, startup recovery. Raw-bytes test: no secret in response, audit or log. Lab: PPPoE password change on the VM's WAN. |

### Phase 2: shell

| Slice | Scope | Files | Done when |
|---|---|---|---|
| L6 | Basket, plain-word review, apply steps, per-field wording; hostname moves in; old single-change path retired (D2) | `web/src/components/DeviceSettings.tsx` (split into `web/src/settings/`), delete `ChangeSettingPanel.tsx`, `ConfigModal.tsx`, `config_changes.go` single path | Review items U3-U6 closed; edits on two sub-pages apply as one change; no caller of the old routes; Vitest for the wording helpers. |
| L7 | Generic `SectionForm` and `SectionList`, Advanced left list, search | `web/src/settings/*`, `web/src/demo.ts` | A catalog section with no custom code renders, validates per row and saves in demo mode; search finds a field by label and by UCI name. |
| L8 | Simple cards (3.2) for what the engine already covers: Name and time, This device's address, Wi-Fi, Access (SSH toggle) | `web/src/settings/simple/*` | Simple mode shows only cards; no UCI word on screen (test scans rendered text). |

### Phase 3: coverage (one LuCI page per PR: catalog file, fixtures, lab test, demo data)

| Slice | Scope | Done when (beyond catalog guard tests) |
|---|---|---|
| L9 | Expert "All settings" writes: any package, section, option; always management class + pinned backup | Lab: set an option in a package with no catalog entry; undo restores it. Secrets stay locked. |
| L10 | System: logging (incl. "Send logs to another computer": remote syslog address and port, plain field), NTP server, description, all `system` options | Lab apply + forced rollback. |
| L11 | Access: dropbear instances, device web page (uhttpd), device password, SSH keys; optional device HTTPS certificate (5.8) | Lab: SSH port change verified at the new port and stored; removing OpenManage's key is refused; password change leaves key login working; certificate swap keeps the device web page reachable or rolls back. |
| L12 | Interfaces: every protocol LuCI core offers (static, DHCP, PPPoE, DHCPv6, unmanaged), IPv6 fields, add and delete an interface, zone assignment; Simple "Internet" and "Local network" cards | Lab: WAN static ↔ DHCP on the VM; delete of the management interface refused. Router test only with him at his desk. |
| L13 | Ports and bridges (not VLANs), global options, IGMP snooping switch per bridge (5.10) | Lab: MTU and bridge member change on a non-management bridge. |
| L14 | Wireless (**security choices subset built**; rest planned): all radio and network options, MAC filter, add and delete a network (password through L5), mesh and client links read-only. Security picker: WPA2 (default), WPA2/WPA3 mixed, WPA3 only, and open-encrypted OWE for guest networks, each with a plain client-compatibility warning from the stored client list (old devices and the Echo EM3 case); needs a full `wpad` build (S14 hides the choice with the reason when absent); WPA3 only and required PMF are never pre-selected. Tuning options get plain labels and a recommended mark (multicast to unicast, DTIM, minimum signal, minimum data rate, 802.11v, proxy ARP, isolation, hidden, client limit `maxassoc`, power, width); a field the radio or wpad build cannot do is hidden with the reason (S14). Minimum signal and minimum rate previews list the clients from the store that would likely lose Wi-Fi. MAC deny list doubles as "Block on Wi-Fi" (L18 shortcut) where no router is managed. | Radio: add a second SSID, a client joins, delete it; WPA3 mixed and OWE networks each take a test client; reconnect tick enforced; a minimum-signal preview names the weak test client. |
| L15 | DHCP and DNS: all dnsmasq tabs, IPv6 (odhcpd), hostnames and DNS records; static leases link to Addresses | Lab: add a hostname, resolve it from a lab client; bad option rolled back by the health step. |
| L16 | Routes and rules, IPv4 and IPv6 | Lab: add a route, see it in the stored live routes, undo. |
| L17 | Firewall: defaults, zones, forwardings | Lab: analyzer cases; zone edit on a non-management zone applied. |
| L18 | Firewall: port forwards, traffic rules, NAT rules, IP sets; Simple "Open a port" card; "Block this device" shortcut on a client (fills a named, tagged reject rule by MAC on the router; in AP-only mode the MAC deny list on the APs, L14), shown in the basket like any edit, Undo removes it | Lab: forward a port to a lab client and reach it from the WAN side; reorder rules; block and unblock a lab client. |
| L19 | Services (on at boot, start, stop, restart), Storage, Lights ("Status light" on/off as UCI `system.led`, LED list from S14), "Restart if the internet is gone" (watchcat, plan 5.7) | Lab: stop and start a harmless service; refusal list enforced; status light off survives a reboot; watchcat on the lab router reboots it after a blocked ping and backs off after repeated reboots. |
| L20 | Scheduled tasks, startup script, firewall include (decision 1). Lines written by Wi-Fi schedules ([wifi](wifi.md) R10) are one tagged block, shown locked with "Managed by Wi-Fi schedule". | Lab: add a cron line, see it run, undo restores the file; the tagged block cannot be edited here. |
| L21 | Installed-service pages. First SQM (used by one-button setup OB4), then DDNS, UPnP, WireGuard (the only VPN page); "Install" card when missing | Per package: lab apply; SQM page and OB4 write the same options. |
| L22 | Status tab: logs, routes, connections, firewall counters, processes | Output capped and scrubbed (test with a planted secret); works for Operator role. |
| L23 | Tools tab: ping, traceroute, name lookup with a typed target; "Find this device" (5.5) | Argument tests (shell characters refused); lab run; on the AX23 the light blinks and its old trigger is back after 30 s. |
| L24 | Parity checklist `docs/luci-parity.md`: every LuCI menu entry on 24.10 and 25.12 → screen, checked on the AX23 and the main router | Every row ticked or listed as "not copied" with the reason from 3.3. Only then call LuCI redundant. |

Order notes:

- L0a, L0b, L0c, L1, L2, L6, L7, L8 need no device and can start now. L0d, L0e, L4 and every lab "Done when" need the lab; wireless ones need a real radio.
- L3-L5 before any phase 3 slice that adds sections or secrets (L11, L12, L14, L17, L18, L21).
- Phase 3 order follows what people open LuCI for most: L12, L14, L15, L18 first; L9 early as the escape hatch.
- D4 (fewer ways to change Wi-Fi) is honoured by L8 and L14: radios are in Advanced only.
- The fleet fixes from the review (P2-1 to P2-6) are not in this plan; they belong to fleet settings.

## 8. Decisions (his answers, 2026-11-16)

All nine defaults accepted. The answer is in brackets.

1. **Scheduled tasks, startup script, firewall include.** They are root shell text, so editing them bends "the browser never sends shell commands". Without them LuCI is not fully redundant. [Build them, Expert only, typed device name, diff preview, backup first (L20).]
2. **Expert writes to any package** (L9), including ones OpenManage does not understand. [Yes, always treated as management class.]
3. **Device password change from OpenManage.** [Yes, shown once, never stored.]
4. **Longer rollback window for slow changes** (PPPoE redial, DFS). [Keep 60 s and keep refusing DFS until lab timings from L0d say what is needed.]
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
| **Mesh SAE (`OB6` / `OB6a` built)** | `wireless.<mesh>` (`mode='mesh'`, `mesh_id`, `mesh_fwding`, `encryption='sae'`, `key` via L5), `network.br-lan.stp='1'`, `wireless.radio1.channel` (shared non-DFS 5 GHz). Pkgs: matching `wpad-mesh-mbedtls` / `-wolfssl` / `-openssl` on every node (swap = prior step). | Reads `Config`, `Facts` (`device / board` S14, `device / package` `wpad-mesh-*`), `Radio` (scans `-65 dBm` gate), `Links` (`network_links` evidence `mesh`). | **Refuse:** non-SAE/open/WPA2 mesh, mixed `wpad-mesh-*` builds across nodes, DFS channel, unknown `wpad` (`fail closed`), missing cable during stage, signal `<-75 dBm` (<-65 on 5G tries 2.4G). **Preview:** shared 5 GHz channel drop + reconnect ack. **Apply:** wired cable in, 5-min window (`Rollback=300` in L0d). **Read back:** mesh peer established + probe frame passes wireless link (not cable alone) -> unplug prompt. **Rollback/Undo:** reverts `wireless` + restores prior channel/STP. | Any multi-AP OpenWrt 23.05–25.12 router/AP with `wpad-mesh-*` matching build. **Blocked** on `wpad-basic`/`mini`. | **Simple:** `"Link by Wi-Fi"` card (unplug prompt + SAE auto-key; never shows key). **Expert:** `wpad-mesh` swap step, peer signal, STP flag. | Extend OB6a (`MeshWpadCard`): swap two test nodes to matching `wpad-mesh-*`, run staged apply with 5-min timer, verify wireless probe & cable unplug; test mixed-build refusal. | OB6a check + SAE mesh lab link passes probe without cable; mixed `wpad-mesh` refused. |
| **NSS / hardware offload (`NO0–NO4`)** | `firewall.@defaults[0].flow_offloading`, `flow_offloading_hw`; per-chip ECM/SFE/WED UCI/init recipe (chip table enabled only when lab-proved). **Zero package/kmod installs** (detect/toggle only). | Reads `Facts` (`device / board`, `device / package`, `system / offload`), `Traffic`, `Services` (SQM state). Writes User layer opt-in + `system / offload`. | **Refuse:** `flow_offloading`/NSS when SQM active (both on refused); unknown chip/missing build (notice only, no apply); dropping management path (L4); unopted Wi-Fi offload kick. **Preview:** trade-offs (SQM off, counter drop %, firewall visibility, brief pause). **Apply:** 60 s `runStagedApply` + L4 verify. **Read back:** engine active + flows offloaded; throughput line if speed-test exists. **Rollback/Undo:** restores old flags cleanly. | Any router/AP for `NO0` read; `flow_offloading` on modern kernels; `flow_offloading_hw` on MT7621/MT798x PPE/WED; ECM/NSS+SFE only on builds shipping NSS/ECM (`IPQ807x/60xx/50xx`); plain AP sees Wi-Fi row only. | **Simple:** `"Faster routing"` card (router wired / AP Wi-Fi), pre-ticks recommended, needs Apply press. **Expert:** `Settings > Services` chip name, flags, per-device counter warning. | `NO0–NO3` on VM/MT7621/R5S (on, off, undo, SQM refusal); `NO4` held until borrowed real NSS (`IPQ*`) & `MT798x` hardware lab run. | NO0–NO3 pass on VM/lab router; NO4 enabled only per proved board row. |
| **WPA3 / OWE (`L14` subset built)** | `wireless.<sec>.encryption` (`psk2`, `sae-mixed`, `sae`, `owe`), `ieee80211w` (`0`/`1`/`2`), optional `owe_transition_ssid`. Omit/delete `bss_transition` when off on `wpad-basic*`. Existing SSIDs/keys untouched unless user replaces via L5. | Reads `Config`, `Facts` (`device / package` `wpad_variant`), `Clients` (`wifi / client` caps for compatibility warning). | **Refuse:** DFS channels; missing `wpad` package inventory (**fix fail-open gap `#786`: fail closed when `wpad_variant == unknown`**); pre-selecting `sae` or `ieee80211w=2`; missing client-reconnect ack. **Preview:** client-compat callout (legacy IoT / Echo EM3). **Apply:** 60 s `runStagedApply`. **Read back (`#786` fix):** verify `hostapd.*` BSS **`ENABLED`** in `ubus` (not UCI ok alone). **Rollback/Undo:** encryption swap is non-undoable by design -> 60 s rollback on fail, manual/SSH or guided reset on post-confirm swap. | OpenWrt 23.05–25.12 AP/router. `sae`/`sae-mixed`/`owe` require full `wpad*` (mbedtls/wolfssl/openssl); `wpad-basic*` refuses SAE (note AX23 `#786`: `wpad-basic` started OWE hostapd BSS `ENABLED`, but strict gate waits until client-join proof). | **Simple:** radio/security choices live in **Wi-Fi > Networks** (`psk2` default), one card/drawer at a time. **Expert:** `Settings > Wireless` picker + S14 capability hide-reason. | On test SSID (`OM-Test`): verify `unknown` `wpad_variant` fails closed; verify `sae-mixed` & `owe` accept test client on full `wpad`; confirm AX23 `hostapd` BSS `ENABLED` guard. | Fail-closed inventory test + test client joins WPA3-mixed & OWE cleanly. |
| **Watchcat (`L19` / §5.9)** | `watchcat.@watchcat[0].mode='ping_reboot'`, `period`, `pinghosts`, `pingperiod`, `forcedelay`. Pkg: `watchcat` (`apk`/`opkg` Install card when missing). | Reads `Facts` (`device / package`), `Network` (WAN/gateway). Stores `services / watchcat` + `device_changes` (`source='watchcat'`). | **Refuse:** AP with no upstream/router target (`AP-only` must ping router or hide WAN mode); wait `<10 min`; missing `watchcat` pkg; **pause automatically** during flash/restore/rollout lock. **Apply:** 60 s `runStagedApply`, cap `3` restarts / `24 h` (halts loop -> raises attention card). **Read back:** UCI + service active. **Rollback/Undo:** off / inverse deletes section. | OpenWrt 23.05–25.12 router with WAN/upstream (24.10 `opkg` / 25.12 `apk` `watchcat`). Off by default. | **Simple:** hidden (no unrequested reboot risk). **Expert:** `Device > Settings > Services` switch `"Restart if the internet is gone"`, bounded fields, 1 attention card per restart. | Block ping target on lab router -> restarts once after wait -> 3rd trigger stopped by 24 h breaker -> toggle off cleans config & restarts cleanly. | Lab router blocked-ping reboot + 3-reboot cap + clean disable pass. |
| **Device HTTPS cert (`L11` / §5.8)** | `uhttpd.main.listen_https`, `redirect_https` (`"HTTPS only"`), `cert`, `key` (sealed via L5, custom cert/key files); optional `acme` pkg + `acme.*` (`enabled`, `domains`, `validation_method`). | Reads `Config`, `Facts` (`device / package` `acme`, `system / device certificate` subject/issuer/expiry/source — **never key**), audits `secret_changes` + `device_file_changes`. | **Refuse:** mismatched cert/key pair, expired cert, SAN/CN mismatch vs device name/IP, ACME when port 80/DNS challenge missing. `"HTTPS only"` refused until HTTPS check succeeds. **Preview:** typed name + password recheck (P2). **Apply:** pinned backup + 60 s rollback (SSH stays untouched -> never cuts management). **Read back:** server fetches device HTTPS URL + HTTP if allowed. **Rollback/Undo:** restores old cert + `uhttpd`; key replace-only (no 1-click key Undo). | Any OpenWrt 23.05–25.12 device running `uhttpd` (+ `acme` for Let's Encrypt). Self-signed stays default. | **Simple:** hidden (Access shows device password + SSH toggle only). **Expert:** `Settings > Access > "Trusted certificate"` card (Upload / ACME tabs) + 14-day expiry attention card. | Lab VM: install test self-signed cert -> HTTPS GET passes; mismatched key refused pre-write; forced bad `uhttpd` config rolls back cleanly to old cert. | Lab cert swap, wrong-key refusal, HTTPS check, & rollback pass. |
| **802.11k + `nrsyncd` (`#757` built; lab `#786`)** | `usteer` (`usteer.@usteer[0].*` `network`, `roam_scan_snr`, `roam_trigger_snr`, `min_snr`, `band_steering`, `load_balancing`), `wireless.<iface>.ieee80211k='1'`, `bss_transition='1'` (**only on full `wpad`**, never write `bss_transition=0` on `wpad-basic`), `nrsyncd` service + `umdns`. Pkgs: `usteer` (feed) + `nrsyncd` (`1.0.5` — absent in stock 25.12 feed -> `partial` warning until feed/package source added). | Reads `Config`, `Facts` (`device / package`), `Clients`, `Services` -> writes `wifi_usteer_settings`, `wifi_usteer_setup`, `services / usteer setup`, `wifi / neighbour sync`, `wifi_usteer_tuning_history`. | **Refuse:** `hard_kick` without explicit ack; `ieee80211k`/`v` writes without opt-in toggle; writing `bss_transition` on `wpad-basic*`; unopted client kicks in auto-tune (`auto_tune` never enables `hard_kick`). **Apply:** APs before router, `ingest` `/etc/config/usteer` (no outside-change drift), verify `ubus call usteer get_clients` + `nrsyncd` running. **Read back (`#786`):** AX23 `nrsyncd` v1.0.5 + `umdns` assembled 2 SSID entries cleanly without touching `wireless`. **Undo:** per-step tuning Undo + Retry on `partial`. | OpenWrt 23.05–25.12 AP/router with `usteer`. Full 11v hints need full `wpad*`; AX23 (`wpad-basic` + `nrsyncd` v1.0.5) ran cleanly on `#786` single AP without `--fix-wireless`, warning `bss_transition=1` absent. Multi-AP sync + package feed still open. | **Simple:** one master switch `"802.11k neighbour sharing and usteer steering"` + `"Fix roaming automatically"` Suggestions card. **Expert:** `Wi-Fi > Roaming` thresholds, per-AP Retry/partial table, tuning history + Undo. | **Done (`#786` single AP AX23):** `usteer` setup, `nrsyncd` v1.0.5 + `umdns` started & assembled 2 SSIDs (`partial` noted for feed). **Remaining:** two-AP multi-node neighbour sync + real client 11k roam + 25.12 `nrsyncd` package-source install. | Single-AP AX23 passed (`#786`); final done when 2-AP sync + feed install verified. |
| **IGMP snooping (`L13` / §5.10)** | `network.<bridge>.igmp_snooping='1'`, `multicast_querier='1'` (default on router bridge, `0` on APs unless isolated). No extra package required (bridge/kernel built-in). | Reads `Config`, `Network` (`network / bridge multicast` counts + querier), `Clients`/`Observations` (mDNS/IPTV presence). | **Off by default.** **Refuse / Warn:** changing management bridge without L4 pass; turning on without a named querier on subnet; **refuse** when store shows mDNS/SSDP Wi-Fi devices (AirPlay/Chromecast/printer) unless user explicitly accepts mDNS-break warning. Card recommends Wi-Fi `"multicast to unicast"` (L14) first when Wi-Fi air is the concern. **Apply:** 60 s `runStagedApply`. **Read back:** bridge `igmp_snooping` / querier state + fresh SSH reachability. **Undo:** restores `igmp_snooping` + `multicast_querier`. | Any OpenWrt 23.05–25.12 router/AP bridge (`br-lan`, etc.). Driver/switch-chip multicast quirks checked per board (S14). | **Simple:** shown **only** as one Home `GuidedCard` when store detects IPTV/heavy multicast; never cluttering typical home UI. **Expert:** per-bridge switch in `Settings > Network > Ports & bridges` with known-issues preview. | Lab bridge: enable `igmp_snooping` + router `multicast_querier`, verify multicast stream reaches joined port only, mDNS test client stays discoverable with querier on, Undo restores flooding. | Lab multicast isolation + mDNS + Undo pass; board caveats logged in S14. |
