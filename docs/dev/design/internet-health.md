# Internet health history

Shows how the Internet line behaves over time: delay, dropped packets, jitter, outages and the speed tests that already exist. Card: `web/src/components/InternetHealthCard.tsx`, on Usage. Move it to the Internet hub ([task-hubs.md](task-hubs.md)) when H2 lands.

## Rules

- Light by design: per router, once a minute, `ping -c 4` to the gateway (default route; on a PPPoE or other point-to-point WAN with no gateway address, the peer address of the WAN device), 1.1.1.1 and 9.9.9.9 (12 packets, about 1 KB). Fixed read operation `health_internet_sample`; no input from the browser.
- No speed tests and no downloads. Speed points come from `probe / speedtest / history:*` records (SQM scheduled or manual tests).
- The sampler skips a router while a night tune run uses the line, and routers that are not online. Only `role=router` is sampled.
- Storage: `internet_health_samples` (migration 122), pruned after 7 days (about 30k rows per router). The API groups readings into 1, 5 or 30 minute buckets for 1 hour, 24 hours, 7 days.
- Admin switch `internet_health_settings.enabled` (default on) stops sampling.
- Jitter is the mean gap between neighbouring replies in one reading (needs two replies).

## Outages

An outage is a run of readings where the two public hosts lose 50% or more. Readings less than 150 s apart join; each reading counts for one minute. Missing readings (router offline) are not outages. The newest outage is "ongoing" when its last reading is at most 150 s old. The card says "Internet is down now". Each outage has a `cause`: `provider_link` (the gateway also lost 50% or more in at least half of its readings during the outage), `beyond_provider` (gateway readings exist and were mostly fine) or `unknown` (no gateway readings).

## API

- `GET /api/internet-health?range=1h|24h|7d&device=<id>` (operate roles). Reads the store only; no device traffic. Fields: `enabled`, `device`, `series` (each point: `loss`, `ms`, `jitter`, `lo`, `hi` = min and max of the readings in the bucket), `speed` (tests in range), `speed_recent` (last 5 tests, any age), `outages` (with `cause`), `summary`, `wan`.
- `summary` covers the range over the public hosts, one value per minute: `uptime_pct` (minutes with loss under 50%), `measured_s`, `loss_pct` (mean), `median_ms`, `p95_ms`, `jitter_ms` (median), `baseline_ms` (median over the last 7 days, whatever the range), `last_at`. Fields are null with no readings.
- `wan` comes from the stored `device / network health` record (see [device-data.md](../device-data.md)): `proto`, `addr`, `private` (any private WAN address; the card says CGNAT only for 100.64.0.0/10, else double NAT), `uptime_s`, `ip_changes_7d`, `ip_change_at`, `gateway`, `gateway_ms`, `dns_ms` (first lookup), `checked_at`. Null when no check is stored.
- `PUT /api/internet-health {enabled}` (admin).

## Card

Pure helpers: `web/src/components/internetHealth.ts`. Parts: `InternetHealthParts.tsx`, chart wiring: `InternetHealthChart.tsx`. A section is hidden when its data is missing (no facts without `wan`, a short empty text and a link without a speed test). The card never starts a test. The dual WAN "Line" picker is not built.

- Short history: when `summary.measured_s` is under 90% of the range span, a "Measured so far (N)" line shows. No router (devices exist, none is `role=router`): the card shows a hint and a link to Internet. On Usage with no data, the card renders above the empty state. Degraded detail starts with the cause (`warnCause`, same limits as the verdict).
- Verdict: an ongoing outage is "Internet is down now". The card never says steady or working well while an outage is in the range; it names the drops.
- Grades: latency good at or under max(baseline x 1.3, baseline + 10 ms) and under 100 ms, fair under 150 ms, else poor. Jitter good under 10 ms, fair under 30. Loss good under 1%, fair under 5. Availability good at 99.9% or more, fair at 99% or more. Loaded delay (loaded minus idle, last speed test) good under 30 ms, fair under 100.
- Good for: video calls, online games, 4K streaming and browsing, rated great, good, fair or poor from median delay, jitter and loss (Cloudflare AIM style). 4K streaming is poor when the last speed test is under 25 Mbit/s. All are poor while the line is down.
- Strip: each bar is 5 min for 1 hour, 15 min for 24 hours (30 on a phone), 2 h for 7 days (4 h on a phone). A bar is down when an outage touches it, some loss at 5% or more, no reading when it has no sample.
- Events, newest first: outages with cause in plain words, slow periods (median at least 1.5 x baseline and 10 ms above it for 15 min or more), WAN address changes from `wan.ip_change_at`.
- Chart: [`TimeChart`](../ui.md): median line, min-max band, dashed baseline, outage shading, loss lane.

## Tests

Parser, outage join, outage causes, summary math and WAN mapping have Go unit tests (`internet_health_test.go`). Grades, good-for, strip, events, verdict and `TimeChart` helpers have Vitest tests. Lab run: see plan.md section 13.
