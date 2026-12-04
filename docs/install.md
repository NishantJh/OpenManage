# Install

Part of the [docs](README.md). OpenManage needs a machine that is on all the time, and PostgreSQL 17.

## Docker Compose (recommended)

1. Install Docker and Docker Compose.
2. Download the compose file and the settings file (no clone or build needed):
   ```sh
   mkdir openmanage && cd openmanage
   curl -fsSLO https://raw.githubusercontent.com/NishantJh/OpenManage/main/compose.yaml
   curl -fsSL https://raw.githubusercontent.com/NishantJh/OpenManage/main/.env.example -o .env
   ```
3. Edit `.env`. Set `POSTGRES_PASSWORD` to a unique long random value. Other options are commented in the file.
4. Choose who can reach it with `OPENMANAGE_PORT`:
   - `127.0.0.1:8080` (default): only the server itself, or a reverse proxy on it.
   - `192.168.1.10:8080` (your server's LAN address): other devices on your LAN.
5. Start it:
   ```sh
   docker compose pull
   docker compose up -d
   docker compose logs -f app
   ```
   The image comes from `ghcr.io/nishantjh/openmanage:latest`. Pin a version with `OPENMANAGE_IMAGE` in `.env`.
6. Open the page. Enter the one-time **setup code** from the log, pick an administrator name and a password of 12+ characters.
7. **Save the recovery key.** It is shown once. It protects the stored device credentials; without it they cannot be recovered. Also see [backup and recovery](operations.md#backup-and-recovery).

### HTTPS
Plain HTTP is only safe on a trusted, isolated LAN. Otherwise put OpenManage behind an HTTPS reverse proxy and set `OPENMANAGE_COOKIE_SECURE=true`: [HTTPS guide](operations.md#https-deployment-recommended-default).

### Upgrade
Back up first ([operations](operations.md#backup-and-recovery)). Then:
```sh
docker compose pull app && docker compose up -d
```
Database changes run at startup. Data lives in the `openmanage_db` volume.

## Windows (.exe)

Download `openmanage.exe` from the [Releases](https://github.com/NishantJh/OpenManage/releases) page.

> **Caution: OpenManage works only while it is running.** If you close the window, log off or the PC sleeps, these stop: data collection (clients, usage, history), health monitoring and alerts, scheduled backups, automatic channel updates and automatic rules. Changes you start by hand still work while it is open. For a network you rely on, run Docker on an always-on machine instead.

1. Have a PostgreSQL 17 database ready (installed on Windows, or in Docker).
2. Set the `DATABASE_URL` environment variable to it, and optionally `OPENMANAGE_PORT` and `OPENMANAGE_DATA_DIR` (where the encryption key is kept).
3. Run `openmanage.exe`. The console window prints the one-time setup code.
4. Open the address it prints in your browser and finish setup as in step 6-7 above.

Keep the console window open. Back up the data folder and the recovery key.

## First steps after install
1. **Add your main router.** Home page, **Add a device**. OpenManage shows the device's SSH key fingerprint; confirm it matches before you accept.
2. **Add your access points** the same way.
3. Take a **backup** of each device before any change: [backups and settings](features/backups-and-settings.md).
