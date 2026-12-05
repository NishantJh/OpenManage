# Release guide

Part of the [docs](README.md). For maintainers.

A release is a `vX.Y.Z` tag on `main`. Two GitHub workflows run from the tag:

- **Release Windows** (`.github/workflows/release-windows.yml`) builds the Windows portable zip and the installer, writes `SHA256SUMS.txt`, and uploads all three to the GitHub release.
- **Publish image** (`.github/workflows/publish-image.yml`) builds and pushes the Docker image to GitHub Container Registry.

## Before you tag

1. **`main` is green.** The CI and security checks passed for the commit you are about to tag. `Publish image` refuses a tag whose commit is not on `main`, and it refuses a commit whose CI or security run did not pass.
2. **The Windows check below passed.** It is the last manual gate.
3. **The version is `vX.Y.Z`.** A pre-release uses a suffix, for example `v1.2.3-rc1`. `Publish image` accepts `vX.Y.Z` and `vX.Y.Z-suffix`; `Release Windows` accepts any `v*` tag.

## Manual Windows check (before tagging)

Use a clean Windows Sandbox and the portable zip built from the commit you are about to tag. The `Release Windows` workflow builds and smoke-tests the same zip; run it by hand (`workflow_dispatch`) first to check the build before you tag.

1. Open **Windows Sandbox**.
2. Copy the zip into the Sandbox and unzip it somewhere writable, such as `C:\OpenManage`. Do not use `Program Files`.
3. Run `openmanage.exe`. The console prints the one-time setup code, and the browser opens the setup page.
4. Finish setup: enter the setup code, choose the administrator name and password, and save the recovery key.
5. Close the console window (or stop the app), then start `openmanage.exe` again.
6. Sign in and confirm the data is still there: the device list, settings, and audit history.
7. Optional: add the lab router read-only and confirm it appears. Do not write to it.
8. Close the Sandbox. Nothing from the test is kept.

The workflow also runs an automated version on a clean Windows runner: start, health check, hard kill, confirm PostgreSQL exited, restart, and confirm the data stayed. For the installer it runs a silent install, checks the service is healthy, restarts it, stops it, and uninstalls while keeping the data folder. The manual check is still the final gate because it uses a real desktop and the actual download.

## Cut the release

1. Tag the commit on `main` and push the tag:

   ```sh
   git tag v1.2.3
   git push origin v1.2.3
   ```

2. Watch both workflows in the **Actions** tab.
3. **Release Windows** creates the GitHub release if it does not exist and uploads:
   - `OpenManage-v1.2.3-windows-x64-portable.zip`
   - `OpenManage-v1.2.3-windows-x64-setup.exe`
   - `SHA256SUMS.txt`
4. **Publish image** pushes these tags:
   - `ghcr.io/nishantjh/openmanage:sha-<commit>` (always)
   - `ghcr.io/nishantjh/openmanage:v1.2.3` (always)
   - `ghcr.io/nishantjh/openmanage:latest` and `:main` only when the tag is the tip of `main` and is not a pre-release.

A nightly **Publish image** run starts at 03:17 UTC. It builds only when `main` has no image yet for that commit, and it tags `sha-<commit>`, `latest` and `main`. A quiet night builds nothing.

If you bump the bundled PostgreSQL, run **Release Windows** by hand first. It prints the downloaded file's SHA-256; put that value in `packaging/windows/postgres.txt` and commit it before tagging. A tag push refuses an `UNPINNED` value.

## How users verify checksums

**Windows.** Download `SHA256SUMS.txt` and the file you want from the release page. In PowerShell:

```powershell
Get-FileHash .\OpenManage-v1.2.3-windows-x64-portable.zip -Algorithm SHA256
```

Compare the result with the line for that file in `SHA256SUMS.txt`. The file lists both the portable zip and the installer. A mismatch means the download is corrupt or was replaced; download it again and do not run it.

**Docker.** The image is signed with cosign (keyless) and has build provenance. The package page shows the digest. Pull by digest if you need a fixed image:

```sh
docker pull ghcr.io/nishantjh/openmanage@sha256:<digest>
```

## If something goes wrong

- **A workflow failed.** Fix the cause, delete the tag and the release, and tag again. Do not move a tag that was already published.
- **A bad Windows build.** Delete the release assets and the tag, fix the problem, and re-tag. Anyone who already downloaded the old file keeps it; tell them.
- **A bad Docker image.** Do not delete the digest. Publish a new patch tag. `latest` moves only on a new release cut from the tip of `main`.

## What the workflows do not do

- They do not code-sign the Windows files yet. SmartScreen shows "Windows protected your PC"; the install docs say **More info**, then **Run anyway**.
- They do not write release notes. The release body is a one-line pointer to [install](install.md).
- They do not publish a pre-release to `latest` or `main`.
