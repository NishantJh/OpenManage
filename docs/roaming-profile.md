# Wi-Fi roaming profile

Status: R1 implemented, awaiting review (plan.md Section 12). The Configuration page has a "Roaming profile" panel under the roaming check. It turns on the standard roaming helpers for one SSID on every access point that offers it, with a backup and one-click undo.

## What it sets

Per access-point `wifi-iface` section that offers the chosen SSID (access-point mode, not disabled):

| Option | Value | Why |
| --- | --- | --- |
| `ieee80211r` | `1` | 802.11r fast transition |
| `mobility_domain` | same four hex characters everywhere | clients can only fast-roam inside one domain |
| `ft_over_ds` | `0` | over-the-air fast transition; the more widely compatible mode |
| `ft_psk_generate_local` | `1` (PSK networks only) | derives the keys on each AP, so no r0kh/r1kh lists are needed |
| `ieee80211k` | `1` | neighbour reports (OpenWrt also enables the RRM neighbour and beacon reports) |
| `bss_transition` | `1` (full hostapd only) | 802.11v BSS transition. There is no `ieee80211v` option |

Options already at the wanted value are left alone. AP-side minimum-signal kicks (`rssi_reject_assoc_rssi`) are not offered: sources report sticky clients and reconnect loops.

Mobility domain: if every section being changed already shares one explicit domain it is kept; otherwise the OpenWrt default is used, the first four hex characters of `md5(ssid + "\n")` (`echo "$ssid" | md5sum | head -c 4`), so access points that relied on the default do not change. The preview shows it.

## Which access points qualify

- Security must be a personal-passphrase mode: `psk`, `psk2`, `psk-mixed`, `sae`, `sae-mixed` (with `+cipher` suffixes). Enterprise (EAP) fast roaming needs key holders and is refused. For SAE networks `ft_psk_generate_local` is not set (hostapd.sh defaults it to 0 for `sae`, and derives the keys from the network key).
- The installed hostapd/wpad package is read live from the access point in the same verified SSH session as its configuration (one extra read-only inventory command), never from a stored firmware inventory:
  - full (`wpad-openssl|wolfssl|mbedtls`, `hostapd-*` equivalents, `wpad-mesh-*`): 802.11r, k and v.
  - basic (`wpad-basic-*`, `hostapd-basic-*`): 802.11r and k. These builds have `CONFIG_IEEE80211R` but not WNM, so 802.11v is not set and the preview says so.
  - mini (`wpad-mini`, `hostapd-mini`): no fast roaming. Skipped.
  - unknown, no wpad/hostapd installed, or an unreadable package list: skipped, with the live reason.
- Where a better package would unlock options, the preview entry carries `package_upgrade` (`from`, `to`, `unlocks`), for example `wpad-basic-mbedtls` to `wpad-mbedtls` unlocking `bss_transition`, and the UI says installing it will be offered in a later update. The preview also shows the same live read's free flash and available RAM (which backs `/tmp`). The package swap itself is not part of R1; it is a separate staged phase (R1b).

## Roaming check

`GET /api/wifi/roaming-check` compares each device's latest saved snapshot. "Check again" uses `POST /api/wifi/roaming-check/refresh`, which reads `uci export wireless` live from every enrolled device (three at a time, 20 second budget) and stores nothing: no snapshot, drift entry or history. The report says `live: true`, `checked_at`, `live_devices`, and `stale_devices` (`device_name` and `captured_at`, or null when no snapshot exists). A device that cannot be read keeps its last saved snapshot and is named in `stale_devices`, so the page never silently mixes live and saved data. The initial page load and the roaming-profile network picker still use saved snapshots, which is why both views say so.

## Flow

1. Preview (`POST /api/wifi/roaming-profile/preview`, returns 202): in the background every enrolled device is read over verified SSH (live `uci export`, 4 at a time, 5 minute budget) and membership is decided from the live configuration, so an AP that started offering the SSID after its last snapshot is included. Snapshots only fill the SSID picker. The result is compared, one ordinary settings-batch preview per access point is stored with its own base-version check, plus one run row holding the plan and the backup of every changed option (old value or "absent"). Nothing is changed. The batches are stored unacknowledged. A device that could not be read is listed as `unreadable` with a warning, and Apply is blocked until a new preview reads it.
2. One tickbox: "each access point's Wi-Fi restarts briefly and devices reconnect". Apply records the acknowledgement on the batches and starts the run.
3. Apply runs in the background, strictly one access point at a time through the existing batch engine: rpcd session, staged UCI, apply with the 60 s rollback, read-back over a fresh SSH connection, confirm, audit. The first failed or rolled-back access point stops the run; later ones are marked not changed and the result lists which were. If an access point changed after the preview, its batch fails without staging anything and the run stops.
4. Undo (`POST /api/wifi/roaming-profile/{run}/undo`) rereads each changed access point, restores the backed-up values and deletes options that were absent, with the same sequential rule, and is recorded as a separate `undo` run. Options someone changed after the apply are flagged in the run warnings and still restored. An older run cannot be undone while a newer active run for the same SSID exists. Undo also prepares in the background; if an access point cannot be reached the undo run ends failed before anything changes. If the 45 minute run limit ends a run between access points, it finishes as partial (or failed if none changed) and the rest are marked not changed.

Only one roaming run can be applying at a time (a partial unique index); a run interrupted by a restart is marked failed after 50 minutes and each access point's own rollback timer has already restored it.

## Option deletion

The settings batch engine now accepts `remove: true` on a change for fields marked removable (only the roaming options). It stages rpcd `uci delete` with `{config, section, option}` using the fixed `uci_delete` operation (rpcd's `rpc_uci_delete` deletes the named option and returns not-found when it is absent, so a removal is only accepted for an option present at preview and rechecked just before applying). Read-back requires the option to be absent. Setting an empty value is never used.

## Risks

- Some older or IoT devices fail to connect when 802.11r is on. Keep a separate non-roaming SSID for them if needed. The preview always shows this warning.
- Each access point restarts its Wi-Fi once; clients on it reconnect.
- Access points skipped by the profile keep their old settings, so moving between them and the others is a normal reconnect.
- Rollback of the migration: `roaming_profile_runs` is additive; older app versions never read it. Dropping it loses only the history and undo backups, not device configuration. A batch row with `remove: true` read by an older app version fails its validation and is not applied.

## Sources

OpenWrt 24.10 `package/network/config/wifi-scripts/files/lib/netifd/hostapd.sh` (UCI options, defaults, FT key derivation) and the `package/network/services/hostapd` Makefile and build configs (`wpad-basic*`: `CONFIG_IEEE80211R` without WNM; full builds: both; `*-mini`: neither). rpcd `uci.c` for `delete` semantics. Network targets: only enrolled devices that carry the SSID, over SSH port 22 with the pinned host key.
