# Windows app: portable and installer

Status: 2026-12-05. W1 to W6 built (portable zip, service, installer). W3 Sandbox test and a first real installer run are the owner's. Service runs as NetworkService (PostgreSQL refuses admin accounts). Setup code goes to `setup-code.txt` in the data folder. The release workflow smoke-tests silent install, restart, stop and uninstall on a GitHub runner.

## Rules that hold

- Both builds ship the same files: `openmanage.exe` (app and launcher, Windows code in `*_windows.go`) plus `pgsql\` (PostgreSQL 17 Windows x64, trimmed) plus `LICENSES\`.
- `DATABASE_URL` unset on Windows means bundled mode. Set means today's behaviour (external Postgres). Linux and Docker are unchanged.
- Bundled mode: data dir; `initdb` on first run with a random password stored owner-only; `pg_ctl` on `127.0.0.1` with a free port (default 54317), 30 s ready wait; app on `127.0.0.1:8080` (no firewall prompt); LAN only via `LISTEN_ADDR`; on exit stop HTTP then `pg_ctl stop -m fast`.
- Data dir: portable `.\data\` next to the exe (override `OPENMANAGE_DATA_DIR`). Installer `%ProgramData%\OpenManage`, ACL SYSTEM and Administrators only. Holds the Postgres cluster, encryption key, logs. Uninstall never deletes data unless "Also delete my data" is ticked.
- Back up the whole data folder plus the recovery key.
- Portable: not on FAT32 or exFAT (needs NTFS permissions). Upgrade is stop, unzip over the old folder; `data\` is kept.
- Installer: Inno Setup `packaging/windows/openmanage.iss`, machine-wide, admin. Service "OpenManage" (auto, delayed). Same `AppId` GUID forever.
- "Allow other devices on my network" checkbox sets `LISTEN_ADDR=0.0.0.0:8080` and adds a Private-only firewall rule.
- In-app update: manual, admin only. Checks the latest release, downloads the setup, verifies SHA-256 against `SHA256SUMS.txt`, the admin runs it (UAC). No silent update from NetworkService.
- Power: sleep stops collection. The service does not keep the PC awake. Say so.
- Release CI: `release-windows.yml` on tag `v*`, GitHub-hosted `windows-latest`, never self-hosted, never PR code. Pinned Postgres zip with SHA-256 in the repo. Inno Setup pinned via choco. Assets go to the GitHub Release, not Actions artifacts.
- Launch unsigned. SmartScreen note in install docs. Azure Artifact Signing public trust is limited to individuals in the USA and Canada (checked 2026-12-04), so an OV certificate is the likely route after launch.

## Risks and mitigations

| Risk | Mitigation |
| --- | --- |
| Bundled mode is new | Ship portable first. Installer and service only after the portable smoke test is green |
| Postgres needs the MSVC runtime | Test on clean Sandbox. If missing, ship the redistributable DLLs next to the binaries |
| Port 8080 or 54317 in use | Clear message naming `LISTEN_ADDR`; pick the next free Postgres port and save it |
| App killed hard leaves Postgres running | Postgres in a Windows Job object with kill-on-close |
| Antivirus locks Postgres files | Document excluding the data dir |
| Unsigned binaries flagged by Defender | Submit each release to Microsoft's portal |
| Licences | PostgreSQL licence in `LICENSES\`; AGPL source link in README |

## Open steps

- W3: Sandbox test (owner). Unzip, run, setup code, add the lab router read-only, stop, start, data kept.
- W4: install docs for the zip (no Postgres step), `LISTEN_ADDR` name fix, SmartScreen note.
- W5 and W6: service mode and installer, after launch.
- W7: code signing. W8: update notice, then installer self-update. W9: tray icon for portable. W10: winget manifest (after signed installer).
- Rejected for launch: SQLite port, embedded-postgres libraries that download binaries at run time, WSL or Docker Desktop.
