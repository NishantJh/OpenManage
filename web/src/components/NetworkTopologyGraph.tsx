import { useEffect, useId, useRef, useState } from "react";
import { apiJSON } from "../api";
import { clearConnectionLink, saveConnectionLink, toLinkInput } from "../connectionsApi";
import { navigate } from "../nav";
import { networkBandChannel } from "../bandChannel";
import type {
  ConnectionLink,
  NetworkDevice,
  NetworkLink,
  NetworkSwitch,
  RouterKind,
  UsageInterface,
  WifiClient,
} from "../types";
import { foreignRouterNode } from "../networkMode";
import {
  buildConnectionEdges,
  linkLookWord,
  resolveDepths,
  switchNodeID,
  topologyRootParent,
  type ConnectionEdge,
  type LinkLook,
} from "../topologyGraph";
import { describeLink } from "../linkLabel";
import { AddSwitchForm, ConnectionFixForm, type FixChild } from "./ConnectionFix";
import { BrandBadge, brandInfo, Button, StatusPill, useToast } from "./ui";
import { usePlain } from "../useUIPrefs";

// Tiered network map: Internet -> router -> switches/access points, with the clients that sit
// directly on each device. The uplinks come from the connections store when it is available
// (docs/connections.md sections 2 and 3): one chain row per real hop, both ports on the label,
// and four confidence styles. Without the store the older wiring/FDB rule still draws the map.
// Nothing here changes a device.

type ClientKind = "wired" | "wifi";
type GraphClient = {
  key: string;
  label: string;
  sub: string;
  detail: string;
  kind: ClientKind;
  vendor?: string;
};
type Node = {
  id: string;
  kind: "internet" | "router" | "switch" | "ap";
  label: string;
  sub: string;
  x: number;
  y: number;
  unmanaged?: boolean;
  detailTitle?: string;
  detailText?: string;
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
const lookTone: Record<LinkLook, "ok" | "info" | "warn"> = {
  confirmed: "ok",
  seen: "ok",
  guess: "info",
  unsure: "warn",
};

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
  connectionLinks,
  hasLinkFeed,
  canEdit,
  apOnly = false,
  routerKind = "unknown",
  focusRequest = null,
  onLinksChanged,
}: {
  devices: NetworkDevice[];
  links: NetworkLink[];
  switches: NetworkSwitch[];
  clients: WifiClient[];
  usage: UsageInterface[];
  connectionLinks: ConnectionLink[];
  hasLinkFeed: boolean;
  canEdit: boolean;
  apOnly?: boolean;
  routerKind?: RouterKind;
  focusRequest?: { id: string; openFix?: boolean; seq: number } | null;
  onLinksChanged: () => void | Promise<void>;
}) {
  const plain = usePlain();
  const idPrefix = useId();
  const toast = useToast();
  const detailRef = useRef<HTMLDivElement>(null);
  const pendingScrollSeq = useRef(0);
  const [picked, setPicked] = useState<string | null>(null);
  const [fix, setFix] = useState<"change" | "switch" | null>(null);
  // Devices whose client chips are all drawn, and whether the panel lists every client.
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const [listAll, setListAll] = useState(false);
  const toggleClients = (id: string) =>
    setExpanded((prev) => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  function pickNode(next: string | null) {
    setPicked(next);
    setListAll(false);
    setFix(null);
  }
  const router = devices.find((d) => d.role === "router");
  const foreign =
    !router && apOnly
      ? foreignRouterNode({ network_mode: "ap_only", router_kind: routerKind }, [])
      : null;
  const topRouterId = router?.device_id ?? foreign?.id ?? null;
  const rootParent = topologyRootParent(router?.device_id, foreign);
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
    const where = networkBandChannel(c) || (c.interface ? "Wi-Fi · " + c.interface : "Wi-Fi");
    addClient(c.device_id, {
      key: "wifi-" + c.id,
      label: c.label || c.name || "Unnamed device",
      sub: clip(where, 25),
      detail: where + (c.signal_dbm !== null ? " · " + c.signal_dbm + " dBm" : ""),
      kind: "wifi",
      vendor: c.vendor,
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
        key:
          "wired-" + row.device_id + "-" + row.name + "-" + (c.ip || c.mac_hint || "") + "-" + ci,
        label,
        sub: clip("Wired · " + port, 25),
        detail: "Wired · " + port + (c.ip ? " · " + c.ip : ""),
        kind: "wired",
        vendor: c.vendor,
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
    declared.push({
      id: switchNodeID(d.uplink_name),
      name: d.uplink_name.trim(),
      sw: switchByName.get(key),
    });
  }
  for (const s of switches) {
    const key = s.name.trim().toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    declared.push({ id: switchNodeID(s.name), name: s.name, sw: s });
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
      sub: s.sw?.managed ? "Managed switch" : "Unmanaged switch",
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

  // Parents: the store first. When the feed answered but has no row for a node, show what the
  // devices last reported, not the older wiring field (a cleared link must stay cleared). With
  // no feed at all, keep the pre-C4 rule so the map still works on an older server.
  const known = new Set<string>([
    "internet",
    ...(topRouterId ? [topRouterId] : []),
    ...items.map((it) => it.id),
  ]);
  const connectionByChild = buildConnectionEdges(
    connectionLinks,
    new Set(devices.map((d) => d.device_id)),
    switches,
  );
  const legacyParent = (it: (typeof items)[number]) => {
    const d = it.device;
    const l = d ? linkOf.get(d.device_id) : undefined;
    if (d?.uplink_kind === "router") return rootParent;
    if (d?.uplink_kind === "switch" && d.uplink_name.trim()) {
      const managed = l?.behind_device_id;
      if (managed && known.has(managed)) return managed;
      return switchNodeID(d.uplink_name);
    }
    if (d && l?.behind_device_id && known.has(l.behind_device_id)) return l.behind_device_id;
    return rootParent;
  };
  const fdbParent = (it: (typeof items)[number]) => {
    const l = it.device ? linkOf.get(it.device.device_id) : undefined;
    if (l?.behind_device_id && known.has(l.behind_device_id)) return l.behind_device_id;
    return rootParent;
  };
  const parentOf = new Map<string, string>();
  for (const it of items) {
    const edge = connectionByChild.get(it.id);
    if (edge && known.has(edge.parent)) parentOf.set(it.id, edge.parent);
    else parentOf.set(it.id, hasLinkFeed ? fdbParent(it) : legacyParent(it));
  }

  const depthParents = new Map(parentOf);
  const depthIDs = items.map((it) => it.id);
  if (topRouterId) {
    depthParents.set(topRouterId, "internet");
    depthIDs.push(topRouterId);
  }
  const depths = resolveDepths(depthParents, depthIDs, "internet", 2);
  for (const it of items) depths.set(it.id, Math.max(2, depths.get(it.id) ?? 2));

  // Order each row by its parent's place in the row above, so a switch chain reads downwards
  // without crossing lines.
  const levels = [...new Set(items.map((it) => depths.get(it.id) ?? 2))].sort((a, b) => a - b);
  const order = new Map<string, number>([
    ["internet", 0],
    ...(topRouterId ? ([[topRouterId, 1]] as [string, number][]) : []),
  ]);
  let orderN = 2;
  const ordered: typeof items = [];
  for (const level of levels) {
    const list = items.filter((it) => (depths.get(it.id) ?? 2) === level);
    list.sort(
      (a, b) =>
        (order.get(parentOf.get(a.id) ?? "") ?? 0) - (order.get(parentOf.get(b.id) ?? "") ?? 0) ||
        a.label.localeCompare(b.label),
    );
    for (const it of list) {
      order.set(it.id, orderN++);
      ordered.push(it);
    }
  }

  // Router flanks: its direct clients sit on both sides so the links to the tier below stay clear.
  const routerClients = router ? (clientsByDevice.get(router.device_id) ?? []) : [];
  const flank = 3;
  const routerOverflow = Math.max(0, routerClients.length - flank * 2);
  const routerOpen = !!router && expanded.has(router.device_id);
  // Opened, the extra clients alternate sides, so the chips already on screen stay put.
  const extra = routerOpen ? routerClients.slice(flank * 2) : [];
  const leftClients = [...routerClients.slice(0, flank), ...extra.filter((_, i) => i % 2 === 1)];
  const rightClients = [
    ...routerClients.slice(flank, flank * 2),
    ...extra.filter((_, i) => i % 2 === 0),
  ];
  const flankRows = Math.max(
    leftClients.length,
    rightClients.length + (routerOverflow > 0 ? 1 : 0),
  );
  const internetY = 12,
    routerY = 82;
  const W = Math.max(900, PER_ROW * (NW + COL_GAP) + 80),
    cx = W / 2;
  const infraTop = routerY + Math.max(NH, flankRows * (CH + CGAP)) + 46;

  // Client chips under an access point: four, or all once opened, plus the "more/fewer" button.
  const chipsOf = (id: string) => {
    const list = clientsByDevice.get(id) ?? [];
    const overflow = Math.max(0, list.length - 4);
    const visible = expanded.has(id) ? list : list.slice(0, 4);
    return { visible, overflow, rows: visible.length + (overflow ? 1 : 0) };
  };
  const slotCount = (it: (typeof items)[number]) =>
    it.device ? chipsOf(it.device.device_id).rows : 0;
  const chunks: { level: number; items: typeof items; y: number }[] = [];
  let nextY = infraTop;
  for (const level of levels) {
    const list = ordered.filter((it) => (depths.get(it.id) ?? 2) === level);
    for (let i = 0; i < list.length; i += PER_ROW) {
      const slice = list.slice(i, i + PER_ROW);
      chunks.push({ level, items: slice, y: nextY });
      const slots = Math.max(0, ...slice.map(slotCount));
      nextY += NH + 10 + slots * (CH + CGAP) + 28;
    }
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
  if (router) {
    nodes.push({
      id: router.device_id,
      kind: "router",
      label: router.device_name,
      sub: `${router.address} · ${statusText[router.status]}`,
      x: cx - NW / 2,
      y: routerY,
      device: router,
    });
  } else if (foreign) {
    nodes.push({
      id: foreign.id,
      kind: "router",
      unmanaged: true,
      label: foreign.shortName,
      sub: foreign.sub,
      detailTitle: foreign.name,
      detailText: foreign.detail,
      x: cx - NW / 2,
      y: routerY,
    });
  }
  for (const chunk of chunks) {
    chunk.items.forEach((it, i) => {
      const x = cx - ((chunk.items.length - 1) * (NW + COL_GAP)) / 2 - NW / 2 + i * (NW + COL_GAP);
      nodes.push({
        id: it.id,
        kind: it.kind,
        label: it.label,
        sub: it.sub,
        x,
        y: chunk.y,
        device: it.device,
        sw: it.sw,
      });
    });
  }
  const byId = new Map(nodes.map((n) => [n.id, n]));

  const graphEdges = topRouterId
    ? [
        {
          from: "internet",
          to: topRouterId,
          label: router?.uplink_local_port ? router.uplink_local_port + " · WAN" : "WAN",
          look: (foreign ? "guess" : "confirmed") as LinkLook,
          medium: "cable" as ConnectionLink["medium"],
        },
        ...items.map((it) => {
          const connection = connectionByChild.get(it.id);
          const from = parentOf.get(it.id) ?? topRouterId;
          const reported = it.device ? linkOf.get(it.device.device_id) : undefined;
          const saved = connection && connection.parent === from;
          const medium = saved
            ? connection.medium
            : reported?.kind === "wifi"
              ? "wifi_backhaul"
              : "cable";
          const look: LinkLook = saved ? connection.look : "confirmed";
          const label = saved
            ? connection.label
            : reported?.kind === "wifi"
              ? "Wi-Fi backhaul"
              : it.device?.uplink_local_port || reported?.port || "LAN";
          return { from, to: it.id, label, look, medium };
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
  const selectedEdge = selected ? connectionByChild.get(selected.id) : undefined;
  const selectedLine = selected ? graphEdges.find((e) => e.to === selected.id) : undefined;
  const selectedChild: FixChild | null = selected?.device
    ? selected.device.role === "router"
      ? null
      : { kind: "device", id: selected.device.device_id, name: selected.device.device_name }
    : selected?.sw
      ? { kind: "switch", id: selected.sw.id, name: selected.sw.name }
      : null;
  const childPorts = selectedChild
    ? selected?.device
      ? selected.device.ports.map((p) => p.name)
      : selected?.sw
        ? Array.from({ length: selected.sw.port_count }, (_, i) => "port " + (i + 1))
        : []
    : [];
  useEffect(() => {
    if (!focusRequest) return;
    pendingScrollSeq.current = focusRequest.seq;
    setPicked(focusRequest.id);
    setFix(focusRequest.openFix ? "change" : null);
  }, [focusRequest?.seq]);
  useEffect(() => {
    if (pendingScrollSeq.current && selected) {
      pendingScrollSeq.current = 0;
      detailRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
  }, [selected, fix]);

  function afterFix(child: FixChild, previous: ConnectionLink | null) {
    setFix(null);
    void onLinksChanged();
    toast("Saved. You set this.", "ok", {
      label: "Undo",
      run: async () => {
        try {
          if (previous) await saveConnectionLink(toLinkInput(previous));
          else await clearConnectionLink(child.kind, child.id);
          void onLinksChanged();
        } catch (e) {
          toast(e instanceof Error ? e.message : "Could not undo the change", "bad");
        }
      },
    });
  }

  async function notPluggedIn(child: FixChild, previous: ConnectionLink | null) {
    setFix(null);
    try {
      await clearConnectionLink(child.kind, child.id);
      void onLinksChanged();
      const undo =
        previous === null
          ? undefined
          : {
              label: "Undo",
              run: async () => {
                try {
                  await saveConnectionLink(toLinkInput(previous));
                  void onLinksChanged();
                } catch (e) {
                  toast(e instanceof Error ? e.message : "Could not undo the change", "bad");
                }
              },
            };
      toast("Cleared. The graph shows what the devices report.", "ok", undo);
    } catch (e) {
      toast(e instanceof Error ? e.message : "Could not clear the connection", "bad");
    }
  }

  async function addSwitchHere(child: FixChild, edge: ConnectionEdge, name: string, ports: number) {
    let created: NetworkSwitch;
    try {
      created = await apiJSON<NetworkSwitch>(
        "/api/network/switches",
        "POST",
        { name, address: "", port_count: ports, notes: "" },
        "Could not add the switch",
      );
    } catch (e) {
      toast(e instanceof Error ? e.message : "Could not add the switch", "bad");
      return;
    }
    const old = edge.link;
    try {
      await saveConnectionLink({
        child_kind: child.kind,
        child_id: child.id,
        child_port: old.child_port,
        parent_kind: "switch",
        parent_id: created.id,
        parent_port: "",
        medium: "cable",
      });
      await saveConnectionLink({
        child_kind: "switch",
        child_id: created.id,
        child_port: "",
        parent_kind: old.parent_kind,
        parent_id: old.parent_id,
        parent_port: old.parent_port,
        medium: old.medium,
      });
    } catch (e) {
      await apiJSON<unknown>(
        `/api/network/switches/${created.id}`,
        "DELETE",
        undefined,
        "Could not remove the switch",
      ).catch(() => undefined);
      toast(e instanceof Error ? e.message : "Could not add the switch", "bad");
      return;
    }
    void onLinksChanged();
    setFix(null);
    toast(`Added ${created.name}.`, "ok", {
      label: "Undo",
      run: async () => {
        try {
          if (old.state === "confirmed") await saveConnectionLink(toLinkInput(old));
          else await clearConnectionLink(child.kind, child.id);
          await apiJSON<unknown>(
            `/api/network/switches/${created.id}`,
            "DELETE",
            undefined,
            "Could not remove the switch",
          );
          void onLinksChanged();
        } catch (e) {
          toast(e instanceof Error ? e.message : "Could not undo the change", "bad");
        }
      },
    });
  }

  const clientChip = (c: GraphClient, x: number, y: number) => {
    const tone = c.kind === "wired" ? "var(--cyan)" : "var(--violet)";
    const brand = brandInfo(c.vendor);
    return (
      <g key={c.key} className="topo-client">
        <title>{`${c.label} — ${c.detail}`}</title>
        <rect x={x} y={y} width={CW} height={CH} rx={7} fill="var(--surface-3)" />
        <rect x={x} y={y} width={CW} height={CH} rx={7} fill={tone} opacity={0.12} />
        <rect
          x={x}
          y={y}
          width={CW}
          height={CH}
          rx={7}
          fill="none"
          stroke={tone}
          strokeOpacity={0.65}
          strokeWidth={1.2}
        />
        {brand?.logo ? (
          <svg
            x={x + 3}
            y={y + CH / 2 - 7}
            width={14}
            height={14}
            viewBox={brand.logo.viewBox}
            aria-hidden="true"
          >
            <path d={brand.logo.path} fill="var(--text)" />
          </svg>
        ) : (
          <circle cx={x + 11} cy={y + CH / 2} r={3} fill={tone} />
        )}
        <text x={x + 20} y={y + 13} fill="var(--text)" fontSize="9.5" fontWeight="600">
          {clip(c.label, 21)}
        </text>
        <text x={x + 20} y={y + 24} fill="var(--muted)" fontSize="8">
          {c.sub}
        </text>
      </g>
    );
  };

  // Shows the clients that do not fit, in place; works by mouse, touch and keyboard.
  const moreChip = (device: NetworkDevice, x: number, y: number, hidden: number) => {
    const open = expanded.has(device.device_id);
    const title = open ? "Show fewer" : `+${hidden} more`;
    const clients = `${hidden} client${hidden === 1 ? "" : "s"}`;
    const hint = open ? `hide ${clients}` : "show them here";
    return (
      <g
        key={"more-" + device.device_id}
        className="topo-more"
        role="button"
        tabIndex={0}
        aria-expanded={open}
        aria-label={`${open ? "Hide" : "Show"} ${hidden} more client${hidden === 1 ? "" : "s"} of ${device.device_name}`}
        onClick={() => toggleClients(device.device_id)}
        onKeyDown={(ev) => {
          if (ev.key === "Enter" || ev.key === " ") {
            ev.preventDefault();
            toggleClients(device.device_id);
          }
        }}
      >
        {/* A taller hit area than the chip, for fingers on a phone. */}
        <rect x={x} y={y} width={CW} height={CH + 12} fill="transparent" />
        <rect
          x={x}
          y={y}
          width={CW}
          height={CH}
          rx={7}
          fill="var(--surface-3)"
          stroke="var(--faint)"
          className="topo-more-box"
        />
        <text x={x + 11} y={y + CH / 2 + 3} fill="var(--muted)" fontSize="10" textAnchor="middle">
          {open ? "−" : "+"}
        </text>
        <text x={x + 20} y={y + 13} fill="var(--text)" fontSize="9.5" fontWeight="600">
          {title}
        </text>
        <text x={x + 20} y={y + 24} fill="var(--muted)" fontSize="8">
          {hint}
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
          const bottom = n.y + NH + 8 + chipsOf(n.device.device_id).rows * (CH + CGAP) - CGAP;
          return [
            <path
              key={"cb-" + n.id}
              d={`M${n.x + NW / 2} ${n.y + NH} V${bottom}`}
              stroke="var(--faint)"
              strokeWidth="1.4"
            />,
          ];
        })}
        {graphEdges.map((e) => {
          const a = byId.get(e.from)!,
            b = byId.get(e.to)!;
          const d = edgePath(a, b);
          const wifi = e.medium !== "cable";
          const dashed = e.look === "guess" || e.look === "unsure";
          const stroke =
            e.look === "unsure" ? "var(--muted)" : wifi ? "var(--violet)" : "var(--faint)";
          // Keep the port label off a node and its client chips: walk points along the drawn
          // line and use the middle-most free one. Long diagonals then label near a real gap
          // instead of over a box.
          const blocked = (x: number, y: number) =>
            nodes.some((n) => {
              // The router's clients sit beside it (flank rows), not below.
              const rows = !n.device || n.kind === "router" ? 0 : chipsOf(n.device.device_id).rows;
              const extra = rows * (CH + CGAP);
              return x > n.x - 30 && x < n.x + NW + 30 && y > n.y - 14 && y < n.y + NH + 6 + extra;
            });
          const pointAt = (t: number) => {
            if (b.y < a.y + NH + 8) {
              const x1 = a.x < b.x ? a.x + NW : a.x,
                x2 = a.x < b.x ? b.x : b.x + NW,
                y = Math.min(a.y, b.y) + NH / 2;
              return { x: x1 + (x2 - x1) * t, y };
            }
            const x1 = a.x + NW / 2,
              y1 = a.y + NH,
              x2 = b.x + NW / 2,
              y2 = b.y,
              mt = 1 - t;
            return {
              x: mt ** 3 * x1 + 3 * mt * mt * t * x1 + 3 * mt * t * t * x2 + t ** 3 * x2,
              y:
                mt ** 3 * y1 +
                3 * mt * mt * t * (y1 + 24) +
                3 * mt * t * t * (y2 - 24) +
                t ** 3 * y2,
            };
          };
          const labelAt =
            [0.5, 0.4, 0.6, 0.3, 0.7, 0.2, 0.8, 0.1, 0.9]
              .map(pointAt)
              .find((p) => !blocked(p.x, p.y)) ?? pointAt(0.5);
          const mx = labelAt.x,
            labelY = labelAt.y;
          const selectable = e.to !== router?.device_id && e.to !== foreign?.id;
          const topoLink = linkOf.get(e.to);
          const described = topoLink
            ? describeLink(
                {
                  medium: topoLink.medium,
                  kind: topoLink.kind,
                  speedMbps: topoLink.speed_mbps,
                  retriesPct: topoLink.retries_pct,
                  duplex: topoLink.duplex,
                  port: topoLink.port,
                  hops: topoLink.hops,
                },
                plain,
              )
            : null;
          // A stored link that identifies nothing (kind unknown, no port) must not replace a
          // legacy caption that does name the uplink or LAN port.
          const identifies = !!topoLink && (topoLink.kind !== "unknown" || !!topoLink.port);
          const edgeCaption =
            described && identifies
              ? [
                  described.label,
                  described.port ? described.port : "",
                  described.hopBadge,
                  described.slow ? "Slow" : "",
                ]
                  .filter(Boolean)
                  .join(" · ")
              : e.label;
          return (
            <g
              key={e.from + "-" + e.to}
              className={"topo-edge" + (selectable ? "" : " fixed")}
              role={selectable ? "button" : undefined}
              tabIndex={selectable ? 0 : undefined}
              aria-label={
                selectable
                  ? `${e.look === "unsure" ? "? " : ""}${edgeCaption}: show ${b.label} and where it is plugged in`
                  : undefined
              }
              onClick={selectable ? () => pickNode(e.to) : undefined}
              onKeyDown={
                selectable
                  ? (ev) => {
                      if (ev.key === "Enter" || ev.key === " ") {
                        ev.preventDefault();
                        pickNode(e.to);
                      }
                    }
                  : undefined
              }
            >
              <title>
                {linkLookWord[e.look]} · {edgeCaption}
                {described?.slowReason ? ` — ${described.slowReason}` : ""}
              </title>
              {selectable && (
                <path
                  d={d}
                  fill="none"
                  stroke="transparent"
                  strokeWidth="12"
                  pointerEvents="stroke"
                />
              )}
              <path
                d={d}
                fill="none"
                stroke={described?.slow ? "var(--warn)" : stroke}
                strokeWidth="1.5"
                strokeDasharray={dashed ? "5 4" : undefined}
              />
              {edgeCaption && (
                <text
                  x={mx}
                  y={labelY - 9}
                  fill={described?.slow ? "var(--warn-ink, var(--warn))" : "var(--muted)"}
                  fontSize="8.5"
                  textAnchor="middle"
                  pointerEvents="none"
                >
                  {edgeCaption}
                </text>
              )}
              {e.look === "unsure" && (
                <g pointerEvents="none">
                  <circle cx={mx} cy={labelY} r={6.5} fill="var(--surface)" stroke="var(--muted)" />
                  <text
                    x={mx}
                    y={labelY + 3}
                    fill="var(--muted)"
                    fontSize="9"
                    fontWeight="700"
                    textAnchor="middle"
                  >
                    ?
                  </text>
                </g>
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
                ? [
                    moreChip(
                      n.device,
                      right,
                      n.y + rightClients.length * (CH + CGAP),
                      routerOverflow,
                    ),
                  ]
                : []),
            ];
          }
          const start = n.y + NH + 8,
            x = n.x + (NW - CW) / 2;
          const { visible, overflow } = chipsOf(n.device.device_id);
          return [
            ...visible.map((c, i) => clientChip(c, x, start + i * (CH + CGAP))),
            ...(overflow
              ? [moreChip(n.device, x, start + visible.length * (CH + CGAP), overflow)]
              : []),
          ];
        })}
        {nodes.map((n, idx) => {
          const count = n.device ? (clientsByDevice.get(n.device.device_id)?.length ?? 0) : 0;
          const tone = n.unmanaged
            ? "var(--muted)"
            : n.kind === "internet"
              ? "var(--cyan)"
              : n.kind === "router"
                ? "var(--primary)"
                : "var(--violet)";
          return (
            <g
              key={n.id}
              className={"topo-node" + (n.unmanaged ? " unmanaged" : "")}
              role="button"
              tabIndex={0}
              aria-label={`${clip(n.label, 18)}${clip(n.sub, 30)}${count > 0 ? `${count} cl` : ""}`}
              aria-pressed={picked === n.id}
              onClick={() => pickNode(picked === n.id ? null : n.id)}
              onKeyDown={(ev) => {
                if (ev.key === "Enter" || ev.key === " ") {
                  ev.preventDefault();
                  pickNode(picked === n.id ? null : n.id);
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
                fill={n.unmanaged ? "var(--surface-2)" : "var(--surface-3)"}
                stroke={
                  picked === n.id
                    ? "var(--primary)"
                    : n.kind === "internet"
                      ? "var(--cyan)"
                      : n.unmanaged
                        ? "var(--muted)"
                        : "var(--faint)"
                }
                strokeDasharray={n.unmanaged ? "5 4" : undefined}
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
          <i className="topo-line confirmed" />
          You set this
        </span>
        <span>
          <i className="topo-line seen" />
          Seen
        </span>
        <span>
          <i className="topo-line guess" />
          Best guess
        </span>
        <span>
          <i className="topo-line unsure" />
          Not sure <b aria-hidden="true">?</b>
        </span>
        <span>
          <i className="topo-line wifi" />
          Wi-Fi backhaul
        </span>
        <span className="muted">Click a device or a line to fix where it is plugged in.</span>
      </div>
      {selected && (
        <div className="topo-detail" aria-live="polite" ref={detailRef}>
          <div>
            <b>{selected.detailTitle ?? selected.label}</b>
            <small>
              {selected.device
                ? `${roleText(selected.device)} · ${selected.device.address} · ${statusText[selected.device.status]}${selected.device.release ? " · OpenWrt " + selected.device.release : ""}`
                : selected.unmanaged
                  ? (selected.detailText ?? "Not managed by OpenManage. Read-only gateway node.")
                  : selected.sw
                    ? `${selected.sw.managed ? "Managed switch" : "Unmanaged switch"}${selected.sw.port_count ? " · " + selected.sw.port_count + " ports" : ""}${selected.sw.address ? " · " + selected.sw.address : ""}${selected.sw.notes ? " · " + selected.sw.notes : ""}`
                    : selected.kind === "internet"
                      ? "Internet uplink"
                      : "Switch"}
            </small>
            {selectedEdge && (
              <small className="topo-link-line">
                Plugged into <b>{byId.get(selectedEdge.parent)?.label ?? "unknown"}</b> ·{" "}
                {selectedEdge.label}{" "}
                <StatusPill tone={lookTone[selectedEdge.look]}>
                  {linkLookWord[selectedEdge.look]}
                </StatusPill>
              </small>
            )}
            {!selectedEdge && selected.device?.role === "router" && (
              <small>This router is the top of your network. Its WAN goes to the internet.</small>
            )}
            {!selectedEdge && selected.unmanaged && (
              <small>
                Gateway upstream of your access points. OpenManage never logs in or changes it.
              </small>
            )}
            {!selectedEdge &&
              selected.kind !== "internet" &&
              !selected.unmanaged &&
              selected.device?.role !== "router" && (
                <small>
                  No saved connection. The line shows what the devices last reported
                  {selectedLine
                    ? `: ${byId.get(selectedLine.from)?.label ?? "unknown"} · ${selectedLine.label}`
                    : "."}
                </small>
              )}
            {selected.device?.reason && <small>{selected.device.reason}</small>}
            {canEdit && selectedChild && (
              <div className="row-actions topo-fix-actions">
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => setFix(fix === "change" ? null : "change")}
                >
                  Change where this is plugged in
                </Button>
                {selectedEdge && selectedEdge.medium === "cable" && (
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => setFix(fix === "switch" ? null : "switch")}
                  >
                    Add a switch here
                  </Button>
                )}
                {selectedEdge && (
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => notPluggedIn(selectedChild, selectedEdge.link)}
                  >
                    Not plugged in like this
                  </Button>
                )}
              </div>
            )}
            {canEdit && selected?.sw === undefined && selected.kind === "switch" && (
              <small className="muted">
                This switch is only named on a device's Wiring card. Add it to the switch list to
                change its own uplink.
              </small>
            )}
          </div>
          {selected.unmanaged ? (
            <small className="muted">
              Unmanaged gateway. No device page, credentials, or edit actions.
            </small>
          ) : selected.sw ? (
            <small className="muted">
              Shown as one box. OpenManage does not read this switch's ports or clients.
            </small>
          ) : selectedClients.length > 0 ? (
            <ul className="topo-clients">
              {(listAll ? selectedClients : selectedClients.slice(0, 20)).map((c) => (
                <li key={c.key}>
                  <span>
                    {c.label} <BrandBadge vendor={c.vendor} />
                  </span>
                  <small>{c.detail}</small>
                </li>
              ))}
              {selectedClients.length > 20 && (
                <li>
                  <Button
                    variant="link"
                    ariaExpanded={listAll}
                    onClick={() => setListAll(!listAll)}
                  >
                    {listAll ? "Show fewer" : `Show ${selectedClients.length - 20} more`}
                  </Button>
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
      {selected && selectedChild && fix === "change" && (
        <ConnectionFixForm
          child={selectedChild}
          childPorts={childPorts}
          devices={devices}
          switches={switches}
          current={selectedEdge?.link ?? null}
          onCancel={() => setFix(null)}
          onSaved={(previous) => afterFix(selectedChild, previous)}
        />
      )}
      {selected && selectedChild && selectedEdge && fix === "switch" && (
        <AddSwitchForm
          childName={selectedChild.name}
          onCancel={() => setFix(null)}
          onAdd={(name, ports) => void addSwitchHere(selectedChild, selectedEdge, name, ports)}
        />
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
