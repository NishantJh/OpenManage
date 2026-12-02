# Tasks for DeepSeek v4.1 Flash, launch round (2026-11-25)

Written against `main` (fcee1e5). Only planned work with a spec; nothing invented. Full settings (LuCI parity L0-L24) is **paused** by the owner: do not start any settings-full slice. Round 1 (IPAM P3-P10, C2-C9) is merged. Rules and PR hygiene: [ext-round-12.md](ext-round-12.md) "Base rules" 1-9 and [ext-go-test-speed.md](ext-go-test-speed.md) rules 1-7 apply, plus the list below.

Status 2026-12-02: D1 phases 1-2 merged (#894); phases 3-4 are post-v1, do not start. D2, D3 (QS1, QS2) and D4 (C3p) merged. Remaining DeepSeek work for v1: LB1-LB7 in [ext-lab-bugs-2026-11-29](ext-lab-bugs-2026-11-29.md).

## Extra rules
1. Check open AND merged (last 5 days) PRs before each task. Stop if an open PR touches the same file.
2. Branch `ext/<function>`, draft, title `[ext] ...`, never self-merge, never mark ready, one PR per task, one commit per step. Ask the "Merge open external agent PRs" thread for a CI slot only after local gates pass.
3. Local gates (each red CI run costs ~20 min): `gofmt -l`, `go vet ./...`, full `go test ./cmd/openmanage/...` with local Postgres 16 (`OPENMANAGE_TEST_DATABASE_URL`, empty `cmd/openmanage/web/dist/index.html`; restart Postgres if tests fail at 0.00 s), staticcheck, deadcode (`.deadcode-allow`). Semgrep: use `var x string`, not `x := ""` then `x == ""`. gosec: no `InsecureSkipVerify` without a pinned fingerprint and `#nosec` reason. Do not chain `go test | tail && git push`.
4. Docs in place, same PR (never appended): the feature doc, `docs/api.md` for routes, `docs/device-data.md` for new stored data, `docs/ui.md` if a page changes, `plan.md` one line.
5. Hard rules: no client disconnect; SSIDs and passwords untouched; no secret or raw MAC in logs, audit or records (MACs keyed-hashed, full MAC admin only); typed ops only, never a shell string from the browser; reads go through the typed store; every device write uses preview, backup, 60 s rollback, read-back, audit. Never touch `.github/`, `go.mod`, `LICENSE`, migrations already merged.
6. Lab proof is Claude's step after merge. Say in the PR body what the lab run must check.

## D1. Go test speed: finish phase 1, then phase 2
- Spec: [ext-go-test-speed.md](ext-go-test-speed.md) phases 1-2. Phase 1 partly merged (#834: firmware cancel, first-run setup, login, package reinstall). Re-measure with `go test -json` first and do only what is still slow.
- Still slow, from the spec: the IPAM auto and reservation tests (`ipam_auto_db_test.go`, `ipam_auto_test.go:198`, `ipam_stale_auto_test.go`, `dhcp_reservation_run_test.go`), about 150 s of the 354 s. Make each fixed wait a package var or struct field with the real default; tests set it small. Shipped defaults unchanged (show the diff of default values).
- Then phase 2: `t.Parallel()` on pure tests first, then private-schema DB tests; tests that set a package global stay serial or move the global into `app`. Stable under `go test -race -count=3 -shuffle=on`.
- Done when: each previously slow test under 1 s; full suite under about 190 s after phase 1, at least 40% less on the rest after phase 2; before/after seconds in the PR body. Do NOT start phase 3 or 4 (package split, CI changes); report first.

## D2. Encryption-key rotation tool (S13, gate before the first public release)
- Spec: [key-rotation.md](../key-rotation.md) sections 1-5 (procedure already written, tool not built). Sealed columns and AAD list: [operations.md](../operations.md#protect-the-encryption-key). Key code: `cmd/openmanage/enrollment.go` (`encryptionKey`, `sshKeyAADFor`, `openDeviceKey`).
- Fix: a subcommand (for example `openmanage rotate-key --old-key-env ... --new-key-env ...`) that, in ONE database transaction, opens every sealed row with the old key and its AAD (SSH keys: v1 and v2), seals with the new key and the same AAD, writes back, verifies by opening every row with the new key only, and rolls back everything on any failure. Refuses to run while the app holds a device lock or a change is in flight. Never prints either key. `--dry-run` reports row counts per table and fails nothing. Add a key-version column only where the doc says a table needs it.
- Done when: DB test seeds every sealed table (backups, snapshots, SSH keys v1 and v2, RADIUS secrets, chat tokens, shared Wi-Fi, guest passphrases), rotates, and opens all under the new key; a forced failure on row N leaves every row readable under the OLD key; a test that no key or plaintext secret appears in output or logs; `key-rotation.md` status line and `operations.md` updated in place.

## D3. Wi-Fi quality score backend: QS1 then QS2
- Spec: [guided-care.md](../guided-care.md) section "QS. Wi-Fi quality score on Home".
- QS1 (read-only): extend `cmd/openmanage/wifi_score.go` (`buildDailyScores`, `wifiScore`) to the four-part model with coverage and stability only, a `partial` flag, parts with no data left out, thresholds and weights in one Go file. Derived, never stored. Synthetic-row tests. Keep `GET /api/wifi/score` shape compatible (add fields only). Done when tests pass; cut-offs for good/fair/poor are NOT set (owner reviews a week of data): return the numbers and the weakest part's plain cause, leave the word unset or behind one clearly named constant.
- QS2 (data), separate PR: client poll (`cmd/openmanage/wifi_clients.go`, `parseWifiClients` :195, `applyClientPoll` :623) also reads link rate, tx retries and failed frames from `iw dev <if> station dump`, stored in the Clients bucket through ingest (see [device-data.md](../device-data.md) 9.2). A device without `iw` stores "no data". Cap output size like `usteerOutputCap`. No extra SSH round trip if it can ride the existing poll command.
- Done when (QS2): parser table tests for `iw station dump` shapes (several stations, missing fields, no `iw`); no new SSH call count in the poll-cost test; docs in place. Lab check on the AX23 is Claude's step.

## D4. Connections C3p: active port probe (wire it up)
- Spec: [connections.md](../connections.md) section 8 and slice table row C3p. Parser exists, not wired: `cmd/openmanage/swconfig_arl.go` (`parseSwconfigARL`, `swconfigARLCommand`). Evidence and resolver already built (C1-C3).
- Fix: one probe run: for each enrolled device A (one at a time, about 1 s apart) send one `arping -U -c 1 -I <bridge> <A bridge IP>` (fallback `ping -b`; neither: "not probed", no install, no config change) on the main LAN bridge only, wait about 2 s, read every other enrolled device's FDB (`bridge fdb`, `brctl showmacs`, swconfig ARL where offered) for A's MAC, write `source = probe` evidence. Never writes `confirmed`, never overwrites one; contradiction becomes `conflict` and the existing ask card. At most once per 5 min, refuses while a device is busy (flash, VLAN apply, any change claim), one audit line per run. Route: `POST /api/network/probe` (admin and operator), result shown through the existing links API; the browser button is Neon's N3.
- Done when: fixture tests per FDB output shape (`bridge fdb`, `brctl showmacs`, swconfig ARL); probe skipped cleanly with no sender tool; rate-limit and busy-refusal tests; audit test; no client disconnected; `connections.md` C3p row and `api.md` updated in place. Claude checks `command -v arping` on 23.05, 24.10, 25.12 and the real wiring in the lab after merge.

## Order
D1 (no feature risk, cuts CI time for every later PR), then D2, D3 (QS1 first, merge before QS2), D4. D3 QS1 unblocks Neon's N2; D4 unblocks Neon's N3, so prefer D3 QS1 and D4 before D2 if you have to choose.

## Report
`Task: PR link, commit hash, before/after seconds (D1), gate output, what the lab run must check.`
