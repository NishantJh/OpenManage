import { useId, useState } from "react";
import { navigate } from "../nav";
import type {
  NetworkDevice,
  NetworkLink,
  NetworkSwitch,
  UsageInterface,
  WifiClient,
} from "../types";

// Read-only tiered network map: Internet -> router -> switches/access points, with the clients
// that sit directly on each device. Wired clients come from the usage reader, which already
// attributes a MAC to the one device that owns the port; an access point's uplink port is not
// counted. Nothing here changes a device, and the layout is computed on every render.

type ClientKind = "wired" | "wifi";
type GraphClient = { key: string; label: string; sub: string; detail: string; kind: ClientKind };
type Node = {
  id: string;
  kind: "internet" | "router" | "switch" | "ap";
  label: string;
  sub: string;
  x: number;
  y: number;
  device?: NetworkDevice;
  sw?: NetworkSwitch;
};

const statusText: Record<NetworkDevice["status"], string> = {
  ready: "Ready",
  unsupported: "Unsupported",
  unreadable: "Unreadable",
};
const roleText = (d: NetworkDevice) =>
  d.role === "router" ? "Router" : d.role === "access_point" ? "Access point" : "No role";
const clip = (text: string, max: number) =>
  text.length > max ? text.slice(0, max - 1) + "…" : text;

// Geometry. Node and client sizes are fixed so the SVG viewBox can grow with the content.
const NW = 190,
  NH = 52,
  CW = 160,
  CH = 32,
  CGAP = 4,
  PER_ROW = 4,
  COL_GAP = 20;

export default function NetworkTopologyGraph({
  devices,
  links,
  switches,
  clients,
  usage,
}: {
  devices: NetworkDevice[];
  links: NetworkLink[];
  switches: NetworkSwitch[];
  clients: WifiClient[];
  usage: UsageInterface[];
}) {
  const idPrefix = useId();
  const [picked, setPicked] = useState<string | null>(null);
  const router = devices.find((d) => d.role === "router");
  const others = devices.filter((d) => d !== router);
  const linkOf = new Map(links.map((l) => [l.device_id, l]));
  const enrolledIPs = new Set(devices.map((d) => d.address).filter(Boolean));
  const enrolledHints = new Set(
    links.map((l) => l.mac_hint).filter((h): h is string => Boolean(h)),
  );
  const clientsByDevice = new Map<string, GraphClient[]>();
  const addClient = (deviceID: string, c: GraphClient) => {
    clientsByDevice.set(deviceID, [...(clientsByDevice.get(deviceID) ?? []), c]);
  };
  for (const c of clients) {
    if (!c.connected) continue;
    const where = c.interface_label || (c.interface ? "Wi-Fi · " + c.interface : "Wi-Fi");
    addClient(c.device_id, {
      key: "wifi-" + c.id,
      label: c.label || c.name || "Unnamed device",
      sub: clip(where, 25),
      detail: where + (c.signal_dbm !== null ? " · " + c.signal_dbm + " dBm" : ""),
      kind: "wifi",
    });
  }
  for (const row of usage) {
    if (row.kind !== "port") continue;
    const port = row.label.trim() || row.name;
    for (const [ci, c] of row.clients.entries()) {
      // An enrolled device has its own node; do not draw it again as a client of its uplink.
      if (c.ip && enrolledIPs.has(c.ip)) continue;
      if (c.mac_hint && enrolledHints.has(c.mac_hint)) continue;
      const label = c.name.trim() || "Unnamed device";
      addClient(row.device_id, {
        key: "wired-" + row.name + "-" + (c.ip || c.mac_hint || "") + "-" + ci,
        label,
        sub: clip("Wired · " + port, 25),
        detail: "Wired · " + port + (c.ip ? " · " + c.ip : ""),
        kind: "wired",
      });
    }
  }
  for (const [id, list] of clientsByDevice) {
    clientsByDevice.set(
      id,
      [...list].sort((a, b) =>
        a.kind === b.kind ? a.label.localeCompare(b.label) : a.kind === "wired" ? -1 : 1,
      ),
    );
  }

  // Switches appear once, whether they come from an access point's wiring or the inventory.
  const switchByName = new Map(switches.map((s) => [s.name.trim().toLowerCase(), s]));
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
  const items: {
    id: string;
    kind: "switch" | "ap";
    label: string;
    sub: string;
    device?: NetworkDevice;
    sw?: NetworkSwitch;
  }[] = [
    ...declared.map((s) => ({
      id: s.id,
      kind: "switch" as const,
      label: s.name,
      sub: "Unmanaged switch",
      sw: s.sw,
    })),
    ...others.map((d) => ({
      id: d.device_id,
      kind: "ap" as const,
      label: d.device_name,
      sub: `${roleText(d)} · ${statusText[d.status]}`,
      device: d,
    })),
  ];

  // Router flanks: its direct clients sit on both sides so the links to the tier below stay clear.
  const routerClients = router ? (clientsByDevice.get(router.device_id) ?? []) : [];
  const flank = 3;
  const leftClients = routerClients.slice(0, flank);
  const rightClients = routerClients.slice(flank, flank * 2);
  const routerOverflow = Math.max(0, routerClients.length - flank * 2);
  const flankRows = Math.max(
    leftClients.length,
    rightClients.length + (routerOverflow > 0 ? 1 : 0),
  );
  const internetY = 12,
    routerY = 82;
  const W = Math.max(900, PER_ROW * (NW + COL_GAP) + 80),
    cx = W / 2;
  const infraTop = routerY + Math.max(NH, flankRows * (CH + CGAP)) + 46;

  const chunks: (typeof items)[] = [];
  for (let i = 0; i < items.length; i += PER_ROW) chunks.push(items.slice(i, i + PER_ROW));
  const slotCount = (it: (typeof items)[number]) => {
    const n = it.device ? (clientsByDevice.get(it.device.device_id)?.length ?? 0) : 0;
    return Math.min(n, 4) + (n > 4 ? 1 : 0);
  };
  const rowYs: number[] = [];
  let nextY = infraTop;
  for (const chunk of chunks) {
    rowYs.push(nextY);
    const slots = Math.max(0, ...chunk.map(slotCount));
    nextY += NH + 10 + slots * (CH + CGAP) + 28;
  }
  const H = Math.max(infraTop + 60, nextY);

  const nodes: Node[] = [
    {
      id: "internet",
      kind: "internet",
      label: "Internet",
      sub: router?.uplink_local_port ? `${router.uplink_local_port} · WAN` : "WAN",
      x: cx - NW / 2,
      y: internetY,
    },
  ];
  if (router)
    nodes.push({
      id: router.device_id,
      kind: "router",
      label: router.device_name,
      sub: `${router.address} · ${statusText[router.status]}`,
      x: cx - NW / 2,
      y: routerY,
      device: router,
    });
  chunks.forEach((chunk, r) => {
    chunk.forEach((it, i) => {
      const x = cx - ((chunk.length - 1) * (NW + COL_GAP)) / 2 - NW / 2 + i * (NW + COL_GAP);
      nodes.push({
        id: it.id,
        kind: it.kind,
        label: it.label,
        sub: it.sub,
        x,
        y: rowYs[r],
        device: it.device,
        sw: it.sw,
      });
    });
  });
  const byId = new Map(nodes.map((n) => [n.id, n]));

  const parentOf = (it: (typeof items)[number]) => {
    const d = it.device;
    const l = d ? linkOf.get(d.device_id) : undefined;
    // What the user wired wins over what the forwarding tables suggest.
    if (d?.uplink_kind === "router") return router?.device_id ?? "internet";
    if (d?.uplink_kind === "switch" && d.uplink_name.trim()) {
      const managed = l?.behind_device_id;
      if (managed && byId.has(managed)) return managed;
      return "sw-" + d.uplink_name.trim().toLowerCase();
    }
    if (d && l?.behind_device_id && byId.has(l.behind_device_id)) return l.behind_device_id;
    return router?.device_id ?? "internet";
  };
  const edges = router
    ? [
        {
          from: "internet",
          to: router.device_id,
          label: router.uplink_local_port ? router.uplink_local_port + " · WAN" : "WAN",
          wifi: false,
        },
        ...items.map((it) => {
          const d = it.device;
          const l = d ? linkOf.get(d.device_id) : undefined;
          return {
            from: parentOf(it),
            to: it.id,
            label: l?.kind === "wifi" ? "Wi-Fi backhaul" : d?.uplink_local_port || l?.port || "LAN",
            wifi: l?.kind === "wifi",
          };
        }),
      ].filter((e) => byId.has(e.from) && byId.has(e.to))
    : [];

  const edgePath = (a: Node, b: Node) => {
    if (b.y >= a.y + NH + 8) {
      const x1 = a.x + NW / 2,
        y1 = a.y + NH,
        x2 = b.x + NW / 2,
        y2 = b.y;
      return `M${x1} ${y1} C${x1} ${y1 + 24} ${x2} ${y2 - 24} ${x2} ${y2}`;
    }
    const y = Math.min(a.y, b.y) + NH / 2;
    const [x1, x2] = a.x < b.x ? [a.x + NW, b.x] : [a.x, b.x + NW];
    return `M${x1} ${y} L${x2} ${y}`;
  };

  const selected = picked ? byId.get(picked) : undefined;
  const selectedClients = selected?.device
    ? (clientsByDevice.get(selected.device.device_id) ?? [])
    : [];

  const clientChip = (c: GraphClient | null, x: number, y: number, more = 0) => {
    const tone = c ? (c.kind === "wired" ? "var(--cyan)" : "var(--violet)") : "var(--muted)";
    return (
      <g key={c?.key ?? "more-" + x + "-" + y} className="topo-client">
        <title>
          {c
            ? `${c.label} — ${c.detail}`
            : `${more} more client${more === 1 ? "" : "s"}; open the device to see all`}
        </title>
        <rect x={x} y={y} width={CW} height={CH} rx={7} fill="var(--surface-3)" />
        {c && <rect x={x} y={y} width={CW} height={CH} rx={7} fill={tone} opacity={0.12} />}
        <rect
          x={x}
          y={y}
          width={CW}
          height={CH}
          rx={7}
          fill="none"
          stroke={c ? tone : "var(--faint)"}
          strokeOpacity={c ? 0.65 : 1}
          strokeWidth={c ? 1.2 : 1}
        />
        {c ? (
          <circle cx={x + 11} cy={y + CH / 2} r={3} fill={tone} />
        ) : (
          <text x={x + 11} y={y + CH / 2 + 3} fill={tone} fontSize="10" textAnchor="middle">
            +
          </text>
        )}
        <text x={x + 20} y={y + 13} fill="var(--text)" fontSize="9.5" fontWeight="600">
          {c ? clip(c.label, 21) : `+${more} more`}
        </text>
        <text x={x + 20} y={y + 24} fill="var(--muted)" fontSize="8">
          {c ? c.sub : "open the device"}
        </text>
      </g>
    );
  };

  return (
    <div className="topo-wrap">
      <svg
        className="topo-graph"
        viewBox={`0 0 ${W} ${H}`}
        role="group"
        aria-label="Tiered network topology"
      >
        {nodes.flatMap((n) => {
          if (!n.device) return [];
          const list = clientsByDevice.get(n.device.device_id) ?? [];
          if (!list.length) return [];
          const visible = list.slice(0, 4),
            more = list.length - visible.length;
          if (n.kind === "router") {
            return [
              ...leftClients.map((c, i) => (
                <path
                  key={"rl-" + c.key}
                  d={`M${n.x} ${n.y + i * (CH + CGAP) + CH / 2} H${n.x - 18}`}
                  stroke="var(--faint)"
                  strokeWidth="1.4"
                />
              )),
              ...rightClients.map((c, i) => (
                <path
                  key={"rr-" + c.key}
                  d={`M${n.x + NW} ${n.y + i * (CH + CGAP) + CH / 2} H${n.x + NW + 18}`}
                  stroke="var(--faint)"
                  strokeWidth="1.4"
                />
              )),
              ...(routerOverflow > 0
                ? [
                    <path
                      key="ro"
                      d={`M${n.x + NW} ${n.y + rightClients.length * (CH + CGAP) + CH / 2} H${n.x + NW + 18}`}
                      stroke="var(--faint)"
                      strokeWidth="1.4"
                    />,
                  ]
                : []),
            ];
          }
          const bottom = n.y + NH + 8 + (visible.length + (more > 0 ? 1 : 0)) * (CH + CGAP) - CGAP;
          return [
            <path
              key={"cb-" + n.id}
              d={`M${n.x + NW / 2} ${n.y + NH} V${bottom}`}
              stroke="var(--faint)"
              strokeWidth="1.4"
            />,
          ];
        })}
        {edges.map((e) => {
          const a = byId.get(e.from)!,
            b = byId.get(e.to)!;
          return (
            <g key={e.from + "-" + e.to}>
              <path
                d={edgePath(a, b)}
                fill="none"
                stroke={e.wifi ? "var(--violet)" : "var(--faint)"}
                strokeWidth="1.5"
                strokeDasharray={e.wifi ? "5 4" : undefined}
              />
              {e.label && (
                <text
                  x={(a.x + NW / 2 + b.x + NW / 2) / 2}
                  y={(a.y + NH + b.y) / 2}
                  fill="var(--muted)"
                  fontSize="8.5"
                  textAnchor="middle"
                >
                  {e.label}
                </text>
              )}
            </g>
          );
        })}
        {nodes.flatMap((n) => {
          if (!n.device) return [];
          const list = clientsByDevice.get(n.device.device_id) ?? [];
          if (!list.length) return [];
          if (n.kind === "router") {
            const right = n.x + NW + 18,
              left = n.x - 18 - CW;
            return [
              ...leftClients.map((c, i) => clientChip(c, left, n.y + i * (CH + CGAP))),
              ...rightClients.map((c, i) => clientChip(c, right, n.y + i * (CH + CGAP))),
              ...(routerOverflow > 0
                ? [clientChip(null, right, n.y + rightClients.length * (CH + CGAP), routerOverflow)]
                : []),
            ];
          }
          const start = n.y + NH + 8,
            x = n.x + (NW - CW) / 2;
          const visible = list.slice(0, 4),
            more = list.length - visible.length;
          return [
            ...visible.map((c, i) => clientChip(c, x, start + i * (CH + CGAP))),
            ...(more > 0 ? [clientChip(null, x, start + visible.length * (CH + CGAP), more)] : []),
          ];
        })}
        {nodes.map((n, idx) => {
          const count = n.device ? (clientsByDevice.get(n.device.device_id)?.length ?? 0) : 0;
          const tone =
            n.kind === "internet"
              ? "var(--cyan)"
              : n.kind === "router"
                ? "var(--primary)"
                : "var(--violet)";
          return (
            <g
              key={n.id}
              className="topo-node"
              role="button"
              tabIndex={0}
              aria-label={`${clip(n.label, 18)}${clip(n.sub, 30)}${count > 0 ? `${count} cl` : ""}`}
              aria-pressed={picked === n.id}
              onClick={() => setPicked(picked === n.id ? null : n.id)}
              onKeyDown={(ev) => {
                if (ev.key === "Enter" || ev.key === " ") {
                  ev.preventDefault();
                  setPicked(picked === n.id ? null : n.id);
                }
              }}
            >
              <title>
                {n.label} — {n.sub}
              </title>
              <rect
                x={n.x}
                y={n.y}
                width={NW}
                height={NH}
                rx={10}
                fill="var(--surface-3)"
                stroke={
                  picked === n.id
                    ? "var(--primary)"
                    : n.kind === "internet"
                      ? "var(--cyan)"
                      : "var(--faint)"
                }
                strokeWidth={picked === n.id ? 2 : 1.2}
              />
              <circle
                cx={n.x + 17}
                cy={n.y + NH / 2}
                r={11}
                fill="none"
                stroke={tone}
                strokeWidth={1.4}
              />
              <path
                d={
                  n.kind === "internet"
                    ? "M6 15a4 4 0 0 1 .6-8 5.5 5.5 0 0 1 10.5 1.6A3.5 3.5 0 0 1 17 15z"
                    : n.kind === "router"
                      ? "M4 12h16M7 12v5m10-5v5M8 7h8"
                      : n.kind === "switch"
                        ? "M4 9h16M4 15h16M7 6v6m10-6v6"
                        : "M12 20h.01M5 12a10 10 0 0 1 14 0M8.5 15a5 5 0 0 1 7 0"
                }
                fill="none"
                stroke={tone}
                strokeWidth="1.5"
                strokeLinecap="round"
                strokeLinejoin="round"
                transform={`translate(${n.x + 5} ${n.y + NH / 2 - 12})`}
              />
              <text
                id={`topo-${idPrefix}-${idx}-name`}
                aria-hidden="true"
                x={n.x + 34}
                y={n.y + 21}
                fill="var(--text)"
                fontSize="11"
                fontWeight="600"
              >
                {clip(n.label, 18)}
              </text>
              <text
                id={`topo-${idPrefix}-${idx}-sub`}
                aria-hidden="true"
                x={n.x + 34}
                y={n.y + 35}
                fill="var(--muted)"
                fontSize="9"
              >
                {clip(n.sub, 30)}
              </text>
              {count > 0 && (
                <g>
                  <title>
                    {count} direct client{count === 1 ? "" : "s"}
                  </title>
                  <rect
                    x={n.x + NW - 42}
                    y={n.y + 8}
                    width={34}
                    height={15}
                    rx={7}
                    fill="var(--surface)"
                    stroke="var(--faint)"
                  />
                  <text
                    id={`topo-${idPrefix}-${idx}-count`}
                    aria-hidden="true"
                    x={n.x + NW - 25}
                    y={n.y + 19}
                    fill="var(--text-soft)"
                    fontSize="8"
                    textAnchor="middle"
                  >
                    {count} cl
                  </text>
                </g>
              )}
              {n.device && (
                <circle
                  cx={n.x + NW - 8}
                  cy={n.y + 8}
                  r={3.2}
                  fill={n.device.status === "ready" ? "var(--ok)" : "var(--warn)"}
                />
              )}
            </g>
          );
        })}
      </svg>
      <div className="topo-legend">
        <span>
          <i className="topo-line" />
          Wired
        </span>
        <span>
          <i className="topo-line wifi" />
          Wi-Fi backhaul
        </span>
        <span>
          <i className="topo-dot wired" />
          Wired client
        </span>
        <span>
          <i className="topo-dot wifi" />
          Wi-Fi client
        </span>
        <span>
          <i className="topo-dot" />
          Warning
        </span>
        <span className="muted">Read-only; click a device for all clients.</span>
      </div>
      {selected && (
        <div className="topo-detail" aria-live="polite">
          <div>
            <b>{selected.label}</b>
            <small>
              {selected.device
                ? `${roleText(selected.device)} · ${selected.device.address} · ${statusText[selected.device.status]}${selected.device.release ? " · OpenWrt " + selected.device.release : ""}`
                : selected.sw
                  ? `Unmanaged switch${selected.sw.port_count ? " · " + selected.sw.port_count + " ports" : ""}${selected.sw.address ? " · " + selected.sw.address : ""}${selected.sw.notes ? " · " + selected.sw.notes : ""}`
                  : "Unmanaged switch"}
            </small>
            {selected.device?.reason && <small>{selected.device.reason}</small>}
          </div>
          {selected.sw ? (
            <small className="muted">
              Shown as one box. OpenManage does not read this switch's ports or clients.
            </small>
          ) : selectedClients.length > 0 ? (
            <ul className="topo-clients">
              {selectedClients.slice(0, 20).map((c) => (
                <li key={c.key}>
                  <span>{c.label}</span>
                  <small>{c.detail}</small>
                </li>
              ))}
              {selectedClients.length > 20 && (
                <li className="muted">
                  +{selectedClients.length - 20} more; open the device page for the full list.
                </li>
              )}
            </ul>
          ) : (
            <small className="muted">No clients are attached directly to this device.</small>
          )}
          {selected.device && (
            <button
              type="button"
              className="secondary"
              onClick={() => navigate("/devices/" + selected.device!.device_id)}
            >
              Open device
            </button>
          )}
        </div>
      )}
      {selected?.device && selectedClients.length > 0 && (
        <p className="topo-hint">
          Direct clients only. An access point's uplink port carries the rest of the LAN and is not
          counted; a device behind an unmanaged switch is counted on the port that reaches the
          switch.
        </p>
      )}
    </div>
  );
}
