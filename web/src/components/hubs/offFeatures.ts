import type { DeviceSettings } from "../../types";
import { handEdited, mwan3Present, wanLines } from "../../settings/dualWanModel";

export type OffFeature = "dual-wan" | "ddns" | "ipv6" | "upnp" | "vpn";

// offFeatures says which features are not set up on a router, from its stored settings.
// When a fact is missing it says nothing: a running feature must never read "Off".
export function offFeatures(settings: DeviceSettings): Set<OffFeature> {
  const off = new Set<OffFeature>();
  const list = (pkg: string, type: string) =>
    settings.packages[pkg]?.sections.filter((s) => s.type === type) ?? [];
  const value = (s: { options: { name: string; value?: string }[] }, name: string) =>
    s.options.find((o) => o.name === name)?.value;

  if (!settings.packages.network) return off;
  const nets = list("network", "interface").filter((s) => value(s, "disabled") !== "1");

  // A hand-written mwan3 file may name lines we do not recognise, so it never reads "Off".
  if (!mwan3Present(settings) || (!handEdited(settings) && wanLines(settings).length < 2))
    off.add("dual-wan");
  if (!list("ddns", "service").some((s) => value(s, "enabled") === "1")) off.add("ddns");
  if (!nets.some((s) => value(s, "proto") === "dhcpv6" || value(s, "ip6assign"))) off.add("ipv6");
  if (!settings.packages.upnpd || list("upnpd", "upnpd").some((s) => value(s, "enabled") === "0"))
    off.add("upnp");
  if (!nets.some((s) => value(s, "proto") === "wireguard")) off.add("vpn");
  return off;
}

// The Device settings menu entries that carry the same "Off" label.
export const SETTINGS_PAGE_FEATURE: Record<string, OffFeature> = {
  mwan3: "dual-wan",
  ddns: "ddns",
  upnp: "upnp",
  wireguard: "vpn",
};
