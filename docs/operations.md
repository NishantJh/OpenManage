# Operations

Part of the [plan](../plan.md) · [all docs](../plan.md#docs-map)

Install, back up, secure and monitor a deployment.

Contents:

- [Home setup on Proxmox: install, add devices, get ready for Wi-Fi sign-in](#home-setup-on-proxmox-install-add-devices-get-ready-for-wi-fi-sign-in)
- [Backup and recovery](#backup-and-recovery)
- [HTTPS deployment (recommended default)](#https-deployment-recommended-default)
- [Persistent monitoring (MVP)](#persistent-monitoring-mvp)
- [Web demo](#web-demo)


## Home setup on Proxmox: install, add devices, get ready for Wi-Fi sign-in

This walks through running OpenManage with Docker inside a Proxmox LXC container, adding an OpenWrt router and access points, and preparing for [Wi-Fi sign-in setup](radius.md#wi-fi-sign-in-with-built-in-radius-setup-and-iphone-test). Addresses below are examples: `192.168.1.10` is the container, `192.168.1.2` an AP. Deleting the container removes OpenManage, but not the key it installed on each device. Remove that too (see step 3).

### 1. Create the container

Access points send RADIUS over UDP 1812, and OpenManage accepts a request only if its source address is the AP's own LAN address. A container on the LAN bridge has its own address and receives packets unchanged, so no port forwarding tricks are needed.

In the Proxmox web UI, **Create CT**:

- **Template**: Debian 12 (download it under *local → CT Templates* if needed).
- **Unprivileged container**: yes. Under **Options → Features**, turn on **nesting** and **keyctl** (Docker needs both in an unprivileged container).
- **Resources**: 2 cores, 2 GiB memory, 16 GiB disk. The image build (frontend and Go) needs the memory; the running app stays well under 512 MiB.
- **Network**: bridge `vmbr0`, a static IPv4 address such as `192.168.1.10/24` with your router as gateway (or DHCP with a reservation). The APs are configured with this address.
- **Options**: Start at boot.

Or from the Proxmox shell (adjust the storage, template name and addresses):

```sh
pct create 120 local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst \
  --hostname openmanage --unprivileged 1 --features nesting=1,keyctl=1 \
  --cores 2 --memory 2048 --rootfs local-lvm:16 \
  --net0 name=eth0,bridge=vmbr0,ip=192.168.1.10/24,gw=192.168.1.1 \
  --onboot 1 --start 1
```

If the Proxmox firewall is enabled for the container, allow TCP 8080 and UDP 1812 from the LAN.

### 2. Install Docker and OpenManage

In the container's console (`pct enter 120`):

```sh
apt update && apt install -y curl git openssl openssh-client tcpdump
curl -fsSL https://get.docker.com | sh
docker run --rm hello-world
```

Then OpenManage:

```sh
git clone https://github.com/NishantJh/OpenManage.git /opt/openmanage && cd /opt/openmanage
cp .env.example .env
openssl rand -base64 24   # POSTGRES_PASSWORD
```

Edit `.env` with that value. The administrator and the encryption key are made in the browser on first start: the setup screen asks for the one-time setup code printed by `docker compose logs app`, then shows the recovery key once. (Advanced: set `OPENMANAGE_ADMIN_USERNAME`, `OPENMANAGE_ADMIN_PASSWORD` and `OPENMANAGE_ENCRYPTION_KEY` yourself to skip the screen.) Uncomment and set `OPENMANAGE_IMAGE=ghcr.io/nishantjh/openmanage:latest` (the prebuilt image, so nothing is built on the container), and change `OPENMANAGE_PORT=192.168.1.10:8080` so the dashboard is reachable from the LAN. That is plain HTTP: fine for a trusted home LAN, but do not use it from guest or shared networks (see step 5 of the README's Quick install). Store the recovery key (the encryption key) in your password manager: without it, the stored SSH keys and RADIUS secrets cannot be recovered ([Backup and recovery](#backup-and-recovery)).

```sh
docker compose pull app
docker compose up -d
docker compose logs -f app   # wait for "OpenManage listening on :8080", then Ctrl+C
```

Sign in at `http://192.168.1.10:8080` as `admin` with the password from `.env`. Both services use `restart: unless-stopped`, so they come back when the container boots.

#### Updating

A prebuilt image is published to GitHub Container Registry every night when `main` has changed (tags `latest` and `main`), and on each release tag `vX.Y.Z` (tag `vX.Y.Z`), and `OPENMANAGE_IMAGE` in `.env` (set in step 2) points at it, so the container never builds anything. For each update:

```sh
cd /opt/openmanage
git pull
docker compose pull app
docker compose up -d
```

`git pull` brings in any `compose.yaml` or `.env.example` changes; the image itself comes from `pull`. Database changes apply on start. To pin or go back to a known version, set `OPENMANAGE_IMAGE` to `ghcr.io/nishantjh/openmanage:v<X.Y.Z>` (a release) or `:sha-<commit>` and run `docker compose up -d`. A merge shows up in `latest` after the next nightly build, not at once; to get it sooner, run the **Publish image** workflow by hand. Not every commit has a `sha-` tag, so pick one that exists in the package list. If `pull` is denied, the package is private: open the repository's **Packages** on GitHub, choose `openmanage`, and set its visibility to public (the image holds no secrets; they come from `.env`). Only if you leave `OPENMANAGE_IMAGE` unset does Compose use a locally built image (`docker compose up -d --build`); that is not the recommended route.

### 3. Add each OpenWrt device

You need only the device's LAN IP address and its **root password** (the one you use to sign in to LuCI; set one first if the router has none). On **Devices → Add device**:

1. Enter the IP address and choose **Find device**. OpenManage reads the device's SSH host-key fingerprint and shows it. On a trusted home network you can accept it; if you want to be certain, compare it with the device's own value (`dropbearkey -y -f /etc/dropbear/dropbear_ed25519_host_key`, then `ssh-keygen -lf`). Every later connection must present exactly this key.
2. Tick the box confirming you trust the fingerprint. Optionally give the device a name and choose its role (**Access point** or **Router / gateway**). Enter the root password and choose **Add and connect**. OpenManage signs in once, installs a key it generates for this device, checks that key login works, then discards the password.

**What happens to the root password:** it is used for that one login only. It is not saved in the database, written to logs, or recorded in the audit trail, and the server clears its copy straight after the login. It stays valid on the router (OpenManage never changes it), so once the key works you can turn off SSH password login in LuCI (**System → Administration → SSH Access**). Use HTTPS if you open OpenManage from another machine, because the password travels from your browser to OpenManage. To remove OpenManage's access later, delete the line ending in `openmanage` from `/etc/dropbear/authorized_keys` on each device. Deleting the device in OpenManage does not remove that line.

The wizard then runs a health check, which fills in the model and firmware.

#### Advanced: add to the inventory first

The wizard's **Advanced / manual** link opens a form that only records the device (name, address, role). It has the same RADIUS tick box. To manage that device later, press the key icon on its row: a device without an OpenManage key opens the same wizard for it (root password once, RADIUS tick box included). A device that already has a key gets the **Replace SSH key** form instead.

To use a key you made instead of the root password, choose **Advanced / manual** inside that wizard. In the container create the key with `ssh-keygen -t ed25519 -N "" -C openmanage -f ~/.ssh/openmanage_ap1`, add the `.pub` contents under LuCI **System → Administration → SSH-Keys**, get the fingerprint from the router console as above, and paste the username, fingerprint and private key. `host_key_mismatch` means the fingerprint is wrong or from another key type; `ssh_auth_failed` means the public key is not on the device.

### 4. Turn on RADIUS (optional)

Skip this unless you want Wi-Fi sign-in; it is off by default and nothing about RADIUS appears in the dashboard's add-device screens until you turn it on:

1. Add `OPENMANAGE_RADIUS_LISTEN=:1812` to `.env`.
2. In `compose.yaml`, under the `app` service `ports:`, add the container's address: `- "192.168.1.10:1812:1812/udp"`.
3. `docker compose up -d`. The **Wi-Fi sign-in (RADIUS)** section now says RADIUS is listening and shows the server certificate.

Then tick **Also let this device check Wi-Fi sign-ins (RADIUS)** when you add each access point. The tick box is in the Add device wizard, in the **Advanced / manual** form, and in the wizard the key icon opens for a device without a key. For a device that is already set up, press **+** (Create secret) on its row on the Configuration page.

OpenManage creates the shared secret and shows it once, together with every step to finish on the AP: the SSH command, a check that the AP can do WPA2-Enterprise, a backup of its Wi-Fi settings, the commands that turn on RADIUS on its **existing** Wi-Fi networks (all of them, or only the ones you name), and the undo command. The secret and port are already filled in. Type the OpenManage LAN address the first time; it is saved and filled in for every later device. No new Wi-Fi network is created. **Switching changes those networks for every device on them: the old Wi-Fi password stops working, and devices can only rejoin with a Wi-Fi user (username and password). Most smart-home devices cannot do that.** The commands stay hidden until you tick that you understand this.

Then follow [Wi-Fi sign-in setup](radius.md#wi-fi-sign-in-with-built-in-radius-setup-and-iphone-test) from step 2 to add a Wi-Fi user and install the iPhone profile.

If the AP's requests do not arrive (no audit event when the phone tries to join), run `tcpdump -ni eth0 udp port 1812` in the container while the phone joins. Nothing at all means the AP points elsewhere or a firewall drops it; packets arriving while the dashboard's "Ignored packets" count rises means the source address or secret does not match the device's inventory entry.

### Backups

Take Proxmox backups of the container (vzdump) and follow [Backup and recovery](#backup-and-recovery) for database dumps. A container backup includes `.env`, so store it as carefully as the encryption key. With device configuration backups enabled, a container backup or database dump plus the key is root-equivalent for every managed router and access point, so keep these files encrypted and off the host.

## Backup and recovery

OpenManage's PostgreSQL database and `OPENMANAGE_ENCRYPTION_KEY` are a coupled recovery set. When first-run setup made the key, it lives in the `openmanage_data` volume (`/data/encryption.key`) and the setup screen showed it once as the recovery key; to restore on a new host, set that value as `OPENMANAGE_ENCRYPTION_KEY`. The database contains SSH private keys encrypted with this key. A database backup without the matching key cannot recover those credentials; a key without the database does not recover inventory or audit history.

### Device configuration backups make dumps more sensitive

OpenManage can store a `sysupgrade -b` archive for every enrolled OpenWrt device, router or access point. The archive holds the device's Wi-Fi keys, RADIUS secrets, SSH host key and root password hash. It is stored encrypted with `OPENMANAGE_ENCRYPTION_KEY`, so a database dump plus that key (or a Proxmox backup of the container, which includes `.env`) is root-equivalent for every managed device. Store dumps and container backups encrypted and off the host, and keep the key apart from them.

A dump is sensitive even without the key: settings that pages read (internet login name, firewall rules, address lists) are stored readable in `device_records` and `device_changes`. Secrets (passwords, keys, SIM PIN, SNMP community, DDNS tokens, URL passwords) and every setting of packages OpenManage has no page for are stored only as keyed digests (security re-review N1, fixed). Treat every dump as private.

Two things to know:

- Older backups keep older secrets. After rotating a leaked Wi-Fi or root password, delete the older device backups in OpenManage, because restoring one brings the old secret back.
- Deleting a backup in OpenManage does not remove it from earlier database dumps or Proxmox backups.

### Protect the encryption key

- Generate a 32-byte key with `openssl rand -base64 32` before enrolling devices.
- Store the exact value of `OPENMANAGE_ENCRYPTION_KEY` in an encrypted password manager or secrets vault, and keep a separately protected recovery copy.
- Do not commit `.env`, print the key into logs, attach it to issues, or store it beside an unencrypted database dump.
- Do not replace the key casually. Existing encrypted credentials require the original key unless you use the tested rotation command: stop the app, run `openmanage rotate-key --dry-run` for counts, then `openmanage rotate-key --old-key-env OLD --new-key-env NEW` (the flags name environment variables, never key values). It re-seals every sealed row in one transaction, verifies with the new key and rolls back on any failure. Procedure and limits: [key rotation](dev/design/key-rotation.md).

What the encryption key protects (security review S13 preparation; every column sealed with AES-256-GCM, AAD-bound to its row, sorted by what is lost if the key is lost):

| What it is | Column | Sealed by (file:line) | AAD | Read by | Lost if the key is lost |
|---|---|---|---|---|---|
| Device configuration backup archives (`sysupgrade -b`) | `device_backups.ciphertext` | `device_backups.go:253` | `openmanage:firmware-backup:v1:<device id>:<backup id>` (`device_backups.go:89`) | restore `device_restore.go:260`, download `device_backups.go:367` | Every stored backup is unreadable and must be deleted; devices keep running, but restore and the pinned pre-flash backups are gone. |
| Device configuration snapshots (`uci export` text) | `config_snapshots.ciphertext` | `devicestate_ingest.go:160` | `openmanage:config-snapshot:v1:<device id>` (`config_snapshots.go:60`) | the one reader `stateConfigs` `devicestate.go:123`, snapshot history `config_snapshots.go:263` | All stored configuration text is unreadable; every page reading through the store shows nothing until each device is read again. Change history and drift detection are gone. |
| Enrolled devices' SSH private keys | `device_credentials.private_key_ciphertext` | enrollment `enrollment.go:219` via `encryptSecret` `enrollment.go:81` (v1 `sshKeyAAD` `enrollment.go:79`), first-run bootstrap `bootstrap.go:269`, resealed to v2 `sshKeyAADFor` `enrollment.go:87` | v1 `openmanage:ssh-private-key:v1`, v2 `openmanage:ssh-private-key:v2:<device id>` | `openDeviceKey` `enrollment.go:93` | OpenManage cannot reach any device; every device must be re-enrolled with new credentials. |
| RADIUS server TLS keys (EAP-TTLS CA and certificate key) | `radius_certificate.ca_key_ciphertext`, `radius_certificate.server_key_ciphertext` | `radius_cert.go:138`, `radius_cert.go:193` via `sealECKey` `radius_cert.go:202` | `openmanage:radius-ca-key:v1`, `openmanage:radius-server-key:v1` (`radius_cert.go:36-37`) | `openECKey` `radius_cert.go:206` (callers `radius_cert.go:151`, `radius_cert.go:181`) | The built-in RADIUS lab feature loses its TLS identity; every Wi-Fi client would have to trust a new CA. |
| RADIUS client shared secrets | `radius_clients.secret_ciphertext` | `network_users.go:367` | `openmanage:radius-secret:v1:<device id>` (`radius.go:43`) | `radius.go:203` | The built-in RADIUS server cannot authenticate those devices; the secrets must be re-entered. |
| Fleet-shared Wi-Fi passphrase | `shared_wifi_secrets.ciphertext` | `shared_wifi.go:220`, `shared_wifi.go:235` | `openmanage:shared-wifi:<profile key>` (`shared_wifi.go:84`) | `shared_wifi.go:123` | The saved passphrase is gone; re-enter it on the Shared Wi-Fi page. |
| Wi-Fi passphrase new/old values of a pending change | `wifi_secret_changes.new_ciphertext`, `.old_ciphertext` | `wifi_secret.go:221`, `wifi_secret.go:224` (also fleet `shared_wifi.go:487`-`491`, template `device_template.go:851`-`853`) | `openmanage:wifi-secret:<new\|old>:<change id>:<device id>` (`wifi_secret.go:71`) | `wifi_secret.go:397`, `wifi_secret.go:402` | Only in-flight passphrase changes and their undo are lost; finished rows are already cleared. |
| VLAN SSID mapping passphrase | `vlan_ssid_runs.secret_ciphertext` | `vlan_ssid.go:247` | `openmanage:vlan-ssid:<run id>:<device id>` (`vlan_ssid.go:82`) | `vlan_ssid.go:379` | A previewed or undoable VLAN SSID run loses its passphrase; applied SSIDs stay on the devices. |
| DHCP reservation change old/new values (undo) | `config_changes.reservation_change` (JSONB `.sealed`) | `sealReservation` `dhcp_reservation_changes.go:96` | `openmanage:dhcp-reservation:v1:<device id>` (`dhcp_reservation_changes.go:27`) | `openReservation` `dhcp_reservation_changes.go:108` | Recent reservation changes cannot be undone from OpenManage; the masked hints remain. |
| Tracked Wi-Fi client MACs | `wifi_clients.mac_ciphertext` | `wifi_clients.go:619` | `openmanage:wifi-client:v1:<hex client key>` (`wifi_clients.go:263`) | `client_diagnosis.go:353` | Tracked clients cannot be named again; labels and room history orphan themselves. |
| Chat destination credentials (Telegram bot token, Discord webhook) | `chat_destinations.secret_ciphertext` | `sealChatSecret` `chat_destinations.go:142` | `openmanage:chat-destination:v1:<id>` (`chat_destinations.go:53`) | `openChatSecret` `chat_destinations.go:154` | Saved chat credentials are gone; re-enter them. |
| Guest bot allowlist chat IDs | `bot_chat_roles.chat_id_ciphertext` | `sealBotChatID` `guest_bot.go:703` | `openmanage:bot-chat-role:v1:<id>` (`guest_bot.go:701`) | `openBotChatID` `guest_bot.go:711` | The bot allowlist is unreadable; re-add the chat. |
| Temporary guest pass keys | `guest_pass_keys.key_ciphertext` | `sealGuestPassKey` `guest_pass_keys.go:88` | `openmanage:guest-pass-key:v1:<id>` (`guest_pass_keys.go:86`) | `openGuestPassKey` `guest_pass_keys.go:96` | Unexpired guest QRs cannot be shown again; keys already on devices keep working until expiry. |
| Home Assistant MQTT credentials | `home_assistant_settings.credentials_ciphertext` | `sealHACredentials` `home_assistant.go:112` | `openmanage:home-assistant-mqtt:v1` (`home_assistant.go:36`) | `openHACredentials` `home_assistant.go:128` | Room-presence publishing stops; re-enter the credentials. |
| Home Assistant API token | `ha_api_settings.token_ciphertext` | `sealHAToken` `ha_api.go:242` | `openmanage:home-assistant-api:v1` (`ha_api.go:33`) | `openHAToken` `ha_api.go:251` | Placement-hint import stops; re-enter the token. |

Not covered by the key: login and network-user passwords are stored as bcrypt hashes, not sealed and not affected (`users.password_hash` in `migrations/002_auth_audit.sql:4`, `network_users.password_hash` in `migrations/009_radius.sql:6`); the PostgreSQL password lives in `.env`/Compose, outside the database; TLS certificates and keys belong to the reverse proxy in front of OpenManage, not to the app; device SSH host keys are never stored, only their fingerprints (`device_credentials.host_key_fingerprint`, `migrations/003_device_credentials.sql:5`); session cookies and CSRF tokens are ephemeral. Three values are key-dependent but not sealed: the `wifi_clients.client_key` hash (`wifi_clients.go:255`), the record secret digests in `device_records` (`devicestate_parse.go:143`) and the snapshot digest (`config_snapshots.go:65`, `keyedDigest` `config_snapshots.go:71`). They hold no recoverable secret, but a replacement key computes different values, so client history would stop matching and old digests would not compare equal.

If the key is lost, OpenManage cannot decrypt the SSH credentials stored in the database. Re-enrolling devices with new credentials may be required.

To rotate the key, stop the app first so no write is in flight, take a database dump, then run the command above. The rotation rewrites every sealed column in the table above, including the older v1 SSH key form, and refuses while a device job is running or the app still holds a table lock. The keyed hashes and digests are not rotatable; old client history stops matching. Keep the old key until the new key and a restored dump are verified. Details: [key rotation](dev/design/key-rotation.md).

### Create a database backup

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

### Restore a database backup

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

### Upgrade PostgreSQL major version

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

### Recovery drill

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

#### Drill record

| Date | Host | Application revision | PostgreSQL | Backup | Restore | Result |
| --- | --- | --- | --- | --- | --- | --- |
| 2026-10-22 | WSL2 Docker (Docker Compose 5.6.0) | ce11f64 | 17.11 | <1 s (16,071-byte dump) | 11 s | Passed |

OM-SAF-06 is satisfied by the passing run recorded above; re-run the drill after schema, backup, or encryption-key handling changes and add a new row.

### Recovery limitations

- This procedure covers the PostgreSQL logical backup and the encryption key, not router configuration backups or the router-side SSH authorized-key state.
- A dump does not back up Compose configuration, the application image, reverse-proxy/TLS configuration, or the key stored outside PostgreSQL. Preserve deployment configuration separately, excluding secrets from source control.
- Validate the process against the PostgreSQL version used by the deployment and test recovery on an isolated stack before relying on it for disaster recovery.
- OpenManage is early-development software. Do not treat this procedure as a substitute for tested, off-host, encrypted backups and a documented recovery exercise.

## HTTPS deployment (recommended default)

OpenManage serves plain HTTP on its own port. Put a TLS reverse proxy in front for routine use, so logins and session cookies are encrypted in transit.

### Steps

1. Keep `OPENMANAGE_PORT=127.0.0.1:8080` (loopback only). The proxy runs on the same host and is the only thing reachable from the LAN.
2. Set `OPENMANAGE_COOKIE_SECURE=true` in `.env`, then `docker compose up -d`.
- Set `OPENMANAGE_TRUSTED_PROXY` to the proxy's IP or CIDR (comma-separated for several). Without it every user shares the proxy's address, so ten wrong logins lock everyone out. Only that peer's `X-Forwarded-For` is believed. HSTS is sent when cookies are Secure.
3. Run a reverse proxy with a certificate your browsers trust. Caddy example (`Caddyfile`):

   ```
   openmanage.home.arpa {
       tls internal
       reverse_proxy 127.0.0.1:8080
   }
   ```

   `tls internal` uses Caddy's own CA; install its root certificate on your devices. For a public DNS name, drop `tls internal` and Caddy gets a Let's Encrypt certificate (DNS challenge for LAN-only names). Nginx, Traefik or a Proxmox-side proxy work the same way: terminate TLS, forward to `127.0.0.1:8080`.
4. Open `https://openmanage.home.arpa`. Log in once to confirm the session cookie carries the `Secure` flag (browser dev tools, Application, Cookies).

### Rules

- With `OPENMANAGE_COOKIE_SECURE=true`, plain HTTP login fails (the browser drops the cookie). The sign-in page now says so ("open it with https://") instead of "Your session expired". Use only the HTTPS address, on every PC.
- Never port-forward the app or the proxy to the internet.
- Direct HTTP on a LAN IP is the less-secure fallback: trusted, isolated LAN only, never guest or shared Wi-Fi.
- Browser app installation (PWA) and service worker registration require HTTPS with a certificate your browser trusts (`localhost` / `127.0.0.1` excepted for local tests). Plain HTTP on a LAN IP still works in a browser tab without offline fallback or installability.
- Back up proxy config and certificates separately (see [Backup and recovery](#backup-and-recovery)).

### Why the cookie default stays `false`

A Secure cookie breaks plain-HTTP installs (login appears to succeed, then the session is lost). The default stays `false` so first-run on loopback or a trusted LAN works. The documented path is HTTPS plus `true`.

## Persistent monitoring (MVP)

OpenManage now has an opt-in server-side monitoring scheduler. It runs inside the existing Go application process; PostgreSQL stores the settings and per-device check history. No Redis, extra container, or browser timer is required. PostgreSQL remains the source of truth; monitoring settings are a single small row and are cheap to read, so a Redis cache would add invalidation and operational failure modes without a demonstrated performance benefit.

### Why Redis is not included yet

Redis is not currently used as a cache or queue. Monitoring settings are one small PostgreSQL row, device credentials are security-sensitive and should not be copied into a cache, and recent history is durable product data that belongs in PostgreSQL. A cache would introduce invalidation rules and another failure dependency without evidence that these reads are a bottleneck.

The current design instead uses a small bounded worker pool, a modestly tuned PostgreSQL connection pool, indexed history queries, and a PostgreSQL advisory lock for scheduler coordination. Reconsider Redis only after measurements show a concrete need—for example, a distributed job queue for a large fleet or sustained scheduling throughput that cannot be met by the current bounded workers.

### Behaviour

- Monitoring is disabled by default. An administrator enables or disables it from the dashboard; the setting is stored in PostgreSQL and survives browser closure and application-container restarts.
- The configured interval is between 60 seconds and 60 minutes; the dashboard currently uses a five-minute default.
- The scheduler polls settings every 15 seconds and processes at most five due, enrolled devices per batch, with up to three checks running concurrently. Each device check has a 20-second SSH/command deadline. A PostgreSQL advisory lock prevents duplicate batches if multiple app instances overlap. Large fleets will therefore take multiple batches to cycle through all devices.
- Checks use the stored SSH credential and pinned host-key fingerprint and run only the existing server-defined, read-only OpenWrt health commands. No arbitrary command is accepted from the UI.
- Results are stored in PostgreSQL with device, status, sanitized reason, start/end timestamps, and duration. History is retained for 30 days.
- TCP/22 connection failures mark the device offline. Successful SSH with one or more failed diagnostics marks it degraded. Credential decryption, SSH authentication, or pinned host-key failures are recorded as errors and do not falsely mark the device offline.
- Monitoring is independent of an authenticated browser session. Configuration changes are admin-only; authenticated users can view settings/history.

### API

- `GET /api/monitoring/settings` — read the persisted enabled flag and interval.
- `PUT /api/monitoring/settings` — administrator-only; accepts `{"enabled":true,"interval_seconds":300}`. Interval must be 60–3600 seconds and requests require normal session and CSRF protection.
- `GET /api/monitoring/history?limit=50` — latest persisted check outcomes, with a limit of 1–100.

The migration `004_monitoring.sql` creates the settings and history tables and inserts the disabled-by-default settings row. Existing device inventory and credentials are unchanged.

### Resource and safety limits

- One scheduler in the existing Go process; at most five devices are selected per batch and up to three checks run concurrently. PostgreSQL advisory locking prevents two instances from running the same batch.
- The PostgreSQL connection pool is explicitly sized to leave capacity for API requests while monitoring workers run. Credentials and health-check output are not cached in Redis or another external cache.
- The application checks only enrolled devices with stored credentials and only private IP addresses on TCP/22.
- No automatic configuration changes, alerts, or arbitrary shell commands.
- History is pruned after 30 days. Database backups now also preserve monitoring settings and history.
- Monitoring cannot run while the OpenManage application itself is stopped. On restart, persisted settings are loaded and due checks resume.

### Validation

The disposable-stack smoke test verifies the disabled-by-default setting, interval validation, enabling/disabling, history endpoint, and persistence across an application-container restart. The OpenWrt container lab (`scripts/openwrt-lab-test.sh`) exercises real SSH checks, pinned host-key mismatch, outage and restart recovery. Neither test replaces a check on the production APs before you rely on monitoring there.

### Rollback

Disable monitoring in the UI. Reverting the feature code does not delete monitoring history automatically. Do not drop the new tables unless you intentionally want to remove persisted monitoring settings and check history.

## Web demo

A no-backend copy of the UI with mock data. It is not published online; run it locally.

- Run locally: `cd web && VITE_DEMO=1 npm run dev`.
- `web/src/demo.ts` replaces `fetch` for `/api/*` with in-memory data. It loads only when built with `VITE_DEMO=1`; the normal build is unchanged.
- Any sign-in works (you are signed in as `demo`). Changes live in memory and reset on reload. Nothing contacts a device.
- Unmocked endpoints return empty data; add handlers to `route()` in `demo.ts` as pages need them.
