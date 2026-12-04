# DFS for every country

Status: design, 2026-12-04. Replaces the India-only IN4 step of [dfs-india](dfs-india.md). IN1-IN3 stay (built dark) and become G1 and the apply path here. Owner asked: DFS must work for users in any country, India included, and OpenManage may fetch rule data after install.

## 1. Goal and rule

Goal: on any OpenWrt device, in any country, DFS channels work when the law of the device's country allows them and the radio can do radar detection; otherwise OpenManage says why in one plain line and offers the fix if one exists.

Rule: **OpenManage never decides what is legal.** The source is the Linux `wireless-regdb` (ISC), applied for the country the admin set. OpenManage only (a) reads what each device already knows, (b) keeps that database current with signed upstream releases, and (c) fills one narrow kind of gap, a missing radar region, only from a cited, owner-reviewed rule. It never adds bands, never raises power, never changes a country code.

## 2. Why the old plan fails

- It fixes one country. Upstream `db.txt` has other countries with DFS flags but no region tag (count not yet measured: kernel.org was not reachable from this session; G0 measures it).
- IN4 hand-built a patched file per country. That does not scale, and no one keeps it current.
- Devices run old regdb builds. A user on an old release misses upstream fixes that already exist.
- It ignores radios that cannot do DFS at all (driver without radar detection) and drivers that keep their own rules (self-managed regdom), so users would see the same confusing failure on other hardware.

## 3. Facts (with sources)

- `country IN` has `DFS` on 5250-5350 and 5470-5725 MHz but no region tag, so the kernel reports `DFS-UNSET` and refuses CAC ([2025 patch showing the block](https://lists.infradead.org/pipermail/wireless-regdb/2025-July/001756.html); lab L2, 2026-11-29). Maintainers asked "what about the DFS region?" and did not decide ([2024-07](https://lists.infradead.org/pipermail/wireless-regdb/2024-July/001553.html)). March 2026 IN patches cover lower 6 GHz only ([2026-03](https://lists.infradead.org/pipermail/wireless-regdb/2026-March/001837.html)).
- India's rule is G.S.R. 1048(E), 22 Oct 2018 ([DoT list](https://dot.gov.in/hi/spectrum-management/2457?page=6)); regdb IN was synced to it in 2019 ([patch](https://lore.kernel.org/linux-wireless/20190209101947.4876-1-nbd@nbd.name/)). A 2023 maintainer review says both bands need DFS and TPC, and the PSD limit keeps EIRP under the TPC threshold ([review](https://lore.kernel.org/all/ZBnde5f7JuORq1PX@do-x1extreme/)). Secondary sources say the gazette text requires "DFS and/or TPC" without naming ETSI or FCC. **Not verified against the gazette PDF** (owner step O2).
- Upstream signs `regulatory.db` with a detached `regulatory.db.p7s`; kernels with `CFG80211_REQUIRE_SIGNED_REGDB` check it against built-in maintainer keys ([kernel commit](https://lore.kernel.org/all/20171009095018.5289-5-johannes@sipsolutions.net/)). OpenWrt loads an unsigned `/lib/firmware/regulatory.db` (dfs-india §2; lab check G0). So on OpenWrt **OpenManage must verify the signature itself** before it installs anything.
- Kernel 4.15+ can reload the database without reboot (`iw reg reload`). Whether OpenWrt 23.05-25.12 drivers re-apply it to running radios is not verified (lab G0).

## 4. Design: four layers

Each layer works alone. Lower layers never wait on higher ones. All run offline.

### Layer 1. Country is set by the admin, not guessed

- One fleet country, asked once in setup (already in `setup_profiles.go` as `country`), with a per-device override for devices abroad. The picker defaults to the browser locale but the admin must confirm.
- **No IP geolocation.** VPNs, CGNAT and travel make it wrong, and a wrong guess changes legal limits.
- Devices whose `wireless.<radio>.country` differs from the fleet country get a Wi-Fi > Channels warning with a one-click fix through the normal safe-change flow. Unset country (`00`, world) means DFS off and a plain "Set your country" line.

### Layer 2. Read what each radio can do (no device change)

Extend the IN1 read (`iw reg get` + `iw phy`) into one per-radio **DFS status**, stored in `wifi_channel_state`:

| Status | Detected by | DFS? | Plain line |
|---|---|---|---|
| `ready` | region `ETSI`/`FCC`/`JP`, radar widths in `iw phy` interface combinations, channel flags read | yes | none |
| `no_radar` | driver lists no radar detect widths | no | "This radio cannot check for radar, so it cannot use DFS channels." |
| `self_managed` | phy has its own regdom in `iw reg get` (firmware rules) | follow the phy's own flags only | Expert only: "Rules come from the radio's firmware." |
| `region_unset` | region `UNSET` for a country with DFS-flagged rules | no, unless Layer 4 fix | "Your country's radar rules are missing from this device. [Fix available / No fix yet]" |
| `stale_db` | device regdb older than the newest verified upstream, and the newer one changes this country | as today | "Newer Wi-Fi rules are available." |
| `unknown` | read failed | no (fail closed) | "Could not read radio rules." |

Per-channel flags (allowed, `no IR`, radar, max power, CAC time) come from `iw phy` and stay the only channel list (DFS1). Weather channels 120-128 stay refused everywhere.

### Layer 3. Keep the database current (signed upstream only)

- **Bundled copy.** Each OpenManage release image carries the newest upstream `regulatory.db` + `.p7s` + `db.txt`, verified at build time in CI. Offline installs always have a known-good copy no older than the app.
- **Optional online check.** Admin switch "Check for new Wi-Fi rules" (off by default; on in Simple setup with one line of explanation). Weekly fetch from `mirrors.edge.kernel.org/pub/software/network/wireless-regdb/` over HTTPS. Accept only if the `.p7s` verifies against maintainer certs pinned in the binary (`wens`, `sforshee`), the version is newer, and it parses. Anything else: keep the old copy, log, no alert spam. A fetched release (a few KB with its `.p7s`) is stored in one additive `regdb_releases` table, so it survives image pulls; the server re-verifies it on every use.
- **Install on a device**, only user-started (or by an opt-in rule, as other auto rules):
  1. Prefer the package manager (`opkg`/`apk upgrade wireless-regdb`) when the device's feed has a newer build. Package stays the owner of the file.
  2. Else write the verified file through a typed fixed operation; keep the stock file as `regulatory.db.om-orig`.
  3. Reload: `iw reg reload`; if G0 shows radios do not pick it up, ask for a user-started reboot.
  4. Health: `iw reg get` parses, every radio that was up is `ENABLED` again, the country and its channel list match the preview. Else restore the original, reload, report.
- **Preview** shows a per-country diff, only for the device's country: bands, power, DFS flags, region. A diff that **adds a band or raises power** for that country is shown as such (it is upstream law, but the admin should see it).
- A later `wireless-regdb` package upgrade or firmware flash replaces the file. OpenManage detects the hash change on poll and shows "Wi-Fi rules were reset by an update" with one-click reapply. Never silent.

### Layer 4. Known gaps: cited radar-region notes

For countries where upstream has DFS flags but no region (IN today):

- A small data file in the repo, `internal/regnotes/regnotes.json`: per country, the region (`ETSI`/`FCC`/`JP`), the rule's name and URL, the clause quoted, reviewer and date, upstream patch link, and `state` (`proposed`, `verified`, `upstream`). Changes go through a normal PR with the owner's review, like code.
- Only `verified` entries offer a fix. The fix builds a database from the **same verified upstream `db.txt`** with exactly one change: the region tag on that country's line. Build is deterministic (`db2fw` logic in Go, same output as upstream for an unchanged `db.txt`; CI checks this). Any other difference is a build failure.
- Why this is legally narrow: setting a region only turns radar detection **on** for bands the law and upstream already list with DFS. It adds no band and no power.
- When upstream gains the region (`state: upstream`), Layer 3 covers it and the note is removed in the next release; installed devices get offered the plain upstream file instead.
- Delivery: notes ride inside OpenManage releases. Optional later step (G6) if releases are too slow: fetch a signed notes file from GitHub releases, ed25519 key pinned in the binary, version must increase, offline-safe. Not v1.
- OpenManage also drafts the upstream patch text per note; the owner sends it.

## 5. Failure and rollback

- Every device write follows the safe-change flow: preview, encrypted backup, typed device name, apply, verify over a fresh SSH connection, rollback on failure, audit, Undo.
- Undo for Layers 3-4 restores `regulatory.db.om-orig` (or reinstalls the feed's package version) and reloads.
- A radio that does not come back after reload or reboot: restore and reboot once (user-started); outcome names it.
- Server offline or kernel.org down: bundled copy only, nothing breaks, status shows the copy's date.
- Signature, parse or diff check fails: nothing is installed; one log line, Expert shows the reason.
- DFS channel apply keeps DFS2/IN3 (180 s window, 202 + detached finish, radar move confirmed as is).

## 6. UI (Simple and Expert, mockup first per ui-build-standard)

- **Wi-Fi > Channels:** one "DFS" row per radio with the status line from §4 Layer 2. Simple: a single card when anything needs action, one button ("Update Wi-Fi rules" or "Turn on radar rules for India"), Why? drawer with the cited rule and the plain "OpenManage does not change your country or power". Expert: region, regdb version and date, source (stock, upstream, upstream + note), diff, Undo.
- **Setup wizard:** country step (Layer 1) with the confirm, and a one-line DFS result per device after the read.
- **Settings > Wi-Fi rules** (Expert): online check switch, last check, bundled version.
- Replaces the IN2 line "A fix is planned." with the real status.

## 7. Slices (one PR each, dark behind `dfsUnlocked` unless noted)

| Slice | What | Done when |
|---|---|---|
| G0 | Desk + lab facts: measure upstream countries with DFS but no region; on AX23 check unsigned load, `iw reg reload` effect, `self_managed`/`no_radar` output. Docs only. | numbers + outputs recorded here |
| G1 | Layer 2 status (extends IN1), store + API field, fail closed. Not gated (read-only). | table tests per status, fake-router |
| G2 | Layer 1: fleet country, per-device override, mismatch warning. | wizard + Channels tests |
| G3 | Layer 3: bundled verified db, CI verify, optional online check, p7s verify, install/reload/health/Undo, overwrite detection. | fake-router + lab apply/undo |
| G4 | Layer 4: `regnotes.json`, deterministic builder, CI equality check, fix flow, upstream patch draft. Ships with no `verified` entry until O2. | builder test, lab IN on AX23 |
| G5 | UI for G1-G4, mockup\|build side by side. | screenshots, empty "Differs" list |
| G6 | (later, optional) signed notes fetch. | owner asks |

Order: G0, G1, G2 (parallel), G3, G4, G5. G1 and G3 alone fix most countries; G4 adds IN-type gaps.

## 8. Lab (one run at a time, AX23 only, ask before device writes)

1. L2a: country DE (ETSI, no patch needed), channel 100 through the editor: proves the DFS2/IN3 path. Flip `dfsUnlocked` on this alone if it passes and G1 refuses `region_unset` cleanly.
2. L2b (after G3): upstream db install, reload, health, Undo, package-upgrade overwrite warning.
3. L2c (after G4 + O2): country IN with the verified note; channel 100 reaches `ENABLED`; Undo returns `DFS-UNSET`.

## 9. Owner decisions

1. O1: Approve Layer 4 at all (OpenManage ships cited region notes that upstream lacks). Recommended yes, verified entries only.
2. O2: India region. Read G.S.R. 1048(E) PDF; if it names EN 301 893 or matches ETSI DFS, `IN = ETSI`. Until then IN shows "No fix yet".
3. O3: Online rule check default: off in Expert, on in Simple setup (recommended), or always off.

## 10. Hard rules

- Never change a country code, never add a band, never raise power beyond upstream.
- Never install an unsigned or unverified database; never auto-install without an opt-in rule.
- Never use IP location for regulatory choices.
- Fail closed on any unread or unknown state. SSIDs, passwords and clients as in ext-dfs.
