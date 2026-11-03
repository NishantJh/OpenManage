# OpenManage safety audit

**Audit date:** 2026-10-20  
**Scope:** repository code and deployment configuration at the `main` revision before the LAN-access and API-role hardening PRs. This is a source review, not a penetration test or a validated production certification. Findings marked pending must be rechecked against the merged code.

## Executive assessment

OpenManage has useful foundations: session tokens are random and stored as hashes, passwords use bcrypt, state-changing API requests require a CSRF cookie/header match, SSH host keys are pinned to an independently supplied fingerprint, SSH private keys are encrypted at rest, enrollment is constrained to private IP literals/TCP 22, and the Compose app runs read-only with dropped Linux capabilities and no-new-privileges.

It is still early-development software and should not be treated as a production management plane. LAN availability is a deployment requirement, but direct HTTP must be understood as an explicitly less-secure mode.

Only open findings are listed below. Findings that were fixed and verified (OM-SAF-01 and OM-SAF-03 to OM-SAF-08: API role enforcement, atomic audit writes, login rate limiting, reproducible dependencies, the restore drill, HTTP request limits, and enrollment failure-path tests) were removed on 2026-11-03; their full text and remediation notes are in the git history of this file.

## Open findings

### OM-SAF-02 — Direct HTTP does not protect credentials or session cookies in transit

**Severity: High when used on an untrusted/shared network; deployment-dependent**

**Status 2026-10-23: partly addressed; still open.** The Compose binding defaults to loopback and LAN access is an explicit choice. The cookie-secure default is still `false`, so HTTPS deployments must set `OPENMANAGE_COOKIE_SECURE=true`.

The default cookie setting is `OPENMANAGE_COOKIE_SECURE=false`, which is necessary for direct HTTP but means the browser can send the session cookie over cleartext HTTP. HttpOnly and SameSite do not encrypt traffic. A LAN-reachable port must therefore be restricted to a trusted network; use HTTPS through a trusted reverse proxy and set `OPENMANAGE_COOKIE_SECURE=true` for routine use. Never port-forward this service to the public internet.

The Compose binding now defaults to `127.0.0.1:8080` (loopback only). LAN access is an explicit `OPENMANAGE_PORT` choice, documented as binding to a specific LAN IP plus firewall restrictions. This is not a substitute for TLS.

## Positive controls observed

- PostgreSQL is not published on a host port by Compose.
- The app container is non-root, read-only, has all capabilities dropped, uses no-new-privileges, and has a small tmpfs.
- The app and database have explicit memory/CPU limits.
- The SSH enrollment transaction couples credential persistence, device status update, and its audit event.
- Private key ciphertext uses AES-GCM with domain-separation associated data and a fresh nonce.
- Arbitrary remote command execution stays disabled: devices are reached only through typed, server-defined operations with policy checks (carried over from OM-SAF-08).
- CI intentionally avoids running untrusted fork pull-request code on any self-hosted runner (WSL2 or the Ubuntu VM).

## Remaining work

Close OM-SAF-02: make HTTPS the documented default deployment, then revisit the cookie-secure default. Writes and firmware upgrades stay behind typed operations, explicit authorization, and tested recovery.
