# Tasks for DeepSeek B, launch round 2 (2026-11-25): VLANs phase 2, live connections, bot guest, AP-only

Written against `main` (846cca3). Separate agent from D1-D4 ([ext-launch-deepseek.md](ext-launch-deepseek.md)) and the DFS agent ([ext-dfs.md](ext-dfs.md)); no shared files. Full settings (L0-L24) stays **paused**. Rules: ext-launch-deepseek.md "Extra rules" 1-6 apply, plus the dark rule below. Neon's UI parts wait for these backends (see [ext-launch-neon-2.md](ext-launch-neon-2.md) NB5, NB7).

## Dark rule (owner: held work not started until lab tests)
Each task below lands **dark**: one file `cmd/openmanage/<feature>_gate.go` with `const <feature>Unlocked = false` (pattern of `dfs_gate.go` in [ext-dfs.md](ext-dfs.md)). Locked = behaviour identical to today (golden test), no new route answers, no UI field except the read-only `*_enabled` bool the UI needs to stay hidden. Tests run with both values. Never read it from env or the browser. Claude flips it after the lab step in [lab-launch.md](lab-launch.md).

## Order
B1 -> B2 -> B3 -> B4 -> B5 -> B6 -> B7. B3 waits for B1 merged; B6 and B7 wait for B5.

## B1. VLANs V9 mDNS reflector (opt-in) and V10 AP-local guest zone
- Spec: [vlans.md](../vlans.md) roadmap lines "V9 IoT extras", "V10" (around line 237), Safety Rules, recovery table (line 205). Files: `cmd/openmanage/vlanplan/plan.go`, `vlan_ap_apply.go`, `vlan_ssid.go:139`, `vlan_discovery.go`.
- V9: optional per-network "let devices find each other across networks" (umdns/avahi install via catalog, off by default, own preview and undo, never started on its own). HA pinhole picker reuses the existing pinhole list.
- V10: guest zone on an AP that is on wireless backhaul only: address-less guest bridge, NAT on the AP, plain note "no fast roaming for guests, double NAT". Refuse when the AP has a wired uplink (use normal VLAN).
- Rules: every write = preview, backup, 60 s rollback, read-back, audit; management stays untagged on VLAN 1; no client drop without opt-in; switches never configured.
- Done when: fake-router tests for each apply, undo, and refusal; `vlans.md` (V9, V10 boxes and as-built) and `roadmap.md` in place; `device-data.md` for any new stored plan field; `api.md` routes. Gate: `vlan2_gate.go`.

## B2. B3a live connections backend
- Spec: [bandwidth.md](../bandwidth.md) "B3a: live connections", copied exactly: op `connection_table`, `usage_flows.go`, `GET /api/usage/flows` (admin only, 10 s cache, audit `usage.flows.view`, nothing stored). Add a read-only `live_connections_enabled` bool to the usage response. Gate: `live_flows_gate.go`.
- Done when: parser tests (TCP, UDP, IPv6, offloaded, no `bytes=`, garbage); handler role + cache test; op read-only test (`usage_test.go:12` style); docs in place (`bandwidth.md`, `api.md`, `device-data.md`: "nothing stored", `plan.md` line). Lab proof is Claude's.

## B3. E4 guest network from the Telegram bot (after V10/B1)
- Spec: [guest-wifi.md](../guest-wifi.md) line 210 (E4) and [roadmap.md](../roadmap.md) line 53. Files: `guest_bot.go:442 parseGuestBotCommand`, `:606 runGuestBotCommand`, `:681 auditGuestBotCommand`, `guest_pass_keys.go`, the VLAN guest plan.
- Fix: command "create guest network" for chat roles that allow create: per-device opt-in (off), create-only, cap 2 per device, expires 4 h unused or 24 h max, kill switch, sealed passphrase never in logs or audit, Section 3 workflow (preview, backup, rollback, read-back). Separate guest zone only where VLANs exist; otherwise the shared guest network (E5) path, said plainly. Gate: `guest_bot_create_gate.go`.
- Done when: fake Telegram tests: role denied, cap, expiry sweep, kill switch, secret not in any row or log; docs in place (`guest-wifi.md`, `api.md`, `device-data.md`, `plan.md`).

## B4. V8 swconfig support (dark, no lab device yet)
- Spec: [vlans.md](../vlans.md) line 87 (swconfig table) and V8 box; detection already read-only (line 91, board facts S14).
- Fix: `switch_vlan` plan and apply for swconfig devices (CPU port tagged), fixtures from real `uci export network` of an Archer C7 and one mt7620 board (ask owner for exports if none in `testdata/`; else write them from OpenWrt docs and label them "synthetic"). Unsupported chips refused with a plain reason. Gate: `swconfig_gate.go`; the UI keeps saying "not supported" while locked.
- Done when: golden plan tests for both fixtures; refusal tests; `vlans.md` V8 box says "built, dark, needs lab device".

## B5. AP-only mode backend AO0 and AO2 (then AO3)
- Spec: [ap-only-mode.md](../ap-only-mode.md) slices AO0, AO2, AO3 (lines 114-117) and risk table (line 149 on). Files: new `network_mode.go`, `/api/network-state` fields `network_mode`, `router_kind`; first-run setup question in `first_run_setup.go`.
- AO0: `networkMode(store)`, `routerCapabilities`, `409 router_required` on router-only write routes. AO2: gateway facts, claim check, "Check my router" op: click-only HTTP `/` and `/cgi-bin/luci/` plus TCP 22 banner, never any credentials, word-list and private-address tests. AO3: IPAM wording and rules for AP-only (no `fixed_ip` flags, no invented leases), subnet from APs, sweep op bounded and read-only. Do not start the rogue-DHCP probe.
- Gate: `ap_only_gate.go`; locked = every user stays in router mode as today.
- Done when: fixture tests listed in each slice's "Done when"; docs in place (`ap-only-mode.md` status, `addresses.md`, `api.md`, `device-data.md`).

## B6. AO6 replace and double-router flows (after B5 and DeepSeek C OB3)
- Spec: ap-only-mode.md section 7, AO6. Prefill never applies without a tick. Same gate. Done when: fixtures, docs in place.

## B7. AO7 optional lease import
- Spec: AO7. Parser for common lease formats (dnsmasq, ISC, OpenWrt `/tmp/dhcp.leases`), read once, stored with "imported on", no secrets stored. Same gate.
- Done when: parser tests, size/line limits, docs in place.

## Report
Per task: branch, PR, commit hash, gate file name, test names for locked and unlocked, what the lab must check (copy into [lab-launch.md](lab-launch.md) steps only via Claude).
