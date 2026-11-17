import type { Device } from "../types";

// A small picture of the network: the internet, the main router, and the access points with how
// many Wi-Fi clients each has. Dots travel along live links; a link to a device that is not
// answering is dashed and red. Drawn from the device list and client counts the page already has,
// so it fetches nothing (docs/ui-redesign.md 4.1). The large pan-and-zoom version for Connections
// comes later (UX11) and reuses `pictureLayout`.

export type PictureNode = {
  id: string;
  name: string;
  role: "internet" | "router" | "ap";
  x: number;
  y: number;
  down: boolean;
  clients?: number;
};
export type PictureLink = { from: string; to: string; down: boolean };

const MAX_APS = 5;

export function pictureLayout(
  devices: Pick<Device, "id" | "name" | "role" | "status">[],
  clientsBy: Record<string, number>,
): { nodes: PictureNode[]; links: PictureLink[]; more: number } {
  const router = devices.find((d) => d.role === "router");
  const aps = devices.filter((d) => d.role !== "router");
  const shown = aps.slice(0, MAX_APS);
  const nodes: PictureNode[] = [
    { id: "internet", name: "Internet", role: "internet", x: 34, y: 75, down: false },
  ];
  const links: PictureLink[] = [];
  const routerId = router?.id ?? "router";
  if (router) {
    nodes.push({
      id: routerId,
      name: router.name,
      role: "router",
      x: 140,
      y: 75,
      down: router.status === "offline",
    });
    links.push({ from: "internet", to: routerId, down: router.status === "offline" });
  }
  shown.forEach((d, i) => {
    const y = shown.length === 1 ? 75 : 20 + (i * 110) / (shown.length - 1);
    nodes.push({
      id: d.id,
      name: d.name,
      role: "ap",
      x: 270,
      y,
      down: d.status === "offline",
      clients: clientsBy[d.id] ?? 0,
    });
    links.push({ from: router ? routerId : "internet", to: d.id, down: d.status === "offline" });
  });
  return { nodes, links, more: aps.length - shown.length };
}

const short = (s: string) => (s.length > 14 ? s.slice(0, 13) + "…" : s);

export function NetworkPicture({
  devices,
  clientsBy,
}: {
  devices: Pick<Device, "id" | "name" | "role" | "status">[];
  clientsBy: Record<string, number>;
}) {
  const { nodes, links, more } = pictureLayout(devices, clientsBy);
  const at = (id: string) => nodes.find((n) => n.id === id);
  return (
    <svg
      className="net-pic"
      viewBox="0 0 340 168"
      role="img"
      aria-label={
        devices.length +
        " devices: " +
        devices.filter((d) => d.status === "offline").length +
        " not answering"
      }
    >
      {links.map((l) => {
        const a = at(l.from),
          b = at(l.to);
        if (!a || !b) return null;
        const d = `M${a.x + 22} ${a.y} C ${a.x + 60} ${a.y}, ${b.x - 60} ${b.y}, ${b.x - 22} ${b.y}`;
        return (
          <g key={l.from + l.to}>
            <path className={"net-link" + (l.down ? " down" : "")} d={d} />
            {!l.down && (
              <circle className="net-dot" r="2.5">
                <animateMotion dur="2.6s" repeatCount="indefinite" path={d} />
              </circle>
            )}
          </g>
        );
      })}
      {nodes.map((n) => (
        <g key={n.id} className={"net-node " + n.role + (n.down ? " down" : "")}>
          <rect x={n.x - 22} y={n.y - 14} width="44" height="28" rx="8" />
          <text x={n.x} y={n.y + 4} textAnchor="middle" className="net-glyph">
            {n.role === "internet" ? "Web" : n.role === "router" ? "Router" : (n.clients ?? 0)}
          </text>
          <text x={n.x} y={n.y + 28} textAnchor="middle" className="net-label">
            {short(n.name)}
          </text>
        </g>
      ))}
      {more > 0 && (
        <text x="318" y="164" textAnchor="end" className="net-label">
          +{more} more
        </text>
      )}
    </svg>
  );
}
