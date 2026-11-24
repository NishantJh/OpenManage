# Lab retest: auto channel (R9) and nrsyncd (2026-11-24)

Instance: main `0fafb0f4`, Docker on the Claude host VM (:8095, own Postgres 17), enrolled with the lab key after checking the host-key fingerprint. Device: lab AX23 192.168.2.3, OpenWrt 25.12.6, kernel 6.12.112, `wpad-basic-mbedtls`, usteer 2025.10.04, country PA. radio0 2.4 GHz `auto` (on ch 13), radio1 5 GHz ch 48 HE80 (on air ch 44). Owner-approved writes on the AX23 only. `uci export` saved before; compared after each test.

## Test A: auto channel apply, rollback, revert

| Step | Result |
|---|---|
| Enable (DFS off), dry preview | radio1 "waiting", target 52 (not DFS on this device; `iw` shows no radar flag). radio0 not listed (channel auto) |
| Two real cycles (test DB `last_run_at` moved back) | Cycle 1: streak 1. Cycle 2: change 48 to 52 applied, "read back over a fresh connection, and confirmed". Air channel moved 44 to 52 in about 10 s |
| Revert via API | 52 back to 48; change 1 `reverted_at` set; revert logged as change 2 (applied) |
| `uci export` after vs before | Identical |

Not run: the 60 s rollback timer expiring. The app confirms inside the window, so it never fires. A manual unconfirmed `uci apply` to force it was not run (blocked in this session). Auto channel turned off after the test.

Observed: the plan picks 52 while the settings editor refuses 52 as DFS (static list), as noted in the item 5 report.

## Test B: nrsyncd v1.0.5

Upstream tag tarball, unpacked on the device, `scripts/install.sh --deps-auto-yes` (no `--fix-wireless`).

- Pulled `umdns` (only new package). Warned `bss_transition=1` missing on both ifaces (wpad-basic). Wrote default `/etc/config/nrsyncd`.
- Runs: `ubus` status shows 2 SSID entries assembled, 2 neighbour sets sent, no failures, no remote entries (single AP). `wireless` config unchanged during the run.
- No uninstall in upstream. Removed by hand: stop, disable, `/etc/config/nrsyncd`, `/etc/init.d/nrsyncd`, `/usr/bin/nrsyncd`, `apk del umdns`, staging dir.
- After: no nrsyncd or umdns files or process, 170 packages (same as the start), `uci export` identical to before, both SSIDs still up.

## Cleanup

Test containers, network, image and build cache removed from the VM. Nothing else changed on the AX23 or the router.
