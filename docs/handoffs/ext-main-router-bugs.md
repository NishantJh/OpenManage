# Ext handoff: main router day bugs (2026-11-24)

Source: [docs/tests/main-router-2026-11-24.md](../tests/main-router-2026-11-24.md) (Findings section).
Two real bugs only. Guest DNS on port 53 is BY DESIGN (53 forwards to dnsmasq on 54). Do not touch it.

Base rules: read docs/ui.md, docs/ui-redesign.md, docs/device-data.md before coding. Branch `ext/main-router-bugs`. Draft PR titled "[ext] ...". Never self-merge. Update docs in place. One commit per bug. Store-only consumers (read the store, not raw device output). Guards must pass. No "claude" in branch names.

## Bug 1: Usage rows appear ~5 min late

What he saw: Usage page shows nothing until the second poll, about 5-6 min after enrol.

Where (verified in repo, line numbers approximate):
- `cmd/openmanage/usage.go:27` `usageEvery = 5 * time.Minute`
- `cmd/openmanage/usage.go:~208-230` `applyUsage`: first read of an interface only stores the baseline. No row is written until a second read gives a delta.
- `cmd/openmanage/usage.go:~288` `pollUsage` marks the poll time before the read.

Root cause: by design, a delta needs two reads. The first hourly row therefore waits one full `usageEvery` interval.

Fix (pick the smaller one, state which in the PR):
1. Schedule the 2nd poll sooner: a device with no baseline (or fewer than 2 reads) is due after ~60 s, then back to 5 min. Keep `usageEvery` for steady state.
2. Usage page empty state: show "Collecting. First hour appears after the next reading (about 1-5 min)." when the device has a baseline but no hourly row.

Tests:
- Unit: `due()` returns true ~60 s after the first read when no second read exists; false after it has 2 reads.
- Unit: empty-state text shown only when baseline exists and no rows.

Done when: fresh enrol gives a second read within ~60 s in the test instance, and the Usage page explains the wait. Docs: docs/ui.md (Usage empty state), docs/bandwidth.md (poll cadence).

## Bug 2: IPAM reservation undo needs a second apply

What he saw: Undo on an applied reservation returns a REMOVE preview. Nothing is removed until a second Apply click. A plain undo call is not enough. First try with an `admin_password` body also got a generic "invalid request".

Where:
- `cmd/openmanage/reservation_undo.go:98` `undoDHCPReservation` (POST `/api/devices/{id}/dhcp-reservation-changes/{change}/undo`). It returns a preview; the apply is a separate call.
- `cmd/openmanage/reservation_undo.go:12-22` comment says the undo goes through the same preview and client-impact gate.
- Web: the Undo button in the IPAM reservation section (find with `grep -rn "dhcp-reservation-changes" web/src`).

Root cause (guess): the undo button calls preview only; the UI does not chain the apply.

Fix:
- UI: Undo runs preview, shows its warnings and diff, and applies on one confirm click. Label the button "Undo" and show the remove diff in the same dialog.
- Keep the client-impact preview gate. Do NOT skip preview to make it one call.
- API: keep response shape. Add nothing that bypasses the 60 s device-side auto-rollback.
- Also return a clear error for a body the endpoint does not take (not "invalid request"), e.g. "this endpoint takes no body".

Tests:
- Go: undo of an applied A1-style reservation yields remove preview; applying it removes the host section; second undo refused ("already undone").
- Web: Undo click leads to one confirm, then section gone (Vitest).

Done when: one Undo click plus one confirm removes the reservation on the test instance, and the router config matches the pre-change backup (`uci export dhcp`).

## Shared checks
- `go test ./cmd/openmanage/...` on touched packages.
- `npm run lint` and Vitest in web/ if web touched.
- UI PR rule: side-by-side mockup|build for the Undo dialog (1440 + 390, light + dark, Simple + Expert) in designs/ui-v3/ipam-undo/ and an empty "Differs from mockup" list.
- Lab: ONE lab run at a time. Ask the coordinator first. No device writes without approval. Test instance on VM only, never production.

## Pointer for Nishant
Give the ext agent: "Read docs/handoffs/ext-main-router-bugs.md. Open branch ext/main-router-bugs, draft [ext] PR."
