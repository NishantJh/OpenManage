# Security

Part of the [docs](../README.md). Deeper: [operations](../operations.md), [key rotation](../dev/design/key-rotation.md).

## Instead of the terminal
Key pinning, encryption and audit happen without you setting them up. HTTPS and two-step login are settings pages, not config files.

- **Typed operations only.** The browser never sends shell commands; the server runs fixed, named actions.
- **Pinned SSH host keys** per device.
- **Encrypted secrets:** device credentials and backups are encrypted with your recovery key. Keep it safe.
- **Roles, audit trail** (90 days) and read-only API tokens.
- **Optional two-step login** (TOTP).
- **HTTPS** by default behind a reverse proxy; plain HTTP only on a trusted LAN.
- Password re-check before restore, enroll and reboot.
- Every password box has an eye button to show what you typed. If the server needs HTTPS and you opened the http:// address, sign-in says so instead of "session expired".

Found a security problem? Open a private security advisory on the GitHub repository.
