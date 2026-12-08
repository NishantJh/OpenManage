import type { HealthNet, NetPing } from "../types";

const ping = (p: NetPing) =>
  p.sent
    ? p.loss_pct + "% lost" + (p.avg_ms !== undefined ? " · " + p.avg_ms.toFixed(1) + " ms" : "")
    : "not tested";

const span = (s: number) =>
  s >= 86400
    ? Math.floor(s / 86400) + " d " + Math.floor((s % 86400) / 3600) + " h"
    : s >= 3600
      ? Math.floor(s / 3600) + " h " + Math.floor((s % 3600) / 60) + " min"
      : Math.floor(s / 60) + " min";

// netRows are the raw numbers of one network check, shown in Expert mode.
export function netRows(n: HealthNet): [string, string][] {
  const rows: [string, string][] = [];
  if (n.wan_iface)
    rows.push([
      "WAN " + n.wan_iface + (n.wan_proto ? " (" + n.wan_proto + ")" : ""),
      (n.wan_up ? "up" : "down") +
        (n.wan_addr ? " · " + n.wan_addr + (n.wan_private ? " (private)" : "") : "") +
        (n.wan_uptime_s ? " · " + span(n.wan_uptime_s) : ""),
    ]);
  if (n.wan_iface) rows.push(["WAN address changes, 7 days", String(n.ip_changes_7d)]);
  if (n.gateway) rows.push(["Gateway " + n.gateway, ping(n.gateway_ping)]);
  if (n.internet_ping.sent) rows.push(["Internet (1.1.1.1 / 9.9.9.9)", ping(n.internet_ping)]);
  if (n.ipv6_ping.sent) rows.push(["IPv6 (2606:4700:4700::1111)", ping(n.ipv6_ping)]);
  for (const q of n.dns ?? [])
    rows.push([
      q.name + " @ " + q.server,
      (q.ok ? "answered" : "no answer") + " · " + q.ms + " ms",
    ]);
  rows.push(["DNSSEC", n.dnssec]);
  if (n.ntp_skew_s !== undefined)
    rows.push([
      "Clock offset",
      n.ntp_skew_s +
        " s" +
        (n.ntp_running === undefined ? "" : n.ntp_running ? " · ntp running" : " · ntp stopped"),
    ]);
  if (n.uptime_s !== undefined) rows.push(["Uptime", span(n.uptime_s)]);
  rows.push(["Restarts 24 h / 7 d", n.reboots_24h + " / " + n.reboots_7d]);
  return rows;
}
