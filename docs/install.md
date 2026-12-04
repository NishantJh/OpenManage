# Install

Part of the [docs](README.md).

OpenManage is a small web app that needs a database. It has to run on a machine that stays on all the time, because it watches your network and does scheduled work in the background. You have two ways to run it: Docker Compose (recommended) or the Windows `.exe`. Both need PostgreSQL 17.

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

## Option 2: Windows (.exe)

Use this if you want to run OpenManage directly on a Windows PC.

Download `openmanage.exe` from the [Releases](https://github.com/NishantJh/OpenManage/releases) page.

> **Caution: OpenManage works only while it is running.** If you close the window, sign out, or let the PC sleep, these stop: data collection (clients, usage and history), health checks and alerts, scheduled backups, automatic channel updates, and automatic rules. Changes you start by hand still work while the window is open. If you rely on the network, run the Docker version on an always-on machine instead.

1. Get a PostgreSQL 17 database ready. You can install it on Windows, or run it in Docker.
2. Set the `DATABASE_URL` environment variable to point at that database. You can also set `OPENMANAGE_PORT`, and `OPENMANAGE_DATA_DIR` (the folder where the encryption key is kept).
3. Run `openmanage.exe`. The console window prints the one-time setup code.
4. Open the address the console prints, and finish setup the same way as steps 5 and 6 above.

Keep the console window open while you use OpenManage. Back up the data folder and your recovery key.

## After install: your first steps

1. **Add your main router.** On the home page, choose **Add a device**. OpenManage shows the device's SSH key fingerprint. Check that it matches what the router shows, then accept it. This is how OpenManage knows the router is really the router later on.
2. **Add your access points** the same way.
3. **Take a backup** of each device before you change anything. See [backups and settings](features/backups-and-settings.md).
4. **Look around.** Health, clients and addresses fill in as OpenManage collects data. Some of that needs OpenManage to be running for a while.
