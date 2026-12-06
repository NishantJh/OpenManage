# DFS for every country

Status: design, 2026-12-04, revised the same day after an Opus review (4 blockers, 8 should-fix, all applied). Replaces the India-only IN4 step of [dfs-india](dfs-india.md). IN1-IN3 stay (built dark) and become part of G1 and the apply path here. Owner asked: DFS must work for users in any country, India included, and OpenManage may fetch rule data after install.

## 1. Goal and rule

Goal: on any OpenWrt device, in any country, DFS channels work when the law of the device's country allows them and the radio can do radar detection. Otherwise OpenManage says why in one plain line and offers the fix if one exists.

Rule: **OpenManage never decides what is legal.** The source is the Linux `wireless-regdb` (ISC), applied for the country the admin confirmed. OpenManage only (a) reads what each device already knows, (b) can install signed upstream releases, and (c) fills one narrow kind of gap, a missing radar region, only from a cited, owner-reviewed rule. It never adds bands, never raises power, never picks a country itself.

Most of the benefit is G1 (reading and explaining): most countries already have a radar region upstream, so DFS works for them once the gate opens. Layers 3-4 are for stale databases and gaps like India.

## 2. Why the old plan fails

- It fixes one country. Upstream has other countries with DFS flags but no region tag (count not yet measured; kernel.org was not reachable from this session; G0 measures it).
- IN4 hand-built a patched file per country. That does not scale, and no one keeps it current.
- Devices run old regdb builds and miss upstream fixes that already exist.
- It ignores radios that cannot do radar detection and drivers that keep their own rules, so users would see the same confusing failure on other hardware.

## 3. Facts (with sources)

- `country IN` has `DFS` on 5250-5350 and 5470-5725 MHz but no region tag, so the kernel reports `DFS-UNSET` and refuses CAC ([2025 patch showing the block](https://lists.infradead.org/pipermail/wireless-regdb/2025-July/001756.html); lab L2, 2026-11-29). Maintainers asked "what about the DFS region?" and did not decide ([2024-07](https://lists.infradead.org/pipermail/wireless-regdb/2024-July/001553.html)). March 2026 IN patches cover lower 6 GHz only ([2026-03](https://lists.infradead.org/pipermail/wireless-regdb/2026-March/001837.html)).
- India's rule is G.S.R. 1048(E), 22 Oct 2018 ([DoT list](https://dot.gov.in/hi/spectrum-management/2457?page=6)); regdb IN was synced to it in 2019 ([patch](https://lore.kernel.org/linux-wireless/20190209101947.4876-1-nbd@nbd.name/)). A 2023 maintainer review says both bands need DFS and TPC, and the PSD limit keeps EIRP under the TPC threshold ([review](https://lore.kernel.org/all/ZBnde5f7JuORq1PX@do-x1extreme/)). **Read in the gazette PDF 2026-12-05 (O2):** rule 3 allows licence-exempt indoor and outdoor use in 5150-5250, 5250-5350, 5470-5725 and 5725-5875 MHz. In 5250-5350 and 5470-5725 an AP with antenna gain 6 dBi or less is limited to 24 dBm conducted (or 11 dBm + 10 log B, B = emission bandwidth in MHz, whichever is less) and 11 dBm PSD per MHz; above 6 dBi both drop by the excess. "The use of appropriate interference mitigation technique dynamic frequency selection and or transmit power control shall be mandatory"; TPC may be skipped when e.i.r.p. is under 500 mW. 5150-5250: 30 dBm conducted, 17 dBm PSD per MHz, outdoor APs 21 dBm e.i.r.p. above 30 degrees elevation. 5725-5875: 30 dBm conducted, 30 dBm per 500 kHz. **The gazette does not name a radar standard, test patterns or detection thresholds.** ETSI appears only in rule 7(2), for safety ("ITU/ETSI/ANSI/BIS/ICNIRP"), and rule 7(1) requires type approval. So the gazette alone does not give a radar region. **Region source (owner-supplied research 2026-12-05; TEC site not reachable from the build host, so not independently verified):** TEC Essential Requirements TEC5943418 (MTCTE, "Equipments Operating in 2.4 GHz and 5 GHz Band"; also TEC59432407) list both ETSI EN 301 893 and FCC CFR47 pt 15.407 for 5 GHz wireless access, and WPC type approval accepts ILAC/NABL test reports against either. India has no national radar waveform table, so IN maps to `DFS-ETSI` (CAC at least 60 s, channel move at most 10 s, non-occupancy at least 30 min; DFS mandatory in 5250-5350 and 5470-5725, TPC optional under 500 mW e.i.r.p.). The WPC/TEC query stays as optional written confirmation. Source: [G.S.R. 1048(E)](https://indiacode.ecourtsindia.com/rules/the-use-of-wireless-access-system-including-radio-local-area-network-b289ae20/) (gazette PDF read 2026-12-05, Extraordinary No. 754, 18 Oct 2018, published 22 Oct 2018).
- Upstream signs `regulatory.db` with a detached `regulatory.db.p7s`; kernels with `CFG80211_REQUIRE_SIGNED_REGDB` check it against built-in maintainer keys ([kernel commit](https://lore.kernel.org/all/20171009095018.5289-5-johannes@sipsolutions.net/)). The `.p7s` carries no version or date, and `db.txt` is not signed. OpenWrt loads `/lib/firmware/regulatory.db` without a signature (dfs-india §2). So on OpenWrt **OpenManage must verify the signature itself and protect against downgrades**.
- To check in G0 (unverified, from memory): OpenWrt's `wireless-regdb` package carries patches (for example a world-domain 5 GHz patch), so stock OpenWrt `regulatory.db` is not upstream bytes. Releases are published as `wireless-regdb-<date>.tar.xz` plus a PGP `.tar.sign`, not as loose `.db` files. Kernel 4.15+ supports `iw reg reload`; whether OpenWrt's `iw` build has it, whether any target builds the db into the kernel, and whether running hostapd picks up new channel flags are unknown.
- cfg80211 keeps one regulatory domain per system, so all radios on a device share one country.
- Weather channels 120-128 are refused by **project policy**, not law (rules differ by country; FCC now allows them).

## 4. Design: four layers

Each layer works alone; lower layers never wait on higher ones; all run offline.

### Layer 1. Country is confirmed by the admin, not guessed

- One fleet country, asked once in setup (`setup_profiles.go` already has `country`), with a per-device override for devices abroad. **One country per device**: radios on the same device can never differ.
- **No default and no guessing.** No IP geolocation (VPN, CGNAT, travel) and no browser-locale default (`en-US` is common worldwide). The admin picks from the list.
- A device whose `wireless.<radio>.country` differs from the confirmed country gets a Wi-Fi > Channels warning with a one-click fix through the normal safe-change flow. The fix only ever writes the admin-confirmed country.
- Unset country (`00`, world) means DFS off and one line: "Set your country".

### Layer 2. Read what each radio can do (no device change)

Extend the IN1 read (`iw reg get` + `iw phy`) into per-radio **DFS flags** stored in `wifi_channel_state`. Several can be true at once; the UI shows the first by this precedence:

| Flag | Detected by | DFS? | Plain line |
|---|---|---|---|
| `unknown` | read failed | no (fail closed) | "Could not read radio rules." |
| `world` | country `00` or unset | no | "Set your country." |
| `no_dfs_bands` | country has no DFS-flagged rules | n/a | none |
| `no_radar` | no radar detect widths in the interface combination for the configured mode (AP, AP+STA, mesh) and width | no | "This radio cannot check for radar in this setup, so it cannot use DFS channels." |
| `self_managed` | phy marked self-managed in `iw reg get` (firmware rules) | per the phy's own flags only; Layers 3-4 do nothing | Expert: "Rules come from the radio's firmware." |
| `eeprom_regd` | phy has its own `phy#N` domain (ath9k/ath10k EEPROM), not self-managed: rules are the intersection with the country | per the intersected flags | Expert: "The radio's built-in rules also apply." |
| `region_unset` | region `UNSET` while the country has DFS-flagged rules | no, unless a Layer 4 fix | "Your country's radar rules are missing on this device. [Fix available / No fix yet]" |
| `stale_db` | device db hash is a known upstream release older than the newest verified one, and the newer one changes this country | as read | "Newer Wi-Fi rules are available." |
| `ready` | region `ETSI`/`FCC`/`JP` and none of the above blocks | yes | none |

Per-channel flags (allowed, `no IR`, radar, max power, CAC time) from `iw phy` stay the only channel list (DFS1). Mesh backhaul, VLAN SSID, setup profiles and the advisor stay non-DFS (dfs-india §7).

### Layer 3. Signed upstream releases

**G3a, server side (no device writes):**
- **Bundled copy in the repo.** `internal/regdb/` holds the upstream release files (`regulatory.db`, `.p7s`, version) and `releases.json`: an ordered list of known upstream releases with their sha256. Updated by PR like code; CI only verifies (no network fetch at build, builds stay reproducible).
- **Online check** (Expert switch, ON by default, owner decision O3 2026-12-05). Weekly fetch of the release tarball and its `.tar.sign` from the kernel.org mirror. Accept only if: the PGP signature verifies against maintainer keys pinned in the binary; the inner `.p7s` verifies against the pinned maintainer public keys (key match, certificate expiry ignored, since upstream certs can be old); the release date is newer than every known one (no downgrade); it parses. Anything else: keep the old copy, one log line, Expert shows the reason. An accepted release goes into one additive `regdb_releases` table and is re-verified on every use. Key rotation arrives only through an OpenManage release.
- **Parsing:** every preview and diff is built by parsing the signed binary `regulatory.db`, never the unsigned `db.txt`. Dependencies (PKCS#7, OpenPGP, xz) are picked and audited in G3a, or a minimal verifier is written; record the choice here.

**G3b, install on a device** (user-started or by an opt-in rule; only after G0 answers the open facts):
- Refused when: any radio's country is `00`/unset; the phy is `self_managed`; G0 shows the target builds the db into the kernel; the device has a Wi-Fi uplink or mesh role, until the lab proves the device-side revert below.
- **Preview** diffs the whole database against the device's current one (all countries, 2.4, 5 and 6 GHz including LPI/NO-IR and power), with the device's own country first. Where the stock OpenWrt file differs from upstream (patched world domain), the preview says so.
- Prefer the package manager (`opkg` on 23.05/24.10, `apk` on 25.12) when the device's own feed has a newer `wireless-regdb`; else write the file through a typed fixed operation: fixed path, size cap, write to a temp file, check sha256 on the device, `mv` into place. Keep the previous file as `/lib/firmware/regulatory.db.om-orig` and record whether `/rom/lib/firmware/regulatory.db` exists. Never add the file to `/lib/upgrade/keep.d`, so a sysupgrade cannot carry a stale file.
- **Device-side revert timer:** a bad database drops cfg80211 to the world domain and can stop the 5 GHz uplink, so the server's 60 s rollback cannot reach the device. Before reload or reboot, OpenManage installs a run-once init script and a timer on the device that restore `.om-orig` and reload unless the server confirms within the window. It runs again after a reboot. The server confirms only after health passes.
- Reload: `iw reg reload`; if G0 shows radios do not pick it up, a user-started reboot.
- Health: `iw reg get` parses; country and region per phy match the preview; every radio that was up is `ENABLED`; uplink and SSH reachable. Else the timer restores the original.
- After an install or Undo, `wifi_channel_state` and auto channel re-read before any DFS decision (`revalidateACDecisions` in `auto_channel_run.go` uses the stored region today).
- A later package upgrade or firmware flash replaces the file. OpenManage sees the hash change on poll and shows "Wi-Fi rules were reset by an update" with one-click reapply. Never silent.

### Layer 4. Cited radar-region notes for gaps

For countries where upstream has DFS flags but no region (IN today):

- `internal/regnotes/regnotes.json`, changed only by PR with the owner's review: country, region (`ETSI`/`FCC`/`JP`), rule name and URL, the quoted clause, TPC note, reviewer and date, upstream patch link, `state` (`proposed`, `verified`, `upstream`).
- Only `verified` entries offer a fix. The fix rebuilds the database from the parsed signed upstream release with exactly one change: the region of that country. A deterministic Go builder; CI checks that an unchanged input rebuilds byte-identical to upstream and that the fixed output differs only in that one region. Any other difference fails the build.
- **Legal meaning, stated plainly:** `UNSET` means no transmitting on DFS channels at all. Setting a region makes transmitting there possible, and it chooses which radar patterns the radio detects. A wrong region is a legal breach. That is why only a `verified` note with the cited rule ships, and why O2 must also confirm TPC is met (OpenWrt has no TPC; the 2023 review says the PSD limit keeps EIRP below the TPC threshold for IN).
- Installed through the same G3b steps, timer and Undo. The file is not upstream-signed; the trust is the signed upstream input plus the reviewed one-line change plus the CI equality check.
- When upstream gains the region (`state: upstream`), Layer 3 covers it and the note goes away in the next release.
- Delivery rides in OpenManage releases. Optional later (G6): a signed notes file from GitHub releases (ed25519 key pinned, version must increase). OpenManage also drafts the upstream patch text; the owner sends it.

## 5. Failure and rollback

- Every device write follows the safe-change flow (preview, encrypted backup, typed device name, apply, fresh-SSH verify, audit, Undo) plus the device-side revert timer for any database change.
- Undo restores `.om-orig` (or the feed's package version) and reloads, under the same timer.
- Server offline or kernel.org down: bundled copy only, nothing breaks, the status shows its date.
- Signature, downgrade, parse or diff check fails: nothing is installed.
- DFS channel apply keeps DFS2/IN3 (180 s window, 202 + detached finish, radar move confirmed as is).

## 6. UI (Simple and Expert, mockup first per ui-build-standard)

- **Wi-Fi > Channels:** one "DFS" line per radio from the Layer 2 precedence. Simple: one card only when something needs action, one button ("Update Wi-Fi rules" or "Turn on radar rules for India"), Why? drawer with the cited rule and "OpenManage does not change your country or power". Expert: flags, region, db version and source (stock, upstream, upstream + note), full diff, Undo.
- **Setup wizard:** country step with no default, then one DFS line per device after the read.
- **Settings > Wi-Fi rules** (Expert): online check switch, last check, bundled version.
- Replaces the IN2 line "A fix is planned." with the real status.

## 7. Slices (one PR each; dark behind `dfsUnlocked` unless noted)

| Slice | What | Done when |
|---|---|---|
| G0 | Desk + lab facts: countries with DFS but no region; OpenWrt package patches vs upstream; unsigned load, built-in db, `iw reg reload` in OpenWrt `iw`, hostapd pick-up; `self_managed`/`eeprom_regd`/`no_radar` output on AX23 and R5S. Docs only. | answers recorded in §3 |
| G1 | Layer 2 flags (extends IN1), store + API, fail closed. Read-only, not gated. | table tests per flag, fake-router |
| G2 | Layer 1: confirmed country, one per device, mismatch warning. | wizard + Channels tests |
| G3a | Bundled db + `releases.json`, CI verify, optional online check, PGP + p7s verify, downgrade guard, `stale_db`. No device writes. | unit tests incl. downgrade and bad signature |
| G3b | Device install, revert timer, reload, health, Undo, overwrite detection. After G0. | fake-router + lab L2b |
| G4 | Layer 4 notes + builder + CI equality check. Ships with one `verified` entry: IN = `DFS-ETSI` (O2, owner decision 2026-12-05). | builder tests, lab L2c |
| G5 | UI for G1-G4, mockup\|build side by side. | screenshots, empty "Differs" list |
| G6 | (later, optional) signed notes fetch. | owner asks |

Order: G0 and G1 first (G1 is the biggest win), G2, G3a, then G3b and G4 only after G0, then G5 per slice.

## 8. Lab (one run at a time, AX23 only, ask before device writes)

1. L2a: country DE (ETSI, no change needed), channel 100 through the editor: proves the DFS2/IN3 path. If it passes and G1 refuses `region_unset` cleanly, flip `dfsUnlocked`.
2. L2b (after G3b): install, reload, health, Undo; pull power during the window and prove the revert timer restores the file after boot; package-upgrade overwrite warning.
3. L2c (after G4 + O2): country IN with the verified note; channel 100 reaches `ENABLED`; Undo returns `DFS-UNSET`.

## 9. Owner decisions (defaults applied, 2026-12-04)

The owner said to go with the review's suggestions, so these defaults stand until the owner says otherwise:
1. O1: Layer 4 is in, `verified` entries only. **Owner confirmed 2026-12-05.**
2. O2: gazette read 2026-12-05: DFS and/or TPC is mandatory in 5250-5350 and 5470-5725, but **no radar standard is named** (dfs-global §3). The text does not support ETSI, FCC or JP by itself, but TEC ER TEC5943418 accepts ETSI EN 301 893 or FCC 15.407 as alternatives and does not itself pick a radar region (Codex review finding, accepted by owner as a known inference); IN maps to DFS-ETSI (owner-supplied research, TEC site not verified by us). **Decided 2026-12-05: apply now. IN gets a `verified` note, region `DFS-ETSI`**, citing G.S.R. 1048(E) plus TEC ER TEC5943418; power limits stay as in the gazette (§3). The WPC/TEC query ([dfs-india-wpc-query](dfs-india-wpc-query.md)) is optional confirmation; if the reply says otherwise, revert the note.
   O1 (Layer 4 per-country fix, `verified` only) is the default and nothing in code gates it yet (G4 unbuilt). Open, not decided here: O3 (weekly online rules check default) keep the defaults above until the owner says otherwise.
3. O3: **Owner decided 2026-12-05: the weekly online rule check is ON by default** (Expert switch can turn it off; it only downloads and verifies, installing on a device stays user-started). The bundled copy also updates with each release. Not built yet (G3a).

## 10. Hard rules

- Never pick a country; only write the one the admin confirmed. Never add a band or raise power beyond upstream.
- Install only upstream-signed databases, or upstream bytes plus one cited region change that passed the CI equality check. Never install a database older than the device's current known release.
- Every database change on a device runs under the device-side revert timer.
- Never use IP location or browser locale for regulatory choices.
- Fail closed on any unread or unknown state. SSIDs, passwords and clients as in ext-dfs.

## 11. G4-lite: India today

Launch path (2026-12-05), smaller than G3 plus G4 and built first. Slices G3a/G3b (signed upstream fetch and install) stay later work.

- **What it does.** For a country whose reviewed note is `verified` in `cmd/openmanage/regnotes/regnotes.json` (IN only today) and whose device reports `DFS-UNSET`, an admin can set that country's radar region in the **device's own** `/lib/firmware/regulatory.db`. `cmd/openmanage/regdb` parses the binary file (kernel `FWDB_VERSION` 20), changes the region byte of that one country (copying a shared rule block if another country uses it), then re-parses both files and fails unless every country, rule and region is identical except that one byte. It refuses unless the country already has DFS-flagged rules in 5250-5350 or 5470-5725 MHz, so it never creates a DFS need. No upstream download, no bundled copy, no signature to forge.
- **Gate per country.** Only `regnotes` entries with `state: verified` offer the fix. Any other country with `DFS-UNSET` gets `no_info`: the reason in plain words and a prefilled GitHub issue link (country code and the radar word only) so someone can share a solution.
- **Refused when:** country `00`/unset; a `regulatory.db.p7s` exists or the kernel config requires a signed database; a Wi-Fi uplink or mesh interface is enabled on the device; a previous change is still pending.
- **Stored region refreshed on apply/undo (2026-12-06).** The Auto channel card reads the region stored by the last channel check, so it kept saying "DFS is not available" after a successful apply. `deviceDFSRulesApply` now writes the region the device reported back into `wifi_channel_state` for that device, and "Check now" (dry run) stores the region it read (region and country only; no channel or streak change). The card shows one combined "Radar rules are on for IN (ETSI) on AP1, AP2, AP3" line (not one per device); the single-device card links "Wi-Fi > Channels".
- **Safety.** Typed device name; audit before and after; the original is copied to `regulatory.db.om-orig`; the marker `/etc/om-regdb-pending` and a boot hook that restores the original are written before the swap, plus a 4 minute device-side timer that restores it unless the server confirms. After `iw reg reload` the server reads `iw reg get` back: country unchanged, region not `UNSET`, no interface lost. Fail: restore and report. Pass: the marker and hook are removed. Undo restores the original and deletes the copy. A later package or firmware update that replaces the file shows as `reset` with one-click reapply.
- **Not covered:** weekly online rules check (O3), signed upstream installs, `stale_db`. The DFS channel apply path (180 s window, 202 plus detached finish) is the existing DFS2/IN3 one; `dfsUnlocked` is open since lab L2a.
- **Lab:** L2c (AX23, country IN): read, apply, `iw reg get` shows `DFS-ETSI`, DFS channel apply (channel 100) reaches `ENABLED`, power-cycle during the window restores the original, Undo returns `DFS-UNSET`.
- **Other devices and builds (owner rule: works for all users).** The patcher accepts only file version 20 (kernel 4.15+, every OpenWrt release since 19.07) and refuses anything else; a fuzz test (truncation, byte flips, wrong version) proves it never panics and never returns a file that fails `regdb.Verify`. Where a device cannot take the fix the result is a plain refusal or an automatic restore, never a half change: no `iw reg reload`, a kernel with a built-in database, or a driver with its own rules leaves the region `UNSET` after the read-back, so the original is put back and the card says so. Lab-proven on AX23 (mt7915) only; other hardware is covered by the refusals above, and users can report results through the "Share a solution" issue link.
