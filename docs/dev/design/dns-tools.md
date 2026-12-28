# DNS tools

Health, Diagnostics. User page: [health.md](../../features/health.md).

## Where they run

On the OpenManage server (`dns_query.go`). OpenWrt's `nslookup` cannot do encrypted DNS, and nothing has to be installed on a device. The one device read is the router's upstream DNS servers (`ubus call network.interface dump`), used for one run and not stored.

## Speed test (`dns_speed.go`, `dns_list.go`)

- Five popular names per server, then the same names with a random first label (uncached). Medians. DNS over HTTPS reports its first query as connect time.
- Only a successful answer counts. A refusal is not a fast answer.
- Built-in encrypted servers carry an `ip`, so reaching them does not depend on the DNS under test.
- Popular list: `cmd/openmanage/dns_servers.json`, shipped in the binary. A speed run fetches the copy on `main` when the last try is 30 days old. The newer `updated` date wins. A list with a private address is rejected. To publish a change, edit the file and its date.
- Limits: 6 servers at once, 2 s per query, 45 s per run, shared diagnostics rate limit.

## Check (`dns_check.go`)

| Test | Method |
| --- | --- |
| Interception | Query documentation addresses (192.0.2.1, 198.51.100.1). Any answer means port 53 is taken over. |
| Redirection | `whoami.akamai.net` via 1.1.1.1 and 8.8.8.8; the answer's owner (offline DB-IP table) must match. |
| Who sees your DNS | `whoami.akamai.net` via the network's DNS; provider from `whoami.cloudflare` over HTTPS. |
| Rewritten names | A random `.com` name must get no address. |

A test that gets no answer shows as not checked, never as passed.

## Live progress and port 53 takeover

- Both runs answer one JSON object per line (`diag_stream.go`), ending with `done`. Speed: `step`, `plan`, `start`, `result`. Check: `step`, `finding`. The page reads them with `apiStream`.
- The cause of a takeover comes from the managed router's `nft` and `iptables` rules (`dns_intercept.go`): `router`, `beyond`, or unknown when no router is managed or readable. The answer is not stored.
- With port 53 taken over, public plain servers are not asked. One server would answer all of them, and the burst trips per-client rate limits (AdGuard Home), which showed as false "blocked" rows.
