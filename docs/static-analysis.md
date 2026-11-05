# Static analysis (gosec + Semgrep)

CI job `static-analysis` in `.github/workflows/security-checks.yml`. Fails on any finding. Local only: no Semgrep login, no telemetry, no SARIF upload. Semgrep rules (Go set) are fetched from a pinned `semgrep-rules` commit; bump `SEMGREP_RULES_SHA` / `SEMGREP_VERSION` / `GOSEC_VERSION` deliberately.

Run locally: `gosec -exclude=G104,G115,G118,G705,G706 ./...` and `semgrep scan --config <semgrep-rules>/go --metrics=off --error .`

## Excluded gosec classes (reviewed 2026-11-05)

| Rule | Why |
| --- | --- |
| G104 | Unchecked `Close()`/cleanup calls on teardown paths, and rollout-pause helpers that already record their own failure. |
| G115 | Integer conversions on bounded protocol values (EAP, IPv4 math, room ids). |
| G118 | Job goroutines (flash, restore, package ops) must outlive the HTTP request. |
| G705 / G706 | Writes are archives, images, SVG, plist; logs go to the operator only. |

## Per-site suppressions

Marked in code with `#nosec Gxxx` (gosec) or `// nosemgrep` (Semgrep) plus a reason: TLS 1.2 pin for EAP-TTLS, MD5 where the RADIUS RFC requires it or the id is non-security, CSRF cookie readable by design, size-capped tar scan, configured build-server fetch, encrypted HA credentials, non-HTML response writes.

Not scanned: Dockerfile and workflow rules (action/base-image digest pinning is tracked separately).
