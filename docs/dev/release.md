# Release guide

Part of the [dev docs](README.md). For maintainers.

A release is a `vX.Y.Z` tag on `main`. Two workflows run from the tag:

- **Release Windows** (`.github/workflows/release-windows.yml`) builds the portable zip and the installer, writes `SHA256SUMS.txt`, and uploads all three to the GitHub release.
- **Publish image** (`.github/workflows/publish-image.yml`) builds and pushes the Docker image to GitHub Container Registry.

## Before you tag

1. `main` is green for the commit you tag. `Publish image` refuses a tag whose commit is not on `main`, or whose CI or security run did not pass.
2. The manual Windows check below has passed.
3. The version is `vX.Y.Z`. Pre-releases use a suffix, such as `v1.2.3-rc1`.

## Manual Windows check

Use a clean Windows Sandbox and the portable zip built from the commit you tag. Run `Release Windows` by hand (`workflow_dispatch`) first.

1. Open Windows Sandbox. Copy the zip in and unzip it to a writable folder, not `Program Files`.
2. Run `openmanage.exe`. Finish setup and save the recovery key.
3. Stop the app and start it again. Sign in and check that devices, settings and audit history are still there.
4. Close the Sandbox. Nothing is kept.

The workflow also runs an automated smoke test on a clean runner. The manual check is still the final gate, because it uses a real desktop and the real download.

## Cut the release

```sh
git tag v1.2.3
git push origin v1.2.3
```

Watch both workflows in the Actions tab.

- **Release Windows** creates the release if needed and uploads the portable zip, the installer and `SHA256SUMS.txt`.
- **Publish image** pushes `sha-<commit>` and `vX.Y.Z` to `ghcr.io/nishantjh/openmanage`. It also pushes `latest` when the tag is the newest release (highest `vX.Y.Z`, not a pre-release), and `main` when the tagged commit is the tip of `main`.

A nightly **Publish image** run starts at 03:17 UTC. It builds only when `main` has no image for its commit, and moves `main`, not `latest`.
To move `latest` to the newest release that is already published, run `Publish image` by hand with that `version`.
If a tag build was refused (red CI on the tagged commit), fix `main`, then run `Publish image` by hand on `main` with the `version` input (for example `v0.9.7`). It tags the green `main` tip with that version.

Bundled PostgreSQL: to bump it, run **Release Windows** by hand first. Put the printed SHA-256 in `packaging/windows/postgres.txt` and commit it before tagging. A tag push refuses an `UNPINNED` value.

## Checksums for users

- **Windows:** `Get-FileHash .\OpenManage-vX.Y.Z-windows-x64-portable.zip -Algorithm SHA256`. Compare with `SHA256SUMS.txt`. On a mismatch, download again and do not run the file.
- **Docker:** the image is signed with cosign (keyless) and has build provenance. Pull by digest for a fixed image: `docker pull ghcr.io/nishantjh/openmanage@sha256:<digest>`.

## If something goes wrong

- **A workflow failed:** fix the cause, delete the tag and the release, and tag again. Never move a published tag.
- **A bad Windows build:** delete the assets and the tag, fix, re-tag. Tell anyone who downloaded the old file.
- **A bad image:** do not delete the digest. Publish a new patch tag. `latest` moves only to the newest release.

## Not done yet

- No Windows code signing. SmartScreen shows a warning, and the install guide says to choose **More info**, then **Run anyway**.
- No generated release notes. The release body points to [install](../install.md).
- Pre-releases never move `latest` or `main`.
