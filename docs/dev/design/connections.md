# Connections: what is plugged into what

One module owns "what is plugged into what". Other pages read it. User page: [live connections](../../features/live-connections.md) and [connections](../../features/connections.md).

Status: C0-C6, C8, C9, and the C3p probe (backend and admin UI, N3) are built. C7 (readers move over) is open. C4 needs a check on a real network.

## Rules

- Only `setLink` and `clearLink` write user links. Only the wiring card, switch form, Add-AP step, ask cards, and the fix form call them. Every write is audited and offers Undo.
- Confirmed rows are never overwritten by discovery. A contradiction sets `conflict` and asks "did it move?".
- Pages never re-derive a fact. Refresh runs the resolver before it answers.
- One table owns each fact; one poll writes it; everything else reads it. Client Wi-Fi attachment stays in `wifi_client_state`; the module exposes it and does not copy it.
- The probe and the usage poll send at most one small frame per device per run. No client is disconnected.

Why the module exists (kept as the reason for its rules): every AP learns every LAN MAC on its uplink, so any AP "knows" the others; "uplink goes to" was ignored for switches; the UI preferred guesses over the user's wiring; switches had no uplink; free-text switch names made phantom switches. Discovery alone cannot learn which switch port a device is on, or how switches chain. That comes from the user, or from LLDP.

## 2 Connections module (C0-C2)

- Data: `network_links` holds one uplink row per child (kind, id, port; parent kind, id, port; medium `cable`, `wifi_backhaul`, or `wifi`; state `confirmed`, `inferred`, `conflict`, `unknown`; confidence 0-100; source; first and last seen). Unique on child. `network_link_evidence` holds what each poll saw, kept 7 days. Migrations 098-100.
- Code: `cmd/openmanage/connections/` holds the pure `Resolve(Input) []Link` (no DB, no SSH). `connections_store.go` holds `setLink`, `clearLink`, `loadLinks`, evidence add and prune. `connections_resolver.go` builds the input after each topology poll and serves `GET /api/network/links`. `device_facts.go` is the one writer of the device MAC.

Resolver rules:

1. Device MAC from neighbour tables, router first.
2. Uplink port: confirmed port, else the port where the device learned the router's MAC, else a lone cable.
3. Device X sits below D when D learned X on a port that is not D's uplink. With several candidates, the parent is the one that sees most others off-uplink.
4. A Wi-Fi port becomes `wifi_backhaul`.
5. Two or more devices on one parent port, or a confirmed switch there, means a switch segment. One declared switch: use it. Otherwise unknown; ask.
5b. No router role: the device with the largest forwarding table is the implied top; confidence capped at 50.
6. Confirmed always wins. Stale evidence over 7 days is ignored; confirmed rows stay.
7. Wired clients on a non-uplink port of the lowest device are placed there. Behind a switch: "behind <switch>, port unknown".
- Confidence 85 needs both ends to agree.

## 3 Confidence and ask cards (C5)

User words: **You set this** (confirmed, solid); **Seen** (both ends agree, or probe agrees, solid); **Best guess** (one side, dashed); **Not sure** (unknown or conflict, dashed grey with "?").

Ask cards: one question at a time, recommended answer first, "I don't know" snoozes 7 days, no bulk apply. Kinds: `device_where`, `switch_where`, `shared_switch`, `switch_port`, `moved`. VLAN apply trusts only "You set this" or "Seen"; a "Not sure" hop blocks with its card.

## 4 Other scattered data

- Device MAC: `device_facts.mac` from the bridge address (`/sys/class/net/br-lan/address`). The ARP walk stays as fallback until every device has facts (C9).
- Client name: one `clientName(key)` resolver with source ([addresses](addresses.md)).
- Client key: one keyed-hash format.
- Client presence: one `last_seen` per client key.
- Snapshot: `/api/network-state` carries `links`.

## 5 Slices

| Slice | Status | Notes |
| --- | --- | --- |
| C0 | Built | FDB fixes; user wiring wins |
| C1 | Built | Store and backfill |
| C2 | Built | Resolver, table tests |
| C3 | Built | Feed and API; no extra SSH reads |
| C3p | Backend and N3 UI built | Active probe, section 8 |
| C4 | Built | Graph reads links; fix in place (section 6) |
| C5 | Built | Ask cards |
| C6 | Built | Writers: switch picker, plugged-into field, Add-AP step |
| C7a-d | Open | Usage, VLAN plan, path test, AP apply, mesh check, roaming still have private uplink rules. One PR each. Done when `grep` finds no FDB uplink inference outside `connections/` |
| C8 | Built | Wired clients persisted; the usage poll writes client places (`connections_wired.go`) |
| C9 | Built | `device_facts` and the MAC |
| N3 | Built | Admin "Check connections" button, per-device lines, conflict table (`ConnectionsProbe.tsx`) |
| Later | Open | LLDP evidence (see below) |

Open proofs: C3p needs swconfig ARL and `bridge fdb` shapes on a real switch; a two-node mesh pair has a Wi-Fi best-guess link under the router. C4: compare `/api/network/links` with the real wiring on the owner's network.

## 6 Discover first, then ask

1. Discover: polls read forwarding tables, neighbour tables, port kinds, Wi-Fi associations, leases. The resolver marks links Seen or Best guess.
2. Ask only the gaps: shared port with no switch named, switch with no uplink, switch port number, conflict. Most OpenWrt-only networks get no cards.
3. Fix in place: click a device, switch, or line, then "Change where this is plugged in". "Add a switch here" adds an unmanaged switch. "Not plugged in like this" clears the user link.
4. Keep checking: a user link that discovery contradicts raises one "did it move?" card.

## 7 Data sources and who adds what

| Fact | Source | State |
| --- | --- | --- |
| Ports, kind, link, speed | `/sys/class/net/*` | Read |
| Device behind a port | `bridge fdb` / `brctl showmacs` | Read |
| IP to MAC | `/proc/net/arp`, `ip neigh` | Read |
| Uplink port | `ip route` default route | Read in the mesh probe only |
| Own bridge MAC | `/sys/class/net/br-lan/address` | Read (C9) |
| Wi-Fi clients | `ubus hostapd.* get_clients` | Read |
| AP wireless uplink BSSID | `iw dev <if> link` | Not built |
| Mesh peers | `iw dev <if> station dump` | Read in mesh probe |
| Switch port behind `eth0.x` (swconfig) | `swconfig dev <switch> get arl_table` | Read (C3p); drivers without it stay Best guess |
| LLDP | `lldpcli show neighbors` (needs `lldpd`) | Parser in `lldp.go`, not wired |
| A switch's own table | Web page or SNMP | Not possible |

What the user supplies: that an unmanaged switch exists, its name and port count; which port each device or switch is on; what a switch is plugged into; a device behind something invisible (hub, powerline); corrections; port notes.

LLDP later: opt-in `lldpd`. Match peers by any known MAC for the device, never by chassis ID alone.

## 8 Active port probe (C3p)

`POST /api/network/probe` (5-minute rate limit; busy check; one audit line per run).

Why not broadcast: a broadcast floods every port, so "who received it" says nothing. Instead:

1. For each enrolled device, one at a time, about 1 s apart: send one unsolicited ARP or broadcast ping from its own bridge MAC. If no tool can send, mark "not probed", fall back to passive reads, and say "Install arping to use this check". Nothing is installed.
2. Wait about 2 s so bridges learn the sender.
3. Read every other enrolled device's forwarding table for that MAC. The port it appears on means the sender is behind that port.
4. Combine pairs: seen on a parent's uplink port means above or beside; on a non-uplink port means below; Wi-Fi port means wireless backhaul; two or more devices on one port means a shared segment.
5. Confidence: both ends agree is Seen; one side is Best guess. A probe never writes confirmed and never overwrites one.

Compatibility: `ping` is BusyBox on 23.05, 24.10, and 25.12. `arping` is not stock; detect with `command -v`. BusyBox ping sends broadcast without `-b`; iputils needs `-b`. Probe uses the sender's own bridge MAC, not a WAN ARP address (lab-found).

Limits: switches the router cannot query have no FDB, so the switch port still comes from the user. Only the main LAN bridge (the one with the default route) is probed. Evidence is kept 7 days.

## Open work

| id | Item | Needs |
| --- | --- | --- |
| C7a-d | Move the five private uplink rules to the module, one PR each | Build |
| C3p | Lab proof: swconfig ARL read; `bridge fdb` shapes on a real switch | Lab switch |
| C4 | Compare `/api/network/links` with real wiring before calling topology done | Owner's network |
| LLDP | Wire `lldp.go`; opt-in `lldpd`; match by known MACs | Switch that sends LLDP |
| Data | AP wireless uplink BSSID read | Build |

## Decisions

- Confirmed links are never overwritten by discovery.
- Words, not numbers, on the graph and in cards.
- Switches are picked from the inventory, never typed. Switch names are unique case-insensitively.
- The probe never writes confirmed rows.

## 9 Infrastructure view

- Two drawings of the same store data, switched by **Board | Tree** (phones always get the Board). Reference image was inspiration only; the look is OpenManage's own.
  - **Board**: Internet pills (second WAN dashed), the router as a card with a strip of plugs (icon, speed LED, device count), one lane under each port, radio and tunnel with nested devices.
  - **Tree**: the router is a faceplate on the left with one plug and socket per port, radio and tunnel. Lines run from each socket to what is behind it, left to right. Shrunk to fit (not below 70%), then scrolls.
- Code: `web/src/infraModel.ts` (pure `buildInfra`), `web/src/infraFace.ts` (pure faceplate layout), `web/src/components/infra/` (`InfraBoard` toolbar and filters, `BoardView`, `TreeView`, `board.css`). Tab on the Topology card in `NetworkTopology.tsx`. Mockups: designs/ui-v3/topology-infra/mockup/.
- Overflow counts always open what they count, in place. The Topology graph draws 4 clients under a device (6 beside the router) and a **+N more** button for the rest.
- Tree rows fit the drawn card height (`TreeView` measures, `layoutFace` takes `heights`), so a wrapped card cannot cover the link under it.
- Reads only the store feeds the Topology graph already uses. No SSH. Root is the router, or the unmanaged router in AP-only mode. WANs come from interfaces named wan* or with a WAN protocol; the IPv6 twin is dropped. A WAN is "not connected" when its port is down. A device or switch hangs under the port its saved link names; a link with no known port goes under "Other connections". Port colour: orange under 1 GbE, blue 1 GbE, green above, grey down. "device can do X": the managed device behind a port has a faster port than the cable negotiated.
- Filters: Internet, VPN tunnels, Wi-Fi names, Channels, find, collapse or expand all, clear filters. Export saves a plain-text outline. Full screen.
- Backend: topology devices carry `wan_ports` (observed Ethernet ports a network interface uses that are not LAN bridge members; read-only, the VLAN plan ignores them) and `vpn_ifaces` (observed `tailscale*`, `wg*`, `tun*/tap*`, `zt*`).
- Link-change log: table `port_link_events` (migration 117). `ingestPortObservation` diffs the new read against the stored one and writes one row per wired port that went up, down or changed speed; the first read is a baseline. Kept 30 days, 200 per device. `GET /api/network/link-events` returns the newest 50. Changes are only seen when a read happens.
- Channel label: stored settings of each device (`/api/devices/{id}/settings`, no SSH, at most 12 devices, only while the tab is open), mapped with `deviceRadios` to the radio of the same band.
- Port icons: one `PortIcon` (`components/ui/PortIcon.tsx`) for every port display: Ethernet jack, Internet port, radio, tunnel, switch, USB, internal. Same job, same icon.
- Drag to correct (admins): `infraMove.ts` (pure rules: only devices and switches move; no drop on self or a card behind it; targets are router cabled ports, switches and access points) and `infra/dnd.tsx` (HTML5 drag, plus a **Move** button and dialog for phones and keyboards). A drop calls `saveConnectionLink` (PUT `/api/network/links`, medium cable, parent port = the plug, or empty for a switch or AP target so the port can be set later in the fix form). The toast's Undo re-saves the previous "You set this" row, or clears the row if the old one was not user-set. Then links reload, so Topology, Wi-Fi roaming and the rest read the new parent. Writes only the connections store, never a device.
- Add switch (admins): toolbar button, dialog asks name, optional port count and where it plugs in (router port, switch or AP). POSTs `/api/network/switches` (unmanaged, no address), then saves its uplink link; removes the switch again if the link fails. A switch with no link is not drawn, so the place is required.
- Radios: from usage tiles or connected clients, plus any band in the device's stored settings (so a radio with no client still shows). A drop on the card's current parent saves nothing. Refresh reads the saved links again after the live read (the resolver writes them during it), and opening the tab re-reads them.
- Known gaps: containers and provider name (no stored source). Pick the parent port on a switch target in the same dialog.

### Device page port cards

The Ports card on the device page reads the same store as the Infrastructure view, with no device contact: link state and speed from `/api/network/topology`, and saved switches or devices behind a port from `/api/network/links` and `/api/network/switches` (`ports/portLinks.ts`). A port with link is "Connected" even with no traffic in the last hour; a port with no link is "No link" whatever old counters say. A saved switch or device on the port names the card ("Switch · Hall"). A port with link and nothing known behind it reads "Link up" with "device not identified". An Ethernet port with no usage row (idle ports store no traffic) is added from the stored link read, so an unplugged port shows "No link" instead of vanishing. Without a stored read the card falls back to counters and clients.
