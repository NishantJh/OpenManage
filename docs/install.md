# Install

Part of the [docs](README.md).

OpenManage is a small web app that needs a database. It has to run on a machine that stays on all the time, because it watches your network and does scheduled work in the background. You have two ways to run it: Docker Compose (recommended) or the Windows portable zip. Both use PostgreSQL 17; the zip includes it.

## Option 1: Docker Compose (recommended)

Docker Compose starts two containers for you: the OpenManage app, and a PostgreSQL database that the app uses. You never have to build anything. The app image is downloaded from GitHub's container registry.

### What you need

- A machine that is on all the time, such as a small server, a NAS, or a Proxmox container.
- Docker and Docker Compose installed on that machine.

### Steps

1. **Make a folder and download the two files you need.** The compose file describes the containers, and `.env` holds your settings.

   ```sh
   mkdir openmanage && cd openmanage
   curl -fsSLO https://raw.githubusercontent.com/NishantJh/OpenManage/main/compose.yaml
   curl -fsSL https://raw.githubusercontent.com/NishantJh/OpenManage/main/.env.example -o .env
   ```

2. **Edit `.env`.** At minimum, set `POSTGRES_PASSWORD` to a long, unique, random value. The other options are explained in the file itself. You can leave most of them alone to start.

3. **Choose who can reach it.** Set `OPENMANAGE_PORT` in `.env`:

   - `127.0.0.1:8080` is the default. Only the machine itself can connect. Use this if you put a reverse proxy on the same machine.
   - `192.168.1.10:8080` (replace the address with your server's LAN address) lets other devices on your home network connect.

   Avoid `0.0.0.0:8080` unless a firewall on your router or host limits who can reach the port.

4. **Start it.**

   ```sh
   docker compose pull
   docker compose up -d
   docker compose logs -f app
   ```

   The first start prints a one-time **setup code** in the log. Leave the log command running, or run `docker compose logs app` again to find the code.

   The image is `ghcr.io/nishantjh/openmanage:latest`. If you want a fixed version, set `OPENMANAGE_IMAGE` in `.env`, for example `ghcr.io/nishantjh/openmanage:v1.2.3`.

5. **Open the page** in your browser, using the address from step 3. Enter the setup code, then pick an administrator name and a password of at least 12 characters.

6. **Save the recovery key.** OpenManage shows it once. It protects the device credentials that OpenManage stores. If you lose it, those stored credentials cannot be recovered, and you will have to sign in to each device again. Keep a copy somewhere safe, and read [backup and recovery](operations.md#backup-and-recovery).

### HTTPS

Plain HTTP is fine only on a trusted, isolated home network. If you open OpenManage from outside that network, or you just want it done properly, put it behind an HTTPS reverse proxy. Then set `OPENMANAGE_COOKIE_SECURE=true` in `.env`. The [HTTPS guide](operations.md#https-deployment-recommended-default) has the details.

### Upgrading

Back up first. See [backup and recovery](operations.md#backup-and-recovery). Then run:

```sh
docker compose pull app && docker compose up -d
```

Database changes run automatically when the new version starts. Your data lives in the `openmanage_db` volume, so an upgrade does not delete it.

#### Coming from an older build-from-source setup

Older copies of `compose.yaml` built the app on your machine (`build: .`). The current one pulls the published image instead. Your data volumes keep their names, so nothing is lost, but check these:

- **Run it from the same folder as before.** Compose names volumes after the folder (for example `openmanage_openmanage_db`). A different folder means a new, empty database and a new setup screen. Check with `docker volume ls`.
- **Keep the same `POSTGRES_PASSWORD`.** PostgreSQL sets the password only when it first creates the volume. A changed value in `.env` makes the app fail to sign in to the database. Put the old value back.
- **Keep the same `.env` and recovery key.** Do not copy `.env.example` over your `.env`.
- Still building from source? Add `-f compose.build.yaml` (see [development](dev/development.md)).

To start again from nothing, take a [backup](operations.md#backup-and-recovery) first, then run `docker compose down -v`. **The `-v` deletes the database and the saved encryption key for good.**

## Windows (installer, runs as a service)

Use this for a Windows PC that stays on. Download `OpenManage-<version>-windows-x64-setup.exe` and `SHA256SUMS.txt` from the [Releases](https://github.com/NishantJh/OpenManage/releases) page, compare the hash, and run it as administrator. Windows may show "Windows protected your PC", because the build is not code-signed yet. Choose **More info**, then **Run anyway**.

- **It runs by itself.** OpenManage installs as the Windows service "OpenManage" (starts with Windows, no sign-in needed) and brings its own PostgreSQL 17. It still stops when the PC sleeps.
- **Setup code:** the one-time code is in `C:\ProgramData\OpenManage\setup-code.txt`. The Start menu item **OpenManage data and logs** opens that folder. Then open **Open OpenManage** and finish setup.
- **Who can connect:** by default only this PC. Tick "Allow other devices on my network" in the installer to listen on port 8080 and open Windows Firewall for Private networks only.
- **Your data** is in `C:\ProgramData\OpenManage`. Back it up, with your recovery key. Uninstalling keeps it unless you choose to delete it.
- **Upgrade:** run the new setup over the old one. It stops the service, replaces the files and starts it again.
- **Command line (advanced):** `openmanage.exe service install [--listen ADDR]` and `openmanage.exe service uninstall`, as administrator.

## Windows (portable zip)

Use this if you want to run OpenManage directly on a Windows PC. The zip includes its own PostgreSQL 17, so you install nothing else.

Download `OpenManage-<version>-windows-x64-portable.zip` and `SHA256SUMS.txt` from the [Releases](https://github.com/NishantJh/OpenManage/releases) page.

> **Caution: OpenManage works only while it is running.** If you close the window, sign out, or let the PC sleep, these stop: data collection (clients, usage and history), health checks and alerts, scheduled backups, automatic channel updates, and automatic rules. Changes you start by hand still work while the window is open. If you rely on the network, run the Docker version on an always-on machine instead.

1. Check the download. In PowerShell, run `Get-FileHash .\OpenManage-*-portable.zip` and compare the result with `SHA256SUMS.txt`.
2. Unzip the folder somewhere you can write, such as `C:\OpenManage`. Do not use `Program Files`, and do not use a FAT32 or exFAT USB stick.
3. Run `openmanage.exe`. Windows may show "Windows protected your PC", because this build is not code-signed yet. Choose **More info**, then **Run anyway**.
4. A console window opens and your browser opens to the setup page. The console prints the one-time setup code. Finish setup the same way as steps 5 and 6 above.

Keep the console window open while you use OpenManage. Closing it stops OpenManage and its database.

- **Your data** is in the `data` folder next to `openmanage.exe`. Back it up, with your recovery key. To keep it somewhere else, set `OPENMANAGE_DATA_DIR`.
- **Who can connect:** by default only this PC (`127.0.0.1:8080`), so Windows Firewall does not ask. To allow other devices on your network, set `LISTEN_ADDR` (for example `0.0.0.0:8080`) before you start it.
- **Port in use:** set `LISTEN_ADDR` to a free port, for example `127.0.0.1:8081`.
- **Upgrade:** in OpenManage open Settings, General, Updates and choose Check for updates (it never checks on its own). Or close OpenManage, then unzip the new version over the old folder. `data` is kept, and database changes run on start.
- **Your own database:** set `DATABASE_URL` and OpenManage uses that PostgreSQL 17 instead of the bundled one.
- **Antivirus:** if PostgreSQL logs access errors (`data\pg.log`), exclude the `data` folder from scanning.

## After install: your first steps

1. **Add your main router.** On the home page, choose **Add a device**. OpenManage shows the device's SSH key fingerprint. Check that it matches what the router shows, then accept it. This is how OpenManage knows the router is really the router later on.
2. **Add your access points** the same way.
3. **Take a backup** of each device before you change anything. See [backups and settings](features/backups-and-settings.md).
4. **Look around.** Health, clients and addresses fill in as OpenManage collects data. Some of that needs OpenManage to be running for a while.
