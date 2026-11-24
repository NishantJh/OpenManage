# Tasks for an outside agent, round 12 (2026-11-24)

Written 2026-11-24 against `main` (885280c). Only existing planned work from [settings-full](../settings-full.md) §7 (L16-L24) and leftovers of [round 9](ext-cleanup-ui-finish-round9.md). Nothing invented. Not in this round: held items (AO0+, B3, IPAM v2, C1-C9), VLAN/lab/device tests, DFS unlock, release work, L11-L15 (Neon), L19 watchcat / L11 HTTPS / L13 IGMP (DeepSeek/Neon open PRs #812-#814).

## Base rules (all tasks)

1. Read first: [AGENTS.md](../../AGENTS.md), [settings-full](../settings-full.md) (§5 safety, §7 slice), [device-data](../device-data.md). Consumers read the store only; only explicit user checks or pre-write validation touch devices.
2. Before each task: check open AND merged (last 5 days) PRs. Stop if an open PR touches the same file.
3. Branch `ext/<function>` (never "claude" in a name). Draft PR, title starts `[ext]`. Never self-merge. One PR per area, one commit per task; each commit builds and passes tests alone.
4. Docs in place, same PR: `docs/settings-full.md` slice status, `docs/ui.md` (pages), `docs/device-data.md` ("no change" is fine), `docs/api.md` for new routes, `plan.md` one line.
5. Hard rules: never disconnect clients without opt-in; SSIDs and passwords never change; RADIUS off; refuse DFS channels; WireGuard only VPN; no GPL code; no CDN; never a shell string from the browser (typed ops only).
6. Writes: preview with diff, backup, apply with 60 s rollback, fresh read-back, confirm, audit. Reads: no SSH from GET handlers.
7. UI PRs: real side-by-side mockup|build (1440 and 390, light and dark, Simple and Expert, `?stress`) in Library `designs/ui-v3/<slice>/`, empty "Differs from mockup" list. Mockup diffs fixed, not accepted.
8. Lab-gated work (any new device write): Claude runs the lab test after merge. Do not mark ready for review until guards pass locally.
9. Ask queue thread "Merge open external agent PRs" for a CI slot. Docs-only PRs need no slot.

## Task list

### T1. L22 read-only Status: logs, processes, routes (Advanced)

- Where: [settings-full](../settings-full.md) §3.1 rows "Status > Routing…", "System log", "Processes", §5.7 P4, slice L22 (§9). New read-only typed ops in `cmd/openmanage/` (follow an existing read op file for shape); device page **Status** tab (`web/src/`).
- Fix: `logread` + `dmesg` (scrubbed for secrets, size-capped, search and level filter), `ip route` and `ip -6 route`, `/proc/net/nf_conntrack` summary (no per-IP flows, that is B3), `nft list counters` or `iptables -vnL`, `ps` summary (no kill). Admin only by default; setting opens to Operator.
- Done when: Go test for scrubbing and admin-only gate; GET makes no SSH (store or a typed read op as the existing pattern does); UI screenshots mockup|build; lab read on AX23 is a Claude step.

### T2. L16 Static routes and rules (Advanced)

- Where: [settings-full](../settings-full.md) §9 L16 (UCI `network` `route`, `route6`, `rule`). Settings > Routes card in `web/src/` settings catalog.
- Fix: typed add/edit/delete of `route` and `rule` sections through the existing settings engine (L3-L5 path). Refuse a route that takes the management address or replaces the default route without a confirm card. Preview, 60 s rollback, read-back, Undo.
- Done when: unit tests for refuse cases; fake-router test for apply and undo; Simple mode hides it; docs updated.

### T3. L18 Port forwards and traffic rules (Simple "Open a port" card on router only)

- Where: [settings-full](../settings-full.md) §9 L18 (UCI `firewall` `redirect`, `rule`, `nat`, `ipset`), §5.7. Phase 3 priority (§7).
- Fix: forward list (`redirect`: name, proto, external port, internal IP and port, enabled). Refuse a forward to the router's own address or a port the router already uses. Simple: one card "Open a port for a game or camera". Expert: full list. No client block in this PR (its own follow-up).
- Done when: validator tests (refuse cases); fake-router apply and undo; `api.md` route list updated; mockup|build for the card.

### T4. L23 Diagnostics: ping, traceroute, name lookup (Advanced) and "Find this device" (Simple)

- Where: [settings-full](../settings-full.md) §9 L23, §5.7 P5. Device page **Tools** tab.
- Fix: typed ops only: `ping`, `traceroute`, `host` (IP/DNS server only). Target and args checked by regex; never a shell string. Operator allowed; rate-limit per user; target audited. "Find this device" needs the S14 LED sysfs path; do it as a second commit only if the LED path is already in the store, else skip and say so.
- Done when: Go test for arg refusal and rate limit; audit row has target; Tools tab mockup|build.

### T5. L24 Parity checklist doc (docs only, Haiku-level)

- Where: [settings-full](../settings-full.md) §1 goal and §7 L24. New file `docs/luci-parity.md`.
- Fix: list every OpenWrt 24.10 and 25.12 LuCI menu entry (Status, System, Network, Services, VPN) with the OpenManage screen or "not built" and the slice that will cover it. Use the §3.1 table as the start; verify each entry against the live LuCI menu from a lab device before ticking.
- Done when: every row has a status and slice; no row says "can be done" without a screen name; link added in `plan.md` docs map.
- Note: most rows say "not built" until T1-T4 and L17-L21 land. Do not tick them early.

### T6. Round 9 leftovers (check first, do only what is still open)

Round 9 ([ext-cleanup-ui-finish-round9](ext-cleanup-ui-finish-round9.md)) merged parts: G3 (#781), U1-U4 (#783), nrsyncd source (#757). Still to check:

- G1. C4 steps 2-3: shared Wi-Fi, template, optimize on `cmd/openmanage/fleet_run.go`, `shared_wifi.go`, `device_template.go`, `wifi_optimize_apply.go`. Move repeated reap, undo, finish and list helpers onto `fleet_run.go`. No route or JSON diff. Done when: one copy of each helper, tests unchanged, `go vet` clean.
- G2. Auto channel preview as a background run: `cmd/openmanage/auto_channel_run.go` (`previewAutoChannel` ~:729, `runAutoChannelCycle` ~:252), `handleLong` in `main.go`. POST returns run id at once; page polls. Dry run only. Done when: request under 1 s; Go test for start, poll, failed device; `api.md` updated; Vitest for the poll hook.
- G4. W5: 65 duplicate selectors in `web/src/theme.css` and `styles.css`. Done when: `node scripts/ui-dead-css.mjs` clean; before and after screenshots pixel-equal on Home, Devices, Wi-Fi, Map, Settings at 1440 and 390, light and dark.

  **Coordinator: W5 is open and needs your decision (checked 2026-11-24).** Findings from the code, not the doc: 36 selector names appear in both files, not 65, and they include base element rules (`body`, `*`, `a`, `h1`-`h3`, `table`, `td`, `summary`, `label`, `textarea`, `warning`, `error`, `notice`) plus shell rules (`topbar`, `sidebar`, `mobile-nav`). `theme.css` is documented as "a later-loaded visual layer" (`development.md`), and the deep-dive review names the cascade inversion as intended; moving colour/typography rules into `styles.css` can change pages beyond the five the done-when covers. Second conflict: `ui-dead-css.mjs` reports `m-press`, `m-lift` and `m-shimmer` as dead, but `docs/ui.md` documents them as the motion kit, so "clean" cannot be reached without deleting documented API. A deterministic screenshot harness exists (fixed clock, paused motion, five routes x 1440/390 x light/dark, two runs identical) and Playwright 1.63.0 plus Chromium are installed under `%LOCALAPPDATA%\Temp\opencode\pw`; a merge helper is written but only dry-run. Nothing under `web/` was changed. Options for the owner: (a) full 36-selector merge with the pixel gate extended to every guard route, (b) keep the layering and close W5 with a note, (c) merge only selectors with no cascade risk. Do not merge base element rules blind. Also: the layout guard reports 4 baseline findings that no longer happen, so `scripts/ui-layout-baseline.txt` can shrink by four lines.

Agent: run `gh pr list --state all` style checks (or GitHub search) and skip any item already merged; say so in the PR body.

### T7. Docs upkeep (one small docs commit)

- `docs/reviews/error-strings.md`: add a line that it is a hand audit, not generated (no generator exists).
- Link `docs/ideas/forum-ideas.md` from the docs map in `plan.md` (only if not already linked).
- Delete finished briefs only after confirming their rounds are merged: `docs/handoffs/glm-tasks.md` and round 3/4 briefs. Keep the durable rules, moved into `docs/development.md`.

## Order

T5 and T7 can go first (docs). Then T1, T2 and T3 (one PR each; T3 touches firewall, so do after T2 is merged to avoid a conflict in the settings catalog). T4 after T1. T6 items as their own PR, one per file area.

## Report

Per task: branch, PR number, commit hash, screenshot folder (UI), guard output lines, "Differs from mockup" list (empty), and what was checked as already merged for T6.
