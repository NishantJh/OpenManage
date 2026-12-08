# Windows app: portable build and installer

Scope: the Windows portable zip and the installer, both running OpenManage with a bundled PostgreSQL 17. User page: [install](../../install.md#windows-installer-service).

Status: W1 (bundled launcher), W2 (release workflow and portable zip), W5 (service mode), and W6 (installer) are built. Open: W3 (Sandbox test, owner), W4 (install docs check), W7-W10 (after launch).

## Rules

- Both builds ship the same files: `openmanage.exe` (app and launcher; Windows-only code in `*_windows.go`), `pgsql\` (PostgreSQL 17 x64, trimmed), and `LICENSES\`.
- `DATABASE_URL` unset on Windows means bundled mode. Set means today's behaviour (external PostgreSQL). Linux and Docker are unchanged.
- Bundled mode: first run runs `initdb` with a random password stored owner-only. `pg_ctl` listens on `127.0.0.1` on a free port (default 54317) and waits up to 30 s. The app listens on `127.0.0.1:8080`, so no firewall prompt appears. LAN access is opt-in through `LISTEN_ADDR`. On exit: stop HTTP, then `pg_ctl stop -m fast`.
- Data dir: portable `.\data\` next to the exe (override `OPENMANAGE_DATA_DIR`). Installer `%ProgramData%\OpenManage`, ACL SYSTEM and Administrators only. Holds the cluster, encryption key, `pg.log`, `app.log`, and the setup code in `setup-code.txt`.
- Uninstall never deletes data unless "Also delete my data" is ticked.
- Back up the whole data folder and the recovery key.
- Portable build: not on FAT32 or exFAT (PostgreSQL needs NTFS permissions). Upgrade: stop, unzip over the old folder; `data\` is kept.
- The service runs as NetworkService, because PostgreSQL refuses to run as an administrator account.
- In-app update: manual and admin only. Checks the latest release, downloads the setup, verifies SHA-256 against `SHA256SUMS.txt`, and serves it to the browser for the admin to run (UAC). No silent update from the service account. Portable shows the zip link; Docker shows the pull command.
- Sleep stops collection. The service does not keep the PC awake. Say so in the install docs.
- Installer: Inno Setup, `packaging/windows/openmanage.iss`. Machine-wide install, admin rights. Service "OpenManage" (auto, delayed). Same `AppId` GUID forever. Upgrade runs the new setup over the old one.
- Optional installer checkbox "Allow other devices on my network": sets `LISTEN_ADDR=0.0.0.0:8080` and adds a Private-network firewall rule only.
- Release CI: `release-windows.yml` on tag `v*`, GitHub-hosted `windows-latest`. Never self-hosted, never PR code. Pinned PostgreSQL zip with its SHA-256 in the repo. Inno Setup pinned through choco. Assets go to the GitHub Release. The job smoke-tests silent install, start, stop, and uninstall.
- Launch unsigned. SmartScreen: the install docs say "More info > Run anyway" and show the SHA-256 to compare.

## How it works

Build steps (CI): `npm ci && npm run build` in `web/`; copy `dist` into `cmd/openmanage/web/dist`; `go build -trimpath -ldflags "-s -w -X main.version=<tag>"` with `GOOS=windows GOARCH=amd64 CGO_ENABLED=0`; fetch the pinned PostgreSQL zip and check its hash; trim to `bin`, `lib`, `share`; build the portable zip and the setup; smoke test: start the exe, wait for `/healthz` or the login page, stop it, check PostgreSQL has exited.

Service commands: `openmanage.exe service install|uninstall|run` (`service.go`).

## Risks

| Risk | Mitigation |
| --- | --- |
| Bundled mode is new | Portable build tested first; the installer and service follow |
| PostgreSQL needs the MSVC runtime | Test on a clean Windows Sandbox; ship the `vcruntime140` DLLs next to the binaries if missing |
| Port 8080 or 54317 in use | Clear error that names `LISTEN_ADDR`; next free PostgreSQL port, saved |
| App killed hard leaves PostgreSQL running | PostgreSQL in a Windows Job object with kill-on-close |
| Antivirus locks PostgreSQL files | Install docs say to exclude the data dir if access errors appear |
| Unsigned binaries flagged by Defender | Submit each flagged release to Microsoft's portal |
| Licences | PostgreSQL licence in `LICENSES\`; AGPL source link in the README |

## Open work

| id | Item | Needs |
| --- | --- | --- |
| W3 | Sandbox test: unzip, run, setup code, add the lab router read-only, stop, start, data kept | Owner |
| W4 | Install docs for the zip (no PostgreSQL step); `LISTEN_ADDR` name; SmartScreen note | Check [install](../../install.md) |
| W7 | Code signing. Options: an OV certificate (likely), or Azure signing through a registered company in a supported region. Sign the exe, setup, and uninstaller. PostgreSQL binaries stay EDB-signed | Certificate purchase |
| W8 | Update notice, then installer self-update (needs signing) | W7 |
| W9 | Tray icon for portable: Open, Restart, Quit, Start with Windows | Build |
| W10 | winget manifest | Signed installer |

## Decisions

- Bundled PostgreSQL 17 with one Go binary driving it.
- PostgreSQL stays on 17 in every build. A major version bump needs a dump and restore step, planned separately.
- Rejected: SQLite port; `embedded-postgres` libraries that download binaries at run time; WSL and Docker Desktop.
- Auto-update order later: notice only; then a signed installer with a download button; portable stays notice only.
