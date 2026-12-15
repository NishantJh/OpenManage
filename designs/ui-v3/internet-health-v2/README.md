# Internet health v2 — mockups (pick A or B)

Render: `index.html?opt=A|B&mode=simple|expert&theme=light|dark`. Files `mock-<opt>-<width>-<theme>-<mode>.png`. Demo data.

Benchmarks: UniFi ISP health (uptime %, latency/loss), PingPlotter (loss lane, hover), SmokePing (median line + spread "smoke"), Cloudflare AIM (use-case grades from latency/jitter/loss), Eero/Firewalla (outage events, speed history).

## What changes (both options)
1. Verdict with context: no "steady" next to an outage. Says what happened + uptime %.
2. KPI tiles with grade + "normal for you" (7-day median baseline) + thresholds (jitter good <10, poor >30 ms; loss good <1%, poor >5%; latency vs baseline).
3. Good-for grades: video calls, games, 4K streaming, browsing (AIM-style, from latency/jitter/loss).
4. Uptime strip: 15 min bars (30 min on phone), up / some loss / down / no reading.
5. One delay chart: y gridlines + units, median line + min-max band, baseline line, outage shading, loss lane on same time axis, hover/tap readout.
6. Events list with likely cause: gateway also lost -> provider line; gateway fine -> beyond provider; WAN IP change / PPPoE reconnect.
7. Speed: last test card (down, up, loaded latency grade) + last 5 tests bars, link to Speed & smart queue. Card never starts a test.
8. Expert: gateway line (ISP access) vs internet, p95, connection facts (WAN type, public IP or CGNAT note, WAN up for, IP changes 7d, gateway, DNS) from the stored health-net facts.
9. Dual WAN: "Line" picker when mwan3 has 2+ WANs; sampler pings per WAN with `ping -I <dev>` (4 pings x 3 targets per WAN per minute).

Load: unchanged per line (12 pings/min, ~1 KB). Everything else is computed from stored samples.

Generalize: new kit `TimeChart` (gridlines, units, hover/tap readout, keyboard) used by this card and the Usage traffic chart.

## Build (option A)
`build-A-<width>-<theme>-<mode>.png`: the built card in demo mode (`VITE_DEMO=1`, `/usage`, with a chart readout open), 1440 and 390, light and dark, Simple and Expert. Not built yet: dual WAN "Line" picker.

Compare: `compare-A-<width>-<theme>-<mode>.png` = mockup | build. Differs from mockup: real demo numbers; Expert "Connection" shows protocol only (no interface name); dual WAN "Line" picker not built yet (follow-up); baseline label sits at chart left.
