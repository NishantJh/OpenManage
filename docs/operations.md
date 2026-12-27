# Operations

Part of the [docs](README.md). Install first: [install](install.md).

This page covers running a deployment: the Proxmox host, HTTPS, the encryption key and its rotation, backups and restores, PostgreSQL upgrades, and monitoring.

Contents:

- [Proxmox LXC](#proxmox-lxc)
- [HTTPS deployment (recommended default)](#https-deployment-recommended-default)
- [Protect the encryption key](#protect-the-encryption-key)
- [Backup and recovery](#backup-and-recovery)
- [Wi-Fi sign-in (RADIUS)](#wi-fi-sign-in-radius)
- [Monitoring](#monitoring)

## Proxmox LXC

This runs OpenManage in an unprivileged Proxmox LXC container with Docker. The examples use `192.168.1.10` for the container. Replace it with your own address.

### Create the container

In the Proxmox web UI, choose **Create CT**:

- **Template:** Debian 12.
- **Unprivileged container:** yes. Under **Options > Features**, turn on **nesting** and **keyctl**. Docker needs both.
- **Resources:** 2 cores, 2 GiB memory, 16 GiB disk. The running app stays well under 512 MiB.
- **Network:** bridge `vmbr0`, a static address such as `192.168.1.10/24`, with your router as gateway.
- **Options:** start at boot.

From the Proxmox shell:

```sh
pct create 120 local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst \
  --hostname openmanage --unprivileged 1 --features nesting=1,keyctl=1 \
  --cores 2 --memory 2048 --rootfs local-lvm:16 \
  --net0 name=eth0,bridge=vmbr0,ip=192.168.1.10/24,gw=192.168.1.1 \
  --onboot 1 --start 1
```

If the Proxmox firewall is on for the container, allow TCP 8080 and UDP 1812 from the LAN.

### Install OpenManage in the container

In the container console (`pct enter 120`), install Docker and then follow the [Docker Compose](install.md#docker-compose) steps in `/opt/openmanage`. In `.env`:

- Set `OPENMANAGE_PORT` to the container's LAN address, for example `192.168.1.10:8080`.
- Set `OPENMANAGE_IMAGE` to the published image so nothing is built in the container.

This is plain HTTP. That is fine on a trusted home LAN only. For anything else, set up [HTTPS](#https-deployment-recommended-default).

Both services use `restart: unless-stopped`, so they return when the container boots.

### Add a device

On **Devices > Add device**, enter the device's LAN address and choose **Find device**. OpenManage reads the SSH host-key fingerprint. Compare it with the device's own value, for example with `dropbearkey -y -f /etc/dropbear/dropbear_ed25519_host_key` followed by `ssh-keygen -lf`. Every later connection must present that same key.

Then enter the device's **root password** and choose **Add and connect**:

- The password is used for one login. It is not saved, logged or written to the audit trail.
- OpenManage installs a key it generates for the device, checks that key login works, and then discards the password.
- The router password stays valid. OpenManage never changes it. You can turn off SSH password login in LuCI under **System > Administration > SSH Access**.
- To remove OpenManage's access later, delete the line ending in `openmanage` from `/etc/dropbear/authorized_keys` on each device. Deleting the device in OpenManage does not remove that line.

Use HTTPS if you open OpenManage from another machine. The password travels from the browser to OpenManage.

Advanced: a key you create yourself can be used instead of the root password. Choose **Advanced / manual** in the wizard, then paste the username, fingerprint and private key. `host_key_mismatch` means the fingerprint is wrong. `ssh_auth_failed` means the public key is not on the device.

### Backups for the container

Back up the container with Proxmox (vzdump) and take database dumps as described in [Backup and recovery](#backup-and-recovery). A container backup includes `.env`. Store it with the same care as the encryption key.

## HTTPS deployment (recommended default)

OpenManage serves plain HTTP on its own port. For routine use, put a TLS reverse proxy in front of it, so logins and session cookies are encrypted in transit.

### Steps

1. Keep `OPENMANAGE_PORT=127.0.0.1:8080`. The proxy runs on the same host and is the only thing the LAN reaches.
2. In `.env`, set `OPENMANAGE_COOKIE_SECURE=true`. Then run `docker compose up -d`. The default is `false`. A Secure cookie breaks plain-HTTP logins, so keep `false` only for first setup on loopback or a trusted LAN.
3. Set `OPENMANAGE_TRUSTED_PROXY` to the proxy's IP or CIDR, comma-separated for several. Without it, every user shares the proxy's address, so ten wrong logins lock everyone out. Only that peer's `X-Forwarded-For` is trusted. HSTS is sent when cookies are Secure.
4. Run a reverse proxy with a certificate your browsers trust. Caddy example (`Caddyfile`):

   ```
   openmanage.home.arpa {
       tls internal
       reverse_proxy 127.0.0.1:8080
   }
   ```

   `tls internal` uses Caddy's own CA. Install its root certificate on your devices. For a public DNS name, drop `tls internal` and Caddy gets a Let's Encrypt certificate. Nginx, Traefik or a Proxmox-side proxy work the same way.
5. Open `https://openmanage.home.arpa` and sign in. In the browser's developer tools, confirm the session cookie has the `Secure` flag.

### Rules

- With `OPENMANAGE_COOKIE_SECURE=true`, a plain-HTTP sign-in fails. The sign-in page says to use `https://`.
- Never port-forward the app or the proxy to the internet.
- Direct HTTP on a LAN IP is the weaker fallback. Use it only on a trusted, isolated LAN, never on guest or shared Wi-Fi.
- Installing the app as a browser app (PWA) and the service worker need HTTPS with a trusted certificate. `localhost` is the exception for local tests.
- Back up proxy configuration and certificates separately.

## Protect the encryption key

`OPENMANAGE_ENCRYPTION_KEY` seals every stored secret. Treat it as part of the database.

- Generate a 32-byte key with `openssl rand -base64 32` before you add devices.
- Store the exact value in an encrypted password manager or vault, plus a separate recovery copy.
- Do not commit `.env`, print the key into logs, attach it to issues, or store it beside an unencrypted database dump.
- With `OPENMANAGE_ADMIN_*` set, first-run setup does not run, so no key file is made. Set `OPENMANAGE_ENCRYPTION_KEY` yourself.
- On first-run setup, OpenManage writes the key to `/data/encryption.key` in the `openmanage_data` volume, and shows it once as the recovery key. To restore on a new host, set that value as `OPENMANAGE_ENCRYPTION_KEY`.
- The container runs as UID 100 and GID 101. Keep the `openmanage_data` volume owned by that user. If the key file cannot be read, `/api/healthz` reports degraded, Home shows a warning, and the startup log names the file. Fix ownership with `docker run --rm -v <project>_openmanage_data:/data alpine chown -R 100:101 /data`.
- Do not replace the key casually. Existing encrypted data needs the original key. Use only the rotation procedure below.
- At startup, OpenManage opens one sealed row and logs which key source it used (`OPENMANAGE_ENCRYPTION_KEY` or the key file). A wrong key is logged and `/api/healthz` reports degraded, so the app does not look healthy until the first read fails. If no key is configured yet, the log says to set `OPENMANAGE_ENCRYPTION_KEY`, or that first-run setup, if pending, will create the key file.

### What the key seals

Every column below is sealed with AES-256-GCM. Each value is bound to its row by additional authenticated data (AAD), so a copied ciphertext fails to open. The list is complete for `openmanage rotate-key`.

| What it is | Column | Lost if the key is lost |
| --- | --- | --- |
| Device configuration backups (`sysupgrade -b`) | `device_backups.ciphertext` | Stored backups are unreadable and must be deleted. Restore and pinned pre-flash backups are gone. |
| Configuration snapshots (`uci export`) | `config_snapshots.ciphertext` | Snapshot text is unreadable until each device is read again. Drift history is lost. |
| Enrolled devices' SSH private keys | `device_credentials.private_key_ciphertext` | OpenManage cannot reach any device. Each device must be enrolled again. |
| RADIUS server TLS keys | `radius_certificate.ca_key_ciphertext`, `radius_certificate.server_key_ciphertext` | Wi-Fi clients must trust a new CA. |
| RADIUS client shared secrets | `radius_clients.secret_ciphertext` | The built-in RADIUS server cannot authenticate those APs. Re-enter the secrets. |
| Fleet-shared Wi-Fi passphrase | `shared_wifi_secrets.ciphertext` | Re-enter it on the Shared Wi-Fi page. |
| Pending Wi-Fi passphrase changes (new and old) | `wifi_secret_changes.new_ciphertext`, `.old_ciphertext` | In-flight changes and their undo are lost. Finished rows are already cleared. |
| VLAN SSID passphrase | `vlan_ssid_runs.secret_ciphertext` | A previewed or undoable run loses its passphrase. Applied SSIDs stay on devices. |
| DHCP reservation undo values | `config_changes.reservation_change` (`.sealed`) | Recent reservation changes cannot be undone from OpenManage. |
| Tracked Wi-Fi client MACs | `wifi_clients.mac_ciphertext` | Tracked clients must be named again. |
| Chat credentials (Telegram token, Discord webhook) | `chat_destinations.secret_ciphertext` | Re-enter the credentials. |
| Guest bot allowlist chat IDs | `bot_chat_roles.chat_id_ciphertext` | Re-add the chats. |
| Temporary guest pass keys | `guest_pass_keys.key_ciphertext` | Unexpired guest QR codes cannot be shown again. Keys on devices keep working until they expire. |
| Home Assistant MQTT credentials | `home_assistant_settings.credentials_ciphertext` | Room-presence publishing stops until re-entered. |
| Home Assistant API token | `ha_api_settings.token_ciphertext` | Placement-hint import stops until re-entered. |
| User two-step (TOTP) secrets | `user_totp.secret_ciphertext` | Users with two-step login cannot verify codes until an admin resets TOTP. |
| VLAN phase 2 guest passphrases | `vlan2_runs.secret_ciphertext` | Previewed VLAN phase 2 AP guest runs lose their sealed passphrase; preview again. |
| First-contact temporary SSH setup keys | `first_contact_runs.private_key_ciphertext` | Active first-contact discovery runs lose their temporary key; start a new run. |
| Mesh undo snapshots | `mesh_apply_undo.state` | Stored mesh undo snapshots cannot be decrypted; mesh links stay up on devices. |

Not covered by the key:

- Login and Wi-Fi user passwords are bcrypt hashes (`users.password_hash`, `network_users.password_hash`).
- The PostgreSQL password lives in `.env`, outside the database.
- TLS certificates for the public face of the app belong to the reverse proxy.
- Device SSH host keys are not stored. Only their fingerprints are.
- Session cookies and CSRF tokens are not stored.

Three values depend on the key but are not sealed: `wifi_clients.client_key`, the record secret digests in `device_records`, and the snapshot digest. They hold no recoverable secret. A different key computes different values, so client history stops matching.

### Rotate the key

Rotation re-seals every column above in one transaction. Keep the old key and a database dump until the new key is verified.

1. **Stop writes.** Stop the app so no row changes during the re-seal:

   ```sh
   docker compose stop app
   ```

2. **Back up.** Take a database dump (see [Create a database backup](#create-a-database-backup)). Keep it until step 6 passes.
3. **Make the new key.** Run `openssl rand -base64 32` and store the result in your vault first. The rotation tool reads the old key from an environment variable, not from the key file. If the app uses `/data/encryption.key` and `OPENMANAGE_ENCRYPTION_KEY` is unset, set `OPENMANAGE_ENCRYPTION_KEY` to that file's value before you rotate.
4. **Count, then rotate.** Put the old and new keys in environment variables. The flags name the variables, so no key value appears in the process list:

   ```sh
   docker compose run --rm -e OLD_OPENMANAGE_KEY -e NEW_OPENMANAGE_KEY app rotate-key --dry-run
   docker compose run --rm -e OLD_OPENMANAGE_KEY -e NEW_OPENMANAGE_KEY \
     app rotate-key --old-key-env OLD_OPENMANAGE_KEY --new-key-env NEW_OPENMANAGE_KEY
   ```

   The tool prints one count per sealed column and never prints a key. The dry run and the real run report the same columns. In one transaction, it:

   - locks every sealed table with `NOWAIT`, so a running app makes it refuse rather than wait;
   - refuses while any device job is in flight;
   - opens each sealed row with the old key and its AAD, seals it with the new key and the same AAD, and writes it back.

   Any failure rolls back the whole transaction.
5. **Verify.** In the same transaction, the tool opens every row with the new key only and checks each backup digest against its archive. A failure rolls back and exits non-zero.
6. **Switch.** Set `OPENMANAGE_ENCRYPTION_KEY` to the new value, start the app, and check that a device read, a snapshot and a backup download work.
7. **Clean up.** Destroy the old key only after the new backup is verified. Delete old device backups that hold secrets now being rotated.

Rules:

- Rotate only with the app stopped and no device write in progress.
- Set the old key explicitly. The tool reads it from an environment variable; it does not read `/data/encryption.key`. If your key lives only in that file, export its value as `OPENMANAGE_ENCRYPTION_KEY` for the rotation.
- Keep the `--dry-run` output with the dump. It needs no key.
- Old dumps and Proxmox backups still hold data under the old key. Keep the old key while any of them is kept.
- The keyed hashes and digests are not rotated. Client history stops matching after rotation.
- Device SSH keys are not rotated by this tool. Replacing them on the devices is a separate task.

## Backup and recovery

The PostgreSQL database and `OPENMANAGE_ENCRYPTION_KEY` form one recovery set. A database backup without the matching key cannot recover credentials. A key without the database recovers no inventory or history.

### Device configuration backups make dumps more sensitive

OpenManage can store a `sysupgrade -b` archive for each enrolled OpenWrt device. An archive holds Wi-Fi keys, RADIUS secrets, the SSH host key and the root password hash. Archives are encrypted with the key. So a database dump plus the key, or a Proxmox backup of the container (which includes `.env`), gives full access to every managed device.

A dump is sensitive even without the key. Settings that pages read are stored readable in `device_records` and `device_changes`. Passwords, keys, SIM PINs, SNMP communities, DDNS tokens and URL passwords are stored only as keyed digests. Treat every dump as private.

Two things to know:

- Older backups keep older secrets. After you rotate a leaked Wi-Fi or root password, delete the older device backups. Restoring one brings the old secret back.
- Deleting a backup in OpenManage does not remove it from earlier dumps or Proxmox backups.

### Create a database backup

Run this from the directory that contains `compose.yaml`. Write the file to a protected disk with enough free space:

```sh
umask 077
mkdir -p backups
docker compose stop app
docker compose exec -T db pg_dump -U openmanage -d openmanage --format=custom > "backups/openmanage-$(date +%F-%H%M%S).dump"
docker compose start app
```

If `pg_dump` fails, the file is not a valid backup. Check the exit status and rerun. Store backups encrypted and off the host. A backup on the same disk is not disaster recovery. Record which application version the dump came from, and keep the matching key separately.

### Restore a database backup

**A restore replaces data in the target database.** Confirm the target is the intended instance, and keep a current backup first.

1. Stop the app:

   ```sh
   docker compose stop app
   ```

2. Restore the dump. `--clean --if-exists` removes objects in the archive before it recreates them:

   ```sh
   docker compose exec -T db pg_restore --clean --if-exists --no-owner --no-privileges -U openmanage -d openmanage < backups/your-backup.dump
   ```

3. Make sure the original matching `OPENMANAGE_ENCRYPTION_KEY` is in the app's environment. Do not generate a new key for an existing database.
4. Start the app and check the logs and `GET /api/healthz`:

   ```sh
   docker compose start app
   docker compose logs --tail=100 app
   ```

5. Sign in. Check inventory and audit history. In a test, confirm that a device's stored credential still authenticates. Test against production devices only after the restored instance is healthy.

If the restore fails, keep the app stopped until the cause is known. Do not run a partial or unverified restore against the only copy of the data.

### Upgrade the PostgreSQL major version

Changing the `db` image does not upgrade the data. PostgreSQL 18 and later store the cluster in a major-version directory, so the Compose volume mounts the parent directory. The image refuses to start while an older cluster is in the volume.

1. Back up the database and keep the matching key with it.
2. Stop the app and take a fresh dump:

   ```sh
   docker compose stop app
   docker compose exec -T db pg_dump -U openmanage -d openmanage --format=custom > backups/pre-upgrade.dump
   ```

3. Stop the database and move the old cluster aside. Find the volume name with `docker volume ls`. Compose usually prefixes the project folder, for example `openmanage_openmanage_db`:

   ```sh
   docker compose stop db
   docker run --rm -v openmanage_openmanage_db:/var/lib/postgresql alpine \
     sh -c 'mv /var/lib/postgresql/data /var/lib/postgresql/data.17'
   ```

4. Pull the new image and start only the database, so it creates an empty cluster:

   ```sh
   docker compose pull db
   docker compose up -d db
   ```

5. Restore the dump with the command in [Restore a database backup](#restore-a-database-backup).
6. Start the app. Check sign-in, inventory, audit history and one stored device credential.

To roll back, stop the stack, move `data.17` back to `data`, and run the previous image and Compose file. Changes made after the upgrade are lost unless dumped. Keep `data.17` until the upgraded instance is verified.

### Recovery drill

`scripts/restore-drill.sh` runs the procedure above on disposable stacks. It needs Docker Compose, `curl`, `python3`, `openssl` and Go. It uses a generated key and fake credentials only. It never touches your `.env` or volumes.

```sh
scripts/restore-drill.sh
```

The drill starts a source stack, creates a device and an audit row, and stores a fake encrypted credential. It dumps the source, restores into an empty second stack with the same key, and checks:

- device and audit row counts match;
- the restored ciphertext is byte-identical, decrypts with the key, and fails with a wrong key.

Ports default to 18081 and 18082 (`OPENMANAGE_DRILL_SRC_PORT`, `OPENMANAGE_DRILL_DST_PORT`). Re-run the drill after any change to the schema, backups or key handling. Timings depend on the host, so compare them only on the same host.

### Limits

- This procedure covers the PostgreSQL dump and the key. It does not cover router configuration backups or authorized keys on the routers.
- A dump does not include Compose files, the app image, proxy and TLS configuration, or the key. Keep deployment configuration in a separate, secret-free place.
- Test recovery on an isolated stack before you rely on it for disaster recovery.

## Wi-Fi sign-in (RADIUS)

OpenManage can answer RADIUS for WPA2-Enterprise sign-in. It is off by default. The full setup, including the AP commands and the iPhone test, is in [Wi-Fi sign-in setup](radius.md).

In short: press **Turn on** on the Wi-Fi users tab. In Docker, publish UDP 1812 on the LAN address only and run `docker compose up -d`. Never forward UDP 1812 from the internet. Packets are accepted only from an enrolled AP's inventory address.

## Monitoring

Monitoring is an opt-in background check. It is off by default. An administrator turns it on under the dashboard's settings. The settings and history are stored in PostgreSQL, and survive restarts.

- **Interval:** 60 to 3600 seconds.
- **What it runs:** fixed, read-only OpenWrt health commands over the stored SSH credential, with the pinned host key. It never runs a command typed in the UI.
- **Results:** device, status, a sanitized reason, start and end times, and duration. History is kept for 30 days.
- **Status meaning:** a TCP/22 failure marks a device offline. A failed diagnostic on a reachable device marks it degraded. A credential or host-key failure is recorded as an error and does not mark the device offline.
- **Scheduler:** polls its settings every 15 seconds, takes at most five due devices per batch, and runs up to three checks at once. Each check has a 20-second deadline. A PostgreSQL advisory lock stops two app instances from running the same batch.
- **Limits:** no automatic configuration changes and no alerts from monitoring itself. Monitoring runs only while the app is running. On restart, due checks resume.

The same settings row also controls scheduled configuration snapshots, device backups, Wi-Fi client tracking, usage tracking and the weekly digest. Their fields are listed in [API](api.md#health-and-monitoring).

Redis is not used. The settings are one small row, and device credentials should not be cached. Reconsider a cache only after measurements show a need.
