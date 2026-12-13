import type { DeviceSettings, SettingField } from "../types";
import { findWanSection } from "./SimpleNetworkCards";

export type DeviceSettingsFocus =
  | "port-forwarding"
  | "wan"
  | "ddns"
  | "ipv6"
  | "sqm"
  | "dhcp"
  | "firewall"
  | "upnp"
  | "wireguard"
  | "internet-backup";

const FOCUS_PAGE: Record<DeviceSettingsFocus, string> = {
  "port-forwarding": "firewall",
  wan: "interfaces",
  ipv6: "interfaces",
  ddns: "ddns",
  sqm: "sqm",
  dhcp: "dhcp",
  firewall: "firewall",
  upnp: "upnp",
  wireguard: "wireguard",
  "internet-backup": "interfaces",
};

export function focusPageKey(focus: DeviceSettingsFocus): string {
  return FOCUS_PAGE[focus];
}

export function filterFieldsForFocus(
  focus: DeviceSettingsFocus | undefined,
  fields: SettingField[],
  settings: DeviceSettings | null,
): SettingField[] {
  if (focus === "wan") {
    const wan = settings ? findWanSection(settings) : null;
    return fields.filter(
      (f) => f.config === "network" && (f.section === wan || /^wan\d*$/.test(f.section)),
    );
  }
  if (focus === "ipv6") {
    return fields.filter(
      (f) =>
        f.config === "network" &&
        (f.section === "wan6" ||
          (f.section === "globals" && f.option === "ula_prefix") ||
          f.option === "reqaddress" ||
          f.option === "reqprefix"),
    );
  }
  return fields;
}
