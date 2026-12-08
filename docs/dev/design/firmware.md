# Firmware and packages

Part of the plan · all docs

Firmware upgrade design and the Wi-Fi package upgrade. Built features are summarised; code is the source of truth. Open items and rules stay here.

Contents:

- [Status and phases](#status-and-phases)
- [Rules that hold](#rules-that-hold)
- [Built features (short)](#built-features-short)
- [Open items](#open-items)
- [Full Wi-Fi package upgrade (plan.md R1b)](#full-wi-fi-package-upgrade-planmd-r1b)

## Status and phases

- 0 Device config backup: built.
- 1 Inventory, plan, preparation, flash, verification, package sources, desired package sets, removals, reinstall batches: built.
- 2 Single-device upgrade: built. Reinstalling third-party packages is a manual step.
- 3 Staged rollout (6a-6d): built. 6e (UI, audit and integration tests) not finished.
- 4 Self-hosted ASU mode: not started. Design only.

No fleet flashing until a physical-hardware qualification is recorded for the board, model and release.

## Rules that hold

- **Firmware is always user-initiated.** Flash confirm = type the device name. No password step on flash.
- **Settings always kept.** Flash never carries `-n` or `-F`.
- **Downgrades:** single device allowed with a warning the admin ticks (never refused). Staged rollouts refuse downgrades.
- **Release path:** same release family or the next one the build server lists. Never snapshots. Large jumps blocked.
- **Typed operations only.** Fixed command templates, validated parameters, no generic shell. Write operations audit transactionally.
- **No automatic package install, removal or reinstall.** Post-flash report lists missing third-party packages; an admin starts each install.
- **Never reinstall, remove or change a package the firmware shipped with** unless the admin swaps it through the allowlisted Wi-Fi flow.
- **One package or firmware job per device.** Restore, config change, firmware and package jobs mutually exclusive.
- **Backups are root-equivalent.** Encrypted at rest (AES-256-GCM, AAD bound to device and backup id), never logged, never extracted on the server, never written to disk. Device output is untrusted.
- **Restore** only for archives OpenManage captured, same device id, refused on board mismatch, needs admin password and typed device name.
- **Retention:** last 5 per device; pre-flash backup pinned until the job is acknowledged.
- **No claim of automatic rollback** on single-partition hardware.
- **Privacy:** public build service sees model and package names. Explicit opt-in.
- **Build service:** public ASU is default (`https://sysupgrade.openwrt.org`). Self-hosted URL allowed (https, or http to a private IP literal). No credentials, query or fragment in the URL.
- **Package sources:** installed only from a registered, admin-confirmed source (GitHub release link or upload). Installed `allow-untrusted` for that one hash-checked file. Scripts run as root, shown to the admin in full.
- **Package output never stored.** Install scripts can print secrets.
- **Non-goals:** unattended fleet flash, one-click approval of all devices, forced sysupgrade flags, retry after an ambiguous flash, out-of-tree kernel modules, building packages from source, extroot devices (refused), package store or search.

## Built features (short)

Code and tests are the reference. Summaries only.

- **Inventory** (`firmware_inventory`): user-installed packages (opkg status / apk world), removed defaults vs `/rom`, custom feed lines (credentials stripped), extroot detection. Newest 20 kept.
  - Code: `cmd/openmanage/firmware*.go`.
- **Upgrade plan** (`GET /api/devices/{id}/firmware-plan`): lists every release the build server offers, blockers (extroot, no board name, no image, apk back to opkg) and warnings (same release, downgrade, snapshot, RC, new branch, opkg to apk, packages missing from feeds).
- **Stock diff** (`firmware-stock-diff`): added vs stock list, removed from stock list.
- **Preparing** (job table `firmware_upgrades`, one open job per device): build on server, download and hash-check image, RAM check, pin backup, stage in `/tmp/.om-firmware`, `sysupgrade -T`. Ready jobs expire after 30 minutes.
- **Flashing and verifying:** re-checks live device (boot id, digests, hash, `sysupgrade -T`), then one detached `sysupgrade` command. Verification polls up to 10 minutes; after restart checks host key, release, board, health, expected packages, config drift (review only). Outcomes: `done`, `done_with_warnings`, `needs_attention`.
- **Rollout resume** (`POST /api/firmware/rollouts/{id}/resume`, admin): refused while any device is mid-job, needs attention, or was stopped after a flash may have been sent.
- **Real restart test:** `scripts/openwrt-vm-flash-test.sh` (manual GitHub workflow, QEMU x86-64). Not a hardware test.
- **Package sources** (`/api/package-sources`): `.ipk` and `.apk` metadata read without extraction. Download only from GitHub release links (github.com, public address, size and time capped). Pending one hour; confirm by repeating SHA-256. Check-for-update asks GitHub for a newer tag; never downloads by itself.
- **Install** (`POST /api/devices/{id}/package-installs`): preflight (format, arch, flash, RAM, deps, no downgrade of shipped packages), stored copy uploaded to `/tmp/.om-pkg`, hash checked, one fixed `opkg install` or `apk add --no-network --allow-untrusted`. Verified from device package list.
- **Removal** (`POST /api/devices/{id}/package-removals`): only user-installed packages; refuses kernel, management, network and security packages; apk dependency check first.
- **Reinstall after flash:** list of candidates with sources; **Reinstall all** batch (max 20, stops at first failure, no retry).
- **Desired package set:** immutable numbered revisions per device. Editing changes next plan only. Core packages can't be removed. Pinned or latest-tracking sources. Snapshotted into each plan.
- **Campaigns (6a-6d):** draft (metadata only), server-computed preview (digest per plan, warning-free required), hardware qualification (append-only; VM and container never qualify; 365-day expiry; exact board/model/release match), canary then batches (max 2 concurrent, default one device canary, ordered, each acknowledged). Any problem pauses.
- **Device config backup (Phase 0):** `sysupgrade -b -` captured, 4 MiB cap, keyed digest, encrypted, download needs password re-entry, restore needs password and typed name. Restore-lockout preflight checks `authorized_keys` and host key fingerprint.
- **Build image check:** ASU manifest compared with device inventory. Blocks on missing package manager, dropbear, core packages, uhttpd or LuCI, wpad/hostapd, any kmod. Other losses are warnings (rollouts accept none).

## Open items

- Verify official images against the release `sha256sums` and `usign` signatures (pinned OpenWrt keys). Not built. Stock images currently rely on HTTPS and the build server's hash.
- Confirm whether `opkg install` of a local `.ipk` is signature-checked in the lab.
- Confirm ASU API `defaults` (uci-defaults) field against API docs.
- Feed-origin detection against official index: waits for upgrade plan step (partly done).
- Self-hosted ASU setup script (`scripts/asu-server-setup.sh`): spec only. Test extra-feed support first; apk-format feeds reported incomplete.
- Phase 6e: campaign UI, audit and integration tests.
- Restore from an uploaded archive: not allowed. Needs its own review.
- Encrypted download with a passphrase: not built (planned age or scrypt).
- Drift reporting against the desired set: deferred.
- Device group model and inheritance for desired sets: deferred.
- Owner questions: which third-party packages besides `luci-theme-fluent`; which devices first; dual-partition devices.

## Full Wi-Fi package upgrade (plan.md R1b)

Replaces the basic `wpad` build on one AP with the full build of the same TLS flavour (802.11v). Typed, admin-only, per-AP job. Never automatic. No package name from a request.

Code: `cmd/openmanage/wifi_package_upgrade.go` (vocabulary), `wifi_package_upgrade_run.go` (SSH driver), `wifi_package_upgrade_api.go` (HTTP and storage). Migration `037_wifi_package_upgrades.sql` (additive).

**Allowlist** (installed to replacement): `wpad-basic-mbedtls` to `wpad-mbedtls`; `wpad-basic-wolfssl` to `wpad-wolfssl`; `wpad-basic-openssl` to `wpad-openssl`; `wpad-mini` to `wpad-mbedtls`. Anything else refused. Already-full builds: nothing to do. Zero or several wpad packages: refused.

**Rules**
- opkg (24.10) hardware-validated. apk (25.12+) validated on lab AX23.
- Preflight read-only. Staging changes nothing (download to `/tmp/.om-wifi-pkg`).
- Space: exact check from installed sizes; `/tmp` needs 4 MiB free with both sets staged.
- Swap runs detached (`setsid`) from a fixed template. Read-back: radios up, one `hostapd.*` ubus object per AP, `bss_transition_request` offered. OpenManage repeats the read-back independently.
- Rollback on failure: remove new, reinstall staged old. Outcomes: `done`, `rolled_back`, `failed`, `cancelled`.
- Uplink refusal heuristic: refuses if an AP reaches the router over Wi-Fi (sta/mesh/adhoc, WDS), no default route, default route via wireless, or via a bridge with no wired port. Errs toward refusing.
- Start: admin, exact device name, `apply_now`, acknowledgement that Wi-Fi restarts. Audit `device.wifi_package_upgrade` (ids and flags only).
- Cancel only before swap starts. Server restart marks job failed with a note to check the device.
- apk: preview runs `apk add --simulate` and lists other packages upgraded; non-empty list needs extra tick. Lab swap drifted six ucode packages.

**Not yet qualified:** opkg command shapes not run on a real 24.10 device. The 150 s read-back can roll back a DFS channel swap that worked (weather-radar channels need 10 min). Run on a spare AP first.
