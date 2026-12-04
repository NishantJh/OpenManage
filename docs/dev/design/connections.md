# Connections: one source of truth for what is plugged into what

Design review, 2026-11-15. Status: C0-C6, C8 and C9 built; C7 proposed. Build slices in [section 5](#5-slices).

Contents: [1. Why topology is wrong](#1-why-topology-is-wrong) · [2. Connections module](#2-connections-module) · [3. Confidence and ask cards](#3-confidence-and-ask-cards) · [4. Other scattered data](#4-other-scattered-data) · [5. Slices](#5-slices) · [6. Discover first, then ask](#6-discover-first-then-ask) · [7. Data sources](#7-data-sources-and-who-adds-what) · [8. Port probe](#8-active-port-probe)

## 1. Why topology is wrong

Line numbers are for main at b7196c9.

| # | Cause | Evidence |
|---|---|---|
| R1 | **AP shown behind another AP.** The FDB lookup takes the first non-router device whose bridge knows the MAC. Every AP learns every LAN MAC on its own uplink port, so any AP "knows" every other AP. The first AP by name wins. | `vlan_discovery.go:518-541` (non-routers first, no uplink-port filter) |
| R2 | **"Uplink goes to: Router" is ignored.** Only a switch name is checked, and only against enrolled device names. An unmanaged or web-only switch is never enrolled, so every wiring entry falls through to the broken FDB rule. | `vlan_discovery.go:486-507` (`other.Name == d.UplinkName`) |
| R3 | **UI prefers the guess over the user.** The graph uses the FDB `behind_device_id` first and the user's switch wiring second. | `NetworkTopologyGraph.tsx:129-135` |
| R4 | **Switches have no uplink.** `network_switches` has no parent or port, so "switch B is on switch A port 4" cannot be stored. Every switch is drawn straight under the router, edge labelled "LAN". | `network_switches.go:20-28`, graph `parentOf` `:129-135` |
| R5 | **Switch picked by free text.** The wiring card has a text box; the graph matches it by lower-cased name and makes a phantom switch on any typo. | `DeviceWiringCard.tsx:55`, graph `:72-87` |
| R6 | **Wired clients behind a switch land on the router.** The router learns a PC behind a switch on its LAN port, so it is drawn as a router client. Nothing says "behind that switch". | `usage_ports.go:174-216`, graph `:49-65` |
| R7 | **Six private uplink rules.** Each feature infers "which port faces the router" its own way; only Usage reads the user's `local_port`. Fixing one leaves five. | topology `vlan_discovery.go:518`, VLAN plan `vlan_plan.go:431-440`, path test `vlan_path.go:241-242`, AP apply `vlan_ap_apply.go:102`, Usage `usage_ports.go:174`, mesh check `best_practice_mesh.go:60-106` |
| R8 | **Nothing is stored.** Topology is read live over SSH on every page load; wired-port clients live in memory only. No history, no "it moved", no confidence. | `vlan_discovery.go:762-763`, `main.go:52` (`portClients`) |

Net effect on any network with 2+ APs: every AP has the others' MACs on its uplink port, so each AP is shown behind whichever AP sorts first (R1), whatever the wiring card says (R2, R3). Chained switches all hang off the router (R4), and wired clients behind a switch show as router clients (R6).

What OpenManage **can** learn on its own: which device port each enrolled device and client sits behind, cable vs Wi-Fi backhaul, and that several devices share one port (so a switch is there). What it **cannot** learn from OpenWrt alone: which unmanaged switch, which switch port, or how switches chain. That part comes from the user (or LLDP, if the switch sends it).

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
- `connections_resolver.go` (C3): builds the resolver input, writes inferred/unknown/conflict rows, and serves `GET /api/network/links`; the same list is in `/api/network-state` as `links`.
- `connections_api.go` (C4): `PUT /api/network/links` (one user answer through `setLink`) and `DELETE /api/network/links/{kind}/{id}` (clear a user answer through `clearLink`). C5's answers use the same writer. No browser call sets state or confidence, and there is one read endpoint only.

### Resolver rules

1. Device MAC from neighbour tables, router first (today's rule, moved here).
2. Each device's uplink port: confirmed `child_port`, else the port where it learned the router's MAC.
3. Device X is below device D when D learned X's MAC on a port that is **not** D's uplink port. Several such D's = a chain; the parent is the lowest one. (Fixes R1.)
4. Port kind `wifi` → `wifi_backhaul`.
5. Two or more enrolled devices on the same parent port, or a confirmed switch there → a switch segment. One declared switch on that port → use it. Otherwise: unknown switch, ask.
5b. No enrolled device has the router role (the user never set it, or the lab enrolled both as access points): the device with the largest forwarding table (ties: first by name, id) is the implied top, treated like the router, with confidence capped at one-sided (50) so an ask card can still fire. A device the user confirmed as a child is never the top. Found in the lab 2026-12-03: without this no uplink was known and the probe wrote no link.
6. Confirmed always wins. Evidence that contradicts a confirmed link (path no longer passes that router port) → `conflict` → ask "did it move?". Never overwrite silently.
7. Wired clients: a client MAC learned on a non-uplink port of the lowest device → plugged in there. Learned only on a port that leads to a switch → "behind Hall switch, port unknown". (Fixes R6.)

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

### C1, C5 and C6 as built

- Migration `098_network_links.sql` (number may move at merge): `network_links` (primary key `child_kind`, `child_id`; `child_id` and `parent_id` are TEXT because clients are keyed by hash) and `network_link_evidence`. Delete triggers on `devices` and `network_switches` remove links and evidence that name the deleted node. A switch row can be a child, so a switch can have an uplink.
- Backfill from `device_uplinks`, in the migration: kind `router` links to the oldest router device (the router itself gets none); kind `switch` links to the switch of that name (case-insensitive). A name with no inventory row gets a switch row, so the link has a real parent. Kind `auto` gets no link. All rows are `confirmed`, confidence 100, source `wiring`. Safe to run twice.
- `connections_store.go`: `setLink` (the only writer of a user-set link; validates, refuses a cycle, writes the `wiring` user fact, bumps `state_version`), `clearLink`, `loadLinks`, `addLinkEvidence`, `pruneLinkEvidence` (7 days, with the other history prune), `syncWiringLink`.
- Wiring PUT still writes `device_uplinks` (GET unchanged, same values) and now mirrors the link in the same transaction. A switch name that is not in the inventory saves no link and creates no switch (no more phantom switch from a typo; C6 replaces the free text with a picker).
### C2 as built

- `cmd/openmanage/connections/` is the pure resolver: `Resolve(Input) []Link`, no DB, no SSH, no hidden clock. Input is one observation per device (port kinds, forwarding table, management MAC, read time) and the user-set confirmed links (a declared switch arrives as a confirmed switch row); `Now` and `StaleAfter` exist for the stale-evidence test.
- Rules 1-7 are implemented as written in section 2. A device's MAC comes from the caller (router-first neighbour tables). Uplink port: confirmed `child_port`, else the port where the device learned the router's MAC, else a lone cable. Freshness is required on the observer, not the child, so a stale/offline child seen by a fresh router gets a one-sided link without raising a `ChildPort` conflict. `lowest()` scores each candidate by how many other candidates it sees on a non-uplink port (order-independent; ties break by non-router, smaller table, then ID), and `clientPorts` counts only the winning parent. A Wi-Fi port makes a `wifi_backhaul`; two mesh nodes that see each other on their wireless uplinks are not put behind each other (no cycle, both stay a router best guess until the BSSID read exists). Two or more devices on one parent port, or a confirmed switch there, make a switch segment: the named switch when confirmed, otherwise an `unknown` row on the observed port so C5 can ask. Confirmed rows are copied through; contradicting evidence sets `conflict` on the user's row (including a fresh child whose observed uplink disagrees with a confirmed `ChildPort`, or a confirmed switch whose known device parent/port disagrees with the observed port) and never rewrites the parent or ports. A confirmed switch parent stays clean when the user's switch sits below the observed switch in a chain. Evidence older than 7 days is ignored (confirmed rows stay). High confidence (85) needs both ends: the parent saw the child and the child saw the router on the same uplink. Wired clients follow rule 7 and are ready for C8.
- Table tests rebuild the C0 fixtures (router -> switch -> three APs, switch chain, direct and daisy-chained APs), plus Wi-Fi backhaul, a shared segment with and without a named switch, conflict vs confirmed, stale evidence and a wired client. They run with `go test ./cmd/openmanage/connections` and need no database.

### C3 as built

- The topology poll (`POST /api/network/topology/refresh`) already reads each device's ports, forwarding table, neighbour table and routes. After the read it records `network_link_evidence` for every enrolled device pair it saw (one row per child/parent/port/source within the same hour of the observation, using the observation's read time; kept 7 days with the other history) and then runs the C2 resolver on the stored observations. Evidence has no medium column: medium is derived from the parent port kind by the resolver. A transaction-scoped advisory lock serialises concurrent polls for the same evidence key. An observation older than the resolver's 7-day window writes no evidence. No SSH read was added: the missing own-bridge-MAC, default-route-port and wireless-BSSID reads from section 7 stay for a later slice.
- `connections_resolver.go` builds the resolver input (devices with their stored observations and router-first MACs, and every user-set link) and writes the answer. A resolver-owned row (`inferred`/`unknown`) may be inserted or replaced by newer evidence. A `confirmed` row is only updated in state and confidence, under the same transaction that re-reads its current state, so the user's parent, ports, medium, source and `updated_by` are never overwritten and a cleared/saved row cannot be resurrected by a stale resolver pass. Deletes are limited to `child_kind='device'` resolver-owned rows and are skipped when no observation is fresh, so the last known place of an offline network survives. Client rows and client evidence belong to C8 and are never touched here; C8 must reuse the one `linkSourceFDB` constant. A change bumps `state_version` and drops the network-state cache. The resolver runs after the topology response, with a detached context, so it never delays the page.
- Device MACs still come from router-first stored ARP. C9 (`device_facts`) will own the MAC; when that table exists this reader should prefer `device_facts.mac` and keep the ARP walk as the fallback until every device has facts. Until then removing the ARP walk would break this slice.
- `GET /api/network/links` returns the store as a bare JSON array (any signed-in role; also allowed for read-only API tokens, the same visibility model as devices and clients in `/api/network-state`, and no secrets) and `/api/network-state` now carries the same list as `links`. Links survive a restart because they are rows, not memory.
- Database test `connections_feed_db_test.go` needs `OPENMANAGE_TEST_DATABASE_URL`: it stores two observations, checks the inferred row and its evidence, the API and snapshot shape, the evidence repeat window and read time, stale-observation retention, a client row surviving a resolver pass, a cleared/ghost confirmed row not being re-inserted, a conflict row cleared by `clearLink`, a simulated restart, and a confirmed link turning into `conflict` without losing the user's port.

- C5 (`connections_asks.go`): `loadConnectionAsks` derives one question list from `network_links` and the newest evidence: `device_where`, `switch_where`, `shared_switch`, `switch_port` and `moved` (confirmed link contradicted by newer evidence, or a `conflict` row). `GET /api/connections/asks` returns the first question not snoozed for the caller and the total. `POST /api/connections/asks/{key}/answer` writes one answer through `setLink` and audits `connections.ask.answer` with the kind, subject and option; `dont_know` (and "keep mine") writes a seven-day per-user row in `attention_dismissals` and audits `connections.ask.snooze`. The Attention feed adds only the first question as a note (source `connections`, with its answers inline); snoozed questions appear under Hidden with Restore. No migration: the dismissal table already exists.
- C6: the wiring card picks a switch from `/api/network/switches` (no free text; a legacy name is shown but not typed). The switch form has "Plugged into" (router or another listed switch) and writes the switch's own link through `setLink`; an unknown or self name is refused. Switch names are unique case-insensitively (migration `099_network_switch_names_unique.sql` renames old duplicates with an id suffix), so one name always names one switch. The Add-AP wizard has an optional "Where is it plugged in?" step that saves through the existing wiring PUT. `GET /api/network/switches` gains `uplink_kind`, `uplink_name`, `uplink_port` and `uplink_local_port` (additive, confirmed links only). Create/update audits record the uplink fields; a notes-only edit never touches the link.

### C8 as built

- The usage poll already reads each bridge's forwarding table; it now stores each client's place as an inferred `network_links` row (`child_kind` `client`, `child_id` the keyed client hash, `parent_kind` `device`, `parent_port` the port, source `fdb`) in the same transaction as its counters (`connections_wired.go`). Every observation also writes `network_link_evidence`. C3's resolver writes device rows and its delete pass is scoped to `child_kind='device'`, so client rows stay with C8; it reuses the same `linkSourceFDB` source and never writes a confirmed row. The in-memory `portClients` cache and its owner map are gone; a restart keeps every row.
- Owner rules live in the store and run under a per-client advisory lock, so two polls cannot flip the owner: an AP's uplink port (from `device_uplinks.local_port`, falling back to `network_links.child_port`) still claims nothing, a confirmed or conflict row always wins and is never overwritten (its `last_seen` is refreshed), and a deeper device (`linkIsBelow`) or AP's own local port keeps a client while it is fresh (15 minutes) instead of an upstream device's claim. A client whose record shows a switch on the same device port reads "Behind <switch>, port unknown" (chained switches walk upward up to 8 hops to the root device port); anything else reads "Plugged into <device>, port <port>". A client connected over Wi-Fi is left out. Inferred rows older than 30 minutes are not shown, and the daily prune removes inferred client rows unseen for 30 days; confirmed rows never expire.
- A wired-only client has no `wifi_clients` row, so its name comes from the latest stored lease and its masked MAC from the stored address rows (lease or ARP), keeping Usage and the Map useful after a restart.
- Usage shows "Behind <switch>, port unknown" next to the client and the full place as the client's hover text; IPAM shows the phrase on the Addresses row; the Map focus line uses it. Nothing is sent to a device, so no client is disconnected.

### C9 as built

- Migration `100_device_facts.sql` adds `device_facts` (one row per device, deleted with the device) with only `mac`, `source`, `read_at` and `updated_at`. Model, release, radios and port counts stay in `device_records` and `device_port_counts`, their existing owners; this table does not copy them. It backfills a MAC from the ARP rows the topology read already saved; running it twice is safe.
- One writer, `storeDeviceFacts` (`device_facts.go`), called by the status poll and Refresh. Both read `/sys/class/net/br-lan/address` in the SSH session they already hold (`bridge_mac`, one line). That read is best effort and not a health operation: a device without `br-lan` keeps its health and stores no MAC. The raw answer is not added to the health response.
- Readers use the stored MAC: the topology page (`loadVLANTopologyDevices` joins `device_facts`), the VLAN plan (`loadVLANPlanInputs`) and the path test and AP apply (`vlanAddressMACs`). The topology page no longer infers parents itself (the old `fdbParent` rule is retired, T5): `GET` and refresh `/api/network/topology` fill `links` from the stored `network_links` rows (`topologyLinks`), the same rows `/api/network/links`, network state, Map, Usage and IPAM read. Refresh runs the resolver first, so the answer is not one poll behind. A device with no stored row shows "not placed yet"; `buildVLANTopology` keeps only per-device port and VLAN data.

### C4 as built

- The topology graph reads C3's `GET /api/network/links` or the same `links` list in the shared snapshot, and falls back to today's wiring/FDB drawing when neither answers. Each row is one hop, so a switch chain draws one row per hop instead of every switch under the router. There is no second read endpoint: this slice adds only the two writers below.
- Line labels name the port at both ends (`lan1 → port 4`, `?` when unknown). The four words map to line styles: You set this and Seen solid, Best guess dashed, Not sure dashed grey with a `?` badge. Wi-Fi backhaul is violet; the label says so when no port is known.
- Click a device, switch or line to open "Change where this is plugged in": parent, both ports, cable/Wi-Fi, pre-filled with the current row. "Add a switch here" creates an unmanaged switch (inventory only) and moves the child under it; "Not plugged in like this" clears the user link. Every save goes through `setLink` as confirmed and is audited; the toast offers Undo. Undo restores a previous user-set row; a guess it replaced comes back from the resolver on the next poll, not from the browser.
- `PUT /api/network/links` and `DELETE /api/network/links/{kind}/{id}` are the HTTP forms of `setLink`/`clearLink`; C5's ask-card answers use the same writer. No device is contacted and no switch is configured.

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
- "**Hall AP** and **Office AP** share router port eth1, so a switch is there. Is it **Hall switch**?" → [Yes] [Another switch ▾] [I don't know]
- "Which port of **Hall switch** goes to **Office AP**?" → [port number ▾] [Skip]
- "**Garage switch** — what is it plugged into?" → [Hall switch, port ▾] [The router, port ▾] [I don't know]
- "**Office AP** looks moved: it was on Hall switch, now we see it on router port eth2. Did you move it?" → [Yes, update] [No, keep mine]

VLAN apply only trusts links that are "You set this" or "Seen"; a "Not sure" hop blocks with the matching card.

C5 as built: the five card kinds are derived from stored links only (`connections_asks.go`). One card at a time, the recommended option is the primary button (or the prefilled port), "I don't know" snoozes seven days per user, every other answer writes one confirmed link through `setLink` and is audited. The Attention feed shows the first question with its answers; the Connections page shows the same card at the top. A wrong or loop-making answer is refused; it never writes a partial change.

## 4. Other scattered data

| Data | Today (all places) | Proposal |
|---|---|---|
| Device MAC | used to be recomputed per request from ARP: `vlan_discovery.go`, `vlan_path.go`, `vlan_ap_apply.go` | stored in `device_facts.mac` (C9, built), written by the status poll and Refresh from the bridge's own address; readers use it |
| Device facts (model, release, radios, port count) | `inventory.go:19-44`, `firmware_inventory.go:130-218`, VLAN observation release `vlan_discovery.go:111-112`, `device_port_counts` | stay in `device_records` and `device_port_counts`, their existing owners; `device_facts` holds only the MAC (C9) |
| Client name | `wifi_clients.label` (user), static DHCP host + lease name `wifi_clients.go:616`, rDNS `:582`, reservation name `dhcp_reservations.go:397`, vendor guess `ipam_device_guess.go`, People owner `network_users.go`; Usage re-resolves in `usage_ports.go:183+` | one `clientName(key)` resolver with source; same item as "one name everywhere" in [addresses](addresses.md). Build it once there, not twice |
| Client key | `wifi_clients.client_key` (BYTEA), `ipam_mac_seen.mac_key` (TEXT) | one keyed-hash format; `ipam_mac_seen` moves to `client_key` |
| Client presence | `wifi_client_state`, `ipam_mac_seen`, `usage_client_*`, in-memory `portClients` | one `last_seen` per client key; wired attachment via connections |
| Snapshot | `/api/network-state` has devices + clients only | add `links`; pages move over as they are touched |

Rule for every row: one table owns the fact, one poll writes it, everything else reads. No page re-derives a fact.

## 5. Slices

Small, one PR each, Sonnet. C0 can ship alone now. No overlap with W1-W9 (web cleanup) or the DeepSeek `ext/` tasks; C4 waits for W1 (Prettier) to merge to avoid format conflicts.

| Slice | What | Done when |
|---|---|---|
| C0 quick fix | FDB rule ignores MACs on the observer's own uplink port; honour `uplink_kind=router`; graph prefers wiring over FDB. | Fixture tests (router → switch → 3 APs; switch chained behind switch; one AP cabled straight to a router port; daisy-chained AP): no AP behind a sibling AP; direct AP under its router port; user wiring wins. Existing topology tests pass. |
| C1 store (**built**, see below) | Migration `network_links` + `network_link_evidence`; backfill from `device_uplinks`; switch rows can have an uplink. | Migration + backfill DB tests; old wiring GET returns the same values. |
| C2 resolver (**built**, see below) | Pure `connections` package, rules 1-7. | Table tests: the C0 fixtures, daisy chain, wifi backhaul, shared segment without switch, conflict vs confirmed, stale evidence. |
| C3 feed + API (**built**, see below; section 7 new reads deferred) | Polls write evidence; resolver runs after polls; `/api/network/links`; `links` in network-state. The own-bridge-MAC, default-route-port and wireless-BSSID reads stay for a later slice so this one adds no SSH read. | Restart keeps links; API test; no extra SSH reads (reuse existing polls). |
| C3p port probe | Active probe, section 8: each enrolled device sends one frame from its own bridge MAC, then every other enrolled device's FDB is read for that MAC. Writes `probe` evidence. User-triggered or on topology refresh. **Backend built 2026-11-25** (`POST /api/network/probe`: `bridge fdb` / `brctl showmacs` / swconfig ARL, `source=probe` evidence, one audit line, 5 min rate limit, busy check); **Probe uses each sender's own bridge MAC as the device MAC while resolving (lab 2026-12-03: an ARP MAC from a WAN address matched nothing, so no link was written; a two-node mesh pair now gets a Wi-Fi best-guess link under the router)**; **Expert UI built (N3)** (`Check connections` button, per-device probed/not-probed lines, conflict table). | Fixture tests per FDB output shape (`bridge fdb`, `brctl showmacs`, swconfig ARL); probe skipped cleanly when no sender tool; no client disconnected; audit line per run; Vitest + layout guard green. |
| C4 topology UI (**built**, see section 2) | Graph reads links: switch chains, ports at both ends, four confidence styles; fix in place (section 6). | Screenshots 1440 + 390, light + dark; fixtures draw as wired; real-network check on a test network. |
| C5 ask cards (**built**, see section 2) | Attention source + Network page card, texts from section 3, answers call `setLink`. | One card at a time; "I don't know" snoozes; answer audited; e2e test per card type. |
| C6 writers (**built**, see section 2) | Wiring card picks a switch from a list (no free text); switch form gets "plugged into"; Add-AP wizard optional plug-in step. | Typo phantom switch impossible; all three write through `setLink`. |
| C7a-d readers | Usage, VLAN plan/path/AP apply, mesh check, roaming read the module; delete their private rules. One PR each. | `grep` finds no FDB uplink inference outside `connections/`; feature tests unchanged. |
| C8 wired clients (**built**, see below) | Persist wired attachment; Map, IPAM, Usage show "plugged into" / "behind switch, port unknown". | `portClients` owner logic gone; survives restart. |
| C9 device facts (**built**, see below) | `device_facts` table + MAC; readers move over. | No per-request ARP MAC lookups left. |
| Later | LLDP evidence (opt-in `lldpd`), if the switches send LLDP; peers matched by known MACs, not chassis ID (section 7). | – |

Test on device: after C3 and C3p, compare `/api/network/links` with the real wiring before C4 ships.

## 6. Discover first, then ask

Works the same on any network; nothing is tuned to one home.

1. **Discover.** Polls read what OpenWrt devices know: bridge forwarding tables, neighbour tables, port kinds, Wi-Fi associations, DHCP leases, later LLDP. The resolver builds every link it can and marks it Seen or Best guess.
2. **Ask only the gaps.** Only what discovery cannot know becomes a card: a shared port with no switch named, a switch with no uplink, a switch port number, a conflict. Most networks with only OpenWrt devices get zero cards.
3. **Fix in place.** On the topology page, click any device, switch or line → "Change where this is plugged in". The same small form as the ask card (parent ▾, port ▾, cable/Wi-Fi), pre-filled with the current guess. Also "Add a switch here" on a line, and "Not plugged in like this" to clear a wrong guess. Saves through `setLink` as You set this, audited, undo from the toast.
4. **Keep checking.** A user-set link that discovery later contradicts raises one "did it move?" card; never silently changed.

Slice C5 builds the cards, C6 the writers (wiring picker, switch "plugged into", Add-AP step). C4 adds fix-in-place (form shared with C5). Built: `components/ConnectionFix.tsx` holds the form, `connectionsApi.ts` the request shapes, and the toast's Undo is the only extra UI state.

## 7. Data sources and who adds what

Checked against the device operations in code (2026-11-15). "Read today" = already collected by a poll; "New read" = fixed read-only command still to add, no package needed unless noted.

### Learned from the devices

| Fact | Command / source | State | Gives |
|---|---|---|---|
| Ports, kind (cable, Wi-Fi, bridge, CPU), link up, speed | `/sys/class/net/*` | Read today (`vlan_discovery.go:48-57`) | port list, cable vs Wi-Fi |
| Who is behind which port | `bridge fdb` / `brctl showmacs` | Read today (`usage_ports.go`, `portClientsScript`: filters local rows before `head -n 512`; `parseVLANObservation` skips `conduit` and prefers `ethernet` over `wifi`) | device or client behind a port, shared segments |
| IP to MAC | `/proc/net/arp`, `ip neigh` | Read today | device MACs |
| Default route and gateway | `ip route` | Read today for routes; gateway port only in the mesh probe (`best_practice_mesh.go:60-100`) | **which port is the uplink** on every device, without asking |
| Own bridge MAC | `/sys/class/net/br-lan/address` | Read today (C9, status poll) | reliable device MAC |
| Wi-Fi clients per AP and radio | `ubus hostapd.* get_clients`, `network.wireless status` | Read today (`wifi_clients.go:60-68`) | client to AP, signal, SSID |
| Roam hints | `ubus usteer get_clients` | Read today if installed | roaming, steering |
| Wireless uplink of an AP (it is a Wi-Fi client of another AP) | `uci export wireless` (mode `sta`/`mesh`), `iw dev <if> link` for the parent BSSID | Config read today (`wifi_consistency.go:344`); **BSSID read is new** | exact wireless backhaul parent |
| Mesh and WDS peers | `iw dev <if> station dump` | Read today in the mesh probe only | mesh topology |
| DHCP leases, static hosts | `/tmp/dhcp.leases`, `uci show dhcp` | Read today | IP, name, which device runs DHCP |
| Bridge and VLAN layout | `uci export network` | Read today | ports in bridge, VLANs |
| Link-layer neighbours (switch name and port) | LLDP, needs `lldpd` on the device (`lldpcli show neighbors`) | **New, optional**; unmanaged switches that send LLDP only show up this way. Parser and matcher built (`lldp.go`), not wired. `lldpd` can take its chassis ID from the wrong interface, so a peer is matched by any MAC we know for that device (bridge, port, radio), never by chassis ID alone | switch to port on both ends |
| Which socket a wired host is on, on swconfig devices | `swconfig dev <switch> get arl_table` where the driver lists it (`swconfig dev <switch> help`); swconfig is stock on those targets | **New read** (C3p); drivers without it stay Best guess | port number where the bridge FDB only sees `eth0.x` |
| Switch's own table | switch web page or SNMP | **Not possible** (web-login switches; read-only rule) | – |

The first six rows let OpenManage place every enrolled device and every client behind the right port with no input. Wireless backhaul and the uplink port are the two reads still missing for full auto discovery.

### What the user supplies

Only what no read can know, each on the page where the question comes up:

| What | Where the user adds it |
|---|---|
| That an unmanaged switch exists, its name, port count | Network page → "Add a switch", or the ask card "Several devices share this port. Is a switch there?" |
| Which port of the switch each device or the next switch is on | Ask card "Which port of <switch>?", or topology: click the line → "Change where this is plugged in" |
| What a switch is plugged into (router, device port, other switch) | Same card; or switch form field "Plugged into" |
| A device behind something OpenManage cannot see (dumb hub, powerline, other router) | Topology: click the device → "Change where this is plugged in" → "Something else (name it)" |
| Corrections of any wrong line | Topology: click the line or device → change, or "Not plugged in like this" |
| Add-AP wizard | Optional last step: "Where is it plugged in?" (cards from section 3, skippable) |
| A client the user knows is wired somewhere unusual | Topology: click the client → move |
| Port notes ("Living room TV") | Existing port note on the device page (display only) |

Rule: everything the user adds is stored once as a "You set this" link (section 2) and read by every page; the old Wiring card becomes a view of that link, not a second copy.

## 8. Active port probe

Slice C3p (backend built 2026-11-25; Expert UI built in N3: `"Check connections"` button, 5-minute rate-limit note, 429/409 callouts, per-device result lines, and `Connection conflicts` table opening `ConnectionFixForm`). Passive FDB reads only show what the network happened to say lately; an entry can be old (aging 300 s) or missing. The probe makes the evidence fresh and direct. Works on any network with 2+ enrolled devices.

**Why not broadcast pings.** A broadcast is flooded out of every port, so "who received it" says nothing. The useful direction is the reverse: one sender, then ask everyone else which port learned the sender.

### Steps (read-only except one frame)

1. **Send.** For each enrolled device A (one at a time, ~1 s apart), send one unsolicited ARP from A's own bridge, e.g. `arping -U -c 1 -I br-lan <A bridge IP>`. Source MAC = A's bridge MAC (read from `/sys/class/net/br-lan/address`, section 7). If `arping` is missing, fall back to `ping -c 1 -W 1 -I br-lan 255.255.255.255` (same source MAC). BusyBox ping sets `SO_BROADCAST` itself, so it needs no `-b`; iputils ping does, and is tried second. If neither tool sends a frame: mark A "not probed", fall back to passive reads, and say "Install arping to use this check". No package is installed, nothing is changed in config.
2. **Wait** ~2 s so every bridge learns A.
3. **Read.** For every other enrolled device B, read its FDB (existing read) and find A's MAC. The port B learned it on is "A is behind B's port P".
4. **Resolve.** Store as evidence, `source = probe`. Combine across all pairs: A seen on B's uplink port = A is above or beside B; on a non-uplink port = A is below B. This is the same rule 3 as section 2, with direct, fresh data. B's port kind `wifi` = wireless backhaul. Two or more devices on one B port = shared segment, switch there (rule 5).
5. **Confidence.** A probe pair where both ends agree is **Seen** after one probe (passive needs 2+ polls). One side only stays Best guess. A probe never writes `confirmed` and never overwrites one; contradiction becomes `conflict` and an ask card.

### What it cannot do

- **Switches OpenManage cannot query** (web-only, unmanaged) have no FDB to read, so which switch port a device is on still comes from the user (section 7). The probe still shows that a switch exists (several devices on one port) and which side of it each device is on.
- A device that cannot send (no `arping`, and a `ping` that cannot broadcast) is still seen by others' FDB, only not freshly. The card says "Install arping to use this check".
- Devices not enrolled are not probed; their MACs are found passively.

### Compatibility (check before build)

- **OpenWrt 23.05, 24.10 and 25.12 (apk).** `ping` is a BusyBox applet in the stock image on all three; `arping` is not (the lab found none on stock 25.12). BusyBox ping sends a broadcast without `-b` because it sets `SO_BROADCAST` itself; iputils ping needs `-b`. Detect with `command -v`, never assume. `ip` and `bridge fdb` are the same on all three; `brctl showmacs` is the fallback (port numbers are mapped to kernel interface names via `brif/*/port_no`, and unmapped numbers are skipped). Probe uses `br-lan` if present, else the first `/sys/class/net/br-*` bridge with `brif`. Verify on one device per release before C3p ships.
- **DSA (bridge ports are real netdevs, e.g. `lan1`).** `bridge fdb show br <bridge>` gives the exact port. Best case.
- **swconfig (older targets).** The software bridge sees one `eth0.x` port for the whole switch chip, so the FDB cannot name a physical port. Where the switch driver offers an ARL table (section 7) and the bridge table shows nothing but CPU/conduit ports, read it after the probe frame and emit `swN:<port>` so it cannot collide with kernel interface names. Otherwise the probe only proves "behind this device's LAN switch": mark Best guess, ask for the port, and skip claiming a port number. Switch kind comes from board facts (device-data S14). Wi-Fi ports (`phy0-ap0` etc.) are separate netdevs and stay exact on both.
- Devices with several bridges or VLANs: probe on the main LAN bridge only (the one holding the default route); other bridges are not probed in this slice.

### Safety

- No client is disconnected; one small frame per device per run, nothing else on the wire.
- Only runs when the user clicks "Check connections" or on a topology refresh, at most once per 5 min, never during a firmware flash, VLAN apply or other busy claim (existing device busy check).
- Needs no new permission beyond the read each poll already has; logged as one audit line per run.
- Probe results are evidence, retained 7 days with the rest.

