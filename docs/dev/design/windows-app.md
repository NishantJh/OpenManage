# Windows app: portable and installer

Status: 2026-12-05. W1-W6 built (portable zip, service, installer). W3 Sandbox test and a first real installer run are the owner's. Service runs as NetworkService (PostgreSQL refuses admin accounts); the setup code goes to `setup-code.txt` in the data folder (no console). The release workflow smoke-tests the silent install, restart, stop and uninstall on a GitHub runner.

## Today

- `openmanage.exe` exists (Go, `CGO_ENABLED=0`, web UI embedded). Built by hand on the owner's PC ([launch-checklist](../launch-checklist.md) step 4).
- User must bring their own PostgreSQL 17 and set `DATABASE_URL` ([install.md](../../install.md#windows-portable-zip)). That is the main blocker for a "just run it" app.
- Default listen is `:8080` (all interfaces), so Windows Firewall prompts on first run.
- Doc bug: install.md names `OPENMANAGE_PORT` for the `.exe`; the code reads `LISTEN_ADDR`.

## Decision: bundle PostgreSQL 17, one Go binary drives it

Both builds ship the same files:

```
OpenManage\
  openmanage.exe        app + launcher (Windows-only code in *_windows.go)
  pgsql\bin, lib, share  PostgreSQL 17 Windows x64 binaries, trimmed (no pgAdmin, docs, includes)
  LICENSES\             AGPL, PostgreSQL licence
```

On Windows, when `DATABASE_URL` is unset, `openmanage.exe` runs "bundled mode":

1. Pick data dir (below). First run: `initdb -U openmanage -A scram-sha-256 --pwfile=<random>`, store the password in the data dir (ACL: owner only).
2. `pg_ctl start` with `listen_addresses=127.0.0.1`, a free port (default 54317), log to `data\pg.log`. Wait for ready (max 30 s).
3. Set the DSN in-process, run migrations as now, start the app on `127.0.0.1:8080` (no firewall prompt). LAN access stays opt-in via `LISTEN_ADDR`.
4. On Ctrl+C, window close or service stop: stop HTTP, then `pg_ctl stop -m fast`. A stale `postmaster.pid` after a crash is handled by Postgres on next start.
5. Open the browser to the setup page on first run (setup code still printed and shown).

`DATABASE_URL` set means today's behaviour (external Postgres). Linux and Docker are unchanged.

Rejected for launch: porting to SQLite (weeks), `embedded-postgres` libs that download binaries at run time (needs network, unpinned), WSL/Docker Desktop (not "an app").

## Data dir

| Build | Data dir | Holds |
| --- | --- | --- |
| Portable | `.\data\` next to the exe (override `OPENMANAGE_DATA_DIR`) | `pg\` cluster, encryption key, `pg.log`, `app.log` |
| Installer | `%ProgramData%\OpenManage` (service) | same; ACL SYSTEM + Administrators only |

- Encryption key lives in the data dir, as `/data` does in Docker. Back up the whole folder plus the recovery key.
- Uninstall never deletes the data dir unless the user ticks "Also delete my data".

## Portable build (zip)

- `OpenManage-vX.Y.Z-windows-x64-portable.zip`. Unzip anywhere writable (not `Program Files`), run `openmanage.exe`.
- Console window stays open; closing it stops OpenManage (the warning in install.md still applies).
- Upgrade: stop, unzip the new version over the old folder, `data\` is kept. Migrations run on start.
- Not on a FAT32/exFAT USB stick (Postgres needs NTFS permissions). Say so in the README in the zip.

## Installer build

- Inno Setup script `packaging/windows/openmanage.iss`, output `OpenManage-vX.Y.Z-windows-x64-setup.exe`. Machine-wide install to `Program Files\OpenManage`, admin rights.
- Runs OpenManage as a Windows service "OpenManage" (auto start, delayed), so it keeps working with no user signed in. Needs `golang.org/x/sys/windows/svc` support in the exe (`openmanage.exe service install|uninstall|run`).
- Start menu: "Open OpenManage" (browser link to `http://127.0.0.1:8080`), "OpenManage logs" (opens data dir), uninstall.
- Optional checkbox: "Allow other devices on my network" sets `LISTEN_ADDR=0.0.0.0:8080` and adds a firewall rule for Private networks only.
- In-app update (Settings > General > Updates, admin, manual only): checks the latest GitHub release, downloads the setup, verifies SHA-256 against `SHA256SUMS.txt`, serves it to the browser; the admin runs it (UAC). The service is NetworkService, so it cannot install silently. Silent one-click would need a SYSTEM update task registered by the installer (follow-up). Portable shows the zip link, Docker shows the pull command.
- Upgrade: run the new setup over the old one; it stops the service, replaces files, starts it. Same `AppId` GUID forever.
- Power: warn that sleep stops collection; service does not keep the PC awake.

## Tray

Not for launch. Later: small tray icon (Open, Restart, Quit, Start with Windows) for portable users who want no console. Service users do not need it.

## Auto-update

Not for launch. Order later:

1. In-app "new version available" from the GitHub Releases API (read only, no download).
2. Installer: "Download and install" button that fetches the signed setup, checks SHA-256, runs it silent. Only after signing exists.
3. Portable: notice only.

PostgreSQL stays on 17 in every build (same rule as compose). A major Postgres bump needs a dump/restore step, planned separately.

## Build and release (CI)

- New workflow `release-windows.yml`, on tag `v*` (same trigger as publish-image), `runs-on: windows-latest` (GitHub-hosted; private repo bills 2x minutes, a few per release). Never self-hosted, never PR code.
- Steps: `npm ci && npm run build` in `web/`, copy dist into `cmd/openmanage/web/dist`, `go build -trimpath -ldflags "-s -w -X main.version=<tag>"` with `GOOS=windows GOARCH=amd64 CGO_ENABLED=0`.
- Download a pinned PostgreSQL 17.x Windows x64 binary zip, check a SHA-256 kept in the repo, trim to `bin`, `lib`, `share`.
- Build the zip and run Inno Setup (install it explicitly with `choco install innosetup` with a pinned version; do not rely on the runner image).
- Upload both files plus `SHA256SUMS.txt` to the GitHub Release. Release assets, not Actions artifacts (artifact storage rule in development.md).
- Smoke test in the same job: start the portable exe, wait for `/healthz` (or the login page), stop it, check Postgres exited.

## Signing

- Launch unsigned. SmartScreen shows "Windows protected your PC"; install docs show "More info > Run anyway" and the SHA-256 to compare.
- Azure Artifact Signing public trust is for individuals in the USA and Canada only (Microsoft docs, checked 2026-12-04), so it is likely not an option for the owner as an individual.
- Next step after launch: buy an OV code-signing cert (cloud HSM or token, CA validation takes days), or Azure signing via a registered company in a supported region. Then sign the exe, `pg` binaries we ship stay EDB-signed, sign setup and uninstaller.
- Unsigned Go binaries sometimes get flagged by Defender. Submit each release to Microsoft's malware submission portal if flagged.

## Risks

| Risk | Mitigation |
| --- | --- |
| Bundled-mode code is new, launch is tomorrow | Ship portable first. Installer + service only if the portable smoke test is green. |
| Postgres binaries need the MSVC runtime | Test on a clean Windows Sandbox. If missing, ship `vcruntime140*.dll` next to `pg` binaries (redistributable) or run the VC++ redist from the installer. |
| Port 8080 or 54317 already in use | Fail with a clear message naming `LISTEN_ADDR`; pick the next free Postgres port and save it. |
| App killed hard leaves Postgres running | Put Postgres in a Windows Job object with kill-on-close. |
| Antivirus locks Postgres files | Document excluding the data dir if Postgres logs access errors. |
| PC sleeps, collection stops | Existing caution in install.md; service mode helps for signed-in-less use, not sleep. |
| Unsigned download scares users | Clear docs and checksums; signing next. |
| Licences | PostgreSQL licence file in `LICENSES\`; AGPL source link in the README. |

## Steps (in order)

Launch day (2026-12-05), must have:

1. W1 Bundled-mode launcher in `openmanage.exe` (`*_windows.go`, unit tests for data dir and DSN).
2. W2 `release-windows.yml`: build exe, fetch pinned Postgres, portable zip, checksums, smoke test.
3. W3 Manual test on a clean Windows Sandbox: unzip, run, setup code, add the lab router read-only (no writes), stop, start again, data kept.
4. W4 Docs: install.md Windows section rewritten for the zip (no Postgres step), fix `LISTEN_ADDR` name, SmartScreen note.

Launch day if W1-W4 are done by midday, else day +1:

5. W5 Service mode (`service install|uninstall|run`).
6. W6 Inno Setup installer + firewall checkbox, added to W2's workflow, same Sandbox test.

After launch:

7. W7 Code signing (cert purchase, then sign in CI).
8. W8 Update notice, then installer self-update.
9. W9 Tray icon for portable.
10. W10 winget manifest (needs signed installer to avoid review friction).
