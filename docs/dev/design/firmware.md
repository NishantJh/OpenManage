# Firmware and packages

Firmware upgrade, staged rollout, device config backup, package sources, package install and removal, and the Wi-Fi package swap (R1b). User page: ../../features/firmware.md. Wi-Fi roaming that needs the swap: [wifi.md](wifi.md).

## Rules

- Firmware is always user-initiated. The flash confirm needs the device name typed exactly. No password step on flash.
- Settings are always kept. Flash never carries `-n` or `-F`.
- Downgrades: a single device may downgrade after a warning the admin ticks. Staged rollouts refuse downgrades.
- Release path: same release family, or the next one the build server lists. Never snapshots. Large jumps are blocked.
- Home attention (`attentionFirmwareItems`): compares the bare version parsed from `devices.firmware` (`installedReleaseVersion`, the stored description is "OpenWrt 25.12.5 r…") with the newest final release of the same branch. Snapshot devices are skipped. `GET /api/attention?refresh=1` bypasses the one-hour build-server cache (`withFreshBuildServer`).
- Typed operations only: fixed command templates, validated parameters, no generic shell. Writes audit in the same transaction.
- No automatic package install, removal or reinstall. The post-flash report lists missing packages. An admin starts each install.
- Post-flash for a router also requires WAN up, a public ping and a DNS lookup (`firmware_flash_wan.go`, waits 3 min). Failure = needs_attention, rollout pauses.
- Never reinstall, remove or change a package the firmware shipped with, except through the allowlisted Wi-Fi swap.
- One package or firmware job per device. Restore, config change, firmware and package jobs are mutually exclusive.
- Backups are root-equivalent. Encrypted at rest (AES-256-GCM, AAD bound to device and backup id). Never logged, never extracted on the server, never written to disk. Device output is untrusted.
- Restore only archives OpenManage captured, onto the same device id. Refused on board mismatch. Needs the admin password and the typed device name.
- No automatic rollback is claimed on single-partition hardware.
- No fleet flash until a physical-hardware qualification is recorded for the board, model and release.
- Build service: public ASU is the default (`https://sysupgrade.openwrt.org`). A self-hosted URL must be https, or http to a private IP literal. No credentials, query or fragment. The device Firmware tab shows the address in Expert mode; saving it uses `PUT /api/firmware/settings`.
- Package output is never stored. Install scripts can print secrets.
- Non-goals: unattended fleet flash, one-click approval of all devices, forced sysupgrade flags, retry after an ambiguous flash, out-of-tree kernel modules, building packages from source, extroot devices (refused), a package store or search.

## How it works

### Status and phases

- Phase 0: device config backup. Built.
- Phase 1: inventory, plan, preparation, flash, verification, package sources, desired package sets, removals, reinstall batches. Built.
- Phase 2: single-device upgrade. Built. Reinstalling third-party packages is manual.
- Phase 3: staged rollout 6a-6d. Built. 6e (campaign UI, audit, integration tests) open.
- Phase 4: self-hosted ASU mode. Design only.
- Phase 5: desired package sets (5a-5b), removal (5c), desired-set UI (5d). Built, except as listed under Open work.

### Flash and verify design

- Inventory (`firmware_inventory`): user-installed packages (opkg status or apk world), removed defaults compared with `/rom`, custom feed lines (credentials stripped), extroot detection. Newest 20 kept.
- Plan (`GET /api/devices/{id}/firmware-plan`): every release the build server offers, with blockers (extroot, no board name, no image, apk back to opkg, snapshot on either side) and warnings (same release, downgrade, snapshot, RC, new branch, opkg to apk, packages missing from feeds). An ABI-version rename (`libgcc1` to `libgcc`, `jansson4` to `jansson`, `libiptext6-0` to `libiptext6`, `libusb-1.0-0` to `libusb-1.0`) is kept under the feed name, not reported as missing.
- Preparing (`firmware_upgrades`, one open job per device): build on the server, download and hash-check the image, check RAM, pin a backup, stage in `/tmp/.om-firmware`, run `sysupgrade -T`. A RAM shortfall names the free memory, the image size and the margin, and suggests a reboot or stopping optional services. Ready jobs expire after 30 minutes.
- Waiting for the image: a full queue (ASU answers 529 above 200 queued jobs), 429, 502, 503 and 504 are retried after 30 seconds, doubling to 2 minutes, with jitter and `Retry-After`. Cached builds skip the queue limit. A queued job is polled (slower above position 20), and posted again if the server forgets it. The wait is limited to 12 hours, a started build to 15 minutes. A restart resumes a waiting single-device job (same request, same build id); rollout jobs stop and pause the rollout. After a wait over 5 minutes the inventory is read again and must be unchanged.
- Flashing: re-checks the live device (boot id, digests, hash, `sysupgrade -T`), then one detached `sysupgrade` command.
- Verifying: polls up to 10 minutes. After restart it checks host key, release, board, health, expected packages and config drift (review only). The package diff compares installed names, so a same-release version bump is not a removal. Outcomes: `done`, `done_with_warnings`, `needs_attention`.
- Rollout resume (`POST /api/firmware/rollouts/{id}/resume`, admin): refused while a device is mid-job, needs attention, or was stopped after a flash may have been sent.
- Restart test: `scripts/openwrt-vm-flash-test.sh` (manual workflow, QEMU x86-64). Not a hardware test.
- Choosing the image: x86, armsr and loongarch take `combined-efi` or `combined` by `/sys/firmware/efi`; other targets take `sysupgrade`, else the one non-factory type (`sdcard`). The file system must match the device's `rootfs_type`. Unknown or ambiguous is a plan blocker, and the job picks again from the build answer. `sysupgrade -T` still runs.
- No radio: `/sys/class/ieee80211` is empty and the wireless config has no `wifi-device`. `ubus call network.wireless status` is not used for this (it can fail with "Not found").
- Build image check: the ASU manifest is compared with the device inventory. Blocks on a missing package manager, dropbear, core packages, uhttpd or LuCI, wpad or hostapd, or any kmod. Other losses are warnings. An ABI-version rename counts as present when the base name is in the image.

### Device config backup (Phase 0)

`sysupgrade -b -` captured with a 4 MiB cap and a keyed digest, then encrypted. Download needs password re-entry. Restore needs the password and the typed name. A restore-lockout preflight checks `authorized_keys` and the host key fingerprint.

### Restore

Restore rewrites `rc.local`, hotplug scripts, `authorized_keys` and `/etc/shadow`, so it runs under the rules above and only for captured archives. A safety backup of the running config is taken (and pinned until the restore is verified) before upload; a device that cannot be backed up is not restored. After reboot `restore_health.go` polls up to 2 min: expected radios up, dnsmasq running, internet no worse than the probe taken before (audit W4).

### Package sources and installs

- Package sources (`/api/package-sources`): `.ipk` and `.apk` metadata read without extraction. Download only from GitHub release links (public address, size and time capped). A source is pending for one hour and is confirmed by repeating the SHA-256. Scripts run as root and are shown to the admin in full.
- After a flash, the inventory replaces the stored release line, so the device list and the update notice (cache dropped on change) show the new release. Migration 134 repairs lines left stale.
- Feed install by name (`POST /api/devices/{id}/feed-packages/install`, `package_feed_install.go`): admin, typed device name, 1-10 names matching a strict pattern, `om_guard` (space, memory, fresh feed, simulation; refuses any upgrade, replace or removal) then `opkg install`/`apk add`. Audited. The device's package list is read again and stored as the newest firmware inventory row, so the Firmware page lists the new packages at once.
- Installing a package source (`POST /api/devices/{id}/package-installs`): preflight (format, arch, flash, RAM, dependencies, no downgrade of shipped packages). The file is uploaded to `/tmp/.om-pkg`, hash checked, then one fixed `opkg install` or `apk add --no-network --allow-untrusted`. Verified from the device package list.
- Removal (`POST /api/devices/{id}/package-removals`): only user-installed packages. Refuses kernel, management, network and security packages. apk checks dependencies first. Installs and removals store the verifying read as the newest firmware inventory row (`ingestManifestAndInventory`), so the page never lists a removed package.

### Package updates

Check-for-update asks GitHub for a newer tag and works out the link. It never downloads or registers anything by itself.

### Reinstalling everything that is missing

After a flash, one batch reinstalls the candidates. Max 20, stops at the first failure, no retry. Each install needs the typed device name and acknowledgement that scripts run as root.

### Desired package sets (Phase 5a-5b)

Immutable numbered revisions per device. Editing changes the next plan only. Core packages cannot be removed. Sources are pinned or latest-tracking. Each plan snapshots the set.

### Campaigns (Phase 3, 6a-6d)

- 6a: draft campaigns with membership, metadata only.
- 6b: server-computed preview, one digest per plan. Warning-free required.
- 6c: hardware qualification, append-only. VMs and containers never qualify. Expires after 365 days. Exact board, model and release match.
- 6d: canary, then batches. Max 2 concurrent. One device canary by default. Each batch is acknowledged. Any problem pauses the campaign.

### Full Wi-Fi package upgrade (R1b)

Replaces the basic `wpad` build on one AP with the full build of the same TLS flavour. Typed, admin-only, per-AP job. Never automatic. No package name comes from a request.

- Allowlist: `wpad-basic-mbedtls` to `wpad-mbedtls`; `wpad-basic-wolfssl` to `wpad-wolfssl`; `wpad-basic-openssl` to `wpad-openssl`; `wpad-mini` to `wpad-mbedtls`. Anything else is refused. Zero or several wpad packages are refused.
- opkg (24.10) is hardware-validated. apk (25.12 and later) is validated on the lab AX23. apk preview runs `apk add --simulate` and lists other packages that would upgrade.
- Preflight is read-only. Staging downloads to `/tmp/.om-wifi-pkg`. Needs 4 MiB free in `/tmp` with both sets staged.
- The swap runs detached (`setsid`) from a fixed template. Read-back checks radios up, one `hostapd.*` ubus object per AP, and `bss_transition_request`. OpenManage repeats the read-back on its own.
- Rollback on failure: remove the new package, reinstall the staged old one. The exact installed build is preferred. If it left the feed (feed carries a newer build for the same release; device already on the latest firmware), the feed's current build of the same package plus any dependency the device lacks is staged instead, with a warning check. No other package is upgraded alone. Refused only if the feed has no build of that package. Outcomes: `done`, `rolled_back`, `failed`, `cancelled`.
- Uplink refusal heuristic: refuses if an AP reaches the router over Wi-Fi (sta, mesh, adhoc, WDS), if there is no default route, or if the default route is wireless. Errs toward refusing.
- Start needs the admin, the exact device name, `apply_now` and acknowledgement that Wi-Fi restarts. Audit `device.wifi_package_upgrade` records ids and flags only.
- Cancel only before the swap starts. A server restart marks the job failed with a note to check the device.

## Open work

| id | item | needs |
| --- | --- | --- |
| F1 | Verify images against release `sha256sums` and `usign` signatures | Pinned OpenWrt keys. Stock images rely on HTTPS and the build server's hash today |
| F2 | Check whether `opkg install` of a local `.ipk` is signature-checked | Lab run |
| F3 | Confirm the ASU `defaults` (uci-defaults) field | ASU API docs |
| F4 | Feed-origin detection against the official index | Part of the upgrade plan step (partly done) |
| F5 | Self-hosted ASU mode (`scripts/asu-server-setup.sh`) | Spec only. Test extra-feed support first; apk-format feeds reported incomplete |
| F6 | Phase 6e: campaign UI, audit, integration tests | Build |
| F7 | Restore from an uploaded archive | Own review; not allowed today |
| F8 | Encrypted download with a passphrase (planned age or scrypt) | Build |
| F9 | Drift reporting against the desired set; device groups and inheritance | Deferred |
| F10 | R1b: opkg command shapes on a real 24.10 device; read-back of 150 s can roll back a DFS swap that worked (weather-radar channels need 10 min) | Run on a spare AP first |
| F11 | Owner questions: third-party packages besides `luci-theme-fluent`; first devices; dual-partition devices | Owner answer |

## Decisions

- Firmware never runs unattended on a fleet. Qualification comes first (6c).
- Package sources are installed only from admin-confirmed GitHub release links or uploads.
- The R1b allowlist is the only way a shipped package changes.
