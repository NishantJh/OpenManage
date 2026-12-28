# Diagnostics

Scope: tools under **Health & logs > Diagnostics** and a device's **Tools** tab. User page: [Health & logs](../../features/health.md).

## Rules

- Read-only. Nothing is installed or stored except the audit event. Operator or Admin.
- Only what a stock OpenWrt image has. Commands are fixed text; the target goes on stdin and is checked twice.
- Every run is audited before it starts and rate limited per user (10 a minute; path test rounds 30 a minute).

## Tools

| Tool | How |
| --- | --- |
| Ping, Traceroute, Name lookup | `device_tools.go` |
| Path test | `net_tools.go`. The page runs 10 rounds. A round is `traceroute -q 2 -m 20` plus `ping -c 2`; the ping is the destination row, because many addresses ignore traceroute probes |
| Port check | The device opens the TCP connection over the SSH link (port forwarding). BusyBox `nc` has no scan mode. No answer in 8 s is `no_answer`; SSH forwarding turned off is `blocked` |
| Packet size | Binary search from 576 to 1500 bytes, IPv4. Each size is sent twice before it counts as lost |
| Speed between devices | The [AP speed test](ap-speed-test.md) card, with the first device pickable |

## Progress

The packet size test streams one line per size tried (`diag_stream.go`), then `done` or `error`. The path test shows the round it is on. Other tools show what they are running.

## Packet size on BusyBox

- A size the kernel has learned is split into fragments and answered anyway, and BusyBox `ip` does not show learned sizes. So each probe runs `ip route flush cache` first. This drops learned path sizes only; the kernel learns them again.
- `traceroute -F` asks which router refuses a size (`!F-1400`). `ping` says whether it arrived.
- The outgoing interface size (for example PPPoE, 1492) caps the search.
- Smaller size with no router naming it means a silent drop: advise **Fix packet size (MSS clamping)** (`firewall` zone `mtu_fix`).

## Open work

- Real devices: not tested. Lab: virtual OpenWrt only.
- IPv6 packet size is not tested.
