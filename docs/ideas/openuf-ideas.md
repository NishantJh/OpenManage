# Ideas from openUF: review record

Part of the [plan](../../plan.md) · [all docs](../../plan.md#docs-map) · listed in [reviews](../reviews.md)

Status: reviewed 2026-11-17 (Opus); all 8 decisions answered the same day. Kept ideas now live in their topic docs (links below); this file only keeps the verdicts, the reasons and the open decisions. Source read 2026-11-17: public repo `yesrab/openUF` (README, REFERENCE, USAGE, PLUGINS).

**What openUF is:** a Lua daemon that makes an OpenWrt AP speak Ubiquiti's inform protocol so a UniFi controller adopts it. Opposite direction from OpenManage (we manage OpenWrt directly), but its feature list, proven on four real boards, is a good check of what an AP manager should expose.

**Licence rule:** GPL-3.0-or-later. Ideas and behaviour only; no code, text or tables copied. Every implementation is our own, from OpenWrt docs and our own lab tests.

## 1. Verdicts

Checked against: OpenWrt 23.05, 24.10, 25.12 (opkg and apk; DSA and swconfig), stock BusyBox only (store review R1 lesson), the hard rules (no client dropped without opt-in, SSIDs and passwords never change, firmware user-started, generic not tuned to one home), and the store rule (every fact in a typed bucket; readers read the store; [device-data](../device-data.md) section 9).

| # | Idea | Verdict | Now lives in | Slice |
|---|---|---|---|---|
| 1 | Locate (blink) and status light on/off | **Keep.** Blink is a sysfs write, not a setting: own typed op, restore old trigger. Light on/off is UCI `system.led`. | [settings-full](../settings-full.md) 3.1, 5.5, L19, L23; [one-button-setup](../one-button-setup.md) 4.3 | L23, L19 |
| 2 | Board profile table | **Changed.** No hand table (it rots, and is per-board tuning). Read stock `/etc/board.json` and store it as facts; capabilities are derived, not stored. Override table only if a board's `board.json` is proven wrong. | [device-data](../device-data.md) 9.1, 10.2, 9.3; [vlans](../vlans.md) device support | S14 |
| 3 | Per-SSID Wi-Fi schedule | **Keep, with a store fix.** Schedule lives on the device (works when OpenManage is down). A scheduled on/off must not look like an outside change. | [wifi](../wifi.md#wi-fi-schedules-and-smart-home-preset-r10-r11); [guest-wifi](../guest-wifi.md) | R10 |
| 4 | Plain-word Wi-Fi tuning switches | **Keep as catalog fields** (L14 already covers the options). Adds: plain labels, capability gating, and a list of clients that a stricter value would strand. usteer steering settings come with decision 7 (L14 follow-up). | [settings-full](../settings-full.md) L14; [wifi](../wifi.md#wi-fi-schedules-and-smart-home-preset-r10-r11) | L14, R11 |
| 5 | IoT preset | **Changed.** Weakening the main network weakens every client, so the default is a new separate smart-home network; editing an existing network only when it is already a separate one. | [wifi](../wifi.md#wi-fi-schedules-and-smart-home-preset-r10-r11) | R11 |
| 6 | DFS radar events | **Keep read-only part.** Radar events and channel DFS state stored; advisor suggests leaving a channel that keeps hitting radar. **Dropped:** nightly automatic channel reset (an unasked write; auto channel already re-picks). Editor DFS refusal stays until L0d/L0e timings. | [wifi](../wifi.md#dfs-and-radar) | R12 |
| 7 | Client block and speed limit | **Block: keep** as a per-client shortcut that fills a normal firewall rule (router) or MAC deny list (AP). **Speed limit: stays in the idea pool:** flow offloading skips the nft forward chain, so a policer is unreliable on most routers. | [settings-full](../settings-full.md) L14, L18; [roadmap](../roadmap.md) idea pool | L18, L14 |
| 8 | Wired hosts per port | **Keep.** Adds the swconfig switch ARL read where the driver has it, so swconfig devices can name a port. | [connections](../connections.md) section 7, 8 | C3p, C8 |
| 9 | LLDP chassis-ID gotcha | **Keep as a rule:** match LLDP peers by every MAC we know for the device, never by chassis ID alone. No device config change. | [connections](../connections.md) section 7 | Later (LLDP) |
| 10 | Installer shape | **Keep as rules** for the prepare helper: all questions first, plan shown, reachable order, one-line undo. We show exact commands; never pipe a remote script (P6). | [one-button-setup](../one-button-setup.md) 6.1 | OB0b, AO4 |
| 11 | Status labels with evidence | **Keep.** Three labels in the test checklists. | [roadmap](../roadmap.md#4-tests-remaining) section 4 | docs |
| 12 | Wi-Fi experience score | **Changed:** a word (good, fair, poor) with its reason, never a number in Simple; computed from the store, not stored. Extends the built client diagnosis. | [guided-care](../guided-care.md) G7a | G7a |
| 13a | Remote syslog | **Keep** as a plain field. | [settings-full](../settings-full.md) L10 | L10 |
| 13b | Per-radio client cap | **Changed:** a plain field only (`maxassoc`); the advisor never sets it by itself. | [settings-full](../settings-full.md) L14 | L14 |
| 13c | Poll cost | **Keep.** Measure on the AX23 and record the number as proof of "lightweight". | [development](../development.md#operational-cautions); [roadmap](../roadmap.md#42-device-management) | lab run |

**Not taking:** UniFi adoption and inform protocol (wrong direction); captive portal (large, new attack surface; QR and temporary keys cover it); third-party plugin hooks (breaks "typed operations only"); 4-address WDS uplink (we plan 802.11s, OB6; revisit only if 11s fails on the AX23); unattended enrol by flags (waits for write API tokens; read-only tokens come first).

## 2. Review flags

1. **Scheduled toggles vs outside-change check.** If R10 toggles `wireless.<iface>.disabled` with `uci commit`, every on/off is an outside change and an attention card. R10 must either toggle at runtime (no UCI change; lab picks the method) or the ingest marks changes that match a stored schedule as "by schedule". Decided in the R10 lab step.
2. **Crontab has one owner.** R10 writes only its own tagged block; L20 (scheduled tasks) shows that block locked with "Managed by Wi-Fi schedule".
3. **Stock tools only.** Every new read (`/etc/board.json`, `/sys/class/leds`, `logread`, `swconfig ... get arl_table`, `iw ... station dump`) gets a word-list test like the config stamp's.
4. **Options differ by release.** Exact UCI option names for the tuning fields come from the L14 fixtures and guard test, not from openUF's list.
5. **AP-only mode.** Block on APs is the MAC deny list only (wired clients cannot be blocked without a router); schedules and the smart-home preset work in both modes.
6. **Build order unchanged.** All of this joins the agreed order (goal review section 6): S14 is read-only and can go with phase 2 lab proof; R12 read-only after it; L-slice items ride their L slice; R10 and R11 after L14 and L20.

## 3. Decisions (all defaults accepted by Nishant, 2026-11-17)

1. Who may press "Find this device": Operator and Admin. [Yes.]
2. Wi-Fi schedule lives on the device (cron), not driven by OpenManage. [Yes.]
3. Smart-home preset creates a new network by default; editing an existing network only if it is not the main one. [Yes.]
4. DFS: radar events read-only first; no nightly reset; editor stays refusing DFS until L0d/L0e. [Yes.]
5. Client block yes (router rule or AP deny list); speed limit stays in the idea pool. [Yes.]
6. Per-client time limits ("parental", firewall rule with weekdays and times): idea pool, not now. [Yes.]
7. usteer kept and extended (changed 2026-11-17 after he asked: nrsyncd only shares neighbour lists, 802.11k/v are the tools usteer uses, so they are complementary; the "two systems fight" reason was wrong). Decision 7c: one opt-in switch makes OpenManage install and set up usteer itself on every Wi-Fi device (apk or opkg), including APs added later, with a fail/partial card. A managed write path (L14-style fields) sets thresholds. Default: observe only plus soft 802.11v requests; band steering and "ask to move" opt-in per network; hard kick (disassociate or deny) a separate opt-in with a warning, since it drops clients. Slice after L14; lab test on the AX23 (2.4 vs 5 GHz). [Yes.]
8. No board override table until a board's `board.json` is proven wrong. [Yes.]
