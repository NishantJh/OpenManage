# Account security

OpenManage protects your devices and your data from the start. You turn on only the extra protection you want.

## Where to find it

- **Two-step login**: the account menu (your name at the top right) > **Two-step login**.
- **API tokens**: the account menu > **API tokens**. Administrators only.
- **Settings > People**: users and their roles. Disabling a person asks first; they are signed out and cannot sign in until you enable them again.
- **Health & logs > Activity**: the audit trail.

## How to use it

1. To turn on two-step login, open **Two-step login**, scan the key with an authenticator app, and enter the 6-digit code. Keep the recovery codes somewhere safe.
2. Keep your recovery key safe. It is shown once, when the server is set up. Without it, the encrypted device data and backups cannot be recovered.
3. For scripts that only read data, create an API token. The token is shown once. Copy it then.
4. Use it with `curl -H "Authorization: Bearer omt_..." https://<your-openmanage>/api/devices`. A token reads only a fixed list of status paths, including the Roaming findings, plan and apply history. It never reaches secrets, backups or settings.

## What OpenManage does for you

- The browser never sends a shell command. The server runs only a fixed list of named actions.
- SSH host keys are pinned. A changed key is refused until you accept it.
- Device credentials and backups are encrypted. Only the most disruptive actions ask for your password again: a factory reset, a restore, changing your own password and turning off two-step login. Everything else trusts your signed-in session.
- Roles control what each user can do. Every change is logged in the audit trail, which is kept for 90 days.
- Repeated wrong passwords lock the sign-in for a while.
- An API token is limited to 120 requests a minute (then `429`). The list shows when and from which address it was last used. The first use after an idle hour is written to the audit trail.
- HTTPS is the default, behind a reverse proxy. Plain HTTP is safe only on a trusted LAN.

## Safety and limits

- Plain HTTP is for a trusted LAN only.
- To report a security problem, open a private security advisory on the GitHub repository. Do not open a public issue first. See the [security policy](../../SECURITY.md).

Design notes: ../operations.md#protect-the-encryption-key
- Activity shows one row per change: preparing a settings change is not listed, only the applied or rolled-back result.
