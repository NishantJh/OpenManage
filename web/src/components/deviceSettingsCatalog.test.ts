import { describe, expect, it } from "vitest";
import type { SettingField } from "../types";
import {
  catalogGroupName,
  filterCatalog,
  orderCatalog,
  panelSections,
  sectionLabel,
} from "./deviceSettingsCatalog";

function field(group: string | undefined, label: string, help = "", key = "k") {
  return { key, label, help, group } as SettingField;
}

describe("device settings catalog", () => {
  it("maps the server groups to System, Network and Expert", () => {
    expect(catalogGroupName("Advanced")).toBe("Expert");
    expect(catalogGroupName("Software")).toBe("System");
    expect(catalogGroupName("Network")).toBe("Network");
  });

  it("orders System, Network, Expert and keeps catalog order inside a group", () => {
    const pages = [
      { key: "advanced", group: "Advanced" },
      { key: "interfaces", group: "Network" },
      { key: "system", group: "System" },
      { key: "software", group: "Software" },
      { key: "dhcp", group: "Network" },
    ];
    expect(orderCatalog(pages).map((page) => page.key)).toEqual([
      "system",
      "software",
      "interfaces",
      "dhcp",
      "advanced",
    ]);
  });

  it("searches page names, groups and field text", () => {
    const pages = [
      {
        label: "DHCP and DNS",
        group: "Network",
        fields: [
          field("lan", "Lease time", "How long a device keeps its address.", "dhcp.lan.leasetime"),
        ],
      },
      { label: "System", group: "System", fields: [field(undefined, "Hostname")] },
    ];
    expect(filterCatalog(pages, "").length).toBe(2);
    expect(filterCatalog(pages, "LEASE").map((page) => page.label)).toEqual(["DHCP and DNS"]);
    expect(filterCatalog(pages, "hostname").map((page) => page.label)).toEqual(["System"]);
    expect(filterCatalog(pages, "dhcp.lan").map((page) => page.label)).toEqual(["DHCP and DNS"]);
    expect(filterCatalog(pages, "not on this device")).toEqual([]);
  });

  it("labels DHCP panel sections as addresses and names", () => {
    expect(sectionLabel("dhcp", "lan")).toBe("Addresses handed out");
    expect(sectionLabel("dhcp", "dnsmasq")).toBe("Names");
    expect(sectionLabel("interfaces", "wan")).toBe("Internet (WAN)");
    expect(sectionLabel("wireless", "radio0")).toBe("Radio 1");
    expect(sectionLabel("wireless", "default_radio1")).toBe("Wi-Fi on radio 2");
    expect(sectionLabel("wireless", "@wifi-iface[0]")).toBe("Wi-Fi networks");
  });

  it("shows a panel tab row only when two or more sections exist", () => {
    expect(panelSections("system", [field(undefined, "Hostname")])).toEqual([]);
    expect(panelSections("interfaces", [field("lan", "LAN IPv4 address")])).toEqual([]);
    expect(
      panelSections("interfaces", [field("lan", "LAN IPv4 address"), field(undefined, "Global")]),
    ).toEqual([]);
    expect(
      panelSections("dhcp", [field("dnsmasq", "Domain"), field("lan", "DHCP pool start")]),
    ).toEqual([
      { key: "lan", label: "Addresses handed out" },
      { key: "dnsmasq", label: "Names" },
    ]);
  });

  it("keeps duplicate section names apart", () => {
    expect(
      panelSections("firewall", [field("lan", "Input"), field("wan", "Input")]).map((s) => s.label),
    ).toEqual(["LAN zone", "Internet (WAN) zone"]);
  });
});
