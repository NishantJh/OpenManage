# Device settings batch changes

Blueprint for ORIO-4. This is a docs-only deliverable; no application code, tests, or
migrations are changed here.

## Goal and user-visible behavior

An administrator opens a device's settings page, edits several curated fields at once,
and submits them as one batch. Every edited row validates in the page itself: an invalid
row shows its message inline and the submit button stays disabled until the row is fixed.
Submit stores one preview (a diff plus a keyed version token per UCI package) and writes
nothing to the device. Apply is a separate confirmed action that takes a baseline
encrypted snapshot, stages every value in one rpcd session, applies once with the
60-second rollback armed, reads every changed value back over a fresh SSH connection, and
confirms or rolls back. Each user action produces one audit event for the whole batch,
not one per setting.

## Non-goals

Copied from the issue and binding:

- Applying a batch across more than one device.
- Scheduling or deferring application.
- Applying settings during or after a firmware flash.
- Any new runtime service (Redis, worker, queue).
- Redesigning the settings editor layout.

Additional non-goals for this change:

- Secret (Wi-Fi key, RADIUS secret) writes, management-access fields, and the raw UCI
  editor. `batchEditableField` keeps them locked (`cmd/openmanage/settings_schema.go:319`).
- Changing the 10-minute preview TTL, the 1-12 item / 4-section limits, or the apply
  engine.
- A client-side validation engine that can bypass or replace server validation. The
  server stays authoritative in every case.

## Current state

Most of this feature already exists on `main`. This section is the baseline the delta is
measured against, so the implementation stage does not rebuild it.

### Backend

| Concern | Location | Behavior today |
|---|---|---|
| Routes | `cmd/openmanage/main.go:306-309` | `GET/POST /api/devices/{id}/config-change-batches` and `POST .../{change}/apply`, `POST .../{change}/undo` |
| Create/preview handler | `cmd/openmanage/config_change_batch.go:203-267` | Validates, checks versions, builds diff, inserts one preview row and one audit event. Reads the live UCI export once over pinned SSH. Writes nothing to the device. |
| Input validation | `cmd/openmanage/config_change_batch.go:67-116` | Unknown keys, non-editable fields, duplicates, item/group caps, missing disruption ack, and per-field `validate()` all produce 400. |
| Staleness | `cmd/openmanage/config_change_batch.go:118-129`, `:235-238` | Compares the page's `base_versions` with a fresh export; mismatch is 409 and returns before any insert. |
| Preview record + audit | `cmd/openmanage/config_change_batch.go:291-322` | One row in `config_changes` (`setting='settings.batch'`) and one `device.config_batch.preview` audit event listing only setting keys. |
| Apply | `cmd/openmanage/config_change_batch.go:393-456`, `:458-653` | Claims the row under the per-device lock, re-reads the export and old values, re-checks the disruption ack and mesh gate, snapshots, stages, applies with rollback, verifies, confirms, then writes one `device.config_batch.<outcome>` audit event. |
| Authorization | `cmd/openmanage/main.go:479-491` | `requireAnyRole(w, r, "admin")` writes 403 with a generic message and returns. No audit row is written for the denial. |
| Schema | `cmd/openmanage/settings_schema.go:42-71`, `:300-333` | `/api/config-schema` returns curated fields with `kind`, `min`, `max`, `options`, `help`, `risk`. Validators are Go functions and are not serialized. |
| Settings read | `cmd/openmanage/settings_view.go:52-98`, `:102-154` | `GET /api/devices/{id}/settings` runs one live `uci export`, redacts secret-looking values, and returns a keyed `version` per package. |
| Error sanitation | `cmd/openmanage/operations.go:300-318` | SSH stderr, raw exit text, and output are never placed in `operationResult.Error`; callers see fixed messages. Batch errors use `settingsReadError` (`config_change_batch.go:345-353`) plus generic detail strings. |
| Migrations | `cmd/openmanage/migrations/031_config_change_batches.sql`, `044_editor_batch.sql` | Additive `batch_changes`, `base_versions`, `disruption_acknowledged`, `editor_batch`. |

### Frontend

- `web/src/components/DeviceSettings.tsx:96-100` derives `changedFields` from drafts and
  live values.
- `:118-129` sends `base_versions`, `changes`, and `acknowledge_disruption` to the preview
  endpoint.
- `:182-186` renders the batch form and disables submit only for `busy`, no changes, or an
  unacknowledged disruptive change. There is no per-row validation and no row error text.
- `:180` renders each editable row; `web/src/settings.css:17-31` has the row and editor
  styles but no error style.
- `web/src/types.ts:15` is the browser-side `SettingField`; it has no validation metadata.

### Tests and docs

- `cmd/openmanage/config_change_batch_test.go:41-207` covers validation, version
  matching, old-value matching, unlock rules, and grouping with pure unit tests.
- `:209-237` asserts all three batch routes answer 403 for `operator` and `readonly`.
- There is no endpoint-level test that an unknown key leaves `config_changes` empty, that a
  stale `base_versions` returns 409, or that a 403 writes an audit event.
- `docs/api.md:84-86` and `:98` document the endpoints, limits, and rollback semantics.

### History

`23e7dd4` added the stale-checked settings batches; `e51c555` added list settings;
`3475f57` added history Undo. The acceptance criteria in ORIO-4 describe this built
feature, so the work below is a gap-closing delta, not a greenfield build.

## Gap analysis against ORIO-4 acceptance criteria

| Acceptance criterion | Status | Evidence / gap |
|---|---|---|
| Admin submits N changes for one device as one batch, one audit event | Met | `insertConfigBatchPreview` writes one `device.config_batch.preview` event for the whole batch (`config_change_batch.go:318-320`); apply writes one outcome event (`:441-443`). Preview and apply are two audited steps, not one event per setting. |
| Unknown setting keys reject 400, nothing written | Met, under-tested | `validateConfigBatch` returns 400 before any key/DB/SSH work (`:67-116`, called at `:217-221`). Add an endpoint test that also asserts zero `config_changes` rows. |
| Stale inventory snapshot rejects 409, nothing written | Met, under-tested | Version mismatch returns 409 before the insert (`:235-238`). Add an endpoint test with a fake device and a stale version map, asserting zero rows. |
| Creating a batch never contacts the device; stores intent only | **Conflicting** | The preview handler performs one bounded read-only `uci export` (`config_change_batch.go:229-234` via `readDeviceUCIExport`/`openDeviceSession`) to compute old values and reject a stale page. See "Decision needed". |
| Non-admin 403 and the rejection is audited | **Gap** | 403 is correct, but `requireAnyRole` writes no audit event (`main.go:479-491`). |
| Error bodies/logs contain no credentials, device output, or raw upstream text | Met, prove it | Operation errors are sanitized (`operations.go:300-318`); batch detail strings are fixed. Add a test that a fake device's stdout/stderr sentinel never appears in a response. |
| Settings page shows per-row validation error, disables submit until fixed | **Gap** | No client validation, row error UI, or submit gating (`DeviceSettings.tsx:96-101`, `:182-186`). |

## Decision needed (one question, recommended default)

Criterion 4 says "Creating a batch never contacts the device; it stores intent only."
The built feature deliberately reads the live configuration once at preview to compute
the before/after diff and to refuse a stale page (also required by `plan.md` Section 3 and
`AGENTS.md`: "Preview with a diff; refuse if the device config changed since the preview").
The read is bounded, read-only, and changes nothing.

Options:

- **A (recommended, no change):** Keep the one read-only export at preview. "Create"
  stores intent and never writes to the device; the live read is the stale check. This is
  the smallest diff, preserves the current safety model, and keeps the diff accurate.
- **B (meets criterion literally):** Build the preview from the latest encrypted
  `config_snapshots` row instead of a live read (`config_snapshots.go:190` stores the
  encrypted export). Return 409 when there is no snapshot or it is older than a freshness
  window, or when its keyed versions do not match the page. The settings page would need
  to capture or refresh a snapshot on load. This removes device contact from create but
  makes create depend on snapshot freshness and adds failure modes when snapshots are
  absent.

The question for the owner: **May preview keep its single bounded read-only export
(Option A), or must POST create the batch from the last stored configuration snapshot with
zero device contact (Option B)?** The plan below is written for Option A and marks the
only place Option B changes the work.

## Proposed change, file by file

### 1. Serialize per-row validation from the server (`cmd/openmanage/settings_schema.go`)

Add one exported JSON field to `settingField`:

```go
// Rule names the client-side check for this field. The browser uses it for
// immediate per-row feedback; the server still re-validates every value.
Rule settingRule `json:"rule"`
```

with a small `settingRule` string type covering the validators the curated editor can
produce:

- `text` (at most 1024 bytes, no NUL/CR/LF)
- `enum` (one of `Options`)
- `bool` (`0`/`1`)
- `int` (`Min`..`Max`, canonical decimal)
- `hostname`
- `ipv4`
- `ssid` (1-32 bytes, no control characters)
- `list` (1..8 non-empty unique lines)
- `ntp_server_list` (`list` plus hostname-or-IP per line)
- `channel` (`auto` or 1..233, canonical decimal)
- `mobility_domain` (four hex characters)
- `uci_local_bool` (UCI boolean spellings; UI only sends `0`/`1`)

Set `Rule` in the existing constructors (`field`, `enumField`, `stringField`,
`ssidField`, `channelField`, `intField`, `boolField`, `hostnameField`, `ipv4Field`,
`listField`, `roamingBoolField`) and in the inline `mobility_domain` field at
`settings_schema.go:388-397`. `getConfigSchema` (`:300-314`) then serializes it with no
extra code.

Add a Go table test that every field for which `batchEditableField` is true has a known,
non-empty `Rule`, and that `wirelessField` covers every Wi-Fi option the editor exposes.
This prevents a new editable field from silently shipping without row validation. The
server remains authoritative; a wrong client rule can only change submit gating, never
bypass validation.

This avoids duplicating ~12 validators in TypeScript. If the owner prefers zero
duplication even at the cost of a network round trip, the alternative is a
`POST /api/devices/{id}/config-change-batches/validate` handler that calls the same Go
validators and returns `{errors: {setting: message}, form_error}`. Do not implement both.

### 2. Browser validation module (`web/src/settingsValidation.ts`, new)

A pure module:

```ts
export function validateDraft(f: SettingField, value: string): string | null
export function byteLength(value: string): number   // TextEncoder, for SSID
```

It mirrors the rule names above and returns the same user-facing text as the Go
validators (including "at most 1024 characters", "must be 0 or 1", "must be a whole number
between X and Y", "must be one of ...", the SSID byte/control rule, the channel rule, the
mobility-domain rule, and the list blank/duplicate/entry-count rules). Keep it free of
React so it is easy to review and could be tested later if a JS test runner is added (none
exists today; `web/package.json` has only `dev`, `build`, `preview`).

### 3. Per-row errors and submit gating (`web/src/components/DeviceSettings.tsx`, `web/src/types.ts`)

- `web/src/types.ts:15`: add `rule?:string`.
- In `DeviceSettings`, compute once per render:
  `const fieldErrors = Object.fromEntries(changedFields.map(f => [f.key, validateDraft(f, drafts[f.key]) ?? ""]))`
  and `const invalid = Object.values(fieldErrors).some(Boolean)`.
- Render the error inside the row (`settings-field`), with `role="alert"` and a stable id,
  and set `aria-invalid` plus `aria-describedby` on the input. Show it only for changed
  fields so an unchanged current value is never flagged.
- Disable the preview button for `invalid` in addition to the existing
  `busy || !changedFields.length || (hasDisruptiveChange && !ackDisruption)`
  (`DeviceSettings.tsx:185`). The disabled state must clear as soon as the draft becomes
  valid again.
- Clear the inline error for a row when it stops being changed, and keep the existing
  "a new edit clears the preview" behavior (`:180`).
- On a server 400, keep showing the message in the existing `message` area; the response
  body is already sanitized.

### 4. Add a `settings-field-error` style (`web/src/settings.css`)

A compact red message under the editor control, matching the existing dark palette; no
layout rework.

### 5. Audit the authorization denial (`cmd/openmanage/config_change_batch.go`)

Add one helper in the same file:

```go
// auditBatchDenied records a refused settings-batch action. It is best effort: a
// database failure must never replace the 403 the caller already received.
func (a *app) auditBatchDenied(r *http.Request, operation, deviceID string)
```

It writes `device.config_batch.denied` with `{"operation": ..., "role": ...}` only. It
must not store the request body, setting values, or device output. It returns early when
the request has no authenticated user (401 is not a role denial) and when `a.db` is nil
(handler unit tests build `&app{}`).

Call it in `previewConfigChangeBatch` (`:209-211`) and `applyConfigChangeBatch`
(`:400-402`) when `requireAnyRole` returns false, and in the same place in the undo
handler if it has one. Do not change `requireAnyRole` globally: other endpoints have their
own auditing expectations, and this issue only asks for batch denials.

The audit write must use its own short-lived context (2 s) and commit independently of
the request, because the request context may already be cancelling.

### 6. Tests

New/extended Go tests (PostgreSQL-backed where marked):

1. `cmd/openmanage/config_change_batch_test.go` (pure):
   - every `batchEditableField` field has a `Rule`;
   - `validateDraft`-equivalent table (Go side) keeps the same messages after the
     constructors are annotated.
2. Handler-level 400 without a device (no DB, no SSH):
   - POST preview with `{"setting":"system.definitely_not_real","value":"x"}` and a
     valid `base_versions` map returns 400 and the handler never reaches
     `encryptionKey`/`readDeviceUCIExport`. Assert the body does not contain the key's
     value or a device sentinel.
3. Handler-level 403 and audit (PostgreSQL, admin seeded):
   - operator/readonly POST preview and apply return 403;
   - exactly one `device.config_batch.denied` row exists, with `role` and `operation`
     details, and the body is the generic message.
4. 409 stale preview (PostgreSQL + fake SSH):
   - add the small `batchDeviceDeps` seam described below, serve a fake `uci export`
     whose computed versions differ from the posted `base_versions`, assert 409 and zero
     rows in `config_changes` for the device.
5. 200 preview (PostgreSQL + fake SSH):
   - assert one `config_changes` row, one `device.config_batch.preview` audit event with
     the sorted setting keys, and no device write command in the fake session's log.
6. Secret sanitation:
   - fake device stdout/stderr containing a sentinel token; assert the error response and
     the audit detail contain neither the sentinel nor raw SSH text.

The fake device can reuse `startFakeSSH` (`cmd/openmanage/dhcp_reservation_run_test.go:158`)
and `generatedSigner` from the existing test helpers. To reach it without dialing
`target.Address:22`, add an injection seam modeled on `app.reservationDeps`
(`cmd/openmanage/main.go` app struct + `dhcp_reservation_changes.go:548-578`):

```go
// batchDeviceDeps replaces the device-side effects of a settings batch; tests set it.
// Nil means a real pinned SSH session and real snapshots.
batchDeps func(ctx context.Context, deviceID, userID string) (batchDeviceDeps, string)
```

with `batchDeviceDeps{export func() (uciConfig, error), open func() (*deviceSession, error),
snapshot func(final bool) string}`. Preview uses `export`; apply uses `open` for staging,
`export` for the pre/post checks, and `snapshot` for baselines. The real implementation is
one `loadDeviceTarget` followed by closures around `openDeviceSession`, exactly like
`reservationDepsFor`. This is test-only indirection and does not change production
behavior. If the reviewer wants a smaller diff, keep the pure decision function tests and
drop the fake-SSH integration test, but then the 409 and 200 paths are only unit-tested.

Option B (if chosen) additionally needs:
- a pure `buildBatchFromSnapshot(snapshotText, key, baseVersions, changes)` test for the
  stale/absent snapshot 409;
- a test that the create handler makes no SSH call (fake opener that fails the test if
  called).

No frontend test runner exists, so the row-validation work is verified by `npm run build`
(TypeScript catches shape errors) and a manual browser check listed under "Test plan".
Adding Vitest is out of scope and would be a new dependency.

### 7. Documentation

Update `docs/api.md:84-86` to state:
- preview rejects unknown keys with 400 and a stale `base_versions` map with 409, and
  writes nothing;
- a refusal for a non-admin caller is audited as `device.config_batch.denied`;
- the per-row `rule` metadata in `/api/config-schema` is advisory UI metadata and the
  server re-validates;
- preview performs one read-only `uci export` (Option A) or none (Option B), whichever the
  owner chooses.

No `plan.md` change: pillar 7 already records batch writes as built.

## Data and migration impact

- No migration. The change adds an audit action string and a JSON field on an existing API
  response; both need no schema.
- Old app / new app: an older server ignores the new `rule` field because it is served by
  the same endpoint and unknown fields are ignored by the browser build. An older browser
  build simply never sends the new validate request and keeps working against the current
  server.
- Rollback: revert the code. New `device.config_batch.denied` audit rows remain and are
  readable by the older `listAudit` implementation because the table shape is unchanged.
  No configuration data, preview rows, or snapshots are touched. No data loss.
- The Go tests in item 4 create rows only in the disposable test database
  (`OPENMANAGE_TEST_DATABASE_URL`).

## Security impact

- Authorization: unchanged (admin-only). The new behavior is that denials are recorded;
  the denial audit deliberately stores only the role and operation, not the caller's
  payload, which may be hostile.
- Secrets: batch-editable fields exclude secrets by construction
  (`settings_schema.go:319-333`). Rule metadata and row errors therefore cannot contain a
  Wi-Fi key or RADIUS secret. No values are logged.
- Untrusted input: every setting key is still looked up in the curated registry and every
  value is re-validated server-side. The client rule is UX only.
- Device output: unchanged. The SSH layer already strips stderr/raw output
  (`operations.go:300-318`); the new tests prove it for this path.
- Network targets: Option A keeps the existing single SSH connection to the enrolled
  device on port 22, bounded by `healthCheckTimeout`/`changeStepTimeout`. Option B removes
  that connection at create and must still re-read live at apply.
- CSRF: the existing middleware covers all POSTs (`main.go:465-471`).
- Denial audit is best effort with a short timeout so a database problem cannot hide the
  403 or hold the request open.
- No new dependency, secret, or container.

## Test plan

Run from the repository root unless stated. These are the commands from `AGENTS.md` and
`docs/agent-details.md:29-33`.

```powershell
cd web && npm ci && npm run build
cd ..
gofmt -l cmd/openmanage/*.go
go vet ./...
staticcheck ./...
go test ./...
docker compose config
docker build -t openmanage:local .
```

PostgreSQL-backed tests need a disposable database:

```powershell
$env:OPENMANAGE_TEST_DATABASE_URL = "postgres://user:pass@localhost:5432/openmanage_test?sslmode=disable"
go test ./...
```

For the strongest pre-handover evidence, also run `go test -race ./...` with the same
variable, matching `pr-validation.yml:101`.

New tests to run explicitly while iterating:

```powershell
go test ./cmd/openmanage -run 'TestBatchEditableFieldRules|TestConfigBatchEndpointsRequireAdmin|TestConfigBatchUnknownKey|TestConfigBatchStalePreview|TestConfigBatchDeniedAudit|TestConfigBatchPreviewAudit|TestConfigBatchNoDeviceOutput'
```

Manual browser check (no JS test runner exists):

1. Open a device's settings page as admin.
2. Enter a hostname with a leading hyphen, channel `999`, and an IPv4 field with
   `999.1.1.1`; each row shows its message and Preview stays disabled.
3. Fix each row; Preview becomes enabled.
4. Submit, confirm the diff, apply, and confirm the history row.
5. As operator, POST the preview endpoint with curl and confirm 403; as admin, confirm the
   `device.config_batch.denied` row appears in the audit log.

If the environment has no Docker or no PostgreSQL, report which commands could not run and
why; do not claim them.

## Risks and open questions

1. **Criterion 4 interpretation (blocking question).** Recommended default: Option A, keep
   the single read-only export. It is the built design, it makes the diff truthful, and it
   is required by the Section 3 workflow. If the owner chooses B, add the snapshot path as
   a separate commit in the same PR and keep apply's live re-check.
2. **Client/server validation drift.** Recommended default: one `Rule` per field plus a Go
   test that every editable field has one; the server remains authoritative, so drift can
   only over- or under-enable the button. If drift is unacceptable, use the validate
   endpoint alternative instead of the rule module.
3. **SSID byte length in the browser.** Recommended default: `TextEncoder().encode(value).length`
   to match Go's `len(v)` (bytes), not `value.length` (UTF-16 units).
4. **Validation blocking submit when the server is slow.** Recommended default: local rules
   run synchronously, so submit gating does not depend on the network. Only the server 400
   remains a network event.
5. **Denial audit failure.** Recommended default: log nothing extra, return the 403, and do
   not retry; a missing audit row is preferable to a failed request. Do not let the audit
   error change the status code.
6. **"One audit event" wording.** Recommended default: keep one event per user action
   (preview, apply, denial), not one event for the entire preview+apply lifecycle; the
   Section 3 rule requires every step audited.
7. **Repeated denied attempts.** Recommended default: no extra rate limit in this change;
   they are already authenticated admins/operators and the existing login limiter targets
   unauthenticated guessing.

## PR slicing

One implementation PR (the pipeline has one implement stage). The backend audit and tests
and the frontend validation are one user-visible behavior; splitting by layer would make
the feature unverifiable end to end. Suggested commits:

1. `settings_schema.go` rule metadata + Go rule tests.
2. `config_change_batch.go` denial audit + `batchDeps` seam + endpoint tests.
3. `web/src/types.ts`, `web/src/settingsValidation.ts`, `DeviceSettings.tsx`,
   `settings.css`.
4. `docs/api.md`.

If the owner chooses Option B, put the snapshot-sourced create in its own commit before
commit 2 and keep the UI unchanged; the stale-snapshot tests move with it.

## Done checklist for the implement stage

- [ ] Unknown key: 400, zero `config_changes` rows, no SSH call.
- [ ] Stale page: 409, zero `config_changes` rows, no SSH call.
- [ ] Preview: one `config_changes` row, one preview audit event, no device write.
- [ ] Apply: existing rollback/verify/confirm behavior unchanged, one outcome audit event.
- [ ] Non-admin: 403 and one `device.config_batch.denied` audit event.
- [ ] Errors: no credential, device output, or raw upstream text in body or audit.
- [ ] Settings page: inline row error and disabled submit until the row is valid.
- [ ] All commands in "Test plan" run and reported with results, or explicitly listed as
      not run with the reason.
- [ ] `CODEQUALITY.md` Section 18 completion report in the PR body.
