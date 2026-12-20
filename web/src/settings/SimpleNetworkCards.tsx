import type { DeviceSettings } from "../types";
import { Card } from "../components/ui";

const protoWords: Record<string, string> = {
  dhcp: "Automatic (DHCP)",
  dhcpv6: "Automatic IPv6 (DHCPv6)",
  pppoe: "Internet login (PPPoE)",
  static: "Fixed address",
  none: "Not managed",
};

function opt(settings: DeviceSettings, config: string, section: string, name: string): string {
  const row = settings.packages[config]?.sections.find((s) => s.name === section);
  const o = row?.options.find((x) => x.name === name);
  return o?.secret ? "" : (o?.value ?? "").replace(/\s*\n\s*/g, ", ");
}

// The internet-facing network: one that logs in (PPPoE), or the one called wan, or any
// network that is not the local one and has its own port. Found from the device's own
// configuration, never by a fixed name.
// The internet-facing network: the one the firewall's wan zone names, else one that logs in
// (PPPoE), else the one called wan. The zone is configuration, so a WAN named `uplink` is
// still found.
export function findWanSection(settings: DeviceSettings): string | null {
  const nets = (settings.packages.network?.sections ?? []).filter((s) => s.type === "interface");
  const zone = (settings.packages.firewall?.sections ?? []).find(
    (s) => s.type === "zone" && s.name === "wan",
  );
  const zoneNets = zone
    ? opt(settings, "firewall", zone.name, "network")
        .split(/[\s,]+/)
        .filter(Boolean)
    : [];
  const fromZone = nets.find((s) => zoneNets.includes(s.name));
  if (fromZone) return fromZone.name;
  const proto = (n: string) => opt(settings, "network", n, "proto");
  const pppoe = nets.find((s) => proto(s.name) === "pppoe");
  if (pppoe) return pppoe.name;
  const named = nets.find((s) => /^wan\d*$/.test(s.name));
  if (named) return named.name;
  return null;
}

export function findLanSection(settings: DeviceSettings): string | null {
  const nets = (settings.packages.network?.sections ?? []).filter((s) => s.type === "interface");
  const lan = nets.find((s) => s.name === "lan") ?? nets.find((s) => s.name !== "loopback");
  return lan?.name ?? null;
}

function Row({ label, value }: { label: string; value: string }) {
  if (!value) return null;
  return (
    <div className="settings-summary-row">
      <span>{label}</span>
      <b>{value}</b>
    </div>
  );
}

export type WanSummary = {
  section: string;
  proto: string;
  protoLabel: string;
  username: string;
  ipaddr: string;
  dns: string;
};

// wanSummary reads the internet-facing network's stored values for the Connection focus view.
export function wanSummary(settings: DeviceSettings): WanSummary | null {
  const wan = findWanSection(settings);
  if (!wan) return null;
  const proto = opt(settings, "network", wan, "proto");
  return {
    section: wan,
    proto,
    protoLabel: protoWords[proto] ?? "Unknown",
    username: opt(settings, "network", wan, "username"),
    ipaddr: opt(settings, "network", wan, "ipaddr"),
    dns: opt(settings, "network", wan, "dns"),
  };
}

// Simple-mode summary of the two networks people ask about first (L12). The values come
// from the stored configuration. Changes use the fields below, so they go through the same
// basket, preview, rollback and Undo as every other change.
export default function SimpleNetworkCards({
  settings,
  only,
}: {
  settings: DeviceSettings;
  only?: "internet" | "local";
}) {
  const wan = only === "local" ? null : findWanSection(settings);
  const lan = only === "internet" ? null : findLanSection(settings);
  const pool = (settings.packages.dhcp?.sections ?? []).find(
    (s) => s.type === "dhcp" && lan && opt(settings, "dhcp", s.name, "interface") === lan,
  );
  const poolStart = pool ? opt(settings, "dhcp", pool.name, "start") : "";
  const poolLimit = pool ? opt(settings, "dhcp", pool.name, "limit") : "";
  const poolOff = pool ? opt(settings, "dhcp", pool.name, "ignore") === "1" : false;
  return (
    <>
      {only === "internet" && !wan && (
        <Card title="Internet" subtitle="How this device connects to your provider.">
          <p className="muted">No internet-facing (WAN) interface is configured on this device.</p>
        </Card>
      )}
      {wan && (
        <Card title="Internet" subtitle="How this device connects to your provider.">
          <Row
            label="Connection"
            value={protoWords[opt(settings, "network", wan, "proto")] ?? "Unknown"}
          />
          <Row label="Login name" value={opt(settings, "network", wan, "username")} />
          <Row label="Address" value={opt(settings, "network", wan, "ipaddr")} />
          <Row label="Provider DNS" value={opt(settings, "network", wan, "dns")} />
        </Card>
      )}
      {lan && (
        <Card title="Local network" subtitle="The network your devices join.">
          <Row label="Device address" value={opt(settings, "network", lan, "ipaddr")} />
          <Row
            label="Addresses handed out"
            value={
              pool
                ? poolOff
                  ? "Off"
                  : `${poolLimit || "?"} addresses, starting at .${poolStart || "?"}`
                : ""
            }
          />
        </Card>
      )}
    </>
  );
}
