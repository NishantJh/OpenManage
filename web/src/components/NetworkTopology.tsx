import { useEffect, useState } from "react";
import { AlertTriangle, Cable, Network, RefreshCw, Wifi } from "lucide-react";
import { apiJSON } from "../api";
import type { NetworkPort, NetworkTopology, Role } from "../types";
import { Button, Callout, Card, DataTable, Disclosure, EmptyState, StatusPill, timeAgo } from "./ui";

const statusTone = { ready: "ok", unsupported: "warn", unreadable: "bad" } as const;
const statusText = { ready: "Ready", unsupported: "Not supported", unreadable: "Unreadable" } as const;
const switchText: Record<string, string> = { dsa: "DSA switch", swconfig: "swconfig switch", bridge: "Software bridge", unknown: "Unknown" };
const portKindText: Record<string, string> = { ethernet: "Ethernet", wifi: "Wi-Fi", bridge: "Bridge", conduit: "CPU port" };
const linkText: Record<string, string> = { wired: "Wired cable", wifi: "Wireless backhaul", unknown: "Unknown" };

function vlanText(vlans?: NetworkPort["vlans"]) {
  if (!vlans?.length) return "—";
  return vlans.map(v => `VLAN ${v.id} ${v.tagged ? "tagged" : "untagged"}${v.pvid ? " (PVID)" : ""}`).join(", ");
}

// VLAN discovery, phase V1 (pillar 8). Reads every enrolled device live over SSH and
// shows ports, link state, existing VLANs and where each access point is plugged in.
// Read-only: nothing is stored and no device is changed.
export default function NetworkTopologyPage({ role }: { role: Role }) {
  const isAdmin = role === "admin";
  const [topology, setTopology] = useState<NetworkTopology | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function load() {
    if (!isAdmin) return;
    setLoading(true); setError("");
    try { setTopology(await apiJSON<NetworkTopology>("/api/network/topology", "GET", undefined, "Could not read the network topology")); }
    catch (e) { setError(e instanceof Error ? e.message : "Could not read the network topology"); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load() }, [isAdmin]);

  if (!isAdmin) return <div className="notice">Only administrators can read the network topology.</div>;

  const devices = topology?.devices ?? [];
  const links = topology?.links ?? [];
  const ready = devices.filter(d => d.status === "ready").length;
  const switchGroups = new Map<string, { name: string; devices: typeof devices }>();
  for (const d of devices) {
    if (d.uplink_kind !== "switch") continue;
    const name = (d.uplink_name || "Unnamed switch").trim();
    const key = name.toLowerCase();
    const group = switchGroups.get(key) ?? { name, devices: [] };
    group.devices.push(d);
    switchGroups.set(key, group);
  }
  const switchList = [...switchGroups.values()].sort((a, b) => a.name.localeCompare(b.name));
  return <div className="network-topology">
    {error && <div className="error"><AlertTriangle size={17} />{error}</div>}
    <Card icon={<Cable size={18} />} title="Topology" tone="green"
      subtitle={topology ? `Read live from every enrolled device ${timeAgo(topology.checked_at)}. Nothing was changed.` : "Reads each device's ports and network configuration. Nothing is changed."}
      action={<Button variant="secondary" icon={<RefreshCw size={14} />} busy={loading} onClick={() => void load()}>Refresh</Button>}>
      {topology?.warnings?.map(w => <Callout key={w} tone="warn" icon={<AlertTriangle size={15} />}>{w}</Callout>)}
      {!topology && !loading && !error && <EmptyState icon={<Cable size={18} />} title="No topology read yet." />}
      {topology && devices.length === 0 && <EmptyState icon={<Cable size={18} />} title="No enrolled devices. Add and enroll a device first." />}
      {topology && devices.length > 0 && <p className="muted">
        {ready} of {devices.length} device{devices.length === 1 ? "" : "s"} ready for VLAN planning.
        Management stays on the untagged default VLAN; a new VLAN is only added.
      </p>}
    </Card>

    {topology && devices.length > 0 && <Card icon={<Network size={18} />} title="Switches" tone="violet"
      subtitle="Switches declared on each device's Wiring card. Managed and unmanaged switches look the same here; OpenManage never configures them.">
      {switchList.length === 0 && <p className="muted">No access point declares a switch uplink yet. If an AP goes through a switch, set the uplink to Switch on its device page.</p>}
      {switchList.map(group => <div className="network-switch-row" key={group.name}>
        <span className="ui-tile ui-tile-violet"><Network size={16} /></span>
        <div><b>{group.name}</b><small>{group.devices.map(d => d.device_name + (d.uplink_port ? " · " + d.uplink_port : "")).join(", ")}</small></div>
        <StatusPill tone="info">{group.devices.length} AP{group.devices.length === 1 ? "" : "s"}</StatusPill>
      </div>)}
      {devices.some(d => d.uplink_kind === "router") && <p className="muted">Some access points connect directly to the router. Change that on their Wiring card if a switch sits in between.</p>}
    </Card>}

    {topology && links.length > 0 && <Card icon={<Wifi size={18} />} title="Connections" tone="blue"
      subtitle="Which port each device was last seen behind. Routers have no uplink.">
      <DataTable columns={[
        { key: "device", label: "DEVICE", render: l => <b>{l.device_name}</b> },
        { key: "link", label: "LINK", render: l => <StatusPill tone={l.kind === "wired" ? "ok" : l.kind === "wifi" ? "warn" : "mute"}>{linkText[l.kind] ?? l.kind}</StatusPill> },
        { key: "behind", label: "CONNECTED TO", render: l => l.behind_device_name ? <>{l.behind_device_name}{l.port && <> · port <code>{l.port}</code></>}</> : <span className="muted">{l.note}</span> },
        { key: "mac", label: "SEEN AS", render: l => l.mac_hint ? <code>{l.mac_hint}</code> : <span className="muted">—</span> },
      ]} rows={links} rowKey={l => l.device_id} empty="No connections seen." />
    </Card>}

    {topology && devices.length > 0 && <Card icon={<Cable size={18} />} title="Devices and ports" tone="indigo"
      subtitle="Port state and VLAN membership from each device's live network configuration.">
      {devices.map(d => <Disclosure key={d.device_id} title={d.device_name} icon={<StatusPill tone={statusTone[d.status]}>{statusText[d.status]}</StatusPill>} count={d.ports.length}>
        <div className="network-device-meta">
          <span>{d.role === "router" ? "Router" : d.role === "access_point" ? "Access point" : "No role set"}</span>
          <span>OpenWrt {d.release || "version unknown"}</span>
          <span>{switchText[d.switch] ?? d.switch}</span>
          {d.bridge && <span>Bridge <code>{d.bridge}</code></span>}
          <span>Uplink: {d.uplink_kind === "router" ? "Router" : d.uplink_kind === "switch" ? "Switch" + (d.uplink_name ? " · " + d.uplink_name : "") + (d.uplink_port ? " · " + d.uplink_port : "") : "Auto"}</span>
          <span><code>{d.address}</code></span>
        </div>
        {d.reason && <Callout tone={d.status === "ready" ? "info" : "warn"} title={d.status === "ready" ? undefined : statusText[d.status]}>{d.reason}</Callout>}
        {d.warnings?.map(w => <Callout key={w} tone="warn"><span>{w}</span></Callout>)}
        <DataTable columns={[
          { key: "port", label: "PORT", render: p => <span className="network-port-label">{p.kind === "wifi" ? <Wifi size={13} /> : <Cable size={13} />}<code>{p.name}</code></span> },
          { key: "kind", label: "TYPE", render: p => portKindText[p.kind] ?? p.kind },
          { key: "state", label: "LINK", render: p => !p.present ? <span className="muted">Not present</span> : <StatusPill tone={p.up ? "ok" : "mute"}>{p.up ? "Up" : "Down"}</StatusPill> },
          { key: "speed", label: "SPEED", render: p => p.speed_mbps ? `${p.speed_mbps} Mb/s` : <span className="muted">—</span> },
          { key: "vlans", label: "VLANS", render: p => p.vlans?.length ? vlanText(p.vlans) : <span className="muted">No VLAN</span> },
        ]} rows={d.ports} rowKey={p => p.name} empty="No ports found." />
        {d.vlans.length > 0 && <div className="network-vlan-list">
          {d.vlans.map(v => <div key={v.id}><b>VLAN {v.id}</b>{v.device && <> on <code>{v.device}</code></>}: {v.ports.length ? v.ports.map(p => `${p.port} ${p.tagged ? "tagged" : "untagged"}${p.pvid ? " (PVID)" : ""}`).join(", ") : "no ports"}</div>)}
        </div>}
        {d.networks.length > 0 && <div className="network-interface-list">
          <b>Networks</b>
          <div>{d.networks.map(n => <span className="pill" key={n.name}>{n.name} · {n.proto}{n.device ? " · " + n.device : ""}{n.disabled ? " · off" : ""}</span>)}</div>
        </div>}
      </Disclosure>)}
    </Card>}

    <Callout tone="info" title="Read-only discovery.">
      Ports and VLANs are read from each device. VLAN plans and applies are on the Network page's other tabs; OpenManage never configures a switch.
    </Callout>
  </div>;
}
