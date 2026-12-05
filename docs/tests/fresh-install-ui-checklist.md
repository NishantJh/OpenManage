# Fresh install UI checklist

Run before a release and after any change to first-run setup or the add-device wizard. Everything is done in the browser, as a user would. API-only checks do not count.

## Why this exists

UI tests that start from a copy of an existing database skip first-run setup and the add-device wizard, because every device is already adopted. A fresh deploy then hit bugs the tests never saw: no feedback when package feeds were unreachable, Stop still adding the device, Retry doing nothing, and a blank Settings page with no way to rename. Always test from an empty database.

## Setup

1. New compose project, new port, new volumes. Set only `POSTGRES_PASSWORD`. Never copy a database or `.env` from another stack.
2. `docker compose up -d`, read the setup code with `docker compose logs app`.
3. Tear down with `docker compose down -v` on that project only.

## Checklist

| # | Step | Pass when |
|---|---|---|
| 1 | Open the page, enter the setup code, create the admin | Recovery key shown once, "Setup finished", sign-in works |
| 2 | Home with no devices | Welcome and "Add device" are visible, nothing else is broken |
| 3 | Add device, enter a lab router IP | Host-key fingerprint and identity shown |
| 4 | Add with the right root password | Device appears on Devices with its name, config is read, Settings is not blank |
| 5 | Rename the device | Name saved, also without a config read |
| 6 | Wi-Fi software install step | Progress and result are shown; success and failure both tell the user what happened |

## Failure paths (each one needs a visible, plain message)

| # | Case | Pass when |
|---|---|---|
| F1 | Device has no internet, package feeds unreachable | Install step says so; user can skip or retry; nothing half-done |
| F2 | Wrong root password | Clear error, nothing stored, can retry |
| F3 | Wrong or changed host key | Refused with an explanation |
| F4 | Press Stop at each wizard step | Nothing is added, and no half-adopted device is left |
| F5 | Config read fails, press Retry | Retry re-runs the read and shows the result or the error |
| F6 | Close the browser mid-wizard, reopen | No orphan device; user can start again |

## Report

For each row: pass, fail with screenshot, or not run with a reason. Mark findings general or specific to the lab device. File bugs; do not fix them in the test thread.
