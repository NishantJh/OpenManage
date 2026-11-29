# Tasks for DeepSeek C, launch round 2 (2026-11-25): one-button setup, RADIUS, ASU script, HA add-on

Written against `main` (846cca3). Separate agent from D1-D4, DFS and DeepSeek B; no shared files (setup files `setup_*.go` are yours). Full settings (L0-L24) stays **paused**: the only settings-full piece you may add is the minimal `sqm` catalog file OB4 needs. Rules: [ext-launch-deepseek.md](ext-launch-deepseek.md) "Extra rules" 1-6 plus the dark rule in [ext-launch-deepseek-b.md](ext-launch-deepseek-b.md) (gate file per feature, locked = today's behaviour).

## Order
C1 -> C2 -> C3 -> C4 -> C5 -> C6 -> C7. C3 waits for C2 (SQM needs the tuner design); OB UI parts wait for you to say the backend is merged (Neon will get a handoff after).

## C1. OB3 "Set up this router" (fresh router, dark)
- Spec: [one-button-setup.md](../one-button-setup.md) slice table OB3 (line 255), section on routers, risks F4. Sealed secret path L5 is merged (#796) for the PPPoE login. Files: `setup_plan_api.go`, `setup_apply.go`, `setup_profiles.go`, `first_run_setup.go`.
- Fix: first-contact probe, device password shown once and never stored, WAN type detect, PPPoE sealed login, LAN from IPAM, checks, preview, apply with rollback window. Replacing a live router is never automatic: refused unless a typed confirmation and a verified backup exist. Gate: `router_setup_gate.go`.
- Done when: fixture tests per WAN type; secret absent from logs/audit/rows (test); refusal tests; docs in place (`one-button-setup.md`, `api.md`, `device-data.md`, `plan.md`).

## C2. OB4 SQM offer
- Spec: OB4 line 256; the only settings-full piece allowed: the `sqm` catalog file in `settingscatalog/`. SQM Auto stays OFF (owner decision 2026-11-17). App-side speed test stored, CPU check, package install, apply, before/after grade, offload hint. "Not now" remembered. Gate: `sqm_gate.go`.
- Done when: fixture tests; tc output parser tests; docs in place.

## C3. OB5 SQM tuner
- Spec: OB5 line 257, store fixes R15/R16 (poll cost). `tc` stats op, idle scheduled tests, rules with bounds, one card, Ask and Auto modes (Auto off by default, never runs while busy). Same gate as C2.
- Done when: fixture tests per rule and bounds; "never while busy" test; docs in place.

## C4. OB6 Wi-Fi link (mesh/wireless backhaul setup, dark)
- Spec: OB6 line 259 and 8.4 (SAE-only mesh; OB6a package check is built). Pre-check scan, plan, 5-minute rollback window, verify, unplug flow, link health card. Gate: `wifi_link_gate.go`. Needs two lab devices: Claude's step.
- Done when: fake-router tests: link up, forced failure restores wired config, rollback timer; docs in place.

## C5. RADIUS extras (dark; RADIUS stays off by default)
- Reading of "RADIUS extras" from [radius.md](../radius.md) line 31 (out of scope for first release) and roadmap pillar 10: (a) MAC authentication beyond the lab test, (b) dynamic VLAN per user or MAC (Tunnel-Type/Medium-Type/Private-Group-ID in Access-Accept, only for VLAN ids in the stored plan). Not in this task: accounting, EAP-TLS, CoA, RadSec, proxying. Say in the PR body if the owner meant something else.
- Rules: RADIUS off by default; shared secrets sealed; rate limit and audit exist, keep them; an unknown MAC is rejected unless the admin set an explicit default VLAN. Gate: `radius_extras_gate.go`.
- Done when: `eapol_test`/`radtest` style unit tests for accept, reject, VLAN attrs, unknown id; `radius.md` and `api.md` in place; real iPhone/Android/Windows tests stay in [lab-launch.md](lab-launch.md).

## C6. Self-hosted ASU setup script
- Spec: [firmware.md](../firmware.md) "Optional self-hosted ASU mode" (line 130). Build-server URL setting is built; the script is not. New `scripts/asu-server-setup.sh` exactly as the spec: Debian/Ubuntu only, pinned ASU tag + checksum, Podman, idempotent, `--uninstall`, `--feed/--feed-key`, binds private, warns before exposing, prints no secrets.
- Done when: `shellcheck` clean; dry-run mode (`--check`) prints what it would do and is run in CI-less local test on a Debian container; `firmware.md` says "script built, untested on a real VM"; docs in place. Never run it on the OpenManage host.

## C7. Home Assistant add-on
- Spec: [goal-review](../reviews/goal-review-2026-11-16.md) line 114 and [security-review](../reviews/security-review-2026-11-16.md) P11. New folder `homeassistant-addon/` (config.yaml, Dockerfile pulling the public image by pinned tag, run script, README). Add-on options: no secrets in options; encryption key generated on first start into `/data`, first admin only while the users table is empty (`first_run_setup.go`), ingress optional. Never touch the main `Dockerfile` or `compose.yaml`.
- Done when: `docker build` of the add-on image works locally; start test with empty `/data` shows first-run setup; restart keeps key; docs in place (`operations.md`, `plan.md`). HA install test is Claude/owner lab.

## Report
Per task: branch, PR, commit hash, gate file, tests for locked and unlocked, and what the lab must check.
