# Backup and recovery

OpenManage's PostgreSQL database and `OPENMANAGE_ENCRYPTION_KEY` are a coupled recovery set. The database contains SSH private keys encrypted with this key. A database backup without the matching key cannot recover those credentials; a key without the database does not recover inventory or audit history.

## Device configuration backups make dumps more sensitive

OpenManage can store a `sysupgrade -b` archive for every enrolled OpenWrt device, router or access point. The archive holds the device's Wi-Fi keys, RADIUS secrets, SSH host key and root password hash. It is stored encrypted with `OPENMANAGE_ENCRYPTION_KEY`, so a database dump plus that key (or a Proxmox backup of the container, which includes `.env`) is root-equivalent for every managed device. Store dumps and container backups encrypted and off the host, and keep the key apart from them.

Two things to know:

- Older backups keep older secrets. After rotating a leaked Wi-Fi or root password, delete the older device backups in OpenManage, because restoring one brings the old secret back.
- Deleting a backup in OpenManage does not remove it from earlier database dumps or Proxmox backups.

## Protect the encryption key

- Generate a 32-byte key with `openssl rand -base64 32` before enrolling devices.
- Store the exact value of `OPENMANAGE_ENCRYPTION_KEY` in an encrypted password manager or secrets vault, and keep a separately protected recovery copy.
- Do not commit `.env`, print the key into logs, attach it to issues, or store it beside an unencrypted database dump.
- Do not replace the key casually. Existing encrypted credentials require the original key unless a deliberate, tested credential re-encryption/rotation workflow is implemented.

If the key is lost, OpenManage cannot decrypt the SSH credentials stored in the database. Re-enrolling devices with new credentials may be required.

## Create a database backup

Run from the directory containing `compose.yaml`. Ensure the destination is on a protected disk with sufficient free space. This example creates a PostgreSQL custom-format dump and restricts local file permissions:

```sh
umask 077
mkdir -p backups
docker compose stop app
docker compose exec -T db pg_dump -U openmanage -d openmanage --format=custom > "backups/openmanage-$(date +%F-%H%M%S).dump"
docker compose start app
```

If the dump command fails, do not treat the resulting file as a valid backup. Check the command's exit status and logs, and rerun it. Store backup files encrypted and off the host; a backup on the same disk is not disaster recovery.

Keep a record of which application version the dump came from, and preserve the matching encryption key in a separate secure location. Test backups periodically by restoring to an isolated environment.

## Restore a database backup

**This replaces data in the target OpenManage database.** Confirm the target is the intended instance and preserve a current backup before proceeding.

1. Stop the app so it cannot write while recovery is in progress:

   ```sh
   docker compose stop app
   ```

2. Restore the custom-format dump into the existing database. `--clean --if-exists` removes existing objects represented in the archive before recreating them:

   ```sh
   docker compose exec -T db pg_restore --clean --if-exists --no-owner --no-privileges -U openmanage -d openmanage < backups/your-backup.dump
   ```

3. Ensure the original matching `OPENMANAGE_ENCRYPTION_KEY` is present in the app's environment. If the key was stored in `.env`, restore it from the secure copy; do not generate a replacement key for an existing database.
4. Start the app and inspect startup logs and `GET /api/healthz`:

   ```sh
   docker compose start app
   docker compose logs --tail=100 app
   ```

5. Log in and verify inventory and audit history. In a controlled test, verify that an enrolled device's stored credential can still authenticate. Never test recovery against production devices until the restored instance is confirmed healthy.

If the database restore fails, keep the app stopped until the cause is understood. Do not run a partial or unverified restore against the only copy of the data.

## Upgrade PostgreSQL major version

Changing the `db` image to a new PostgreSQL major version does not upgrade the cluster. PostgreSQL 18+ also changed the image layout: the cluster lives in a major-version directory under `/var/lib/postgresql`, so the Compose volume mounts that parent directory instead of `/var/lib/postgresql/data`. The image refuses to start while an older cluster is still in the volume, rather than silently starting with an empty database.

Take a dump first, move the old cluster aside, then restore into the new cluster:

1. Back up the database and keep the matching `OPENMANAGE_ENCRYPTION_KEY` with it, as described above.
2. Stop the app and take a fresh custom-format dump:

   ```sh
   docker compose stop app
   docker compose exec -T db pg_dump -U openmanage -d openmanage --format=custom > backups/pre-upgrade.dump
   ```

3. Stop the database and move the old cluster out of the way. Find the volume name first with `docker volume ls`; Compose normally prefixes the project directory, for example `openmanage_openmanage_db`:

   ```sh
   docker compose stop db
   docker run --rm -v openmanage_openmanage_db:/var/lib/postgresql alpine \
     sh -c 'mv /var/lib/postgresql/data /var/lib/postgresql/data.17'
   ```

4. Pull the new image and start only the database so it initializes an empty cluster:

   ```sh
   docker compose pull db
   docker compose up -d db
   ```

5. Restore the dump into that cluster:

   ```sh
   docker compose exec -T db pg_restore --clean --if-exists --no-owner --no-privileges -U openmanage -d openmanage < backups/pre-upgrade.dump
   ```

6. Start the app, then verify login, inventory, audit history and a stored device credential.

To roll back, stop the stack, move `data.17` back to `data`, and run the previous image and Compose file. Changes made after the upgrade are lost unless they were dumped. Do not delete `data.17` or the volume until the upgraded instance has been verified.

## Recovery drill

`scripts/restore-drill.sh` proves the procedure above on disposable stacks. It needs Docker Compose, `curl`, `python3`, `openssl`, and Go (the credential check runs the app's own encrypt/decrypt code via two skipped-by-default tests in `cmd/openmanage/restore_drill_test.go`). It uses a generated encryption key and fake credentials only.

```sh
scripts/restore-drill.sh
```

The drill:

1. Starts a source stack, creates a device through the API (producing a `device.create` audit row), and stores a fake credential encrypted with the generated key. Real SSH enrollment needs a live router, so the ciphertext is inserted directly.
2. Stops the app and takes a `pg_dump --format=custom`.
3. Starts a second, fresh stack with an empty database and the same key, stops its app, runs `pg_restore --clean --if-exists --no-owner --no-privileges`, and restarts the app.
4. Verifies device and audit row counts match, the device and audit history are visible through the API after login, and the restored ciphertext is byte-identical, decrypts to the original plaintext with the key, and fails with a wrong key.
5. Removes both stacks and volumes, and prints versions and timings.

Ports default to 18081 and 18082 (`OPENMANAGE_DRILL_SRC_PORT`, `OPENMANAGE_DRILL_DST_PORT`). The script never touches your real `.env` or volumes. Timings include building the app image when it is not cached and vary with host speed, so compare them only on the same host.

### Drill record

| Date | Host | Application revision | PostgreSQL | Backup | Restore | Result |
| --- | --- | --- | --- | --- | --- | --- |
| 2026-10-22 | WSL2 Docker (Docker Compose 5.6.0) | ce11f64 | 17.11 | <1 s (16,071-byte dump) | 11 s | Passed |

OM-SAF-06 is satisfied by the passing run recorded above; re-run the drill after schema, backup, or encryption-key handling changes and add a new row.

## Recovery limitations

- This procedure covers the PostgreSQL logical backup and the encryption key, not router configuration backups or the router-side SSH authorized-key state.
- A dump does not back up Compose configuration, the application image, reverse-proxy/TLS configuration, or the key stored outside PostgreSQL. Preserve deployment configuration separately, excluding secrets from source control.
- Validate the process against the PostgreSQL version used by the deployment and test recovery on an isolated stack before relying on it for disaster recovery.
- OpenManage is early-development software. Do not treat this procedure as a substitute for tested, off-host, encrypted backups and a documented recovery exercise.
