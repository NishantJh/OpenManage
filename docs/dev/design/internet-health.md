# Internet health history

Shows how the Internet line behaves over time: delay, dropped packets, jitter, outages and the speed tests that already exist. Card: `web/src/components/InternetHealthCard.tsx`, on Usage. Move it to the Internet hub ([task-hubs.md](task-hubs.md)) when H2 lands.

## Rules

- Light by design: per router, once a minute, `ping -c 4` to the gateway, 1.1.1.1 and 9.9.9.9 (12 packets, about 1 KB). Fixed read operation `health_internet_sample`; no input from the browser.
- No speed tests and no downloads. Speed points come from `probe / speedtest / history:*` records (SQM scheduled or manual tests).
- The sampler skips a router while a night tune run uses the line, and routers that are not online. Only `role=router` is sampled.
- Storage: `internet_health_samples` (migration 122), pruned after 7 days (about 30k rows per router). The API groups readings into 1, 5 or 30 minute buckets for 1 hour, 24 hours, 7 days.
- Admin switch `internet_health_settings.enabled` (default on) stops sampling.
- Jitter is the mean gap between neighbouring replies in one reading (needs two replies).

## Outages

An outage is a run of readings where the two public hosts lose 50% or more. Readings less than 150 s apart join; each reading counts for one minute. Missing readings (router offline) are not outages. The newest outage is "ongoing" when its last reading is at most 150 s old. The card says "Internet looks down for X".

## API

- `GET /api/internet-health?range=1h|24h|7d&device=<id>` (operate roles): `series`, `speed`, `outages`, `enabled`, `device`. Reads the store only.
- `PUT /api/internet-health {enabled}` (admin).

## Tests

Parser, outage join and pure chart helpers have unit tests. Lab run: see plan.md section 13.
