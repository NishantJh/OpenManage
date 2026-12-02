# Lab bugs from L2-L15, handoff (2026-11-29)

Source: [lab report](../tests/lab-l2-l15-2026-11-29.md). DFS-India bugs are in [ext-dfs-india](ext-dfs-india.md), not here.

Rules: [ext-round-12](ext-round-12.md) "Base rules". One PR per slice, branch `ext/<function>`, title `[ext] LBn: ...`, draft, never self-merge. Update docs in place, `plan.md` one line. Local tests on touched packages only. Line numbers are from main 2026-11-29: re-check.

## Slices (independent, any order)

Status 2026-12-02: LB1-LB7 all still open on main (checked). Owner: DeepSeek. Suggested order: LB3, LB1, LB4, LB5, LB6, LB2, LB7 (LB3 unblocks Neon N3; LB4-LB6 block lab L11 and L12). Batch into 2 PRs max (LB1+LB2+LB7 'status and backup'; LB3-LB6 'probe, SQM, refresh store'), one commit per slice.

- **LB1 rotate-key re-keys backup digest** (severity high: old backups unrestorable).
  Where: `cmd/openmanage/rotate_key.go:51` (`device_backups.ciphertext` target only re-seals); digest is `backupDigest(key, contentDigest)` (`device_backups.go:93`), checked at `device_restore.go:266`.
  Fix: in the same transaction, decrypt each archive with the old key, recompute `info.ContentDigest`, write `digest = backupDigest(newKey, ...)` with the new ciphertext. Dry-run counts the digests. Mention in `docs/key-rotation.md`.
  Done when: test rotates a key with 2 backups, then restore passes the integrity check; dry-run output lists digests; `key-rotation.md` updated.
- **LB2 system log read returns the tail** (502 on a busy device).
  Where: `cmd/openmanage/device_status.go:29` (`statusLogOutputLimit` 128 KiB) and `:59-60` (`logread 2>/dev/null`).
  Fix: run `logread | tail -n N` on the device (N sized to stay under the limit), or keep the tail when output hits the limit; show "last N lines".
  Done when: test with a 137 KB log returns 200 with the newest lines and a "truncated" flag; no 502.
- **LB3 C3p probe sender on stock 25.12**.
  Where: `cmd/openmanage/connections_probe.go:36-47` (`portProbeSendOperation`); stock 25.12 has no `arping`, BusyBox `ping` has no `-b`, so every device reports "the frame could not be sent" (`:125-140`).
  Fix: pick one: (a) offer a one-click `arping` install (package catalog, user-confirmed, never silent); (b) send the frame another way (for example `ip neigh`/`nping` is not available, so prefer `arping`; or a raw UDP broadcast with BusyBox `nc -u` to 255.255.255.255 via `-s <br-lan ip>`). Plain message when no sender: "Install arping to use this check".
  Done when: unit tests cover all three branches; lab row L4 C3p retest finds the AX23 port; never marks `confirmed`.
- **LB4 SQM apply creates or edits the queue section**.
  Where: `cmd/openmanage/sqm.go:403-410` writes `sqm.@queue[0].*`. Stock `sqm-scripts` has a named disabled section `sqm.eth1` (or none), so the edit fails with "a setting changed after preview".
  Fix: resolve the section: use the first `queue` section (named or anonymous); if none, add one through the section-ops engine (`settings_section_ops.go`) with the same options. Preview shows "create smart queue" vs "edit".
  Done when: tests for named section, anonymous section and no section; apply reads back; undo restores byte-identical `/etc/config/sqm`.
- **LB5 refresh stores the package list**.
  Where: `cmd/openmanage/devicestate_refresh.go:45` (`readDeviceNow`) never reads installed packages, so `sqm.go:510` reports `installed:false, packages:[]` and the mesh view says Wi-Fi package unknown (blocks lab L12 wpad check).
  Fix: read `apk info`/`opkg list-installed` in the refresh, store in the typed store bucket (`docs/device-data.md`), consumers read the store only.
  Done when: refresh on a fake device fills the bucket; SQM `installed` true with sqm-scripts + kmod-sched-cake; mesh check reads the store.
- **LB6 refresh keeps the SQM speed test result**.
  Where: refresh clears the stored speed test (entity `speedtest`, `sqm.go:26`); found in lab L11.
  Fix: refresh must not touch `sqmEntitySpeed`; only a new speed test or an age limit replaces it.
  Done when: test refreshes a device and the stored result is unchanged.
- **LB7 nft counters empty on the AX23** (low, check first).
  Where: `cmd/openmanage/device_status.go:50` (`nft list counters`, iptables fallback), parse at `:459-475`; status read returned `counters: null` on the AX23.
  Fix: confirm what the AX23 prints; if fw4 has no named counters, show "no counters on this device" in plain words instead of null, or read `nft list ruleset` packet counters.
  Done when: UI shows a plain line, test with empty nft output.

## Report
`LBn: PR link, commit hash, what the lab run must check.` Claude reruns the lab rows (L3/L4/L11/L12) later, one lab run at a time.
