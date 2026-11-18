# Project structure review (repo-wide), 2026-11-18

Part of the [plan](../plan.md) · [all reviews](../reviews.md)

Read-only structure review of the repository layout at commit `703914cc` (branch `ext/radar-line`). No code was changed. Companion reviews: [backend](backend-structure-review-2026-11-18.md), [frontend](frontend-structure-review-2026-11-18.md).

Criteria: the [QA-of-code "Structuring your project" guidance](https://best-practice-and-impact.github.io/qa-of-code-guidance/project_structure.html) (reproducible end-to-end runs, clean structure and filename conventions, DAG organisation, preserved raw inputs, disposable outputs, modules and packages, templates, version control) and common large-project layout conventions (Go module layout, feature-organised frontend, config/deploy/docs separation).

## 1. Repository shape

832 tracked files, 989 commits since 2026-10-20. One repo, one product, two apps in one build (Go server embeds the React build).

| Path | Role | Size (tracked) |
|---|---|---|
| `cmd/openmanage/` | Go HTTP server: 388 `.go` files (211 tests, 54%), ~65k non-test lines, 93 embedded SQL migrations, embedded `web/dist` (untracked build output) | 399 files |
| `web/` | React 19 + TypeScript + Vite frontend; built by CI into the binary | 254 files |
| `docs/` | 24 topic docs + `reviews/`, `handoffs/`, `ideas/`; hierarchical map from `plan.md` | 24 + 3 |
| `scripts/` | CI/lab/UI-guard scripts (`smoke-test.sh`, layout guard, click audit, OpenWrt lab, QEMU VM helper) + `openwrt-vm/`, `radius-probe/` | 20 + 2 |
| `.github/workflows/` | 7 workflows: `ci`, `pr-validation`, `security-checks`, `publish-image`, `dependency-lockfiles`, `openwrt-lab`, `openwrt-vm-flash` | 7 |
| root | `compose.yaml`, `Dockerfile` (pinned digests, multi-stage), `.env.example`, `AGENTS.md`, `plan.md`, `README.md`, `LICENSE`, `COMMERCIAL.md`, `.deadcode-allow` | — |

## 2. Assessment against the guidance

**Reproducible end-to-end — strong.** `Dockerfile` pins every base image by digest and builds frontend → assets → static Go binary in three stages; `npm ci` and `go mod verify` run from lockfiles; `dependency-lockfiles.yml` regenerates them on trusted `main` only. `scripts/smoke-test.sh` starts a disposable Compose stack on a free port, exercises the live API, and removes the stack and volume in a trap. `ci.yml` replays the whole path on `main`; `pr-validation.yml` adds disposable PostgreSQL, static analysis, race tests and the UI guards. Migrations run at startup under an advisory lock and refuse to start on a newer schema.

**Filename conventions — strong.** Go files are `feature_role.go`; migrations are zero-padded `NNN_name.sql` (duplicate-number guard in `migrations_test.go`, four pre-guard duplicates grandfathered); review docs use ISO dates (`structure-review-2026-11-18.md`); scripts are kebab-case. This matches the guidance's own rules (no spaces, ISO `YYYY-MM-DD`, padded numbers).

**DAG organisation — holds where it is documented to hold.** The intended flow is one-directional: browser → typed JSON API → policy/validation (`permissions.go`, `device_gate.go`) → device engine or the device-data store → PostgreSQL → JSON → UI. Devices are reached only through server-defined operations; the browser never sends shell commands. The store slices (S0–S13) enforce "one ingest path, one reader" (`devicestate.go`) — that is the guidance's "ingest → process → report" shape applied to device state, and guard tests fail drift. The remaining backward edges are documented as pending work, not hidden (Home, Map, Usage and the device page still fetch their own data; see the frontend review).

**Raw inputs preserved, outputs disposable — strong.** Device backups are stored encrypted in the database and every restore re-checks the admin password; config snapshots are stored raw and only redacted in diffs; migrations are additive by rule. On the output side, `web/dist`, the binary and logs are git-ignored and rebuilt by CI/Docker — nothing generated is tracked. Local debris breaks this in two places (findings PS1, PS2).

**Modules and packages — appropriate at the top, strained inside the backend.** One Go module, two clean build units, no runtime services beyond PostgreSQL. Inside `cmd/openmanage` everything is one flat `package main` — deliberate, but at ~65k lines the cost is real; see the backend review (BS2).

**Templates and consistency — strong.** `AGENTS.md` is the conventions file agents and humans actually follow (workflow, safety, quality standard); `docs/ui.md` plus the kit (`components/ui`) plus ratchet gates (`ui-control-gate.sh` with a baseline, layout guard with a baseline) act as the project template for UI work; the PR checklist in `AGENTS.md` plays the cookiecutter role for process consistency.

**Version control — sound, with hygiene debt.** Single project per repo; feature branches and PRs with CI gates on the exact head; private-repo runner policy documented and enforced in workflow conditions. Hygiene debt: 41 stale registered worktrees from past sessions, plus untracked local debris (PS1–PS4).

## 3. Findings

Statuses as of 2026-11-18; resolution detail where acted on.

| ID | Severity | Finding | Evidence / fix / status |
|---|---|---|---|
| PS1 | High (repo hygiene, Windows-specific) | A full second copy of the project lived at `OpenManage/` — an orphaned worktree of a third-party git client (its `.git` file pointed at a `multica` tool cache on `C:`), last written 2026-11-07. It was invisible to `git status` because `.gitignore:13` (`/openmanage`, meant for the compiled binary) matched the directory case-insensitively on Windows. It contained a `CODEQUALITY.md` that existed nowhere else. | **Resolved 2026-11-18 (owner-approved).** The worktree was clean (branch `agent/the-engineer/e030c8610497`, no uncommitted work), so it was removed properly via the multica cache's own `git worktree remove`; `CODEQUALITY.md` (31 KB, the multica agent quality standard) was salvaged to the session temp folder first; `.gitignore` now ignores `openmanage` and `openmanage.exe` (root and `cmd/openmanage/`) with a comment explaining the case-insensitivity trap. During cleanup the harness actually loaded the nested copy's `AGENTS.md` as repo instructions once — the confusion hazard was real. |
| PS2 | Low | `run413.log` (80 KB GitHub Actions validate-job log, 2026-11-11) sat at the root. | **Resolved 2026-11-18:** deleted. |
| PS3 | Low | `dribbble-ref/` was an empty directory (0 items, nothing tracked). | **Resolved 2026-11-18:** deleted. |
| PS4 | Low | 41 registered git worktrees from past sessions; most on merged or abandoned branches. | **Resolved 2026-11-18:** pruned, and 17 provably-safe worktrees removed (1 ancestor-merged, 16 clean with a tip tree identical to a commit in `origin/main` — the repo squash-merges PRs, so branch SHAs are never ancestors; tree equality is the safe test). Branch refs survive, so nothing was lost. 24 remain for the owner: 6 dirty (om-nrsyncd, om-ports-design, openmanage-bandwidth-b1, openmanage-e3d, openmanage-firmware-details, openmanage-roaming-refresh) and 18 clean whose trees match no main commit (mostly old squash-onto-later-base PR branches such as om-pr453-459; likely landed in content, kept out of caution). |
| PS5 | Info | `.gitignore:8-9` needs the negation `!web/src/components/coverage/` because a feature folder is named `coverage`, the same name as tooling output. | **Filed, not acted on (owner decision 2026-11-18):** recommendation 7 of the frontend structure review — rename the folder when next touched, keep the negation until then. |
| PS6 | Medium (CI) | The trusted `main` CI path (`ci.yml`) ran only `npm run build` for the frontend; `format:check`, `lint` (oxlint) and `vitest` ran only in PR validation, so a direct trusted push to `main` could land frontend code that never ran unit tests or lint on CI. | **Resolved 2026-11-18 (owner-approved):** the ci.yml step is now "Check and build frontend" and runs `npm run format:check`, `npm run lint`, `npm test` before `npm run build`, mirroring PR validation. |

## 4. What is already strong (facts, not praise)

- Deployment files are the best in class in this repo: hardened Compose (read-only rootfs, `cap_drop: ALL`, no-new-privileges, memory/CPU limits, loopback default), digest-pinned multi-stage Dockerfile, non-root user, config entirely through `.env.example` + compose env.
- Documentation is hierarchical by design (`plan.md` → topic docs → reviews) and the reviews carry status; this review follows that map.
- CI separates trusted (`main`, persistent runner) from untrusted (PR, GitHub-hosted) code paths, with `workflow_dispatch` ref gates and no `pull_request_target`; publish signs images with cosign.
- No secrets in fixtures or repo; test credentials are generated; `.env` is ignored with a documented example.

## 5. Recommended actions — status

1. **Done (2026-11-18):** PS1 resolved — `CODEQUALITY.md` salvaged, nested copy removed via the multica cache, ignore rule fixed (`.gitignore`).
2. **Done (2026-11-18):** the three cheap frontend checks added to `ci.yml` (PS6).
3. **Done (2026-11-18):** debris deleted (PS2, PS3) and stale worktrees pruned; 17 removed, 24 kept for owner review (PS4).
4. **Done (2026-11-18):** PS5 filed as recommendation 7 in the frontend structure review instead of acting now.

Two files changed in the repo as a result of this review: `.gitignore` (binary ignores + comment) and `.github/workflows/ci.yml` (frontend checks on the `main` path). Both are small, isolated and reversible; commit and PR them with the owner's next batch.

