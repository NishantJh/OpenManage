# Full Wi-Fi package upgrade (plan.md R1b)

Replaces the basic `wpad` build on one access point with the full build of the same TLS flavour, so 802.11v (BSS transition) works. It is a typed, administrator-only, per-AP job. It never runs automatically and no package name comes from a request.

Code: `cmd/openmanage/wifi_package_upgrade.go` (fixed vocabulary), `wifi_package_upgrade_run.go` (SSH driver), `wifi_package_upgrade_api.go` (HTTP and storage). Migration `037_wifi_package_upgrades.sql` (additive; dropping it later loses job history only).

## Allowlist

Only these pairs exist (installed -> replacement). Anything else is refused.

| installed | replaced by |
| --- | --- |
| `wpad-basic-mbedtls` | `wpad-mbedtls` |
| `wpad-basic-wolfssl` | `wpad-wolfssl` |
| `wpad-basic-openssl` | `wpad-openssl` |
| `wpad-mini` | `wpad-mbedtls` (mini has no TLS library, so the default is used) |

Already-full builds are reported as nothing to do. Zero or several wpad packages installed is refused.

## opkg and apk

opkg (OpenWrt 24.10) is hardware-validated. apk (25.12 and later, apk-tools 3.0.5) is built but **not yet validated on hardware** (plan.md Section 4); the AX23 already runs a full `wpad-openssl`, so it cannot exercise the swap without first being put on a basic build. Differences:

- Staging: `apk fetch --recursive` for the full build, then files for packages the device already has at that version are deleted (using `/lib/apk/db/installed`); the old build is fetched alone at its installed version. Files are named `<name>_<version>.apk`. `apk fetch` checks each package against the signed index.
- Swap: one `apk add --no-network --allow-untrusted <staged files> '!<old>'` transaction, so nothing the new build needs (`hostapd-common`) is removed on the way. `--allow-untrusted` is needed because OpenWrt signs the index, not each package; the staged files are checked against hashes recorded at staging before the script runs.
- apk pins a local file in `/etc/apk/world` by checksum (`name><hash`), which would block later upgrades, so the script rewrites those entries to the bare name and deletes the leftover `!name` line.
- Rollback is the same transaction in reverse from the staged old build.

## Flow

1. **Preflight (read-only).** Inventory plus a fixed probe: installed wpad and version, uplink, Wi-Fi state, free flash and `/tmp`. Used by `GET /api/devices/{id}/wifi-package` and again by the job.
2. **Stage, changing nothing.** Into `/tmp/.om-wifi-pkg/{new,old}`: the full package with the dependencies that are not installed yet, and the exact installed version of the current package. opkg-lede saves `--download-only` and `download` results in the current directory (`--tmp-dir` is only its scratch directory, removed on exit), so each command first changes into its staging directory. The new set uses `opkg --download-only install`, which checks the signed list and each file's hash. The old set uses `opkg download`, which checks no hash, so its SHA-256 must appear in a list under `/var/opkg-lists`. `install --force-reinstall` is never used: opkg would remove the installed package first, even with `--download-only`. Every downloaded file must be the full package, or an installed package at its installed version; if the feed no longer offers the installed version, the job stops. Hashes of the staged files are recorded.
3. **Space.** Before download, floors: 4 MiB flash, 8 MiB `/tmp`. After staging, exact: flash needs `3 x (new + old) + 2 MiB` (3 x is a conservative estimate of installed size from package file size; both sets are counted so a rollback also fits), and `/tmp` must still have 4 MiB free with both sets staged.
4. **Swap, detached.** A script rendered from a fixed template (package names only from the allowlist) is written to the staging directory and started with `setsid`, so an SSH drop cannot interrupt it. It re-checks the staged hashes, removes the old package (`opkg remove --force-depends`, which leaves its dependencies installed), installs from the staged files only (`opkg install` with local paths; opkg prefers files given by hand, and every missing dependency is staged), restarts wpad and reloads Wi-Fi, then waits up to about 150 s for the read-back (long enough for a DFS channel availability check). OpenManage polls the script's status file over fresh connections.
5. **Read-back.** Wi-Fi radios up at least as many as before, one `hostapd.*` ubus object per AP interface, and each offering the `bss_transition_request` ubus method (OpenWrt's hostapd registers it only when built with `CONFIG_WNM`, which the full builds set and the basic and mini builds do not). OpenManage also repeats this, and checks the inventory (new package present, old gone), independently of the script's own verdict.
6. **Rollback.** If the swap or the read-back fails, the script removes the new package and reinstalls the staged old files. If the script said `ok` but OpenManage's own read-back disagrees, OpenManage removes the status file and starts the same script in `rollback` mode. Outcomes: `done`, `rolled_back`, `failed` (including a failed rollback or an unconfirmed state, where the staged files are kept until reboot), `cancelled`.

Decision logic is the pure function `wifiUpgradeDecision`; the script is tested by executing it against stub package managers.

## Uplink refusal (heuristic)

Wi-Fi restarts, so an AP that reaches the router over Wi-Fi would be cut off. Refused when any of these hold, using live state:

- an enabled `wifi-iface` in `sta`, `mesh` or `adhoc` mode, or an `ap` with `wds '1'` (from `uci show wireless`);
- no default route;
- the default route leaves through a wireless interface;
- the default route leaves through a bridge with no wired member port.

It errs on the side of refusing. An AP with a wired uplink that also has a Wi-Fi client or mesh interface is refused too.

## Safety and operations

- Start needs the admin role, the exact device name, `apply_now` and an acknowledgement that Wi-Fi restarts. Audited as `device.wifi_package_upgrade` (upgrade id and flags only; no package output). One job per device, blocked while a restore, config change, firmware upgrade or other package job runs, and it blocks them.
- Package-manager output is discarded; stored checks hold fixed text. Staging is bounded by per-command timeouts and a 20 minute job limit. Cancel works only before the swap starts (`swap_started_at`); afterwards the on-device script owns the outcome.
- Network reached: the AP's package feeds (during staging only, from the AP itself) and the AP over SSH.
- If the server restarts mid-job the record is marked failed with a pointer to check the device; the script finishes or rolls back by itself.
- Rollback of this feature: the table can be left in place. On a device, a failed rollback needs the staged files in `/tmp/.om-wifi-pkg` (lost on reboot) or a configuration backup and a package reinstall; wired SSH is unaffected.

## Not yet qualified

The opkg command shapes and the ubus method used for the read-back were checked against the opkg-lede and hostapd sources OpenWrt 24.10 builds, but have not been run on a real 24.10 device. The read-back waits about 150 s because a 5 GHz radio on a DFS channel listens for at least 60 s before it transmits; a weather-radar channel (10 min check) can still exceed it and roll back a swap that worked. Run it on a spare AP first. A wrong shape fails safe at staging (nothing changed).
