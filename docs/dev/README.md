# Developer docs

For contributors and coding agents. Users start at [docs/README.md](../README.md). Rules: [AGENTS.md](../../AGENTS.md). Status and roadmap: [plan.md](../../plan.md).

| Doc | What it holds |
|---|---|
| [development.md](development.md) | Architecture, code map, checks, CI, runners, lab VM, security tools |
| [ui.md](ui.md) | UI rules, kit, layout, one interface, motion, guards, mockup compare, slice index |
| [device-data.md](device-data.md) | The device-data store: one write path, buckets, merge rules |
| [testing.md](testing.md) | UI end-to-end rules, fresh-install checklist, lab rows, open findings |
| [release.md](release.md) | Tagging a release, images, Windows builds |
| [design/](design/) | One design doc per topic: rules, how it works, open work |

Design docs: [settings](design/settings.md) (incl. LuCI parity table), [wifi](design/wifi.md), [map](design/map.md), [dfs](design/dfs.md), [firmware](design/firmware.md), [vlans](design/vlans.md), [addresses](design/addresses.md), [bandwidth](design/bandwidth.md), [offload](design/offload.md), [connections](design/connections.md), [one-button-setup](design/one-button-setup.md), [ap-only-mode](design/ap-only-mode.md), [guest-wifi](design/guest-wifi.md), [wireguard](design/wireguard.md), [guided-care](design/guided-care.md), [ap-speed-test](design/ap-speed-test.md), [windows-app](design/windows-app.md), [task-hubs](design/task-hubs.md), [led-status](design/led-status.md), [diagnostics](design/diagnostics.md), [dns-tools](design/dns-tools.md).

Other inputs read by code: `docs/api.md` (route test), `docs/radius.md` step 3 (lab script), `docs/mockups/` (layout guard), `docs/tests/fixtures/` (Go tests).

## Old paths in code comments

Code comments may cite old doc paths. Section numbers and ids (S0, L12, OB6, 5.9 …) were kept in the new docs, so look them up here:

| Old cite | Now |
|---|---|
| `docs/ui.md`, `docs/ui-redesign.md` (§1.3–4.2, rule 0) | [ui.md](ui.md) (headings tagged "was N") |
| `docs/device-data.md` | [device-data.md](device-data.md) |
| `docs/guided-care.md` | [design/guided-care.md](design/guided-care.md) |
| `docs/settings-full.md` (§5.x, §6.x, §7), `docs/settings.md`, `luci-parity.md` | [design/settings.md](design/settings.md) |
| `docs/key-rotation.md` | [operations.md](../operations.md#protect-the-encryption-key) |
| `docs/dfs-india.md` (IN1–IN4, section 6), `dfs-global.md`, `dfs-india-wpc-query.md` | [design/dfs.md](design/dfs.md) |
| `docs/map-walls-doors.md` (WD1–WD6) | [design/map.md](design/map.md) |
| `docs/<topic>.md` (wifi, firmware, vlans, addresses, bandwidth, offload, connections, one-button-setup, ap-only-mode, guest-wifi, guest-wi-fi, windows-app, ap-speed-test) | `design/<topic>.md` (guest-wi-fi = guest-wifi) |
| `docs/development.md` | [development.md](development.md) |
| `docs/release.md` | [release.md](release.md) |
| `docs/roadmap.md`, `launch-checklist.md` (L1–L17) | [plan.md](../../plan.md), lab rows in [testing.md](testing.md) |
| `docs/handoffs/*` (lab-launch L-rows, ext-dfs, ext-ao-easy, ext-add-device-mesh MJ1, lab bugs LB1–LB7) | Open items in [testing.md](testing.md) and [plan.md](../../plan.md); design facts in the topic design doc |
| `docs/tests/ui-e2e-plan.md` | [testing.md](testing.md) |
| `plan.md Section N` | [plan.md](../../plan.md) keeps the same section numbers |
