# OpenManage safety audit

**Audit date:** 2026-10-20  
**Scope:** repository code and deployment configuration at the `main` revision before the LAN-access and API-role hardening PRs. This is a source review, not a penetration test or a validated production certification. Findings marked pending must be rechecked against the merged code.

## Executive assessment

OpenManage has useful foundations: session tokens are random and stored as hashes, passwords use bcrypt, state-changing API requests require a CSRF cookie/header match, SSH host keys are pinned to an independently supplied fingerprint, SSH private keys are encrypted at rest, enrollment is constrained to private IP literals/TCP 22, and the Compose app runs read-only with dropped Linux capabilities and no-new-privileges.

It is still early-development software and should not be treated as a production management plane. LAN availability is a deployment requirement, but direct HTTP must be understood as an explicitly less-secure mode.

Only open findings are listed below. Findings that were fixed and verified (OM-SAF-01 to OM-SAF-08: API role enforcement, atomic audit writes, login rate limiting, reproducible dependencies, the restore drill, HTTP request limits, and enrollment failure-path tests) were removed on 2026-11-03; their full text and remediation notes are in the git history of this file.

## Open findings

None. OM-SAF-02 (direct HTTP) closed 2026-11-05: HTTPS behind a reverse proxy with `OPENMANAGE_COOKIE_SECURE=true` is the documented default ([docs/https.md](https.md)). Direct HTTP remains a supported but less-secure fallback for a trusted, isolated LAN. The cookie-secure default stays `false` on purpose, because a Secure cookie breaks plain-HTTP installs.

## Positive controls observed

- PostgreSQL is not published on a host port by Compose.
- The app container is non-root, read-only, has all capabilities dropped, uses no-new-privileges, and has a small tmpfs.
- The app and database have explicit memory/CPU limits.
- The SSH enrollment transaction couples credential persistence, device status update, and its audit event.
- Private key ciphertext uses AES-GCM with domain-separation associated data and a fresh nonce.
- Arbitrary remote command execution stays disabled: devices are reached only through typed, server-defined operations with policy checks (carried over from OM-SAF-08).
- CI intentionally avoids running untrusted fork pull-request code on any self-hosted runner (WSL2 or the Ubuntu VM).

## Remaining work

Writes and firmware upgrades stay behind typed operations, explicit authorization, and tested recovery.
