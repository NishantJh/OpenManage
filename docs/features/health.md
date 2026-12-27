# Health & logs

Check device reachability, Internet health, audit activity, and diagnostic tools from one place (`/health`).

## Tabs

- **Checks:** View scheduled health checks, Internet health, and their history.
- **Activity:** Review who changed what in OpenManage and inspect live device command logs.
- **Diagnostics:** Run ping, traceroute, DNS lookup, or blink a device LED.

## Redirects

- `/checks` and `/monitoring` redirect to `/health?tab=checks`.
- `/activity` and `/access` redirect to `/health?tab=activity`.
- `/network/path-test` and old `/health?tab=path-test` links redirect to `/local-network?tab=path-test`.

Internet health uses one set of plain names. **Fine-tune** holds the technical figures (latency, jitter, packet loss), connection details and the router to provider line on the chart.
