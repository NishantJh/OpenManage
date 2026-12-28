# Health & logs

Check device reachability, Internet health, audit activity, and diagnostic tools from one place (`/health`).

## Tabs

- **Checks:** View scheduled health checks, Internet health, and their history.
- **Activity:** Review who changed what in OpenManage and inspect live device command logs.
- **Diagnostics:** Pick a device and run a tool from it, or blink its LED. Test DNS speed and check for DNS leaks.

## Diagnostics tools

| Tool | What it tells you |
| --- | --- |
| Ping, Traceroute, Name lookup | Whether an address answers, the path to it, and what a name resolves to. |
| Path test | Loss and delay at every hop over 10 rounds. Loss at one middle hop that does not carry on is normal. |
| Port check | Whether a TCP port on a device or site accepts a connection from this device. Nothing is sent to it. |
| Packet size | The largest packet (MTU) that reaches an address. Finds lines where pages half load. IPv4 only. |
| AP speed test | Speed between two of your devices. Administrators only. It loads the link for about 20 seconds. See [AP speed test](ap-speed-test.md). |

Every tool that takes more than a moment says what it is doing: the path test names the round, the packet size test lists each size tried, and the port check says what it is connecting to.

## DNS speed test

**Test speed** asks popular public DNS servers, your router, your internet provider's servers and your own list, over plain DNS, HTTPS, TLS and QUIC where offered.

- Before a run the card lists the servers by type. During a run it shows how many are done, which ones are being tried, and each result as it arrives. A server that never answers shows why; a lost lookup shows as, for example, 4 of 5 answered.
- The OpenManage server asks each one directly, so your current DNS setup is skipped. A phone on Wi-Fi adds its own delay.
- **New name** is real lookup speed: the name cannot be in any cache. **Cached name** is a popular name.
- If something on your network takes over plain DNS, the card says what: your router's own firewall rule (normal with ad blocking or AdGuard Home), or something beyond your router. Plain internet servers are then not tested, because one server would answer them all. HTTPS, TLS and QUIC results stay true. If your router is not managed, the card cannot tell which it is.
- Add your own servers under **Fine-tune**, for example `192.168.1.5`, `tls://dns.example.com` or `https://dns.example.com/dns-query`.
- The popular list updates at most monthly from the OpenManage repository when you run a test.

## DNS leak and hijack check

**Check DNS** lists what it asks, shows each step and finding as it happens, and shows whether plain DNS is intercepted or redirected, who your network's DNS questions reach the internet through, and whether missing names are rewritten. It does not check browsers that use their own secure DNS.

## Redirects

- `/checks` and `/monitoring` redirect to `/health?tab=checks`.
- `/activity` and `/access` redirect to `/health?tab=activity`.
- `/network/path-test` and old `/health?tab=path-test` links redirect to `/local-network?tab=path-test`.

Internet health uses one set of plain names. **Fine-tune** holds the technical figures (latency, jitter, packet loss), connection details and the router to provider line on the chart.
