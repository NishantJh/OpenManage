# Encryption key rotation

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map) · [reviews](reviews.md) (S13) · [operations: protect the key](operations.md#protect-the-encryption-key)

Status: **procedure written, rotation tool not built, not tested on a real database.** Rotation is a gate before the first paid or public release ([security review 2026-11-16](reviews/security-review-2026-11-16.md)). Until the tool exists, do not rotate; keep the key and back it up.

## 1. The key

- One 32-byte key, base64 encoded, read from `OPENMANAGE_ENCRYPTION_KEY`. If unset, the key file that first-run setup wrote is used (`encryptionKey`, `cmd/openmanage/enrollment.go`).
- The same key seals every secret column: device backups, config snapshots, SSH private keys, RADIUS secrets, chat tokens, shared Wi-Fi passphrases, guest-network passphrases.
- Every sealed value uses AES-256-GCM with an AAD string that names its row. A ciphertext copied to another row fails to open.
- The list of sealed columns, their AAD and what is lost without the key is in [operations: protect the key](operations.md#protect-the-encryption-key).

## 2. What is already in place (S13 part)

- SSH keys: new writes use the per-device AAD `openmanage:ssh-private-key:v2:<device id>` (`sshKeyAADFor`). Old rows with the shared v1 AAD still open once and are resealed to v2 on next use (`openDeviceKey`). Rows used rarely stay v1 until used.
- Backups: `backupKeyVersion = 1` is stored per backup, so a rotation tool can find them.
- Snapshots and shared Wi-Fi secrets are row-bound.

## 3. What is not built

- No command or endpoint that rotates the key. No code that re-seals every table.
- No key-version column on every sealed table. Backups have one; the others must be found by their AAD and column.
- No test that proves a full re-seal leaves every row readable under the new key.

## 4. Procedure to build (planned steps)

1. Stop writes: stop the app (`docker compose stop app`), so no row changes during the re-seal.
2. Back up: take a database dump and a device-backup export. Keep both until step 6 passes.
3. Make the new key: `openssl rand -base64 32`. Store it in the password manager first.
4. Run the rotation tool (to build). In one database transaction it:
   - opens each sealed row with the old key and its AAD (v1 or v2 for SSH keys);
   - seals it with the new key and the same AAD;
   - writes the row back; any failure rolls the whole transaction back.
5. Verify: open every sealed row with the new key only. Any failure means abort; the transaction already rolled back.
6. Switch: set `OPENMANAGE_ENCRYPTION_KEY` to the new value (or replace the key file), start the app, check that a device read, a snapshot and a backup download work.
7. Clean up: keep the old key in the vault until the new backup is verified, then destroy it. Delete old device backups that hold secrets now being rotated ([operations](operations.md#device-configuration-backups-make-dumps-more-sensitive)).

## 5. Rules

- Never rotate with a device write in progress (one change per device, see [settings](settings.md)).
- Never print the old or new key into logs or the tool's output.
- Old database dumps and Proxmox backups still hold data sealed with the old key. Keep the old key as long as any such dump is kept, or delete the dump.
- SSH key rotation on devices (new keys on the router, removing the old one) is a separate, later item ([roadmap](roadmap.md) pillar 1, "Later").
