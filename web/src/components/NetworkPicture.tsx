import type { InternetState } from "./internetHealth";
import { Globe, Router, Wifi, WifiOff } from "lucide-react";
import { FOREIGN_ROUTER_ID } from "../networkMode";
import { navigate } from "../nav";
import type { Device, RouterKind } from "../types";

// The picture of the network on the Home hero: glass tiles for the internet, the main router and
// the access points. Each access point shows its name, how many Wi-Fi clients it has and a status
// dot; dots travel along live links; a device that is not answering is dimmed with a dashed
// link. Drawn from the device list and client counts the page already has, so it fetches nothing
// (docs/ui-redesign.md 4.1). The large pan-and-zoom version for Connections comes later (UX11)
// and reuses `pictureLayout`.

export type PictureNode = {
  id: string;
  name: string;
  role: "internet" | "router" | "ap";
  x: number; // tile centre
  y: number; // tile centre
  down: boolean;
  unchecked?: boolean;
  unmanaged?: boolean;
  clients?: number;
  sub: string;
};
export type PictureLink = {
  from: string;
  to: string;
  down: boolean;
  unmanaged?: boolean;
  unchecked?: boolean;
};

const MAX_APS = 5;
const STEP = 76;
const TOP = 34;
const NODE_X = { internet: 46, router: 226, ap: 420 };

export function pictureLayout(
  devices: Pick<Device, "id" | "name" | "role" | "status">[],
  clientsBy: Record<string, number>,
  opts?: { apOnly?: boolean; routerKind?: RouterKind; internet?: InternetState | null },
): { nodes: PictureNode[]; links: PictureLink[]; more: number; height: number } {
  const router = devices.find((d) => d.role === "router");
  const showForeign = !router && Boolean(opts?.apOnly);
  const aps = devices.filter((d) => d.role !== "router");
  const shown = aps.slice(0, MAX_APS);
  const count = Math.max(1, shown.length);
  const height = TOP * 2 + (count - 1) * STEP + 20;
  const mid = TOP + ((count - 1) * STEP) / 2;
  const routerDown = router?.status === "offline";
  // Only a stored reading may say the internet works; without one the tile says "Not checked".
  const internet = opts?.internet;
  const internetDown = !!routerDown || internet === "down";
  const wired = aps.length;
  const nodes: PictureNode[] = [
    {
      id: "internet",
      name: "Internet",
      role: "internet",
      x: NODE_X.internet,
      y: mid,
      down: internetDown,
      sub: routerDown
        ? "Not reachable"
        : internet === "down"
          ? "Down"
          : internet === "slow"
            ? "Slow"
            : internet === "working"
              ? "Working"
              : internet === null
                ? ""
                : "Not checked",
    },
  ];
  const links: PictureLink[] = [];
  const routerId = router?.id ?? (showForeign ? FOREIGN_ROUTER_ID : "router");
  if (router) {
    nodes.push({
      id: routerId,
      name: router.name,
      role: "router",
      x: NODE_X.router,
      y: mid,
      down: !!routerDown,
      ...(router.status === "unknown" && { unchecked: true }),
      sub: routerDown
        ? "Not answering"
        : router.status === "unknown"
          ? "Not checked"
          : wired + (wired === 1 ? " device" : " devices"),
    });
    links.push({ from: "internet", to: routerId, down: internetDown });
  } else if (showForeign) {
    nodes.push({
      id: routerId,
      name: "Your router",
      role: "router",
      x: NODE_X.router,
      y: mid,
      down: false,
      unmanaged: true,
      sub: opts?.routerKind === "openwrt" ? "Not added yet" : "Not managed",
    });
    links.push({ from: "internet", to: routerId, down: false, unmanaged: true });
  }
  const hasRouterNode = Boolean(router || showForeign);
  shown.forEach((d, i) => {
    const down = d.status === "offline";
    const clients = clientsBy[d.id] ?? 0;
    nodes.push({
      id: d.id,
      name: d.name,
      role: "ap",
      x: NODE_X.ap,
      y: TOP + i * STEP,
      down,
      ...(d.status === "unknown" && { unchecked: true }),
      clients,
      sub: down ? "Not answering" : d.status === "unknown" ? "Not checked" : clients + " connected",
    });
    links.push({
      from: hasRouterNode ? routerId : "internet",
      to: d.id,
      down,
      ...(d.status === "unknown" && { unchecked: true }),
    });
  });
  return { nodes, links, more: aps.length - shown.length, height };
}

const short = (s: string) => (s.length > 16 ? s.slice(0, 15) + "…" : s);
const HALF = { internet: 28, router: 34, ap: 28 };

export function NetworkPicture({
  devices,
  clientsBy,
  apOnly = false,
  routerKind = "unknown",
  internet = "unknown",
}: {
  devices: Pick<Device, "id" | "name" | "role" | "status">[];
  clientsBy: Record<string, number>;
  apOnly?: boolean;
  routerKind?: RouterKind;
  internet?: InternetState | null;
}) {
  const { nodes, links, more, height } = pictureLayout(devices, clientsBy, {
    apOnly,
    routerKind,
    internet,
  });
  const at = (id: string) => nodes.find((n) => n.id === id);
  const h = height + (more > 0 ? 16 : 0);
  const offline = devices.filter((d) => d.status === "offline").length;
  return (
    <svg
      className="net-pic"
      viewBox={"0 0 560 " + h}
      // "img" would hide the "+N more" link from screen readers.
      role={more > 0 ? "group" : "img"}
      aria-label={devices.length + " devices: " + offline + " not answering"}
    >
      {links.map((l) => {
        const a = at(l.from),
          b = at(l.to);
        if (!a || !b) return null;
        const x1 = a.x + HALF[a.role],
          x2 = b.x - HALF[b.role];
        const mx = (x1 + x2) / 2;
        const d = `M${x1} ${a.y} C ${mx} ${a.y}, ${mx} ${b.y}, ${x2} ${b.y}`;
        return (
          <g key={l.from + l.to}>
            <path
              className={"net-link" + (l.down ? " down" : "") + (l.unmanaged ? " unmanaged" : "")}
              d={d}
            />
            {!l.down && !l.unmanaged && !l.unchecked && (
              <circle className="net-dot" r="3">
                <animateMotion dur="2.8s" repeatCount="indefinite" path={d} />
              </circle>
            )}
          </g>
        );
      })}
      {nodes.map((n) => {
        const half = HALF[n.role];
        const Icon =
          n.role === "internet" ? Globe : n.role === "router" ? Router : n.down ? WifiOff : Wifi;
        const labelRight = n.role === "ap";
        const lx = labelRight ? n.x + half + 12 : n.x;
        return (
          <g
            key={n.id}
            className={
              "net-node " + n.role + (n.down ? " down" : "") + (n.unmanaged ? " unmanaged" : "")
            }
          >
            <rect
              x={n.x - half}
              y={n.y - half}
              width={half * 2}
              height={half * 2}
              rx={n.role === "router" ? 22 : 18}
            />
            <Icon x={n.x - 12} y={n.y - 12} width={24} height={24} className="net-icon" />
            {labelRight && (
              <circle
                className={"net-status" + (n.down ? " down" : n.unchecked ? " unchecked" : "")}
                cx={n.x + half - 4}
                cy={n.y - half + 4}
                r="5"
              />
            )}
            <text
              x={lx}
              y={labelRight ? n.y - 3 : n.y + half + 18}
              textAnchor={labelRight ? "start" : "middle"}
              className="net-label"
            >
              {short(n.name)}
            </text>
            <text
              x={lx}
              y={labelRight ? n.y + 14 : n.y + half + 33}
              textAnchor={labelRight ? "start" : "middle"}
              className="net-sub"
            >
              {n.sub}
            </text>
          </g>
        );
      })}
      {more > 0 && (
        <g
          className="net-more"
          role="link"
          tabIndex={0}
          aria-label={`${more} more access points: open Devices`}
          onClick={() => navigate("/devices")}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              navigate("/devices");
            }
          }}
        >
          <rect x="400" y={h - 20} width="140" height="22" fill="transparent" />
          <text x="420" y={h - 2} className="net-sub">
            +{more} more in Devices
          </text>
        </g>
      )}
    </svg>
  );
}
