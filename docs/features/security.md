# Security

Part of the [docs](../README.md). For more, see [operations](../operations.md) and the [key rotation design](../dev/design/key-rotation.md).

## What is protected for you

You do not need to set most of this up. It works from the start.

- **Typed operations only.** The browser never sends shell commands. The server runs a fixed list of named actions.
- **Pinned SSH host keys.** Each device's key is remembered, so a changed key is noticed.
- **Encrypted secrets.** Device credentials and backups are encrypted with your recovery key. Keep that key safe. Without it, the encrypted data cannot be recovered.
- **Roles and an audit trail.** The audit trail is kept for 90 days. You can also create read-only API tokens.
- **Password re-checks.** OpenManage asks for your password again before a restore, an enrollment or a reboot.
- **HTTPS by default,** behind a reverse proxy. Plain HTTP is only safe on a trusted LAN.

## Things you can turn on

- **Two-step login (TOTP).** Turn this on in the settings if you want a code from an authenticator app each time you sign in.

## Small things that help

Every password box has an eye button, so you can check what you typed. If the server needs HTTPS and you opened the `http://` address, the sign-in page says so. It does not just say "session expired", which would be confusing.

## Found a security problem?

Open a private security advisory on the GitHub repository. Please do not post it as a public issue first.
