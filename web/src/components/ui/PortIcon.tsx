import { Cable, Cpu, EthernetPort, Globe, Network, ShieldCheck, Usb, Wifi } from "lucide-react";

// One icon per kind of port, used by every port display (Usage, device page, Topology, Infrastructure).
// Same job, same icon: an Ethernet jack, the Internet port, a radio, a tunnel, a switch uplink.
export type PortIconKind =
  "ethernet" | "wan" | "uplink" | "radio" | "vpn" | "switch" | "usb" | "internal";

const icons = {
  ethernet: EthernetPort,
  wan: Globe,
  uplink: Cable,
  radio: Wifi,
  vpn: ShieldCheck,
  switch: Network,
  usb: Usb,
  internal: Cpu,
};

// portIconKind picks the kind from what the store says about a port: its observed kind
// ("ethernet", "wifi", "bridge", "conduit") and its name. Unknown names are Ethernet jacks.
export function portIconKind(kind = "", name = ""): PortIconKind {
  const n = name.toLowerCase();
  if (kind === "wifi" || kind === "wireless" || kind === "radio") return "radio";
  if (kind === "wan" || kind === "uplink" || kind === "vpn" || kind === "switch") return kind;
  if (kind === "bridge") return "switch";
  if (kind === "conduit") return "internal";
  if (/^(wg|tailscale|tun|tap|zt)/.test(n)) return "vpn";
  if (/^usb/.test(n)) return "usb";
  return "ethernet";
}

export function PortIcon({
  kind,
  name,
  size = 16,
}: {
  kind?: PortIconKind | string;
  name?: string;
  size?: number;
}) {
  const Icon = icons[portIconKind(kind, name)];
  return <Icon size={size} aria-hidden="true" />;
}
