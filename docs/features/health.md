# Health & logs

Check device reachability, audit activity, VLAN path tests, and diagnostic tools from one place (`/health`).

## Tabs

- **Checks:** View scheduled health checks and their history.
- **Activity:** Review who changed what in OpenManage and inspect live device command logs.
- **Path test (Expert):** Verify that a VLAN crosses cables and unmanaged switches before applying it.
- **Diagnostics:** Run ping, traceroute, DNS lookup, or blink a device LED.

## Redirects

- `/checks` and `/monitoring` redirect to `/health?tab=checks`.
- `/activity` and `/access` redirect to `/health?tab=activity`.
- `/network/path-test` redirects to `/health?tab=path-test`.
