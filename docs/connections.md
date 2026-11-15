# Connections: one source of truth for what is plugged into what

Design review, 2026-11-15. Status: proposed, not built. Build slices in [section 5](#5-slices).

Contents: [1. Why topology is wrong](#1-why-topology-is-wrong) · [2. Connections module](#2-connections-module) · [3. Confidence and ask cards](#3-confidence-and-ask-cards) · [4. Other scattered data](#4-other-scattered-data) · [5. Slices](#5-slices) · [6. Open questions](#6-open-questions)

## 1. Why topology is wrong

Line numbers are for main at b7196c9.

| # | Cause | Evidence |
|---|---|---|
| R1 | **AP shown behind another AP.** The FDB lookup takes the first non-router device whose bridge knows the MAC. Every AP learns every LAN MAC on its own uplink port, so any AP "knows" every other AP. The first AP by name wins. | `vlan_discovery.go:518-541` (non-routers first, no uplink-port filter) |
| R2 | **"Uplink goes to: Router" is ignored.** Only a switch name is checked, and only against enrolled device names. A Horaco switch is never enrolled, so every wiring entry falls through to the broken FDB rule. | `vlan_discovery.go:486-507` (`other.Name == d.UplinkName`) |
| R3 | **UI prefers the guess over the user.** The graph uses the FDB `behind_device_id` first and the user's switch wiring second. | `NetworkTopologyGraph.tsx:129-135` |
| R4 | **Switches have no uplink.** `network_switches` has no parent or port, so ".230 is on .2 port 4" cannot be stored. Every switch is drawn straight under the router, edge labelled "LAN". | `network_switches.go:20-28`, graph `parentOf` `:129-135` |
| R5 | **Switch picked by free text.** The wiring card has a text box; the graph matches it by lower-cased name and makes a phantom switch on any typo. | `DeviceWiringCard.tsx:55`, graph `:72-87` |
| R6 | **Wired clients behind a switch land on the router.** The router learns the PC (switch .2 port 3) on its LAN port, so it is drawn as a router client. Nothing says "behind switch .2". | `usage_ports.go:174-216`, graph `:49-65` |
| R7 | **Six private uplink rules.** Each feature infers "which port faces the router" its own way; only Usage reads the user's `local_port`. Fixing one leaves five. | topology `vlan_discovery.go:518`, VLAN plan `vlan_plan.go:431-440`, path test `vlan_path.go:241-242`, AP apply `vlan_ap_apply.go:102`, Usage `usage_ports.go:174`, mesh check `best_practice_mesh.go:60-106` |
| R8 | **Nothing is stored.** Topology is read live over SSH on every page load; wired-port clients live in memory only. No history, no "it moved", no confidence. | `vlan_discovery.go:762-763`, `main.go:52` (`portClients`) |

Net effect for this home: AP1, AP2, AP3 and the AX23 all have each other's MACs on their uplink port, so each AP is shown behind whichever AP sorts first (R1), whatever the wiring card says (R2, R3). Both Horaco switches hang off the router (R4), and the PC shows as a router client (R6).

What FDB **can** tell here: AP1-3 sit on one router port (shared segment), the AX23 on eth2. What it **cannot** tell: which switch, which switch port, or that .230 is behind .2. Only the user knows that (web-login switches).

## 2. Connections module

One module owns "what is plugged into what". Everything else reads it; only listed writers change it.

### Data (one migration, additive)

- `network_links`: one row per node uplink (the network is a tree).
  `child_kind` (device, switch, client), `child_id`, `child_port`, `parent_kind` (device, switch, internet), `parent_id`, `parent_port`, `medium` (cable, wifi_backhaul, wifi), `state` (confirmed, inferred, conflict, unknown), `confidence` 0-100, `source`, `first_seen`, `last_seen`, `updated_by`. Unique on (`child_kind`, `child_id`).
- `network_link_evidence`: what each poll saw (child, parent, ports, source, observed_at). Kept 7 days. Feeds confidence and "it moved".
- Backfill: `device_uplinks` → confirmed rows (`router` → the router device; switch name → `network_switches` by name, created if missing). `device_uplinks` stays readable for one release, then its writer goes.
- Wi-Fi client to AP stays in `wifi_client_state` (high churn, already canonical); the module exposes it, it does not copy it.

### Code shape

- `cmd/openmanage/connections/` (pure sub-package, fits D5): `Resolve(inputs) []Link`. No DB, no SSH, table tests.
- `connections_store.go` (main package): load and save links and evidence, one writer function `setLink(ctx, tx, link, user)` with audit.
- `GET /api/network/links` and a `links` field in `/api/network-state`.

### Resolver rules

1. Device MAC from neighbour tables, router first (today's rule, moved here).
2. Each device's uplink port: confirmed `child_port`, else the port where it learned the router's MAC.
3. Device X is below device D when D learned X's MAC on a port that is **not** D's uplink port. Several such D's = a chain; the parent is the lowest one. (Fixes R1.)
4. Port kind `wifi` → `wifi_backhaul`.
5. Two or more enrolled devices on the same parent port, or a confirmed switch there → a switch segment. One declared switch on that port → use it. Otherwise: unknown switch, ask.
6. Confirmed always wins. Evidence that contradicts a confirmed link (path no longer passes that router port) → `conflict` → ask "did it move?". Never overwrite silently.
7. Wired clients: a client MAC learned on a non-uplink port of the lowest device → plugged in there. Learned only on a port that leads to a switch → "behind switch .2, port unknown". (Fixes R6.)

### Who reads, who writes

| Module | Reads | Writes |
|---|---|---|
| Wiring card, switch inventory | links of that device or switch | confirmed links (only writers of `confirmed`, with the ask cards) |
| Add-AP wizard | switch list | confirmed link ("Where did you plug it in?", optional step) |
| Ask cards (Attention feed + Network page) | unsure and conflict links | confirmed link from the answer |
| Topology poll, client poll, usage poll | – | evidence only |
| Resolver (after each poll) | evidence + confirmed | inferred, conflict, unknown rows |
| Topology page | full graph | – |
| Map | AP for a client, AP uplink | – |
| Usage, port tiles | uplink port per device, wired client per port | – |
| IPAM | "plugged into" for one address | – |
| VLAN plan, path test, AP apply | path router → AP, ports per hop, medium; switch + port for the manual tagging steps | – |
| Wi-Fi best practice (mesh) | AP uplink medium | evidence (its live probe) |
| Roaming | AP uplink medium (backhaul warning) | – |

## 3. Confidence and ask cards

Users see four words, not numbers:

| Word | When | Look on the graph |
|---|---|---|
| You set this | confirmed | solid line |
| Seen | inferred, both ends agree (parent sees child off-uplink, child sees router on uplink), 2+ polls | solid line |
| Best guess | inferred, one side or one poll only | dashed line |
| Not sure | unknown or conflict | dashed grey, "?" badge, ask card |

Ask cards: one at a time, recommended answer pre-filled, "I don't know" always offered (snoozes 7 days), no bulk apply. Shown in the Attention feed and on top of the Network page. Examples:

- "Where is **Hall AP** plugged in?" → [Into the router: port eth1 (recommended)] [Into a switch: pick ▾ / add a switch] [I don't know]
- "**Hall AP** and **Office AP** share router port eth1, so a switch is there. Is it **Switch .2**?" → [Yes] [Another switch ▾] [I don't know]
- "Which port of **Switch .2** goes to **Office AP**?" → [port number ▾] [Skip]
- "**Switch .230** — what is it plugged into?" → [Switch .2, port ▾] [The router, port ▾] [I don't know]
- "**Office AP** looks moved: it was on Switch .2, now we see it on router port eth2. Did you move it?" → [Yes, update] [No, keep mine]

VLAN apply only trusts links that are "You set this" or "Seen"; a "Not sure" hop blocks with the matching card.

## 4. Other scattered data

| Data | Today (all places) | Proposal |
|---|---|---|
| Device MAC | recomputed per request from ARP: `vlan_discovery.go:462-480`, `vlan_path.go:451`, `vlan_ap_apply.go:92-102` | store in `device_facts`, written by the inventory poll |
| Device facts (model, release, radios, port count) | `inventory.go:19-44`, `firmware_inventory.go:130-218`, VLAN observation release `vlan_discovery.go:111-112`, `device_port_counts` | one `device_facts` row per device, one writer (inventory poll), `read_at`; others read |
| Client name | `wifi_clients.label` (user), static DHCP host + lease name `wifi_clients.go:616`, rDNS `:582`, reservation name `dhcp_reservations.go:397`, vendor guess `ipam_device_guess.go`, People owner `network_users.go`; Usage re-resolves in `usage_ports.go:183+` | one `clientName(key)` resolver with source; same item as "one name everywhere" in [addresses](addresses.md). Build it once there, not twice |
| Client key | `wifi_clients.client_key` (BYTEA), `ipam_mac_seen.mac_key` (TEXT) | one keyed-hash format; `ipam_mac_seen` moves to `client_key` |
| Client presence | `wifi_client_state`, `ipam_mac_seen`, `usage_client_*`, in-memory `portClients` | one `last_seen` per client key; wired attachment via connections |
| Snapshot | `/api/network-state` has devices + clients only | add `links`; pages move over as they are touched |

Rule for every row: one table owns the fact, one poll writes it, everything else reads. No page re-derives a fact.

## 5. Slices

Small, one PR each, Sonnet. C0 can ship alone now. No overlap with W1-W9 (web cleanup) or the DeepSeek `ext/` tasks; C4 waits for W1 (Prettier) to merge to avoid format conflicts.

| Slice | What | Done when |
|---|---|---|
| C0 quick fix | FDB rule ignores MACs on the observer's own uplink port; honour `uplink_kind=router`; graph prefers wiring over FDB. | Home fixture test (router eth1 → .2 → APs, .230 under .2, AX23 on eth2): no AP behind another AP; AX23 under router eth2; switch wiring wins. Existing topology tests pass. |
| C1 store | Migration `network_links` + `network_link_evidence`; backfill from `device_uplinks`; switch rows can have an uplink. | Migration + backfill DB tests; old wiring GET returns the same values. |
| C2 resolver | Pure `connections` package, rules 1-7. | Table tests: home fixture, daisy chain, wifi backhaul, shared segment without switch, conflict vs confirmed, stale evidence. |
| C3 feed + API | Polls write evidence; resolver runs after polls; `/api/network/links`; `links` in network-state. | Restart keeps links; API test; no extra SSH reads (reuse existing polls). |
| C4 topology UI | Graph reads links: switch chains, ports at both ends, four confidence styles. | Screenshots 1440 + 390, light + dark; home fixture draws as the real home. |
| C5 ask cards | Attention source + Network page card, texts from section 3, answers call `setLink`. | One card at a time; "I don't know" snoozes; answer audited; e2e test per card type. |
| C6 writers | Wiring card picks a switch from a list (no free text); switch form gets "plugged into"; Add-AP wizard optional plug-in step. | Typo phantom switch impossible; all three write through `setLink`. |
| C7a-d readers | Usage, VLAN plan/path/AP apply, mesh check, roaming read the module; delete their private rules. One PR each. | `grep` finds no FDB uplink inference outside `connections/`; feature tests unchanged. |
| C8 wired clients | Persist wired attachment; Map, IPAM, Usage show "plugged into" / "behind switch, port unknown". | `portClients` owner logic gone; survives restart. |
| C9 device facts | `device_facts` table + MAC; readers move over. | No per-request ARP MAC lookups left. |
| Later | LLDP evidence (opt-in `lldpd`), if the switches send LLDP. | – |

Test on device: after C3, compare `/api/network/links` with the real wiring before C4 ships.

## 6. Open questions

Asked 2026-11-15; answers go into the home fixture:

1. Which router port goes to switch .2 port 1: eth1? (eth0 = PPPoE WAN, eth2 = AX23?)
2. Which OpenManage device names are AP1, AP2, AP3?
3. Switch .2 port 3 has AP3 **and** the PC: is the PC plugged into AP3's LAN port, or is there a small unmanaged switch?
4. Are both Horaco switches in the switch list, and under what names?
5. Do the Horaco switches have LLDP on? (Decides whether the "Later" slice is worth it.)
