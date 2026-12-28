# Device settings

Settings editor for one device, and fleet settings (one change to many devices). One write path. One owner per fact.

User page: ../../features/backups-and-settings.md

## Rules

- All writes go through `runStagedApply` (`staged_apply.go`). No second apply path.
- Typed operations only. The browser never sends shell text.
- No client drop without a server-checked tickbox. Existing SSIDs and passphrases never change automatically.
- Secrets are never logged, audited, listed or put in an error.

## 1. Scope

Goal: make LuCI redundant. No one logs into a device, by web or SSH, for:

1. Settings: every option LuCI edits, in any installed package.
2. Status: logs, routes, connections, processes, leases, Wi-Fi stations.
3. Tools: ping, traceroute, name lookup, service start or stop, reboot.
4. Files and accounts: device password, SSH keys, scheduled tasks, startup script.

Done test: section 7 (L24). Open.

## 2. Levels and UX

| Level | Who | Content |
|---|---|---|
| Simple | Everyone | About 15 settings as cards, one open at a time. |
| Advanced | Simple off | LuCI parity, grouped like LuCI. |
| Expert | Admin | All settings, any package (raw editor, L9). |

- Tabs on the device page: Settings, Status, Tools (../ui.md section 8). The page opens from the store at once. Edits collect in one basket.

## 3. One owner per fact

| Fact | Owner |
|---|---|
| Wi-Fi name and passphrase | Wi-Fi > Networks |
| Static DHCP leases | Addresses |
| Bridge VLANs | Network > VLANs |
| Faster routing (offload) | Faster routing card (offload.md) |

Other screens link to the owner.

## 4. Not copied from LuCI

swconfig and DSA switch config; OpenVPN and Tailscale (decision 10); LuCI theme, language and packages; hardware recovery and fleet flashing; process kill, a free command box, a free file editor.

## 5. Apply rules

### 5.1 Write pipeline and timing

1. Admin only. Typed ops only. An empty or no-op batch is refused before `uci apply`.
2. Preview: one live read, then ingest. Stale config returns HTTP 409; the draft is kept.
3. Validate at preview and at apply: fields, management impact (5.2), slice guards, IP collisions.
4. Baseline snapshot always. Pinned encrypted backup for management-class or Expert changes.
5. Stage, re-read, `uci apply` with a 60 s rollback timer (`Rollback` spec parameter).
6. Hold-off 5 s. Fresh SSH verify at 12 s, for `network`, `wireless`, `firewall`, `dropbear`.
6b. Router address move (`router_move_static.go`): preview refuses while another device's stored config has a static gateway or DNS equal to the old router address, or a static address in the old subnet when the subnet changes (audit W8). Fix those devices first, then the router.
6c. Network edit, static to DHCP: an edit that hides an option (address, gateway, DNS when `proto` leaves `static`) removes it on the device instead of being refused; the LAN address field also accepts `a.b.c.d/nn` (OpenWrt 25.12 stores it that way) and LAN gateway and DNS can be removed on the Interfaces page.
7. Pre-confirm health (`apply_health.go`, `apply_wan_health.go`): fresh SSH dial; every hostapd BSS `ENABLED` in ubus. A change to `network`, `firewall`, `sqm` or `mwan3` also probes the gateway ping, a public ping and a name lookup before and after; what worked before and fails after rolls the change back (audit W1). A line that was down before is never blamed. AP `dnsmasq` with `ignore=1` and an unloaded `fw4` are normal. Services running before the apply are restarted on rollback.
8. Confirm before the deadline (window minus 15 s), then snapshot, audit and Undo. Management moves and secrets stay replace-only.

### 5.2 Hard refusals

No tickbox bypasses these:

- Delete or disable the management interface, device or bridge.
- A route that overrides server reachability, or a firewall change that rejects the server's SSH.
- Turn off the last dropbear listener, or delete the OpenManage SSH key.
- Disable `rpcd`, `dropbear`, `network` or `firewall` at boot.
- DFS channels 52-144 while the DFS gate is closed. The gate is open now, so the auto-channel "Allow DFS channels" switch governs (5.6). Weather channels 120-128 stay refused.

Management class (typed device name, pinned backup, double verify): any change on the management path, and uncataloged packages in Expert. Address parsing accepts `ipaddr` plus `netmask` and 25.12 `ip/prefix`. Multi-IP lists are refused. Final proof before `uci confirm`: fresh SSH login.

### 5.3 Clients and wpad

- Client tickbox needed when `wireless` reloads, `network` restarts an interface with clients, or a disruptive `dnsmasq` lease edit runs.
- Multi-AP SSIDs link to Wi-Fi > Networks. They never drift one AP silently.
- `wpad` checks fail closed. If `wpad_variant` is unknown, SAE, OWE, 802.11v and fast roaming are refused with "Run package check first".
- On `wpad-basic*`, omit `bss_transition` when off. Never write `bss_transition=0`; it stops hostapd.

### 5.4 Secrets

One sealed path (`secret_change.go`, migration 096) for every secret: Wi-Fi keys, PPPoE, WireGuard, DDNS, 802.11r, device TLS key, SNMP community. RADIUS secrets are refused.

A WireGuard interface section (`network`, `proto=wireguard`) carries `private_key`. Section read-back, previews and undo records for the `network` package skip secret options, as for DDNS, so adding a tunnel verifies without ever reading the key.

- Write-only: the UI shows Set or Not set, and Replace.
- Never in previews, history, audit, logs or the store (digest only). Redaction covers `pin`, `r0kh`, `r1kh`, `community`.
- No one-click Undo. Replace-only.

### 5.5 Things outside UCI

| Thing | How | Guard |
|---|---|---|
| Device password | Typed op; stdin; never stored; shown once | Login by key; no self-lockout |
| SSH keys | Add, remove | OpenManage key cannot be removed |
| Services | Typed op per name from the device list | 5.2 list; stopping asks the reconnect tick |
| Scheduled tasks, startup script | See 5.11. Firewall include (`firewall.user`) stays skipped | Admin only; raw edit and custom command Expert only; size cap; Wi-Fi schedule block locked; no `#` in BusyBox cron |
| Find this device | LED timer for 30 s, then restore; no UCI change | Refused while flash or restore runs |
| Diagnostics; logs, processes, connections | Typed read-only ops, one validated argument | Operator may run (P4, P5); capped, scrubbed |

### 5.6 Limits and windows

- Editor batch: 64 options, 16 sections. Fleet runs keep their own limits.
- One apply per device at a time, serialized with restore, firmware, packages and VLAN work.
- Window is 60 s. Changes that cannot settle in 60 s (some PPPoE redials) are refused for now.
- Radio-only DFS change: window 180 s (`dfsRollbackSeconds`). Hostapd is polled every 4 s until the radio shows `ENABLED`. Another channel confirms and names the new one. None before the deadline rolls back. A DFS apply answers 202 and finishes detached.

### 5.7 Security rules (P1-P12)

Each rule is part of its slice's "done when".

- P1 (L20): typed device name, attention card per change.
- P2 and P9 (L11): typed device name on device password change. Device password shown once.
- P3 (L9): changes that open SSH or the web page to the internet are refused or typed-name gated.
- P4 (L22): logs Admin-only by default; a setting opens them to Operator. Scrubbed.
- P5 (L23): Operator may run diagnostics. Rate limited, target audited, arguments checked.
- P10 to P12: API tokens hashed and scoped (120 requests a minute per token, in-memory window; last address kept in `api_tokens.last_used_ip`; first use after an idle hour audited as `api_token.use`); first-run setup only while no admin exists; UI preferences use an allow-list.

### 5.8 Device HTTPS certificate (L11)

Optional; off by default. Expert only, one "Trusted certificate" card.

- Own certificate: the key uses 5.4. Refused before write: key mismatch, expired chain, a name that is neither the device address nor its name.
- ACME: needs the `acme` package and a public name. OpenManage warns 14 days before expiry.
- Backup first; rollback restores the old certificate. "HTTPS only" waits for the HTTPS check. Management stays on SSH.

### 5.9 Restart if the internet is gone (watchcat, L19)

Opt-in, off by default. Uses the `watchcat` package.

- Ping address (default: stored gateway); check every 1 min; wait 30 min (minimum 10 min).
- Limit of 3 restarts in 24 h, then only an attention card. Blocked during flash, restore or rollout.
- Pings the chosen address plus 1.1.1.1 and 9.9.9.9 (access points: the local router address only). A restart needs every host silent.
- A second section (`om_watchcat_wan`, `restart_iface`) restarts the WAN interface after half the wait (minimum 5 min); the reboot is the last step.
- The cap uses uptime resets stored by the network check (`reboot_times`, any cause): at 3 in 24 h the next check turns watchcat off through the normal apply and writes one change row (`source='watchcat'`) for the attention card. Code: `watchcat_breaker.go`.

### 5.11 Scheduled tasks and Startup (L20)

Files, not UCI. Code: `device_tasks.go`. Pages: Settings > Scheduled tasks (Simple and Expert) and Settings > Startup (Expert). Init script enable and disable reuse `POST /services` (5.5).

- **Scheduled tasks** edit `/etc/crontabs/root`. The page builds each line from a schedule (every few minutes, hourly, daily, weekly, monthly, or a five-part custom schedule) and one of four kinds: a service action (list from the read services; `serviceActionRefusal` applies, so network, SSH and boot scripts cannot be stopped or restarted), a script (executable regular file in `/root`, `/usr/local/bin`, `/etc/scripts` or `/opt`, found by the read and re-checked on the device before the write), a restart, or a custom command. A name goes on a `# om-task: ` line above the task; no `#` is allowed in a command (BusyBox cron). Lines OpenManage did not write stay as they are. The Wi-Fi schedule block is shown read-only and cannot be edited or deleted here. A task id is a hash of its line, so an edit for a line that has changed is refused.
- **Startup script** edits `/etc/rc.local` (16 KB cap). The device runs `sh -n` on the new text before it replaces the old file (mode 755).
- **Raw edits** (crontab as text, rc.local) and custom commands need the device name typed. A pattern list (`startupRisks`) flags reboot, stopping or restarting network, SSH or firewall, firmware or settings erase, `rm` of system folders, firewall flush, password or network changes, and (rc.local only) a command that may never finish. Any hit needs a second tick (`ack_risks`); the server returns `422` with the reasons until it is set.
- **Write path:** audit row first, busy check, live read, refuse when the hash differs from what the page read, device-side backup (`.om-bak`, kept), temp file then `mv`, cron enabled and restarted, read-back compared, backup put back if it differs. A failed write leaves the file as it was. No rollback timer: a crontab or rc.local change cannot cut the link, and rc.local first runs at the next boot (the page says so).
- **Activity** names what changed ("added scheduled task: restart dnsmasq (0 4 * * *)", "edited the startup script (rc.local), 12 lines"). Custom commands and raw text never enter the audit row.
- **Store:** 10.1. The stored copy of a command is masked; the editor reads the live file.
- No password re-check and no encrypted backup are taken for these two files (the device keeps the previous copy). Firewall include (`firewall.user`) is not built.

### 5.10 IGMP snooping (L13)

Per-bridge opt-in (`igmp_snooping`), off by default. A card appears only when IPTV or heavy multicast is stored. Shown before apply:

1. The bridge needs an IGMP querier (router by default, `multicast_querier`).
2. mDNS and SSDP discovery can fail without IGMP joins. Refused while such devices sit on the bridge, unless the user accepts.
3. Some drivers flood anyway; the lab decides per board (S14).
4. With Wi-Fi "multicast to unicast" (L14) on, suggest that first.

## 6. Data

### 6.1 Reads come from the store

- Settings, Status and Tools read `devicestate` accessors, not SSH. `GET /api/devices/{id}/settings` is built on `stateConfigOf` with `read_at` and `read_source`. Zero SSH on open (`TestGetDeviceSettingsOpensNoSSH`).
- Only preview and apply read live, and both ingest.
- Typed records: `system / ssh access`, `system / web access`, `system / time`, `system / led`, `system / mount`, `system / device certificate` (never the key), `addresses / dns service`, `network / device`, `network / globals`, `firewall / defaults`, `firewall / ipset`, `services / upnp`, `services / upnp rule`, `services / ddns`, `services / <package>`. Never `other / uci section`.
- Status records: `network / route`, `network / connection count` (`used`, `max`, `nat`), `network / firewall counter` (one per counting rule), `device / process summary`, `device / service` (one per rc.common init script: `enabled`, `running`; volatile fact, no change row). `device / log tail` is never stored.
- Non-UCI facts: `system / ssh key` (never the key), `system / scheduled task` and `system / startup script` (digest and line count).

### 6.2 Catalog

`cmd/openmanage/settingscatalog/` is pure Go, one file per UCI package. `settings_schema.go` is the adapter.

- Sections are found by type and name, never by position. Writes use real `cfg*` IDs.
- `/api/config-schema` serves the catalog. Validators stay in Go.
- One generic renderer (`SectionForm`, `SectionList`). A new page is a catalog file.
- Guard tests: every option has label, help, kind and restart class.

### 6.3 Changes

- `batch_changes` takes `op` (`set`, `unset`, `add_section`, `delete_section`, `reorder`). Undo stores the inverse. JSON only, no migration.
- Locked owner sections (DHCP static hosts, `bridge-vlan`) are refused.
- `wifi_secret_changes` has `config`, `option_name`, `secret_digest` (migration 096).
- `device_file_changes` records digests and status only.
- The device is the truth; applies return through ingest.

## 7. LuCI parity

Status is the code on main, not a device result. "In review" means an open pull request, not merged.

| id | LuCI page | Status | Note |
|---|---|---|---|
| L0a to L0c | (safety) | Built | Stuck rows, validators, zone names, redaction. |
| L0d | (safety) | Built, lab-proven | Hold-off 5 s, verify 12 s. |
| L0e | (safety) | Built, lab-proven | Channel list, DFS at preview, service health. |
| L1 | (catalog engine) | Built | `settingscatalog/*.go`. |
| L2 | All Settings pages | Built | Store read; zero SSH on GET. |
| L3 | Section add, delete, reorder | Built | Device confirm pending. |
| L4 | Lockout check | Built 2026-12-08, lab rollback pass pending | `managementImpact` replaces `riskManagement`. The review drawer lists why a change touches the management path and asks for the device name. The client-reconnect tick is enforced at preview (`acknowledge_disruption`); apply re-checks only field risk. |
| L5 | Secrets | Built | RADIUS refused. |
| L6 | Settings shell and basket | Built | `web/src/settings/`. |
| L7 | Section list and form | Built | Owner links. |
| L8 | Simple cards | Partial | |
| L9 | Expert > All settings | Open | Raw page has no fields (`settingscatalog/pages.go`). |
| L10 | System > System | Built 2026-12-08 (name, zone, clock, description, log server and levels); lab UI test pending | |
| L11 | Administration | Built 2026-12-08, lab UI test pending | Settings > Access: SSH login options, SSH network guard, web listen addresses, SSH keys (list, add, remove; OpenManage key protected), device password (made by OpenManage, shown once); HTTPS certificate built earlier. |
| L12 | Network > Interfaces | Built 2026-12-08, lab UI test pending | Advanced add and delete of networks; IPv6 options (`ip6assign`, `ip6hint`, `ip6addr`, `ip6gw`, `reqprefix`, `reqaddress`, proto `dhcpv6`); Simple Internet and Local network summary cards (`SimpleNetworkCards.tsx`, read-only, edit through the fields below). DHCP pool RA and DHCPv6 mode fields exist but are not on the page yet. |
| L13 | Bridges, global options, IGMP | Built, lab pending | Global options built 2026-12-09 (IPv6 private prefix `ula_prefix` checked as fc00::/7 up to /64, packet steering flows; on Settings > Interfaces). IGMP built; add, edit and delete bridges built 2026-12-08 (unit + demo, lab pending). |
| L14 | Wireless radio and SSIDs | Built through the Wi-Fi page | Radio options are edited here. SSIDs are added and removed on the Wi-Fi page, which owns passphrases and keeps every device in step: shared networks by SSID and band with fleet, role or device scope (`shared_wifi.go`), and the shared guest network (`guest_shared_network.go`). The Settings Wireless page links there. A one-device SSID that bypasses the fleet is not offered. |
| L15 | DHCP, DNS, hostnames | Built 2026-12-08 (resolver options, local host names, name aliases); IPv6, SRV, MX, host records later; lab UI test pending | |
| L16 | Routing | Built | Lab pending. |
| L17 | Firewall General | Partial | Six zone options. Zone add, edit, delete and network assignment built 2026-12-08 (Advanced, `firewallZoneGuard`: unique short name, networks exist, one zone per network, no delete or rename while rules name the zone; lockout check judges the management zone). Lab pending. |
| L18 | Forwards, rules, NAT, IP sets | Partial | Port forwards built (Network > Port forwarding, lab UI test pending); zone forwarding, address translation (NAT) and IP sets built 2026-12-09 (Settings > Firewall, Advanced, `settingscatalog/firewall_extra.go`; every address parsed, forwarding to the same zone refused, IP sets hold at most 256 entries; lab pending). A client block is a traffic rule with an IP set; no Simple card yet. |
| L19 | Startup, mounts, LEDs, watchcat | Built, lab UI test pending | Watchcat, Storage (mounts) and Lights built 2026-12-08. Services: Status > Services lists init scripts and starts, stops, restarts, enables and disables them (`device_services.go`, Admin; `network`, `dropbear` and boot scripts refuse stop, restart and disable; `firewall` refuses stop and disable; only rc.common scripts are run; read-back after each action, repeated for up to 6 s until the state matches). A package file the device lacks (fstab without block-mount) reads as empty and is created at the first section add (`uci_config_exists`, `uci_ensure_config`). |
| L20 | Scheduled tasks, rc.local | Built 2026-12-09, lab pending | See 5.11. `firewall.user` stays skipped until the owner asks. |
| L21 | SQM, DDNS, UPnP, WireGuard | Partial | SQM built (gate open). UPnP and NAT-PMP built 2026-12-09 (Settings > UPnP and NAT-PMP, Advanced only, `settingscatalog.UPnPPage`, the page offers a typed-name package install when `upnpd` is missing (`SettingsPackageCard`, `POST /settings-packages/install`, fixed list in `device_settings_package.go`); a field written as `@type[0]` also finds the device's one named section of that type, `settingSectionPath`; lab pending). Dynamic DNS built 2026-12-09 (Settings > Dynamic DNS, Advanced only; entries add, edit, delete; lab pending). The account password is never a field: it goes through the sealed Device secrets path (`secretOptionPolicy`, `ddns`). `update_url` and `update_script` are not editable. A ddns entry that holds a password or URL credentials can still be edited or deleted: `sectionValuesForConfig` skips those options for `ddns` only, and the delete preview says an undo returns the entry without the password. Global network options (ULA prefix, steering flows) list under Interfaces > Global options when the device has a `globals` section. WireGuard interface fields, peers and guards built 2026-12-09 (Settings > WireGuard, Advanced only; key generation and peer status built; lab pending), see [wireguard](wireguard.md). |
| L22 | Status | Built, lab pending | `device_status.go`; Services chip added with L19. Reads on tab open (`web/src/liveRead.ts`). |
| L23 | Diagnostics; Find this device | Built, lab pending | `device_tools.go`; path test, port check and packet size in [diagnostics](diagnostics.md). |
| L24 | Parity checklist and walk | Open | No row walked. |

No slice: Load graph, Repo public keys, Connections graph.

## 8. Decisions

1. Scheduled tasks, startup script, firewall include: Expert only, typed name, diff, backup first (L20).
2. Expert may write any package; always management class.
3. Device password shown once, never stored.
4. One owner per fact (section 3).
5. IPv6 is Advanced only.
6. Status and Tools readable by Operator; settings Admin only; logs Admin by default.
7. WPA2 is the default security; WPA3 and OWE are offered.
8. Watchcat is opt-in, off by default.
9. HTTPS certificate is optional.
10. VPN is WireGuard only.
11. Not planned: ad blocking, DNS over HTTPS, firmware update window, captive portal, Prometheus or SNMP export.
12. IGMP snooping is opt-in per bridge.
13. Radio edits stay in Advanced; the Simple Wi-Fi card only links.
14. Window is 60 s, except the radio-only DFS change (180 s).
15. Secrets and password changes have no one-click Undo.
16. Fleet S4 accepts typed and generated passphrases. F2 waits for S4 proof.

## 9. Fleet settings

Curated keys only, across devices. Secrets use only the S4 and F2 paths. SSH, LAN, DHCP pool and firewall stay per device.

### 9.1 Hard rules and model

- Section 9 uses the same write rules as section 5. Every write reuses `runConfigChangeBatch`.
- Profile entry per key; scope `all`, `role` or `device`. Narrowest scope wins. Table `shared_settings`.
- Preview reads live `uci export` per device. Results: `ready`, `unchanged`, `skipped`, `unreadable`.
- Apply: one run and one device at a time; APs before the router; first failure stops.
- Drift: Adopt updates the profile; Revert applies again. Passphrases are never adopted.

### 9.2 Keys and slices

- S1 safe keys, S2 and F3 drift, S3 Wi-Fi keys by SSID and band (disconnect tickbox), F1 dnsmasq and DNS keys, F4 scope explanation. Built.
- W1: all live interfaces. A management address change needs the typed name, a private-address probe, a verified reconnect, a pending-move row and startup reconciliation. Built.
- W2 to W4: DHCP pool fields, radio and Wireless fields, device Settings tab. Built.
- S4: one Wi-Fi passphrase on one AP network and device. Not SSID, EAP, OWE, open, `sta`, `mesh`, or fleet-wide.
  - Own table `wifi_secret_changes`. Old and new passphrases sealed with AAD `openmanage:wifi-secret:<new|old>:<id>:<device>`. Both wiped on any terminal state.
  - `psk*` writes `key`; `sae` writes `sae_password`; `sae-mixed` writes what is present.
  - Generated passphrase: 20 characters, `crypto/rand`, shown once.
  - Apply: `acknowledge_disconnect`; stage through `opUCI*` (stdin); 60 s rollback; fresh read-back; confirm. No undo after confirm. Any secret-path change needs independent review.
- F2: shared passphrase in `shared_wifi_secrets`, sealed per SSID and band, never returned by the API. All-devices only; APs first, router last. Built; proof waits for S4.

### 9.3 Template for a new device (T)

Built as the first slice. Plan read on demand; never stored with secrets.

- Copied: timezone, NTP, dnsmasq domain and upstream, LAN pool when roles match, interface DNS, MTU, IPv6, radio country, per-band SSID and encryption, and the passphrase through S4.
- Never copied: host keys, root password, authorized keys, hostname, MACs, addresses, VPN keys, other secrets.
- Guards: both devices verified; `mesh` or `sta` source refused unless unticked; band mismatches skipped.
- Apply: pinned backup of the target, then one batch. Undo restores it.

### 9.4 Batch editor open items

1. Denial audit: a non-admin 403 writes no audit event. Add `device.config_batch.denied` (role and operation only).
2. Per-row validation: a `rule` per curated field; inline `role="alert"`; submit disabled while invalid.
3. Endpoint tests: unknown key gives 400 and 409 cases with zero rows; stderr never reaches a response or audit.
4. Owner decision: preview reads the device once (Option A, current) or uses the latest snapshot (Option B). Ask before changing.

Update the batch section of `../../api.md` too.

Review text (settings/settingsHelpers.ts): `sectionTitle` and `changedOptions` build the plain title and the changed-options line for section ops; `OldValue` and `NewValue` stay raw because the drift check compares them. `sectionHasContent` hides the unused `wireguard_wgN` peer lists.

## Open work

| id | Item | Needs |
|---|---|---|
| L4 | `managementImpact` | Review, fixture matrix, lab lockout rollback |
| L9 | Raw UCI write | Build; lab; P3 test |
| L10 to L15, L19 | Items in review | Merge; lab checks |
| L13, L14 | Global options; SSID add and delete on the Wi-Fi page | Lab; AX23 client join |
| L16, L17, L22, L23 | Lab runs | VM route, zone apply, status, tools; AX23 LED |
| L18, L20, L21 | Client block, NAT, IP sets; scheduled tasks; DDNS, UPnP, WireGuard | Build; lab |
| L24 | Device walk | After rows above; main router (25.12), AX23 (24.10, 25.12) |
| S4, W1, F2 | Lab and AX23 proof | Lab first, router last; F2 after S4 |
| Batch 1-4 | Section 9.4 | Owner decision for item 4 |

## One writer per device

Feed installs (`apk add` / `opkg install` from the live feed: SQM, WireGuard, UPnP, DDNS, mwan3, Wake on LAN, iperf3, hostapd-utils, avahi, usteer) all go through `feedInstallScript` (`feed_install_guard.go`): free flash and RAM first, then `apk add --simulate` / `opkg install --noaction`. It refuses (nothing installed, plain message "update the firmware first") when the feed is unreachable, the packages cannot be satisfied (a kmod built for another kernel) or the plan would upgrade or replace any installed package (no partial upgrades). `executeRaw` maps the `OM_GUARD:<reason>` stderr line to the sentence.

Every handler or job that writes to a device holds the device first: a job row that `deviceBusyChecks` reads, or `claimDirectOp` (`claimOpsOrReply` for HTTP handlers, several devices at once for mesh). Reboot, factory reset, Wi-Fi restart, mesh, guest network, SSH keys, radar rules and package installs use it, so a reboot cannot land in the middle of a package swap or restore. Factory reset also needs a backup under 24 hours old and the "at the device, cable unplugged" confirmation, because a reset device serves DHCP on 192.168.1.1. `serviceContextRefusal` (`device_services.go`) blocks stopping `wpad` on a mesh or Wi-Fi-uplink device and `dnsmasq`/`odhcpd` on a DHCP host.
