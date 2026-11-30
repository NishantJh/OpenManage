# Easy AP setup under a router OpenManage does not manage (AO4 + cut to 4 steps), handoff 2026-11-29

Written against `main` (9915077). Split: **AE1-AE3 backend (DeepSeek)**, **AE4 UI (Neon)**. AE4 waits for AE1+AE2 merged. Rules: [ext-launch-deepseek.md](ext-launch-deepseek.md) "Extra rules" 1-6 (draft PR, `ext/` branch, `[ext]` title, never self-merge, one PR per area, one commit per task; check open AND recently merged PRs first; docs `ui.md`, `ui-redesign.md`, `device-data.md`, `api.md`, `ap-only-mode.md` updated **in place** in the same PR). UI: mockup | build compare. Do not touch `ext-ob-ui-neon.md` files (`setup_*.go`, `RouterSetup*.tsx`; PR #878 edits router setup).

## Goal
AP behind an ISP box or any non-OpenWrt router. Today (path A, [one-button-setup 6.1](../one-button-setup.md), [ap-only-mode 6](../ap-only-mode.md)) the user does about 9 things: copy command, disconnect PC from home net, cable PC to fresh AP, run, unplug, reconnect, plug AP in, reserve its address on the router by hand, press Check. Target: **4 user actions**:

1. Copy one line.
2. Cable PC to the new AP, paste, press Enter. AP prints "Done. Unplug me and plug me into your router."
3. Plug AP into the router (a LAN port, not the Internet/WAN port). PC goes back to the home network.
4. Wizard has already found it: "Found a new OpenWrt device (MAC aa:bb:..) at 192.168.1.37. Add it?" One tap. Normal AP setup (OB1/OB2) continues.

What goes away: subnet / gateway / free-address questions, the "is it free" probe, the manual reservation step, the Check button, and the PC step when the PC has a second network port.

## Research (2026-11-29, why this design)
- Fresh OpenWrt: LAN `192.168.1.1` static, DHCP server **on**, empty root password. It must never meet the live LAN with the DHCP server on (rogue leases). A fresh device cannot be found on the home LAN by anything but its own address, so the one hop on an **isolated cable** stays. (Host-networking auto-find is refused, decided 2026-11-17.)
- A dumb AP can be a DHCP **client** on `lan` (`proto dhcp`, DHCP server `ignore=1`): address, gateway and DNS then come from the router, so no questions ([OpenWrt dumb AP recipe](https://openwrt.org/docs/guide-user/network/wifi/dumbap), [forum: dumb AP with client DHCP](https://forum.openwrt.org/t/dumb-ap-access-point-only-client-dhcp/46551)). ISP boxes keep the same lease per MAC in practice.
- Fresh-device firewall: the WAN zone rejects SSH, so plugging the AP's WAN port into the router hides it. Wizard text must say "a LAN port". Lab checks whether the AP then answers (L8).
- Ruled out: IPv6 link-local SSH (needs the PC interface name and the AP's MAC; too hard for newbies); `/32` host route to `192.168.1.1` (needs admin, and breaks the PC's internet when the ISP box is `192.168.1.1`); ARP or broadcast from the app (Docker without host networking cannot); Wi-Fi first contact (fresh device radio is off). First-boot image (path C) stays "later".
- Dark by design: discovery needs a login-free way to know "this host is mine". Chosen: the command installs OpenManage's **public** setup key; the app tries that one key. No password, no guess.

## DECIDED 2026-11-29 (Nishant): default address mode = follow
[ap-only-mode 9, decision 8](../ap-only-mode.md) (2026-11-17) said: static AP address, no DHCP-client mode in v1, because OpenManage must follow an AP whose address moves. This handoff reverses it. Build **both**, one setting `ap_address_mode` per setup run:
- `follow` (recommended default): AP stays a DHCP client. OpenManage keys the device by **MAC and host key**, not IP; address is a cached fact. AE3 re-finds it when it moves.
- `static`: today's behaviour (planned address, copy block "reserve this", probe). Kept for users who want it, and as the fallback when discovery cannot reach the subnet.
Decision 8 in ap-only-mode.md is replaced: update it in place in the AE1 PR (follow default, static optional).

## Hard rules
1. SSIDs, passwords and clients are never touched. The command changes only LAN address mode, DHCP server and IPv6 handout, and installs the public key.
2. A fresh device never joins the live network with a DHCP server or IPv6 RA on. Command order keeps SSH reachable on the PC cable to the end; network restart is last and runs in the background (as `firstContactLines` does today).
3. Enrol only inside an open setup run and only after the user taps "Add it". Pin the host key at that moment. No secret is ever sent during discovery; only the public setup key is offered, only to hosts with TCP 22 open, at most one attempt per host per run.
4. Discovery is bounded: private subnet the user confirmed (or the PC's /24 as seen by the server), max /23, TCP 22 only, 20 hosts/s, 90 s window, nothing stored except the matched device. No `fixed_ip` or lease facts invented. IPAM stays read-only.
5. Setup key = per-run ed25519 pair, public half in the command, private half sealed in the run record, deleted at run end or after 1 h. Never logged, never in audit rows.
6. Dark: all new routes and fields behind `apOnlyUnlocked` (`ap_only_gate.go`); **no new gate file**. Locked = `/api/first-contact/*` byte-identical to today (golden test). Tests run both values.
7. Router mode (an OpenWrt router exists) keeps today's wizard and IPAM reservation. This work is AP-only mode only.

## AE1. Follow-mode command and plan (backend, DeepSeek)
- Files: `cmd/openmanage/first_contact.go` (`firstContactLines` :79, `buildFirstContactPlan` :128, `firstContactPlanHandler` :154, `firstContactFromView` :188, `firstContactUndoLines` :100), `first_contact_test.go`.
- Build: request field `address_mode` (`follow` default when locked-off value absent, `static`). `follow` lines, in this order: `dhcp.lan.ignore=1`, `dhcp.lan.dhcpv6=disabled`, `dhcp.lan.ra=disabled`, `dhcp.lan.ndp=disabled`, append setup public key to `/etc/dropbear/authorized_keys` (mode 600), `network.lan.hostname='OM-AP-<6 hex of run id>'`, `network.lan.proto='dhcp'`, delete `network.lan.ipaddr`, `netmask`, `gateway`, `dns`, `ip6assign`, commit, background restart. Print "Done. Unplug me and plug me into your router." before the restart. Undo line gets the matching reverse (proto static, `192.168.1.1`, delete hostname).
- Plan response adds `address_mode`, `setup_run_id`, `expires_at`, `pc_needs_disconnect` (true only when the subnet hint overlaps `192.168.1.0/24`; hint order: stored AP facts, else the PC's /24 from the request source, else `unknown` which the UI turns into one yes/no question), `second_port_ok` is a UI-only answer, not stored. `static` keeps all current fields. `follow` needs no gateway, subnet or IPAM view (works with zero managed devices).
- Done when: golden test for locked; table tests for both modes, line order (address change last), IPv6 handout off in both, key line contains only the public half, undo restores defaults; never a private key or secret in `p.Block` or `SSHCommand`.

## AE2. Find the new AP (backend, DeepSeek)
- Files: new `first_contact_find.go` next to `first_contact.go`; route `POST /api/first-contact/find` (admin, `require(w, r, "first_contact_check")` pattern at :320; register beside `main.go:493`); reuse `probeTCP` :300 and the SSH client used by enrol (search `knownhosts` / `ssh.Dial` in `cmd/openmanage`); sweep pacing pattern in `ipam_sweep.go`.
- Build: body `{setup_run_id, subnet?}`. Scan as rule 4. For each TCP-22 host not already a managed device: SSH with the run's setup key only (key auth, no password). On success read `cat /sys/class/net/br-lan/address`, `hostname`, `/etc/board.json` model, `ubus call system board`, and the DHCP lease address from `ifstatus lan`. Answer `{found:[{address, mac, hostname, model, host_key_fingerprint}], scanned, done}`; 0 hits is a normal answer, the UI keeps polling every 5 s up to 5 minutes. No write to the device.
- Enrol: `POST /api/first-contact/adopt` `{setup_run_id, mac}` pins the host key, hands off to the existing enrol path with the **MAC as identity** and `address_mode`, then deletes the setup key from the device (`authorized_keys` line) after the normal key is installed and read back.
- Fallback when the app cannot route to the subnet (no hit after the window, or probe says unreachable): response `fallback:"type_address"`; the UI shows "Find it by name `OM-AP-xxxxxx` in your router's device list, then type its address" (that is the old manual path, reusing `/api/first-contact/check`).
- Done when: fake-SSH tests: one match, two matches (user chooses), wrong key (no match, no second attempt), host with password-only (skipped), scan cap /23 and 20/s (clock fake), public/private address refusal as `firstContactTarget`, run expiry, setup key removed after adopt; audit rows `first_contact.find` and `first_contact.adopt` carry no key text.

## AE3. Follow the AP when its address moves (backend, DeepSeek)
- Files: `devicestate_refresh.go` (unreachable handling), the device store address field (see `docs/device-data.md`), `ipam_sweep.go` sweep op.
- Build: for devices with `address_mode=follow`: when unreachable for 3 refreshes, try one bounded re-find (AE2 scan, key = the normal OpenManage key, expected host key fingerprint **and** MAC must match). On match update the stored address, write an Activity line ("Office AP moved from .37 to .52"), reset health. No match: normal offline status, no change. Prefer the sweep from another managed AP on the same subnet (AO3 op) over an app-host scan.
- Settings: per device "Keep this address" (Expert, plain words): shows the one copy block "reserve this MAC in your router" (existing AO3 copy list, tick "I did this" is a note only).
- Done when: tests: address moved, same MAC new host key (refused, raises the host-key warning, never auto-trusted), two devices swap addresses, offline device stays offline, no write to any device.

## AE4. Easy wizard UI (Neon, after AE1+AE2)
- Files: `web/src/components/PrepareDevice.tsx` (steps array :140, `build` :83, `runCheck` :126, `CopyBlock` :39), entry from `AddApWizard.tsx`. Same `FlowShell` and shared `Button` kit as [ext-ob-ui-neon.md](ext-ob-ui-neon.md) rules (no raw `<button>`, Simple plain words, Expert "More choices" and "Details" for UCI lines).
- Build, one card per user action, a visible 4-dot progress that matches the 4 steps above:
  1. "Copy this line" with the SSH command and the web-page path ("no terminal?", existing `luci` table). One question before it, only when needed: "Is your home network 192.168.1.x?" (when `pc_needs_disconnect` is `unknown`) and "Does this PC have a spare network port?" (hides the disconnect warning when yes and the subnet does not overlap).
  2. "Cable your PC to the new device and run it". Text computed from `pc_needs_disconnect`; shows the full order (disconnect, cable, run) in one list. Expected output "Done. Unplug me and plug me into your router." shown so the user knows what success looks like.
  3. "Plug the new device into a LAN port of your router". Live "Looking for it" with spinner and elapsed time; auto-advances. After 90 s: tips (LAN not Internet port, wait two minutes, undo line for a device that was prepared but never enrolled).
  4. Result card: found device (model, MAC, address, name), "Add it" and "This is not mine". Multiple hits: choose one. Fallback card for `type_address`.
- Expert: shows `ap_address_mode` choice (follow / static) with one sentence each and the "Keep this address" copy block after adopt. Static mode keeps the old cards.
- Hidden while locked (today's UI byte-for-byte, Vitest both states). `?ap_only` demo preview shows the new flow with fake `find` results (one hit, two hits, none).
- Done when: Vitest per card, both address modes, both gate states, the fallback, the two-hit choose; mockup | build in `designs/ui-v3/ao-easy/` (1440 + 390, light + dark, Simple + Expert, stress demo) with an empty "Differs from mockup" list; `ui.md` AP-only slice list, `ui-redesign.md`, `ap-only-mode.md` section 6 as-built paragraph updated in place.

## Order and ownership
AE1 -> AE2 -> AE3 (one backend PR each, DeepSeek, may be one agent in sequence) -> AE4 (Neon). AO4 in [ap-only-mode.md](../ap-only-mode.md) section 8 is this work; when AE1-AE2 merge, mark AO4 "built dark" and update plan.md in the same PR.

## Lab (Claude, row L8 in [lab-launch.md](lab-launch.md))
Fresh AX23 under the lab router left unenrolled as the "foreign router" case, both ranges (`192.168.1.0/24` with the PC step, another range with a second port). Pass means: command leaves SSH reachable until the restart; AP then has no DHCP server, no RA, gets a lease, never serves one; find returns exactly the AP; adopt pins the key and removes the setup key; AP moved address is re-found; plugging into the WAN port is recorded (hidden or reachable); no credential ever sent in discovery; no client dropped. Empty-password login on 24.10/25.12 still to confirm (6.1).

## Report
Per slice: branch, PR, commit hash, test names for locked and unlocked, "Differs from mockup" list (AE4), what L8 must check.
