# DFS (all countries, India first)

Dynamic frequency selection: which countries and radios may use DFS channels, how OpenManage reads the regulatory state, the India radar-region fix, and the apply window. User page: ../../features/dfs-channels.md. Channel editor and auto channel: [wifi.md](wifi.md).

## Rules

- OpenManage never decides what is legal. The source is Linux `wireless-regdb` (ISC), applied for the country the admin confirmed.
- Never adds bands, never raises power, never picks a country. Never uses IP location or browser locale. One country per device, confirmed by the admin, no default. `00` means DFS off.
- Weather channels 120-128 are refused by project policy, not by law.
- Fail closed on any unread or unknown state.
- Every regulatory database change runs under a device-side revert timer. The server's 60 s rollback cannot reach a device that lost its 5 GHz uplink.
- Only upstream-signed databases, or upstream bytes plus one cited region change that passed a CI equality check. Never install a database older than the device's current release.
- A device that cannot take a fix gets a plain refusal or an automatic restore, never a half change.
- SSIDs and passwords never change. Clients are never dropped without opt-in. Reboots are user-started.
- Only `verified` notes ship. A wrong region is a legal breach, because `UNSET` means no DFS transmit and a region enables it.
- Code: `cmd/openmanage/dfs_gate.go`, `regdb/`, `autochannel/`.

## How it works

### Facts

- `country IN` has DFS bands (5250-5350 and 5470-5725 MHz) but no region tag. The kernel reports `DFS-UNSET` and refuses CAC (lab AX23, mt7915, OpenWrt 25.12.6, lab L2). Upstream has not decided India's region.
- India's rule, G.S.R. 1048(E) of 18 Oct 2018 (read 2026-12-05): DFS and/or TPC mandatory in 5250-5350 and 5470-5725 MHz (TPC may be skipped under 500 mW e.i.r.p.). It names no radar standard.
- Region source (owner research, 2026-12-05): TEC ER TEC5943418 lists ETSI EN 301 893 and FCC 15.407. The TEC site is not verified by us. Decision O2: India maps to `DFS-ETSI`.
- Upstream signs `regulatory.db` with a detached `.p7s`. OpenWrt loads the file without checking it, so OpenManage must verify signatures and guard against downgrades.
- cfg80211 keeps one regulatory domain per system. All radios on a device share one country.
- Lab: L2a (country DE, channel 100 through the editor) passed. L2c (country IN, channel 100 reaches `ENABLED`, Undo returns `DFS-UNSET`) proven on the AX23 with G4-lite.

### Layer 1. Country confirmed by the admin

One fleet country, asked in setup, with a per-device override. A radio whose country differs gets a warning and a one-click fix that writes only the confirmed country.

### Layer 2. Read what each radio can do (read-only)

Per-radio flags in `wifi_channel_state`, shown in this precedence:

| Flag | Meaning | DFS? |
| --- | --- | --- |
| `unknown` | Read failed | No |
| `world` | Country `00` or unset | No |
| `no_radar` | No radar-detect widths in this mode | No |
| `self_managed` | Rules come from firmware | Per the phy's own flags |
| `eeprom_regd` | Built-in rules intersect the country | Per intersected flags |
| `region_unset` | Region `UNSET` while the country has DFS rules | No, unless a fix exists |
| `stale_db` | Device db older than a newer verified release | As read |
| `ready` | Region `ETSI`, `FCC` or `JP` | Yes |

Per-channel flags from `iw phy` remain the only channel list. Mesh backhaul, VLAN SSIDs, setup profiles and the advisor stay non-DFS.

### Layer 3. Signed upstream releases (not built)

Bundled release files and an ordered `releases.json`, verified in CI. Accept only if the PGP signature verifies against pinned maintainer keys, the inner `.p7s` verifies, the release is newer than every known one, and it parses. Installs are user-started, with a preview of the whole diff. Refused when any radio is `00`, the phy is self-managed, the device has a Wi-Fi uplink or mesh role, or G0 shows the kernel builds the db in.

### Layer 4. Cited region notes for gaps (G4-lite, live for IN)

`regnotes.json` entries (country, region, rule, URL, quoted clause, TPC note, reviewer, state `proposed`, `verified` or `upstream`). Only `verified` offers a fix. The fix rebuilds the database from the parsed upstream file with exactly one change: that country's region byte. CI checks that an unchanged input rebuilds byte-identical and that output differs only in that byte. Only file version 20 is accepted.

- Refused when: country `00`; a `.p7s` exists or the kernel requires signed databases; a Wi-Fi uplink or mesh is enabled; a change is already pending.
- Safety: typed device name; audit before and after; original copied to `regulatory.db.om-orig`; a marker and boot hook restore the original; a device timer of 240 s restores it unless the server confirms. After `iw reg reload`, `iw reg get` must show the same country, a region that is not `UNSET`, and no lost interface. Undo restores the original. A package or firmware update that replaces the file shows as `reset` with a one-click reapply.
- Proven on the lab AX23 (mt7915) only. Other devices: if reload is not possible, the region stays `UNSET` after read-back, the original is restored, and the card says so.

### India editor and auto channel (IN1, IN2)

- IN1: `iw reg get` is parsed per phy into a region (`ETSI`, `FCC`, `JP`, `UNSET`, `unknown`) and stored with the radio state. `UNSET` or `unknown` refuses DFS (fails closed). Auto channel skips DFS channels on those radios. Migration 113.
- IN2: with Always open Fine-tune off, one calm line ("DFS is not available with your country setting."). With it on, the fact is shown. The page disables the DFS chips with the reason. No raw `iw` text.

## 6. India apply window (the 150 s drop)

A DFS apply takes up to 180 s plus confirm and read-back. The HTTP call used to drop at about 150 s. IN3 returns `202` with a change id after the first device write. The browser polls the status until confirmed, rolled back or failed. Server work runs detached with its own deadline (window plus 60 s). The route timeout is not raised globally.

## Open work

| id | item | needs |
| --- | --- | --- |
| G0 | Facts: kernel db build, `iw reg reload` on OpenWrt, `self_managed` and `eeprom_regd` on AX23 and R5S, whether wireless-regdb patches differ | Lab and desk checks |
| G1 | Layer 2 flags: store, API, fail closed | Build |
| G2 | Layer 1 confirmed country and mismatch warning | Build |
| G3a | Bundled db, CI verify, optional online check, PGP and `.p7s` verify, downgrade guard | Build. Online check defaults on (O3) |
| G3b | Device install, revert timer, reload, health, Undo, overwrite detection | After G0. Lab L2b: prove the timer restores the file after a power cut in the window |
| G5 | UI for G1 to G4 | Mockup first, then build |
| G6 | Signed notes fetch | Later, when the owner asks |
| O3 | Weekly online rule check (downloads and verifies only; installs stay user-started) | Not built |
| L2b | Revert-timer proof and package-upgrade overwrite warning | Lab run |
| IN4 | Done-when tests: refusal under 1 s; 170 s apply returns at once; disconnect mid-apply does not leave a half change | Fake-router tests and `docs/api.md` update |
| O2 | Optional regulator query to WPC/TEC on the DFS radar standard, not sent. Owner verifies the recipient address, sends, records the reply here; if it differs, revert the IN note | Owner action |

## Decisions

- O1: Layer 4 is in, `verified` entries only (2026-12-05).
- O2: India uses `DFS-ETSI` (2026-12-05). The WPC query is optional confirmation only.
- O3: weekly online check on by default; it downloads and verifies, never installs.
- IN4 is superseded by G4-lite. Options C (patched regdb from OpenManage) and D (custom firmware) are replaced by G4-lite. Option E (another country code) is rejected and never suggested.
- Option B (upstream patch for `country IN`): the owner sends it. No link recorded yet.
- Lab steps run one at a time on the AX23 only. The main router is asked first.
