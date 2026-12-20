# Destination map and country blocking

Live destination map and network-wide country blocking. User page: [../../features/live-connections.md](../../features/live-connections.md). Bandwidth rules: [bandwidth.md](bandwidth.md).

## Rules

- The map is live only, admin only, and stores nothing. It uses the same `/api/usage/flows` read as the live connections list. It is the **Live connections** tab under **Map**.
- Country blocking is network-wide on the main router. It is the **Country blocking** section below the map on the same **Map > Live connections** tab. There is no per-device UI in this version.
- OpenManage keeps the country list in `geo_blocks`. The router gets runtime nftables rules only; no country sets are stored in UCI or on flash.
- Preview, then apply, then read-back. The current chain is read before the write and restored when the write or read-back fails.
- The preview warns about CDN, VPN and shared-hosting breakage, existing connections stopping, the router itself not being blocked, IPv4-only coverage, runtime-only persistence, flow offloading, and large sets.
- The feature gate `geoBlockUnlocked` is open after the lab row L18 passed. The map is not gated.
- GeoIP data: DB-IP IP to Country Lite, CC BY 4.0. Every page that shows results carries "IP Geolocation by DB-IP" with a link to https://db-ip.com.

## How it works

### GeoIP data

- `cmd/openmanage/geoip_data.bin.gz` is generated from the DB-IP Lite Country CSV and Natural Earth country metadata. It is embedded in the binary.
- Format `OMGEO3`: source month, country metadata (ISO code, name, centroid) and delta-varint IPv4 ranges. Older `OMGEO2` files without the source month still load. Only IPv4 ranges are included in this version.
- `geoLookup` returns a country for public IPv4 addresses. Private, loopback, link-local, multicast, unspecified, IPv6 and unknown addresses return no country.
- `geoCountryCIDRs` converts a country's ranges to the smallest CIDR list and caches it in memory.
- The map dots in `web/src/components/ui/worldMap.ts` are generated from Natural Earth 1:110m land (public domain).
- The UI shows the DB-IP source month next to the attribution, for example `IP Geolocation by DB-IP · 2026-12`.

### Updating the database

DB-IP Lite Country is published monthly. The embedded file is updated by a scheduled workflow, not by a runtime download:

- `.github/workflows/update-geoip.yml` runs on the 2nd of each month and can be started by hand. It runs `go run ./cmd/geoipgen -out cmd/openmanage/geoip_data.bin.gz`, verifies the new file with `go test ./cmd/openmanage -run 'TestGeo|TestRangeToCIDRs'`, and opens a PR on a `chore/update-geoip-YYYY-MM` branch when the file changed. It never commits to `main`.
- `cmd/geoipgen` downloads the current DB-IP month (falling back to the previous month when the new file is not published yet) and the pinned Natural Earth 50m countries file. It merges adjacent ranges with the same country, adds a fallback entry for any country code missing from Natural Earth, and writes the file atomically.
- Local rebuild: `go generate ./cmd/openmanage` or `go run ./cmd/geoipgen -out cmd/openmanage/geoip_data.bin.gz`. Use `-month YYYY-MM` to pin a month, or `-csv` and `-countries` to use local files.
- Source: https://db-ip.com/db/download/ip-to-country-lite. License: CC BY 4.0. Attribution: "IP Geolocation by DB-IP" with a link to https://db-ip.com.
- The workflow PR carries the `ci-go` label so the normal Go checks run. Review the source month and file size before merging.

### Router rules

- One nftables table `inet openmanage_geo`, one set `om_geo_<CC>` per blocked country, and one chain `forward` at priority `-10` with `ip daddr @om_geo_<CC> drop` per set.
- Sets use `type ipv4_addr`, `flags interval` and `auto-merge`.
- The whole table is replaced atomically with `nft -f -`: `add table`, `delete table`, then the new table. An empty list removes the table.
- The read operation lists only the forward chain, not the set elements, so a large set does not flood SSH output.
- Apply reads the current chain, writes the new table, reads the chain back over a fresh connection, and restores the previous chain when the write or read-back fails.
- The router itself is not filtered because the chain hooks `forward`. IPv6 is not filtered because the sets and rules are IPv4 only.
- Flow offloading can bypass the forward chain for established flows. The preview warns about this.

### Store

- `geo_blocks(device_id, country_code, created_at, created_by, applied_at, last_error)` holds the active list for the main router.
- The main router is the device with the most recently read WAN port in `usage_counters`, the same choice as live connections.
- Apply and unblock update `geo_blocks` and write an audit event in one transaction. A failed apply records `last_error` on an existing row and audits the failure best-effort.
- Re-apply sends the stored list again and updates `applied_at`. Automatic re-apply after a reboot is not built yet.

### API

| Route | Purpose |
| --- | --- |
| `GET /api/geo/countries` | Country list from the embedded database |
| `GET /api/geo/blocks` | Active blocks from the store |
| `POST /api/geo/blocks/preview` | Range count, rule size, active list after the change, warnings |
| `POST /api/geo/blocks/apply` | Apply one block or unblock; requires `acknowledge` for a block |
| `POST /api/geo/blocks/reapply` | Send the stored list to the router again |

All routes are admin only and registered only when `geoBlockUnlocked` is true.

### Large sets

The DB-IP Lite database has many IPv4 ranges for some countries. Measured from the embedded data:

| Country | CIDRs | Ruleset size |
| --- | --- | --- |
| US | 156,442 | about 3.5 MB |
| CA | 41,127 | about 945 KB |
| GB | 39,807 | about 915 KB |
| DE | 31,309 | about 715 KB |
| CN | 8,010 | about 181 KB |
| KP | 11 | about 554 bytes |

The preview warns when a country has more than 10,000 CIDRs or the ruleset is over 1 MiB.

Lab spike on 2026-12-20 (OpenWrt 25.12-SNAPSHOT, nftables 1.1.6, 495 MB RAM):

- US: 156,442 CIDRs, 3,565,532 bytes of rules. Apply took 4.5 s. Router used memory rose from about 103 MB to 120 MB (about 17 MB); available memory fell from about 342 MB to 325 MB. Unblock took 2.3 s.
- KP: 11 CIDRs. Apply took 227 ms; unblock took 219 ms.
- Rollback on a simulated `nft -f -` failure restored the previous chain and left no block row.
- After a router reboot the runtime table was gone; **Re-apply to router** restored the stored block.

## Open work

| Item | Needs |
| --- | --- |
| IPv6 country blocking | IPv6 GeoIP data and IPv6 sets |
| Automatic re-apply after router reboot | Boot detection or a scheduled reconcile |
| Per-device country blocking | Not planned for now |
