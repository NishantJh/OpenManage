# Lab steps before launch (2026-11-25), Claude only

ONE lab run at a time; tell the coordinator at each start and end. Lab runs on device "my-vm", never prod, never his desktop. Ask before ANY device or backup write; batch approvals into one pasteable line. On a failure: search online first (Haiku), no guess-and-retry. Every result goes to `docs/tests/<name>-<date>.md` labelled Proven on device, Lab only or Not run, with date and device; flip a gate (`*_gate.go` const) only in its own one-line PR after its steps pass, then update docs "refused/dark" lines in place. Main router (NanoPi R5S 192.168.1.1) writes need his OK each time. Lab AX23 192.168.2.3 (key LAB_Hall unchanged), lab router 192.168.2.1.

Order (earlier steps unblock later ones; mark ✔ when done):

| # | Step | Needs | Pass means | Unlocks |
|---|------|-------|------------|---------|
| L1 | **#416 VLAN 4.9 live test** (lab run 2026-11-29, [report](../tests/l1-vlan-4-9-2026-11-29.md): steps 5-8 + SSID removal recheck PASS; **steps 4 and 9 (switch, main R5S) NOT RUN, need a tested switch recipe**) ([roadmap 4.9](../roadmap.md) steps 4-10; his OK 2026-11-25). Switch 192.168.1.2 (SST-WTG4E2S): Hybrid, VLAN 20 tagged on router and AX23 ports, VLAN 1 untagged/PVID, never Trunk, keep management port. Then path test, AP apply, SSID `Guest Test`, phone on 192.168.20.x, failure drill, cleanup. | Him at desk with a wired PC; main router, AX23 wired to it | every roadmap 4.9 box ticked; no VLAN 20 left after cleanup | VLAN phase 2 (B1), E4 (B3), guest wizard apply |
| L2 | **DFS** per [ext-dfs.md](ext-dfs.md) "Lab steps" 1-6 (AX23 5 GHz channel 100, CAC/ENABLED timing, radar fallback, non-occupancy, failure path, rollback const) | DFS2 merged | timings recorded, rollback works | `dfsUnlocked = true` |
| L3 | Round-12 leftovers: L16/L18 apply+undo, L22/L23 reads on the AX23, #826 usage/undo on a test instance | none | as in the round-12 doc | ticks in roadmap |
| L4 | D-round proofs from [ext-launch-deepseek.md](ext-launch-deepseek.md) PR bodies: key rotation (D2) on a test instance with backup restore after rotation; Wi-Fi quality (QS1/QS2) readings vs. real AX23 data; **C3p probe** needs 2+ enrolled devices (lab router + AX23) | D2-D4 merged | restore works after rotation; probe finds the AX23 port; never marks `confirmed` | S13 release gate, QS3/QS4, N3 |
| L5 | **B3 live connections** (`live_flows_gate.go`): test PC with a download on the main router; operator gets 403; audit row; CPU/memory flat after 10 reads | B2 merged, his OK for main router | per bandwidth.md B3a "Done when" | flip gate, NB5 shows card |
| L6 | **VLAN phase 2** (`vlan2_gate.go`): V10 guest zone on an AP with wireless backhaul only (AX23 as the backhaul AP under the lab router), V9 mDNS reflector (umdns) apply/undo; **V8 swconfig** needs a swconfig device (owner supplies one; else it stays dark and the UI says "not supported") | L1 done, B1 merged | apply, undo, refusal, no client drop without opt-in | flip gates |
| L7 | **E4 bot guest** (`guest_bot_create_gate.go`): real Telegram bot token (his item), create, cap 2, expiry, kill switch, no secret in logs | L6, bot token from him | per guest-wifi.md E4 | flip gate |
| L8 | **AP-only mode** (`ap_only_gate.go`): fresh AX23 under the lab router left unenrolled as the "foreign router" in 192.168.1.0/24 and another range; Check my router fingerprint; AP3 addresses; AO6 replace flow (after OB3) | B5 merged | no clash, no lease or RA from new device; no credentials ever sent | flip gate, NB7 UI |
| L9 | **UX15 real-device pass + PWA** (NB6): phone and dark mode on the deployed build; install the app, check no `/api` in cache, offline page | prod deploy (his item) | click audit + nav test green | UX15 "built" |
| L10 | **OB3 router setup** (`router_setup_gate.go`): lab VM router first (PPPoE faked); real replace of the main router only with his explicit OK and a verified backup | C1 merged | per one-button-setup.md OB3 | flip gate |
| L11 | **SQM OB4/OB5** (`sqm_gate.go`): `tc` shaping verified on the lab router, grade moves on a loaded link, "Not now" remembered; tuner never runs while busy | C2, C3 merged | per OB4/OB5 table rows | flip gate; Auto stays off |
| L12 | **OB6 Wi-Fi link** (`wifi_link_gate.go`): two devices (AX23 + lab router or a second AP): link up, unplug, survive; forced failure restores wired config; wpad-mesh matrix | C4 merged, second device | per OB6 row | flip gate |
| L13 | **RADIUS extras** (`radius_extras_gate.go`): `eapol_test`, then real iPhone, Android, Windows; dynamic VLAN lands on the right VLAN | C5 merged, L1 done | clients join; wrong MAC rejected | flip gate |
| L14 | **ASU script + HA add-on**: run `scripts/asu-server-setup.sh --check` then real on a Debian VM (not the OpenManage host), one build with an extra feed; HA add-on install, key survives restart | C6, C7 merged; a Debian VM; a Home Assistant | script idempotent, uninstall clean; add-on first-run works | firmware.md and operations.md lines |
| L15 | Old leftovers: B0 on 24.10 (no 24.10 device yet), hostapd `bytes` with a real Wi-Fi client, IPAM I3b/I5 Auto + stale rule + pool apply on the main router, Telegram bot real test | devices, his OK | as in lab-item6 and main-router docs | roadmap ticks |

## Held gates (his rule 2026-11-18: not started until lab tests)
B3 (L5), AO0-AO7 (L8) and everything dark above stay locked until their row passes. If a row cannot run (no device), the gate stays closed and the docs say so in plain words.

## Not lab, his items
Prod deploy, license placeholders and lawyer review, GHCR public + cosign verify, Telegram bot token. Release promo video only when he says release-ready.
