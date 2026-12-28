# Health & logs

Check device reachability, Internet health, audit activity, and diagnostic tools from one place (`/health`).

## Tabs

- **Checks:** View scheduled health checks, Internet health, and their history.
- **Activity:** Review who changed what in OpenManage and inspect live device command logs.
- **Diagnostics:** Run ping, traceroute, DNS lookup, or blink a device LED. Test DNS speed and check for DNS leaks.

## DNS speed test

**Test speed** asks popular public DNS servers, your router, your internet provider's servers and your own list, over plain DNS, HTTPS, TLS and QUIC where offered.

- The OpenManage server asks each one directly, so your current DNS setup is skipped. A phone on Wi-Fi adds its own delay.
- **New name** is real lookup speed: the name cannot be in any cache. **Cached name** is a popular name.
- If something on your network takes over plain DNS, a warning says so. HTTPS, TLS and QUIC results stay true.
- Add your own servers under **Fine-tune**, for example `192.168.1.5`, `tls://dns.example.com` or `https://dns.example.com/dns-query`.
- The popular list updates at most monthly from the OpenManage repository when you run a test.

## DNS leak and hijack check

**Check DNS** shows whether plain DNS is intercepted or redirected, who your network's DNS questions reach the internet through, and whether missing names are rewritten. It does not check browsers that use their own secure DNS.

## Redirects

- `/checks` and `/monitoring` redirect to `/health?tab=checks`.
- `/activity` and `/access` redirect to `/health?tab=activity`.
- `/network/path-test` and old `/health?tab=path-test` links redirect to `/local-network?tab=path-test`.

Internet health uses one set of plain names. **Fine-tune** holds the technical figures (latency, jitter, packet loss), connection details and the router to provider line on the chart.
