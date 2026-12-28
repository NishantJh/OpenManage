# Install

Part of the [docs](README.md). After install, read [operations](operations.md) for backups, the encryption key and HTTPS.

OpenManage is a web app with a PostgreSQL database. It must run on a machine that stays on, because it polls devices and runs scheduled work in the background.

| Option | Best for | Database |
| --- | --- | --- |
| [Docker Compose](#docker-compose) | An always-on server, NAS or Proxmox container | PostgreSQL 17 container |
| [Windows installer](#windows-installer-service) | A Windows PC that stays on | PostgreSQL 17, bundled |
| [Windows portable zip](#windows-portable-zip) | Running it by hand on a Windows PC | PostgreSQL 17, bundled |

## Docker Compose

Compose starts two containers: the OpenManage app and PostgreSQL 17. The app image comes from GitHub Container Registry. Nothing is built on your machine.

You need a machine that is on all the time, with Docker and Docker Compose installed. For a Proxmox setup, see [Proxmox LXC](operations.md#proxmox-lxc).

1. **Download the two files.** `compose.yaml` describes the containers. `.env` holds your settings.

   ```sh
   mkdir openmanage && cd openmanage
   curl -fsSLO https://raw.githubusercontent.com/NishantJh/OpenManage/main/compose.yaml
   curl -fsSL https://raw.githubusercontent.com/NishantJh/OpenManage/main/.env.example -o .env
   ```

2. **Edit `.env`.** Set `POSTGRES_PASSWORD` to a long, random value. The file describes the other options.

3. **Choose who can reach the app.** Set `OPENMANAGE_PORT` in `.env`:

   - `127.0.0.1:8080` (the default): only this machine can connect. Use it with a reverse proxy on the same machine.
   - `192.168.1.10:8080`: other devices on the LAN can connect. Use your server's own LAN address.

   Avoid `0.0.0.0:8080` unless a firewall limits who can reach the port.

4. **Start it.**

   ```sh
   docker compose pull
   docker compose up -d
   docker compose logs -f app
   ```

   The first start prints a one-time **setup code** in the log. Run `docker compose logs app` again if you lost it.

5. **Open the app** at the address from step 3. Enter the setup code, then create an administrator name and a password of at least 12 characters.

   If you set `OPENMANAGE_ADMIN_USERNAME` and `OPENMANAGE_ADMIN_PASSWORD`, browser setup is skipped and no key is made. Set `OPENMANAGE_ENCRYPTION_KEY` in `.env` before the first start (`openssl rand -base64 32`).

6. **Save the recovery key.** The setup screen shows it once. It protects the device credentials that OpenManage stores. Keep a copy somewhere safe. See [Protect the encryption key](operations.md#protect-the-encryption-key).

To serve OpenManage over HTTPS, see [HTTPS deployment](operations.md#https-deployment-recommended-default).

### Pin a version

The image is `ghcr.io/nishantjh/openmanage:latest` by default. To pin a release, set `OPENMANAGE_IMAGE` in `.env`, for example `ghcr.io/nishantjh/openmanage:v1.2.3`, then run `docker compose up -d`.

Images are published as follows:

- Nightly, when `main` has changed: tags `main` (unreleased code) and `sha-<commit>`.
- On each release tag `vX.Y.Z`: tags `vX.Y.Z` and `sha-<commit>`, plus `latest` when it is the newest release and not a pre-release.

If `docker compose pull` is denied, the package is private. Open the repository's **Packages** page on GitHub, choose `openmanage`, and set its visibility to public. The image holds no secrets. Secrets come from `.env`.

## Upgrade

Back up first. See [Backup and recovery](operations.md#backup-and-recovery).

```sh
docker compose pull app && docker compose up -d
```

Database changes run when the new version starts. Your data stays in the `openmanage_db` volume.

If you keep the install in a Git checkout, run `git pull` first so `compose.yaml` and `.env.example` match the image.

Do not run `docker compose down -v` to start over unless you want to lose data. The `-v` deletes the database and the saved encryption key for good. Take a backup first.

To build from source instead of pulling the image, see [Development](dev/development.md).

## Windows installer (service)

Use this for a Windows PC that stays on. Download `OpenManage-<version>-windows-x64-setup.exe` and `SHA256SUMS.txt` from the [Releases](https://github.com/NishantJh/OpenManage/releases) page. Compare the hash, then run the installer as administrator.

Windows may show "Windows protected your PC", because the build is not code-signed. Choose **More info**, then **Run anyway**.

- **It runs by itself.** The installer adds the Windows service "OpenManage". It starts with Windows and needs no sign-in. It stops when the PC sleeps.
- **Setup code.** The one-time code is in `C:\ProgramData\OpenManage\setup-code.txt`. The Start menu item **OpenManage data and logs** opens that folder. Then open **Open OpenManage** and finish setup.
- **Who can connect.** By default, only this PC. Tick **Allow other devices on my network** in the installer to listen on port 8080. The installer then opens Windows Firewall for Private networks only.
- **Data.** Stored in `C:\ProgramData\OpenManage`. Uninstalling keeps it unless you choose to delete it.
- **Upgrade.** Run the new setup over the old one. It stops the service, replaces the files and starts the service again.
- **Command line.** As administrator: `openmanage.exe service install [--listen ADDR]` and `openmanage.exe service uninstall`.

## Windows portable zip

Use this to run OpenManage by hand on a Windows PC. The zip includes PostgreSQL 17, so you install nothing else.

Download `OpenManage-<version>-windows-x64-portable.zip` and `SHA256SUMS.txt` from the [Releases](https://github.com/NishantJh/OpenManage/releases) page.

> **OpenManage works only while it is running.** If you close the window, sign out or let the PC sleep, these stop: data collection, health checks, alerts, scheduled backups, automatic channel updates and automatic rules. Changes you start by hand still work while the window is open. For an always-on setup, use Docker on a server instead.

1. Check the download. In PowerShell, run `Get-FileHash .\OpenManage-*-portable.zip` and compare the result with `SHA256SUMS.txt`.
2. Unzip the folder somewhere you can write, such as `C:\OpenManage`. Do not use `Program Files`, and do not use a FAT32 or exFAT USB stick.
3. Run `openmanage.exe`. Windows may show the same "protected your PC" prompt. Choose **More info**, then **Run anyway**.
4. A console window opens and your browser opens the setup page. The console prints the one-time setup code. Finish setup as in the Docker steps 5 and 6.

Keep the console window open. Closing it stops OpenManage and its database.

- **Data.** In the `data` folder next to `openmanage.exe`. Set `OPENMANAGE_DATA_DIR` to store it elsewhere.
- **Who can connect.** By default, only this PC (`127.0.0.1:8080`), so Windows Firewall does not prompt. To allow other devices, set `LISTEN_ADDR` (for example `0.0.0.0:8080`) before you start.
- **Port in use.** Set `LISTEN_ADDR` to a free port, for example `127.0.0.1:8081`.
- **Updates.** In OpenManage, open **Settings > General > Updates** and choose **Check for updates**. OpenManage never checks on its own. Or close OpenManage and unzip the new version over the old folder. `data` is kept.
- **Your own PostgreSQL.** Set `DATABASE_URL` to use a PostgreSQL 17 server instead of the bundled one.
- **Antivirus.** If PostgreSQL logs access errors in `data\pg.log`, exclude the `data` folder from scanning.

## First steps

1. **Add your main router.** On the home page, choose **Add a device**. OpenManage shows the SSH host-key fingerprint. Check that it matches the device, then accept it. See [Add a device](operations.md#add-a-device).
2. **Add your access points** the same way.
3. **Take a backup** of each device before you change anything. See [backups and settings](features/backups-and-settings.md).
4. **Wait for data.** Health, clients and addresses fill in as OpenManage collects data. Some of it needs OpenManage to run for a while.
