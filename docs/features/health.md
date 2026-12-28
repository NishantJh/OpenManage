# Health & logs

Check device reachability, Internet health, audit activity, and diagnostic tools from one place (`/health`).

## Tabs

- **Checks:** View scheduled health checks, Internet health, and their history.
- **Activity:** Review who changed what in OpenManage and inspect live device command logs.
- **Diagnostics:** Pick a device and run a tool from it, or blink its LED.

## Diagnostics tools

| Tool | What it tells you |
| --- | --- |
| Ping, Traceroute, Name lookup | Whether an address answers, the path to it, and what a name resolves to. |
| Path test | Loss and delay at every hop over 10 rounds. Loss at one middle hop that does not carry on is normal. |
| Port check | Whether a TCP port on a device or site accepts a connection from this device. Nothing is sent to it. |
| Packet size | The largest packet (MTU) that reaches an address. Finds lines where pages half load. IPv4 only. |
| AP speed test | Speed between two of your devices. Administrators only. It loads the link for about 20 seconds. See [AP speed test](ap-speed-test.md). |

## Redirects

- `/checks` and `/monitoring` redirect to `/health?tab=checks`.
- `/activity` and `/access` redirect to `/health?tab=activity`.
- `/network/path-test` and old `/health?tab=path-test` links redirect to `/local-network?tab=path-test`.

Internet health uses one set of plain names. **Fine-tune** holds the technical figures (latency, jitter, packet loss), connection details and the router to provider line on the chart.
