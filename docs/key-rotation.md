# Encryption key rotation

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map) · [reviews](reviews.md) (S13) · [operations: protect the key](operations.md#protect-the-encryption-key)

Status: **tool built 2026-11-25, tested on PostgreSQL 16; not yet run on production data.** Rotation is a gate before the first paid or public release ([security review 2026-11-16](reviews/security-review-2026-11-16.md)). Keep the old key and a database dump until the new key is verified.

## 1. The key

- One 32-byte key, base64 encoded, read from `OPENMANAGE_ENCRYPTION_KEY`. If unset, the key file that first-run setup wrote is used (`encryptionKey`, `cmd/openmanage/enrollment.go`).
- The same key seals every secret column: device backups, config snapshots, SSH private keys, RADIUS secrets, chat tokens, shared Wi-Fi passphrases, guest-network passphrases.
- Every sealed value uses AES-256-GCM with an AAD string that names its row. A ciphertext copied to another row fails to open.
- The list of sealed columns, their AAD and what is lost without the key is in [operations: protect the key](operations.md#protect-the-encryption-key).

## 2. What is already in place (S13 part)

- SSH keys: new writes use the per-device AAD `openmanage:ssh-private-key:v2:<device id>` (`sshKeyAADFor`). Old rows with the shared v1 AAD still open once and are resealed to v2 on next use (`openDeviceKey`). Rows used rarely stay v1 until used.
- Backups: `backupKeyVersion = 1` is stored per backup, but the rotation finds rows by their sealed column and AAD, not by a version column.
- Snapshots and shared Wi-Fi secrets are row-bound.
- `openmanage rotate-key` re-seals every column in the [operations list](operations.md#protect-the-encryption-key), including backups, snapshots, SSH keys (v1 and v2), RADIUS secrets and certificates, shared and guest Wi-Fi passphrases, temporary guest keys, chat tokens, Home Assistant credentials, TOTP secrets, VLAN SSID passphrases and the reservation undo blob. TLS keys are re-sealed as bytes, not parsed.

## 3. What the tool does not do

- It does not rotate the keyed hashes and digests (`wifi_clients.client_key`, `device_records` secret digests, snapshot digests); a new key computes different values, so old client history stops matching. It does not change device SSH keys; that stays a separate item ([roadmap](roadmap.md) pillar 1).
- It does not re-encrypt old database dumps or Proxmox backups. Keep the old key as long as any such dump exists.
- It does not add a key-version column to every table; the column list and AADs are the map.

## 4. Procedure

1. Stop writes: stop the app (`docker compose stop app`), so no row changes during the re-seal.
2. Back up: take a database dump and a device-backup export. Keep both until step 6 passes.
3. Make the new key: `openssl rand -base64 32`. Store it in the password manager first.
4. Count first, then rotate while the app is stopped:
   ```sh
   docker compose stop app
   docker compose run --rm -e OLD_OPENMANAGE_KEY -e NEW_OPENMANAGE_KEY app rotate-key --dry-run
   docker compose run --rm -e OLD_OPENMANAGE_KEY -e NEW_OPENMANAGE_KEY \
     app rotate-key --old-key-env OLD_OPENMANAGE_KEY --new-key-env NEW_OPENMANAGE_KEY
   ```
   The flags name environment variables, never key values, so no key appears in the process list. The tool prints one count per sealed column and no value. In one database transaction it:
   - takes `ACCESS EXCLUSIVE` locks on every sealed table with `NOWAIT`, so a running app or an in-flight write makes it refuse instead of waiting;
   - refuses while any device job is still in flight (the same busy list the app uses);
   - opens each sealed row with the old key and its AAD (v1 or v2 for SSH keys);
   - seals it with the new key and the same AAD and writes the row back; any failure rolls the whole transaction back.
5. Verify: the same transaction opens every sealed row with the new key only. A failure rolls back and the database is unchanged; the command then exits non-zero. A success means the old key no longer opens the rows.
6. Switch: set `OPENMANAGE_ENCRYPTION_KEY` to the new value (or replace the key file), start the app, check that a device read, a snapshot and a backup download work.
7. Clean up: keep the old key in the vault until the new backup is verified, then destroy it. Delete old device backups that hold secrets now being rotated ([operations](operations.md#device-configuration-backups-make-dumps-more-sensitive)).

## 5. Rules

- Never rotate with a device write in progress (one change per device, see [settings](settings.md)). The tool refuses, but stop the app first so no new write starts.
- Run `--dry-run` first and keep its output with the database dump. It needs no key.
- Never print the old or new key into logs or the tool's output.
- Old database dumps and Proxmox backups still hold data sealed with the old key. Keep the old key as long as any such dump is kept, or delete the dump.
- SSH key rotation on devices (new keys on the router, removing the old one) is a separate, later item ([roadmap](roadmap.md) pillar 1, "Later").
