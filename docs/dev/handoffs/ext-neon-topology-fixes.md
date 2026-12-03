# Tasks for Neon: topology fixes (2026-12-03)

Source: Neon's read-only review, re-checked against `main` (e7ef8b52, after #932 #934 #946). Only verified items are here. Re-check each before you start; drop any that is gone.

## Rules
- One PR per slice (T1-T5). Branch `ext/topology-<slice>`, draft PR, title `[ext] ...`. Never self-merge. One commit per task.
- Docs in place: `docs/dev/design/connections.md` and `docs/features/` (if user-visible); `plan.md` one line.
- DEVICE-DATA: facts go into typed store buckets; consumers read the store only.
- Generic for any network: no home-specific names, ports or addresses in code or tests.
- No schema migration. Read-only device commands only. No UI change in T1-T3; T4 has none either.
- Tests: Go only for touched packages (`go test ./cmd/openmanage/...`); CI queue is one PR at a time.

## Dropped (checked, not a bug now)
- H1 MAC mismatch: `ownMAC` already uses the probed bridge MAC (`connections_probe.go:497`).
- H1 `ReadAt` zeroed: `resolve.go:165` treats a zero `ReadAt` as fresh. Not skipped. Probe-only FDB for non-probed devices is by design (probe never deletes, `allowDelete=false`).
- H3 AP-only: #934 `impliedTopID` (`resolve.go:419`) already makes the largest-table device the top, so `routerMAC` is set and multi-port APs resolve. `bothSidesAgree` stays capped at one-sided on purpose (implied top, ask card stays reachable). No `GatewayMAC`.
- L1 `lldp.go` / passive swconfig: out of scope.
- L2 "Seen" at 60: by design (`topologyGraph.ts:19` comment; wired clients are written at 60). No change.

## T1. Active probe port names (`cmd/openmanage/connections_probe.go`)
- `:38,66` `b=br-lan` hardcoded in both operations. Fix: use `br-lan` if present, else first `/sys/class/net/br-*` that has `brif`. Done when: a device with only `br-xyz` is probed.
- `:160-210` `brctl showmacs` and swconfig ARL store bare numbers ("1") as ports; resolver `Ports` are kernel names (`lan1`), so lookups and `contradicts` never match. Fix: emit `brport <iface> <port_no>` (from `brif/*/port_no`, as `portClientsScript` does) before `brctl`, map the number to the name, skip unmapped. swconfig ARL: use only when the bridge table shows nothing but the CPU/conduit port, and prefix as `swN:<port>` so it can't collide. Done when: parsed ports equal kernel names or are skipped.
- Tests (`connections_probe_test.go`): brctl number-to-name map; unmapped number skipped; swconfig fallback only when needed; non-`br-lan` bridge.

## T2. Wired clients (`connections_wired.go`, `usage_ports.go`)
- `connections_wired.go:114` only `linkConfirmed` is kept; next poll overwrites a `conflict` row back to `inferred`. Fix: keep `linkConflict` too (refresh `last_seen` only). Test: conflict row survives a poll.
- `:119-121` AP shield only protects AP-owned rows from non-AP polls. `Router -> AP1 -> AP2 -> client` flips owner each poll when both have wiring. Fix (answer to Q1: keep incremental): before overwriting a fresh row with another `parentID`, call `linkIsBelow` and keep the deeper parent. Test: three-hop chain stable over 3 polls.
- `:154-162` + `usage_ports.go:145` AP uplink read only from `device_uplinks.local_port`, so an unwired AP reports no clients. Fix: fall back to `network_links.child_port` for `child_kind='device'`. Test: AP with link-only uplink reports its clients; AP with neither still reports none.
- `:206-245` `loadClientAttachments` joins only `parent_kind='device'` switches, so `SwitchB -> SwitchA -> device` leaves `DeviceID`/`Port` empty. Fix: load all switch rows and walk parents (depth cap 8). Test: chained switches resolve the root device and port.

## T3. Resolver (`cmd/openmanage/connections/resolve.go`, `connections_resolver.go`)
- H4 `resolve.go:188,247`: a child with stale `ReadAt` is skipped even when a fresh router sighting exists. Fix: drop the `!fresh[x.ID]` skip on the child (keep it on the observer `p`); a stale child resolves at one-sided confidence (`bothSidesAgree` false) and never raises a `ChildPort` conflict. Test: offline AP seen by router gets a one-sided link.
- M3 `resolve.go:510`: `contradicts` ignores `ChildPort`. Fix: if the child is fresh and has a known uplink different from `l.ChildPort`, conflict. Switch parent: if observed switch unknown but the confirmed switch has a known parent `(id, port)` different from the observed one, conflict. Tests: both cases; a chain (switch below observed) stays clean.
- M5 `resolve.go:324,454`: `lowest()` is one pass, order-dependent with 3+ candidates; `clientPorts++` runs for every observer before the winner is chosen, so a shared-port count is inflated. Fix: score each candidate by how many others it sees on a non-uplink port, take the minimum, ties by non-router then smaller FDB then ID; increment `clientPorts` only for the winner. Tests: all permutations of 3 candidates give one answer; count accuracy.
- M4 `connections_resolver.go:163-170`: evidence for an AP with unknown uplink records the child on the parent's own uplink side. Fix: use the same uplink fallback as `uplinkPort` and skip non-router, non-Wi-Fi observations when uplink is unknown. Test: multi-port AP without router MAC in its table writes no reversed evidence.

## T4. Observation parsing (`vlan_discovery.go`, `usage_ports.go`)
- M2 `vlan_discovery.go:50`, `usage_ports.go:31`: `head -n 256` runs before the `$8=="00"` filter, so a busy bridge drops learned MACs. Fix: filter first, then `head -n 512`. Test: parser given 300 local rows then 5 learned rows keeps the 5.
- M2 `vlan_discovery.go:117-129`: duplicate MAC picks the alphabetically first port. Fix: skip `conduit` ports; prefer `ethernet` over `wifi`; then name order. Test: `lan1` vs `phy0-ap0` for one MAC.

## T5. One resolver for topology (M1, approved by Nishant 2026-12-03). Start after T1-T3 merge
- `vlan_discovery.go:682,716` (`GET` and refresh `/api/network/topology`) build links with `buildVLANTopology` + `fdbParent` (`:841`) + `setLinkFromWiring` (`:776`): no router-first MAC, no switches, no conflicts, no confidence. `/api/network/links`, Map, Usage, IPAM read `network_links` (`loadLinks`, `connections_store.go:171`), so pages can disagree.
- Fix: topology `Links` come from `loadLinks`; `buildVLANTopology` keeps only per-device port/VLAN data. Delete `fdbParent` and `setLinkFromWiring` once unused; `deadcode` clean. Refresh path: run `refreshNetworkLinks` before building the response so the page is not one poll behind.
- Other callers of `buildVLANTopology`: `vlan_path.go:191` and `vlan_plan_adapters.go:35` (VLAN planner). They read device and port data, not links: check each for use of `.Links`; any that do must read `loadLinks` too. Planner output must not change (golden tests).
- Done when: for one stored fixture (router, 2 APs, 1 switch, 1 conflict row) `/api/network/topology`, `/api/network/links`, network-state and Map show the same parent and port per device. Test asserts it. VLAN planner tests unchanged.
- Docs: `connections.md` section on the old topology rule removed in place.

## Held (do not start)
- Unify wired clients into `connections.Resolve`: `Input.Clients` is never fed in production and client keys are hashed (no MAC stored). Later slice.
