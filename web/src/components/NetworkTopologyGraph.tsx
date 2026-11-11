import { useState } from "react";
import { navigate } from "../nav";
import type { NetworkDevice, NetworkLink, NetworkSwitch, WifiClient } from "../types";

// Read-only tiered network map: Internet -> router -> switches/APs. Client counts sit on the
// nodes; selecting one lists its clients and links to the device page. Nothing here changes a
// device, and the layout is computed on every render.

type Node = { id: string; kind: "internet" | "router" | "switch" | "ap"; label: string; sub: string; x: number; y: number; device?: NetworkDevice; sw?: NetworkSwitch };
const statusText: Record<NetworkDevice["status"], string> = { ready: "Ready", unsupported: "Unsupported", unreadable: "Unreadable" };
const roleText = (d: NetworkDevice) => d.role === "router" ? "Router" : d.role === "access_point" ? "Access point" : "No role";

export default function NetworkTopologyGraph({ devices, links, switches, clients }: {
  devices: NetworkDevice[]; links: NetworkLink[]; switches: NetworkSwitch[]; clients: WifiClient[];
}) {
  const [picked, setPicked] = useState<string | null>(null);
  const router = devices.find(d => d.role === "router");
  const others = devices.filter(d => d !== router);
  const linkOf = new Map(links.map(l => [l.device_id, l]));
  const connected = clients.filter(c => c.connected);
  const byDevice = new Map<string, WifiClient[]>();
  for (const c of connected) byDevice.set(c.device_id, [...(byDevice.get(c.device_id) ?? []), c]);
  const switchByName = new Map(switches.map(s => [s.name.trim().toLowerCase(), s]));
  const declared: { id: string; name: string; sw?: NetworkSwitch }[] = [];
  const seen = new Set<string>();
  for (const d of others) {
    if (d.uplink_kind !== "switch" || !d.uplink_name.trim()) continue;
    const key = d.uplink_name.trim().toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    declared.push({ id: "sw-" + key, name: d.uplink_name.trim(), sw: switchByName.get(key) });
  }
  for (const s of switches) {
    const key = s.name.trim().toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    declared.push({ id: "sw-" + key, name: s.name, sw: s });
  }
  const items: { id: string; kind: "switch" | "ap"; label: string; sub: string; device?: NetworkDevice; sw?: NetworkSwitch }[] = [
    ...declared.map(s => ({ id: s.id, kind: "switch" as const, label: s.name, sub: s.sw ? `${s.sw.port_count || "?"} ports${s.sw.address ? " · " + s.sw.address : ""}` : "Declared switch", sw: s.sw })),
    ...others.map(d => ({ id: d.device_id, kind: "ap" as const, label: d.device_name, sub: `${roleText(d)} · ${statusText[d.status]}`, device: d })),
  ];
  const perRow = 4;
  const rows = Math.max(1, Math.ceil(items.length / perRow));
  const W = 860, cx = W / 2, H = 220 + rows * 96;
  const nodes: Node[] = [{ id: "internet", kind: "internet", label: "Internet", sub: router?.uplink_local_port ? `${router.uplink_local_port} · WAN` : "WAN", x: cx - 65, y: 10 }];
  if (router) nodes.push({ id: router.device_id, kind: "router", label: router.device_name, sub: `${router.address} · ${statusText[router.status]}`, x: cx - 75, y: 88, device: router });
  items.forEach((it, i) => {
    const r = Math.floor(i / perRow), c = i % perRow, inRow = Math.min(perRow, items.length - r * perRow);
    const x = cx - ((inRow - 1) * 200) / 2 - 90 + c * 200, y = 190 + r * 96;
    nodes.push({ id: it.id, kind: it.kind, label: it.label, sub: it.sub, x, y, device: it.device, sw: it.sw });
  });
  const byId = new Map(nodes.map(n => [n.id, n]));
  const nw = 180, nh = 50;
  const edgePath = (a: Node, b: Node) => {
    const x1 = a.x + nw / 2, y1 = a.y + nh, x2 = b.x + nw / 2, y2 = b.y;
    return `M${x1} ${y1} C${x1} ${y1 + 24} ${x2} ${y2 - 24} ${x2} ${y2}`;
  };
  const edges = router ? [
    { from: "internet", to: router.device_id, label: router.uplink_local_port ? router.uplink_local_port + " · WAN" : "WAN", wifi: false },
    ...items.map(it => {
      const d = it.device;
      const l = d ? linkOf.get(d.device_id) : undefined;
      const parent = d && l?.behind_device_id && devices.some(x => x.device_id === l.behind_device_id) ? l.behind_device_id : d?.uplink_kind === "switch" && d.uplink_name.trim() ? "sw-" + d.uplink_name.trim().toLowerCase() : router.device_id;
      return { from: parent, to: it.id, label: l?.kind === "wifi" ? "Wi-Fi backhaul" : d?.uplink_local_port || l?.port || "LAN", wifi: l?.kind === "wifi" };
    }),
  ].filter(e => byId.has(e.from) && byId.has(e.to)) : [];
  const selected = picked ? byId.get(picked) : undefined;
  const list = selected?.device ? byDevice.get(selected.device.device_id) ?? [] : [];
  return <div className="topo-wrap">
    <svg className="topo-graph" viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Tiered network topology">
      {edges.map(e => {
        const a = byId.get(e.from)!, b = byId.get(e.to)!;
        return <g key={e.from + e.to}>
          <path d={edgePath(a, b)} fill="none" stroke={e.wifi ? "var(--violet)" : "var(--edge)"} strokeWidth="1.5" strokeDasharray={e.wifi ? "5 4" : undefined} />
          {e.label && <text x={(a.x + nw / 2 + b.x + nw / 2) / 2} y={(a.y + nh + b.y) / 2} fill="var(--muted)" fontSize="8.5" textAnchor="middle">{e.label}</text>}
        </g>;
      })}
      {nodes.map(n => {
        const count = n.device ? (byDevice.get(n.device.device_id)?.length ?? 0) : 0;
        const tone = n.kind === "internet" ? "var(--cyan)" : n.kind === "router" ? "var(--primary)" : n.kind === "switch" ? "var(--violet)" : "var(--violet)";
        return <g key={n.id} className="topo-node" role="button" tabIndex={0} onClick={() => setPicked(picked === n.id ? null : n.id)}
          onKeyDown={ev => { if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); setPicked(picked === n.id ? null : n.id) } }}>
          <rect x={n.x} y={n.y} width={nw} height={nh} rx={10} fill="var(--surface)" stroke={picked === n.id ? "var(--primary)" : n.kind === "internet" ? "var(--cyan)" : "var(--line)"} strokeWidth={picked === n.id ? 2 : 1} />
          <circle cx={n.x + 17} cy={n.y + nh / 2} r={11} fill="none" stroke={tone} strokeWidth={1.4} />
          <path d={n.kind === "internet" ? "M6 15a4 4 0 0 1 .6-8 5.5 5.5 0 0 1 10.5 1.6A3.5 3.5 0 0 1 17 15z" : n.kind === "router" ? "M4 12h16M7 12v5m10-5v5M8 7h8" : n.kind === "switch" ? "M4 9h16M4 15h16M7 6v6m10-6v6" : "M12 20h.01M5 12a10 10 0 0 1 14 0M8.5 15a5 5 0 0 1 7 0"}
            fill="none" stroke={tone} strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" transform={`translate(${n.x + 5} ${n.y + nh / 2 - 12})`} />
          <text x={n.x + 34} y={n.y + 21} fill="var(--text)" fontSize="11" fontWeight="600">{n.label}</text>
          <text x={n.x + 34} y={n.y + 35} fill="var(--muted)" fontSize="9">{n.sub}</text>
          {count > 0 && <g><rect x={n.x + nw - 42} y={n.y + 8} width={34} height={15} rx={7} fill="var(--surface-2)" stroke="var(--line)" /><text x={n.x + nw - 25} y={n.y + 19} fill="var(--muted)" fontSize="8" textAnchor="middle">{count} cl</text></g>}
          {n.device && <circle cx={n.x + nw - 8} cy={n.y + 8} r={3.2} fill={n.device.status === "ready" ? "var(--ok)" : "var(--warn)"} />}
        </g>;
      })}
    </svg>
    <div className="topo-legend"><span><i className="topo-line" />Wired</span><span><i className="topo-line wifi" />Wi-Fi backhaul</span><span><i className="topo-dot" />Warning</span><span className="muted">Read-only; click a node for clients.</span></div>
    {selected && <div className="topo-detail">
      <div><b>{selected.label}</b><small>{selected.device ? `${roleText(selected.device)} · ${selected.device.address} · ${statusText[selected.device.status]}${selected.device.release ? " · OpenWrt " + selected.device.release : ""}` : selected.sw ? `${selected.sw.port_count || "?"} ports${selected.sw.address ? " · " + selected.sw.address : ""}` : "Declared switch"}</small>{selected.device?.reason && <small>{selected.device.reason}</small>}</div>
      {list.length > 0 ? <ul className="topo-clients">{list.slice(0, 12).map(c => <li key={c.id}><span>{c.label || c.name || "Unnamed device"}</span><small>{c.interface_label ? c.interface_label.replace(" · ", " ") : c.interface}{c.signal_dbm !== null ? " · " + c.signal_dbm + " dBm" : ""}</small></li>)}</ul> : <small className="muted">{selected.device ? "No connected Wi-Fi clients." : "Switch inventory only; OpenManage does not read it."}</small>}
      {selected.device && <button type="button" className="secondary" onClick={() => navigate("/devices/" + selected.device!.device_id)}>Open device</button>}
    </div>}
  </div>;
}
