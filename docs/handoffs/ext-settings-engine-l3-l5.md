# Tasks for an outside agent, round 10: settings engine L3 and L5 (2026-11-24)

Rules, report format: [ext-cleanup-ui-finish-round9.md](ext-cleanup-ui-finish-round9.md) header and [ext-ui-leftovers.md](ext-ui-leftovers.md) "Rules for this round". Draft PRs against `main`, `[ext]` title, branches `ext/<function>`, one PR per area, one commit per task, Claude queues CI (`ci-go`) and fixes CI/conflicts. Do not touch firmware, backup/restore, `.github/`, `go.mod`, lockfiles, `LICENSE`. Stop if an open PR touches the same file (`gh pr list --state all --limit 40`).

Spec: [settings-full.md](../settings-full.md) sections 5, 6, 7 (Phase 1) and the Nov-24 design in #787. Docs in place, same PR: settings-full.md, [ui.md](../ui.md), [ui-redesign.md](../ui-redesign.md), [device-data.md](../device-data.md), `plan.md` one line.

Hard rules: no client disconnect without opt-in ack; existing SSIDs and passwords unchanged; RADIUS off; editor refuses DFS; no hardcoded IPs or SSIDs; no GPL, no CDN. No device writes in tests (fixtures and Docker lab only). L4 (`managementImpact`) is NOT in this round: Claude does it with an Opus review.

## PR A. L3: section ops. Branch `ext/settings-section-ops`

- Where: `cmd/openmanage/config_change_batch.go` (limits `:20-21`), `config_changes.go` (`opUCIAdd`, `opUCIDelete`), `settings_undo.go`, `web/src/types.ts`.
- Fix: batch ops `add_section`, `delete_section`, `reorder`. Sections addressed by real id (`cfgXXXXXX`), never `@type[n]`, because deleting an anonymous section shifts later indices. Limits 64 sections, 16 ops. Each op has an inverse for Undo. Typed ops only; the browser never sends shell text. Empty batches refused before apply.
- Tests: plan and inverse per op; delete the middle of three anonymous rules and the right one goes; limits; stale id refused.
- Lab (Docker, not a real device): add then undo a firewall rule.
- Done when: unit tests pass, no UI change, `api.md` updated.

## PR B. L5: sealed path for any secret option. Branch `ext/settings-secret-change`

- Where: `wifi_secret.go` becomes `secret_change.go` (generalise, keep Wi-Fi behaviour identical), one additive migration, `WifiPassphraseCard.tsx` unchanged in look.
- Fix: any secret option (PPPoE password, WireGuard key, DDNS, 802.11r key, RADIUS-ready fields kept disabled, TLS key, SNMP) goes through the sealed path: sealed at rest, wiped on every end state (applied, failed, undone, expired), never in a response, audit row or log; only a digest in `secret_changes`.
- Tests: DB tests for wipe on every end state and startup recovery; raw-bytes test that no secret appears in response, audit or log; existing Wi-Fi tests pass unchanged.
- Done when: all pass, `device-data.md` bucket updated.

## Report

Per PR: commits, test output, "Differs from design" list (empty is fine). Ask in the PR, not the chat.
