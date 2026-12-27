# Guided care (pillar 11)

Guided Wi-Fi and client help for non-experts: attention feed, Wi-Fi optimize, coverage, client diagnosis, runbooks and simple mode. User page: ../../features/wifi.md. UI rules: [ui](../ui.md).

## Rules

These rules apply to all code in this pillar.

1. Never disconnect clients without the user ticking an acknowledgement in the same flow. Every wireless change restarts a radio. There is no "safe" Wi-Fi change.
2. Never change an SSID, passphrase, encryption, management address, firewall zone, VLAN or firmware in G2, G3, G4 or G9a.
3. Never pre-tick a change that disconnects. The user ticks each item.
4. Device writes go only through the existing engines: `executeConfigChangeBatch`, roaming runs, auto channel, and VLAN applies. No new SSH or UCI write path. No shell string built from input.
5. One AP at a time for any wireless change. Never two radios restarting together.
6. Read-only endpoints never open SSH. They read the database only.
7. No secret, raw MAC, raw UCI or command output in any row, log, audit detail or response. Use the opaque client ID and `mac_hint`.
8. Roles are exactly `admin`, `operator` and `readonly`.
9. No new Go module, npm package, service, worker or Redis.
10. Derived results are not stored. See [device-data](../device-data.md) rule 9.2.5.

## How it works

Status is checked by code search on 2026-12-08.

| ID | Item | Status | Code |
| --- | --- | --- | --- |
| G1 | Attention feed and Home card | verified | `attention.go`, `GET /api/attention`, `AttentionCard.tsx` |
| G2 | "Make my Wi-Fi better" (S2a-S2c) | verified | `wifi_optimize*.go`, `OptimizePanel.tsx` |
| S2a | Optimize preview on server | verified | `POST /api/wifi/optimize/preview` |
| S2b | Optimize apply and undo (D2, D3) | verified | `POST /api/wifi/optimize/{id}/apply`, `/undo` |
| S2c | Wi-Fi page uses optimize runs | verified | `web/src/components/optimize/` |
| G3 | Trial-and-keep (S3a-S3d) | partial | Home score only. Trials not built |
| S3a | Home score, read-only | verified | `wifi_score.go`, `GET /api/wifi/score` |
| S3b-S3d | Trials, evaluation, revert | not built | No `wifi_trials` or evaluator in code |
| G4 | Autopilot and weekly digest (S4a-S4b) | partial | Digest only |
| S4a | Weekly digest, off by default | verified | `digest.go` |
| S4b | Autopilot notify rules | not built | Blocked by S3d |
| G5 | Coverage and placement (S5a-S5b) | verified | `coverage.go`, `GET /api/wifi/coverage` |
| S5b | Coverage overlay on Map | verified | `web/src/components/coverage/` |
| G6 | Guest wizard (S6a-S6c) | partial | Preview and share only |
| S6a | Readiness and preview, VLAN only (D6) | verified | `guest_wizard.go`, `POST /api/guest-network/preview` |
| S6b | Wizard apply and undo | not built | Route not registered |
| S6c | Share QR for existing guest network | verified | Guest pass key and guest Wi-Fi QR routes |
| G7 | Client verdict and runbooks (S7a-S7d) | verified | |
| S7a | Client diagnosis API | verified | `client_diagnosis.go`, `GET /api/wifi-clients/{id}/diagnosis` |
| S7b | "Why?" drawer | verified | `web/src/components/clients/useDiagnosis.ts` |
| S7c | Runbooks backend, 3 typed checks (D7) | verified | `triage.go`, `triage_checks.go` |
| S7d | Runbooks UI | verified | `web/src/components/runbooks/` |
| G8 | Plain wording by default, Always open Fine-tune for technical wording | verified | `ui_prefs.go`, `GET/PUT /api/preferences/ui` |
| G9 | Whole-home presets, replace and retire (G9a) | not started | No preset code |
| QS1 | Four-part score model | verified | `wifi_score.go`. Weights 40, 40, 10, 10 |
| QS2 | Link rate and retries from `iw station dump` | verified | `wifi_clients.go`, `wifi_signal_hourly` |
| QS3 | Quality word on Home | verified | `Home.tsx`, `GET /api/wifi/score?days=14` |
| QS4 | Expert "Why?" drawer | verified | `WifiQualityDrawer.tsx` |

## Open work

| ID | Item | Needs |
| --- | --- | --- |
| G3 | Trial store, evaluation job, revert, UI (S3b-S3d) | A week of S3a data reviewed (D4). Open decision 1: 24 h window and 50 client-hours minimum |
| G4 | Notify rules and digest delivery options (S4b) | G3 trials (D5). Open decision 5: digest by email |
| G6 | Wizard apply and undo (S6b) | Guest VLAN applies verified on the lab |
| G7 | Lab run of `device_missing` and `internet_down` | A free lab slot |
| G9 | Presets and replace or retire (G9a) | Not started |
| i18n | Translations | Not started. Open decision 6: timing |
| QS | Quality cut-offs 80 and 60 | Provisional. Review after the D4 week |
| Power | Power advice | Live typed read of txpower first. OpenWrt default is unset, so the advisor skips it |
| G1 | Advisor items link to `/configuration` | Point to the Wi-Fi page |

## Decisions

Each decision still constrains new work.

- D1: replaced by one interface. The Simple/Expert switch is removed; Fine-tune is closed for everyone until they open it, or turn on Always open Fine-tune.
- D2: Optimize waits for the device to answer, then a fixed 90-second settle. No live client poll in v1. Built (S2b).
- D3: An AP may restart twice in one run. The tick text says "up to twice". Built (S2b, S2c).
- D4: Build the home score first and watch it for a week. No trial code before then. Blocks G3 trials.
- D5: No power autopilot in v1. G4 is digest and notify only. Channel autopilot is the existing auto channel.
- D6: The guest wizard creates a guest VLAN only and refuses otherwise. In force (S6a).
- D7: Runbooks may add three typed read-only checks: route, a fixed ping and a fixed DNS name. Admin only. Built (S7c).
