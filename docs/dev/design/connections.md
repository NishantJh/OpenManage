# Connections: one source of truth for what is plugged into what

Status: design review 2026-11-15. C0-C6, C8, C9 and the C3p probe backend are built. C7 (readers move over) is open. Built parts are summarised with code pointers. Resolver rules, writers, data sources and open slices stay here.

Contents: [Why topology was wrong](#why-topology-was-wrong) · [Module](#connections-module) · [Confidence and ask cards](#confidence-and-ask-cards) · [Other scattered data](#other-scattered-data) · [Open slices](#open-slices) · [Discover first, then ask](#discover-first-then-ask) · [Data sources](#data-sources-and-who-adds-what) · [Active port probe](#active-port-probe)

## Why topology was wrong

Fixed by the module. Kept as the reason for its rules.

- **R1** Every AP learns every LAN MAC on its uplink port, so any AP "knows" the others. The first AP by name used to win.
- **R2** "Uplink goes to: Router" was ignored for unmanaged switches.
- **R3** The UI preferred the guess over the user's wiring.
- **R4** Switches had no uplink, so chained switches all hung off the router.
- **R5** Switch picked by free text, which made phantom switches on typos.
- **R6** Wired clients behind a switch showed as router clients.
- **R7** Six separate "which port faces the router" rules.
- **R8** Nothing stored. Topology read live on each page load.

What OpenManage can learn alone: which device port each device and client sits behind, cable vs Wi-Fi, and that several devices share a port. It cannot learn which unmanaged switch, which switch port, or how switches chain. That comes from the user, or LLDP if the switch sends it.

## Connections module

One module owns "what is plugged into what". Others read it. Only listed writers change it.

**Data.** `network_links`: one row per child uplink (tree). Fields: child kind and id and port, parent kind and id and port, medium (`cable`, `wifi_backhaul`, `wifi`), state (`confirmed`, `inferred`, `conflict`, `unknown`), confidence 0-100, source, first and last seen, updated by. Unique on child. `network_link_evidence`: what each poll saw, kept 7 days. Wi-Fi client to AP stays in `wifi_client_state`; the module exposes it and does not copy it.

Migrations: `098_network_links.sql` (tables, delete triggers, backfill from `device_uplinks`), `099_network_switch_names_unique.sql`, `100_device_facts.sql` (MAC only).

**Code.**
- `cmd/openmanage/connections/`: pure `Resolve(Input) []Link`. No DB, no SSH. Table tests.
- `connections_store.go`: `setLink` (only writer of user links; refuses cycles; audited), `clearLink`, `loadLinks`, evidence add and prune.
- `connections_resolver.go`: builds input after each topology poll, writes resolver-owned rows, never overwrites confirmed rows. Serves `GET /api/network/links` (bare array; same list in network-state as `links`).
- `connections_asks.go`: derives the ask cards.
- `connections_wired.go`: client placement from usage poll.
- `device_facts.go`: one writer for the device MAC (bridge address).
- `PUT /api/network/links` and `DELETE /api/network/links/{kind}/{id}` are HTTP forms of `setLink` and `clearLink`.

**Resolver rules.**
1. Device MAC from neighbour tables, router first.
2. Each device's uplink port: confirmed port, else the port where it learned the router's MAC, else a lone cable.
3. Device X sits below D when D learned X on a port that is not D's uplink. Several candidates: the parent is the one that sees most others off-uplink (order-independent). Fixes R1.
4. Wi-Fi port becomes `wifi_backhaul`.
5. Two or more devices on the same parent port, or a confirmed switch there, means a switch segment. One declared switch: use it. Otherwise unknown, ask.
5b. No device has the router role: the device with the largest forwarding table is the implied top, confidence capped at 50.
6. Confirmed always wins. Contradicting evidence sets `conflict` and asks "did it move?". Never overwrite silently. Stale evidence over 7 days is ignored (confirmed stays).
7. Wired clients on a non-uplink port of the lowest device are plugged there. On a port leading to a switch: "behind <switch>, port unknown".
- High confidence (85) needs both ends to agree (parent sees child off-uplink, child sees router on uplink).
- Resolver delete pass is limited to resolver-owned device rows and skipped when no observation is fresh.
- Pages never re-derive a fact. Refresh runs the resolver before answering.

**Who reads and writes.**

| Module | Reads | Writes |
| --- | --- | --- |
| Wiring card, switch inventory | own links | confirmed links (via asks and fix form) |
| Add-AP wizard | switch list | optional "Where is it plugged in?" |
| Ask cards | unsure and conflict links | confirmed link from answer |
| Topology, client and usage polls | none | evidence only |
| Resolver | evidence and confirmed | inferred, conflict, unknown rows |
| Topology, Map, Usage, IPAM, VLAN plan, path test, AP apply, mesh check, roaming | links | none |

Writers: only `setLink` (and `clearLink`), and only via the wiring card, switch form, Add-AP step, ask cards and the fix form. Every write is audited. The toast offers Undo.

## Confidence and ask cards

Words, not numbers:

| Word | When | Graph |
| --- | --- | --- |
| You set this | confirmed | solid |
| Seen | inferred, both ends agree, or probe agrees | solid |
| Best guess | one side or one poll | dashed |
| Not sure | unknown or conflict | dashed grey, "?" |

Ask cards (one at a time, recommended answer first, "I don't know" snoozes seven days, no bulk apply): device where (AP plugged into router port or switch), shared switch (several devices on one port), switch port, switch uplink, and "moved" (confirmed link contradicted by newer evidence). VLAN apply trusts only "You set this" or "Seen"; a "Not sure" hop blocks with its card.

## Other scattered data

| Data | Rule |
| --- | --- |
| Device MAC | `device_facts.mac` from bridge address. Readers use it. ARP walk stays as fallback until every device has facts |
| Device facts (model, release, radios, ports) | stay in their existing tables |
| Client name | one `clientName(key)` resolver with source. Same item as "one name everywhere" in [addresses](addresses.md) |
| Client key | one keyed-hash format. `ipam_mac_seen` to move to the same key |
| Client presence | one `last_seen` per client key. Wired attachment via connections |
| Snapshot | `/api/network-state` carries `links` |

Rule: one table owns each fact, one poll writes it, everything else reads.

## Open slices

- **C7a-d readers:** Usage, VLAN plan, path test, AP apply, mesh check and roaming still have private uplink rules. Move each to the module, one PR each. Done when `grep` finds no FDB uplink inference outside `connections/`.
- **C3p probe, lab proof:** backend built 2026-11-25, UI built in N3. A two-node mesh pair got a Wi-Fi best-guess link under the router (lab 2026-12-03). Probe must use each sender's own bridge MAC, not a WAN ARP address. Still to prove: swconfig ARL read, and `bridge fdb` shapes on a real switch.
- **C4 test on device:** compare `/api/network/links` with the real wiring on the owner's network before calling the topology done.
- **Later:** LLDP evidence (opt-in `lldpd`). Parser and matcher built in `lldp.go`, not wired. Match peers by any known MAC for the device (bridge, port, radio), never by chassis ID alone.

## Discover first, then ask

1. Discover: polls read forwarding tables, neighbour tables, port kinds, Wi-Fi associations, leases, later LLDP. Resolver builds links and marks them Seen or Best guess.
2. Ask only the gaps: shared port with no switch named, switch with no uplink, switch port number, conflict. Most OpenWrt-only networks get zero cards.
3. Fix in place: click a device, switch or line, then "Change where this is plugged in". Same form as ask cards. "Add a switch here". "Not plugged in like this" clears.
4. Keep checking: a user link that discovery contradicts raises one "did it move?" card. Never silently changed.

## Data sources and who adds what

| Fact | Source | State | Gives |
| --- | --- | --- | --- |
| Ports, kind, link, speed | `/sys/class/net/*` | read | port list, cable vs Wi-Fi |
| Who is behind which port | `bridge fdb` / `brctl showmacs` | read | device or client behind port |
| IP to MAC | `/proc/net/arp`, `ip neigh` | read | device MACs |
| Default route and gateway | `ip route` | routes read; gateway port only in mesh probe | which port is uplink |
| Own bridge MAC | `/sys/class/net/br-lan/address` | read (C9) | reliable device MAC |
| Wi-Fi clients per AP | `ubus hostapd.* get_clients`, `network.wireless status` | read | client to AP, signal |
| Roam hints | `ubus usteer get_clients` | read if installed | steering |
| AP wireless uplink parent | `iw dev <if> link` BSSID | **new read, not built** | exact wireless backhaul parent |
| Mesh and WDS peers | `iw dev <if> station dump` | read in mesh probe only | mesh topology |
| DHCP leases, static hosts | `/tmp/dhcp.leases`, `uci show dhcp` | read | IP, name |
| Bridge and VLAN layout | `uci export network` | read | ports, VLANs |
| Switch name and port via LLDP | `lldpcli show neighbors` (needs `lldpd`) | optional, not wired | switch to port on both ends |
| Socket on swconfig devices | `swconfig dev <switch> get arl_table` | new read (C3p); drivers without it stay Best guess | port number behind `eth0.x` |
| Switch's own table | web page or SNMP | not possible | – |

Full automatic discovery still needs the uplink port (default route) and the wireless parent BSSID reads.

What the user supplies (only what no read can know): that an unmanaged switch exists, its name and port count; which port each device or switch is on; what a switch is plugged into; a device behind something invisible (hub, powerline, other router); corrections; a client wired somewhere unusual; port notes (display only).

## Active port probe

Built backend (2026-11-25): `POST /api/network/probe`. UI: "Check connections", 5-minute rate limit, per-device lines, conflict table. Passive FDB reads can be old (aging 300 s) or missing. The probe makes evidence fresh.

**Why not broadcast:** a broadcast floods every port, so "who received it" says nothing. The useful direction: one sender, then ask every other device which port learned that sender.

Steps (read-only except one frame):
1. For each enrolled device, one at a time, about 1 s apart: send one unsolicited ARP (or broadcast ping) from its own bridge MAC. Source MAC is the bridge MAC read from sysfs. If neither tool can send, mark "not probed", fall back to passive, and say "Install arping to use this check". Nothing installed, nothing configured.
2. Wait about 2 s so bridges learn the sender.
3. Read every other enrolled device's forwarding table for the sender's MAC. The port it appears on means "sender is behind that port".
4. Combine pairs: seen on a parent's uplink port means above or beside; on a non-uplink port means below. Wi-Fi port means wireless backhaul. Two or more devices on one port means a shared segment.
5. Confidence: both ends agree after one probe is Seen. One side is Best guess. A probe never writes confirmed and never overwrites one. Contradiction becomes conflict and an ask card.

Limits: switches the router cannot query have no FDB, so which switch port still comes from the user. Unenrolled devices are only seen passively. Only the main LAN bridge (the one with the default route) is probed.

Compatibility: `ping` is BusyBox on 23.05, 24.10 and 25.12. `arping` is not stock. BusyBox ping sends broadcast without `-b`. iputils needs `-b`. Detect with `command -v`. DSA ports are real netdevs (exact). swconfig: one `eth0.x` for the chip, so a port number needs the ARL read, else mark Best guess and ask. Verify one device per release.

Safety: no client disconnected. One small frame per device per run. Runs only on button press or topology refresh, at most once per 5 minutes, never during a firmware flash, VLAN apply or other busy claim. One audit line per run. Evidence retained 7 days.
