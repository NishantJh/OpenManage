# Tasks for DeepSeek v4.1 Flash, round 1: IPAM v2 P3-P10 and connections C2-C9 (2026-11-24)

Rules, report format and PR hygiene: [ext-settings-engine-l3-l5.md](ext-settings-engine-l3-l5.md) header, plus [ext-ui-leftovers.md](ext-ui-leftovers.md) "Rules for this round". One PR per task, one commit per task. Branch `ext/<function>`, draft, title starts `[ext]`. Never self-merge; Claude reviews and merges. Take tasks in the order below; start the next only after the previous PR is merged or Claude says go.

UI PRs need real before | after side-by-sides at 1440 and 390, light and dark, Simple and Expert, in the PR body with a "Differs from design" list (empty is fine). Docs in place (never appended), same PR: the feature doc below, [ui.md](../ui.md), [ui-redesign.md](../ui-redesign.md), [device-data.md](../device-data.md), `plan.md` one line.

Hard rules: no client disconnect without opt-in ack; SSIDs and passwords untouched; RADIUS off; no hardcoded IPs or SSIDs; no GPL, no CDN; plain words for casual users (no UCI names in Simple); every device fact goes through the typed store ([device-data.md](../device-data.md)); Postgres 17 only; no device write without the existing backup + rollback path. Read-only tasks first. P1 and P2 are already merged (#803, #801).

## Part 1. IPAM v2 (spec: [addresses.md](../addresses.md) "Part 0" table)

Do not touch P9 (real-router checks; Claude does those in the lab).

1. **P3** Save Skip (forever, per item) and Later (7 days) per user in "Check my addresses"; "Show skipped" link. Branch `ext/ipam-skip-later`. Done when: a skipped card stays gone after restart; Later returns after 7 days (time injected in tests).
2. **P4** Undo for a manual pool change in Recent changes, same as reservations (stored old start/limit, stale check refuses if the pool moved). Branch `ext/ipam-pool-undo`. Done when: undo restores old numbers on the fake router; stale case shows a plain reason.
3. **P10** Key items by UCI section id everywhere so duplicate identical host sections stay separate. Branch `ext/ipam-section-id-keys`. Done when: two identical host sections both fix independently in a test.
4. **P7** Change preview for admins shows device name and what they will notice; read-only roles keep address-only text. Branch `ext/ipam-preview-names`. Done when: both role texts are tested.
5. **P8** "Probably fixed" label with a one-line why; no action taken from the guess alone. Branch `ext/ipam-fixed-doubt`. Done when: a sleeping phone is not shown as fixed.
6. **P5** One "Let OpenManage tidy addresses" card: three plain tickboxes, each with what it does and never does, one shared log with undo. No behaviour change. Branch `ext/ipam-auto-card`.
7. **P6** Simple mode shows Overview and Addresses only; the other tabs under "More". Hide, never remove. Branch `ext/ipam-simple-tabs`.

## Part 2. Connections (spec: [connections.md](../connections.md) section 5 slices)

Order: C2, C3, C5 (backend part), C6, C8, C9, then C4, C7a-d. Skip C3p (active probe) until Claude says go. Each slice's "Done when" is the Tests column in section 5.

8. **C2** Pure `connections` package, resolver rules 1-7, table tests with the C0 fixtures. Branch `ext/connections-resolver`.
9. **C3** Polls write evidence; `/api/network/links`; `links` in network-state; restart keeps links; no extra SSH reads. Branch `ext/connections-feed`.
10. **C5** Ask cards (attention source + Network page card), answers call `setLink`, "I don't know" snoozes, answer audited. Branch `ext/connections-ask-cards`.
11. **C6** Writers: wiring card picks a switch from a list, switch form gets "plugged into", Add-AP wizard optional step. Branch `ext/connections-writers`.
12. **C8** Persist wired attachment; Map, IPAM, Usage show "plugged into" or "behind switch, port unknown". Branch `ext/connections-wired-clients`.
13. **C9** `device_facts` table + MAC; readers move over. Branch `ext/connections-device-facts`.
14. **C4** Topology UI reads links; fixtures draw as wired. Branch `ext/connections-topology-ui`.
15. **C7a-d** Readers (Usage, VLAN plan/path/AP apply, mesh check, roaming) read the module; delete their private rules; one PR each.

Any migration: next free number, additive only. Ask in the PR, not the chat.

## Report

Per PR: commits, test output (Go tests for the touched package, `tsc -b`, Vitest, `npm run format`), screenshots path, "Differs from design" list.
