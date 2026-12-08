# DFS for every country

Status: design, 2026-12-04, revised after an Opus review. Replaces the India-only IN4 step of [dfs-india](dfs-india.md). Layer 4 lite (G4-lite, verified notes, one device-side patch) is built and dark for IN. Layer 3 (signed upstream installs) and the weekly online check are not built.

## Rules that hold

- **OpenManage never decides what is legal.** The source is Linux `wireless-regdb` (ISC), applied for the country the admin confirmed. OpenManage reads what each device knows, can install signed upstream releases, and fills one narrow gap (a missing radar region) only from a cited, owner-reviewed rule.
- Never adds bands, never raises power, never picks a country.
- Never uses IP location or browser locale for regulatory choices. One country per device, confirmed by the admin, no default.
- Weather channels 120-128 are refused by project policy, not law.
- Fail closed on any unread or unknown state.
- Every database change on a device runs under a device-side revert timer. The server's 60 s rollback cannot reach a device that lost its 5 GHz uplink.
- Only upstream-signed databases, or upstream bytes plus one cited region change that passed a CI equality check. Never install a database older than the device's current release.
- Users with a device that cannot take the fix get a plain refusal or an automatic restore, never a half change.

## Facts (sources)

- `country IN` has DFS on 5250-5350 and 5470-5725 MHz but no region tag. The kernel reports `DFS-UNSET` and refuses CAC (2025 patch; lab L2, 2026-11-29). Maintainers have not decided India's region (2024-07 thread). March 2026 patches cover lower 6 GHz only.
- India's rule is G.S.R. 1048(E), 18 Oct 2018 (gazette read 2026-12-05). Rule 3: licence-exempt use in 5150-5250, 5250-5350, 5470-5725 and 5725-5875 MHz. In 5250-5350 and 5470-5725 DFS and/or TPC is mandatory (TPC may be skipped under 500 mW e.i.r.p.). Power limits: 24 dBm conducted, or 11 dBm plus 10 log B, and 11 dBm per MHz PSD for antenna gain up to 6 dBi. The gazette names **no radar standard**.
- Region source (owner-supplied research, 2026-12-05, TEC site not verified by us): TEC ER TEC5943418 lists ETSI EN 301 893 and FCC 15.407 for 5 GHz access. India has no national radar table, so IN maps to `DFS-ETSI`. The WPC/TEC query ([dfs-india-wpc-query](dfs-india-wpc-query.md)) is optional confirmation. If the reply says otherwise, revert the IN note.
- Upstream signs `regulatory.db` with a detached `.p7s`. OpenWrt loads the file without a signature. So OpenManage must verify signatures itself and guard against downgrades.
- cfg80211 keeps one regulatory domain per system. All radios on a device share one country.
- Still to verify (G0): whether OpenWrt's `wireless-regdb` patches differ from upstream, whether `iw reg reload` works on OpenWrt, whether hostapd picks up new flags, and how `self_managed` and `eeprom_regd` phys behave on AX23 and R5S.

## Four layers

Each layer works alone. Lower layers never wait on higher ones.

**Layer 1. Country confirmed by the admin.** One fleet country, asked in setup, with a per-device override. No default, no guessing. A device whose radio country differs from the confirmed one gets a warning with a one-click fix that only writes the confirmed country. Unset (`00`) means DFS off and "Set your country".

**Layer 2. Read what each radio can do (read-only).** Per-radio DFS flags in `wifi_channel_state`, shown by precedence:

| Flag | Meaning | DFS? |
| --- | --- | --- |
| `unknown` | read failed | no |
| `world` | country `00` or unset | no |
| `no_radar` | no radar-detect widths in this mode | no |
| `self_managed` | rules come from firmware | per the phy's own flags only |
| `eeprom_regd` | radio's built-in rules intersect the country | per intersected flags |
| `region_unset` | region `UNSET` while the country has DFS rules | no, unless a fix exists |
| `stale_db` | device db older than a newer verified release for this country | as read |
| `ready` | region `ETSI`, `FCC` or `JP` | yes |

Per-channel flags from `iw phy` stay the only channel list. Mesh backhaul, VLAN SSID, setup profiles and the advisor stay non-DFS.

**Layer 3. Signed upstream releases (not built).** Bundled release files and an ordered `releases.json`, CI verify only. Optional weekly online check (owner decision 2026-12-05: on by default, Expert switch to turn off). Accept only if the PGP signature verifies against pinned maintainer keys, the inner `.p7s` verifies, the release is newer than every known one, and it parses. Installs are user-started, with preview of the whole database diff, the device's own country first. Refused when any radio is `00`, the phy is self-managed, the device has a Wi-Fi uplink or mesh role (until the revert timer is proven), or G0 shows the kernel builds the db in.

**Layer 4. Cited radar-region notes for gaps.** `regnotes.json` entries (country, region, rule and URL, quoted clause, TPC note, reviewer, state `proposed`, `verified` or `upstream`). Only `verified` offers a fix. The fix rebuilds the database from the parsed signed upstream file with exactly one change: that country's region. CI checks that an unchanged input rebuilds byte-identical and that the output differs only in that byte. When upstream gains the region (`state: upstream`), Layer 3 covers it.

Legal note: `UNSET` means no DFS transmitting. A region enables it and selects the radar patterns. A wrong region is a legal breach. Only `verified` notes ship.

## G4-lite: India today (built, dark)

Built first, as the launch path (2026-12-05). Layer 3 stays later work.

- **What it does.** For a country with a `verified` note (IN only) whose device reports `DFS-UNSET`, an admin sets that country's region in the device's own `/lib/firmware/regulatory.db`. `cmd/openmanage/regdb` parses the file (kernel `FWDB_VERSION` 20), changes that one country's region byte (copying a shared rule block if another country uses it), re-parses both files, and fails unless only that byte differs. Refuses unless the country already has DFS rules in 5250-5350 or 5470-5725 MHz. No download, no bundled copy.
- **Gate.** Only `verified` entries offer a fix. Any other country with `DFS-UNSET` gets `no_info`, with the reason and a prefilled "Share a solution" issue link (country code and radar word only).
- **Refused when:** country `00`; a `.p7s` exists or the kernel requires signed databases; a Wi-Fi uplink or mesh is enabled; a change is already pending.
- **Stored region** is refreshed on apply and undo. The Auto channel card shows one combined line per device group, not one per device.
- **Safety.** Typed device name. Audit before and after. Original copied to `regulatory.db.om-orig`. Marker `/etc/om-regdb-pending` and a boot hook that restores the original, plus a 4-minute device timer that restores unless the server confirms. After `iw reg reload`, read `iw reg get`: country unchanged, region not `UNSET`, no interface lost. Pass removes the marker and hook. Fail restores and reports. Undo restores the original. A package or firmware update that replaces the file shows as `reset` with a one-click reapply.
- **Other devices.** The patcher accepts only file version 20 and refuses anything else. A fuzz test (truncation, byte flips, wrong version) must never panic and never return a file that fails `regdb.Verify`. Where a device cannot take the fix (no reload, built-in db, driver with its own rules), the region stays `UNSET` after read-back, the original is restored, and the card says so. Lab-proven on AX23 (mt7915) only.
- **Lab L2c** (AX23, IN): read, apply, `iw reg get` shows `DFS-ETSI`, channel 100 reaches `ENABLED`, power-cycle in the window restores the original, Undo returns `DFS-UNSET`.

## Slices

| Slice | What | Status |
| --- | --- | --- |
| G0 | Desk and lab facts (above) | open |
| G1 | Layer 2 flags, store, API, fail closed | open |
| G2 | Layer 1 confirmed country and mismatch warning | open |
| G3a | Bundled db, CI verify, optional online check, PGP and p7s verify, downgrade guard | open. Online check default on per owner |
| G3b | Device install, revert timer, reload, health, Undo, overwrite detection | open, after G0 |
| G4 | Layer 4 notes, builder, CI equality check. IN `DFS-ETSI` | G4-lite built, dark |
| G5 | UI for G1 to G4 (mockup, build side by side) | open |
| G6 | Signed notes fetch | later, owner asks |

Order: G0 and G1 first (G1 gives most of the benefit: explaining and reading), then G2, G3a, then G3b and G4 after G0.

## Lab

1. L2a: country DE, channel 100 through the editor. Proves the DFS path. Passed; `dfsUnlocked` is open.
2. L2b (after G3b): install, reload, health, Undo. Pull power in the window and prove the timer restores the file after boot. Package-upgrade overwrite warning.
3. L2c (after G4-lite): country IN, channel 100 reaches `ENABLED`, Undo returns `DFS-UNSET`.
4. Main router: ask first.

## Owner decisions

- O1: Layer 4 in, `verified` entries only. Confirmed 2026-12-05.
- O2: IN gets a `verified` note, region `DFS-ETSI`, citing G.S.R. 1048(E) and TEC ER TEC5943418. Decided 2026-12-05.
- O3: weekly online rule check on by default; it only downloads and verifies. Installs stay user-started. Not built.

## Open

- G0 facts and the revert-timer proof (L2b).
- Layer 3 signed installs, online check, `stale_db`.
- Whether the owner's TEC research holds (WPC/TEC query).
