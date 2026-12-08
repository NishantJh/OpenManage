# Encryption key rotation

Part of the plan · all docs · reviews (S13) · operations: protect the key

Status: tool built 2026-11-25, tested on PostgreSQL 16. Not yet run on production data. Rotation is a gate before the first paid or public release (security review 2026-11-16). Keep the old key and a database dump until the new key is verified.

## Rules that hold

- One 32-byte key from `OPENMANAGE_ENCRYPTION_KEY` (or the first-run key file, `encryptionKey` in `enrollment.go`). It seals every secret column with AES-256-GCM. AAD names the row, so a ciphertext copied to another row will not open.
- Sealed columns and their AADs are listed in operations: protect the key.
- SSH keys use per-device AAD (`sshKeyAADFor`). Old shared-AAD rows are resealed on use.
- The tool re-seals: backups, snapshots, SSH keys (v1 and v2), RADIUS secrets and certificates, shared and guest Wi-Fi passphrases, temporary guest keys, chat tokens, Home Assistant credentials, TOTP secrets, VLAN SSID passphrases, reservation undo blob. TLS keys are re-sealed as bytes.
- The tool does not rotate keyed hashes or digests (client keys, secret digests, snapshot digests). New key means new values, so old client history stops matching. Backup digests are the exception and are rewritten.
- Does not re-encrypt old database dumps or Proxmox backups. Keep the old key while any such dump exists.
- Does not change device SSH keys. Separate later item (roadmap pillar 1).

## Procedure

1. Stop writes: `docker compose stop app`.
2. Back up: database dump and device backup export. Keep both until step 6 passes.
3. New key: `openssl rand -base64 32`. Store it in the password manager first.
4. Dry run, then rotate, with the app stopped. Flags name environment variables, never values:
   ```sh
   docker compose run --rm -e OLD_OPENMANAGE_KEY -e NEW_OPENMANAGE_KEY app rotate-key --dry-run
   docker compose run --rm -e OLD_OPENMANAGE_KEY -e NEW_OPENMANAGE_KEY \
     app rotate-key --old-key-env OLD_OPENMANAGE_KEY --new-key-env NEW_OPENMANAGE_KEY
   ```
   One transaction: `ACCESS EXCLUSIVE` locks with `NOWAIT` on every sealed table; refuses while any device job is in flight; opens each row with the old key and AAD, reseals with the new key, writes back. Any failure rolls back everything. Prints counts per column, never values.
5. Verify in the same transaction: every row opens with the new key only, and every backup digest matches its archive. Failure rolls back and exits non-zero.
6. Set `OPENMANAGE_ENCRYPTION_KEY` to the new value (or replace the key file). Start the app. Check a device read, a snapshot and a backup download.
7. Keep the old key in the vault until the new backup is verified, then destroy it. Delete old device backups that hold rotated secrets.

## Rules for running it

- Never rotate with a device write in progress. The tool refuses, but stop the app first.
- Run `--dry-run` first and keep its output with the dump. It needs no key.
- Never print the old or new key into logs or output.
- Old dumps and Proxmox backups still need the old key, or delete them.
- Device SSH key rotation is a separate later item.
