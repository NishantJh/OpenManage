import { describe, expect, it } from "vitest";
import type { SettingField } from "../types";
import {
  catalogGroupName,
  fieldHelp,
  fieldLabel,
  filterCatalog,
  isRawUciPath,
  sectionHasContent,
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

  it("never shows a raw UCI path as a Simple-mode label", () => {
    const fields = [
      field("lan", "lan protocol", "How this interface gets its address.", "network.lan.proto"),
      field(
        "lan",
        "network.lan.proto",
        "How this interface gets its address.",
        "network.lan.proto",
      ),
      field(undefined, "network.lan.proto", "", "network.lan.proto"),
      field("dnsmasq", "", "", "dhcp.dnsmasq.domain"),
    ];
    for (const f of fields) {
      expect(isRawUciPath(fieldLabel("interfaces", f, true))).toBe(false);
    }
    expect(fieldLabel("interfaces", fields[1], true)).toBe("LAN");
    expect(fieldLabel("interfaces", fields[2], true)).toBe("Setting");
    expect(fieldLabel("interfaces", fields[1], false)).toBe("network.lan.proto");
  });

  it("recognises UCI paths but not addresses or plain labels", () => {
    expect(isRawUciPath("network.lan.proto")).toBe(true);
    expect(isRawUciPath("wireless.@wifi-iface[0].ssid")).toBe(true);
    expect(isRawUciPath("192.168.1.1")).toBe(false);
    expect(isRawUciPath("LAN: Protocol")).toBe(false);
  });

  it("gives a Simple-mode row help text when the server sends none", () => {
    expect(fieldHelp({ help: "" }, true)).toBe("Shown as it is on the device.");
    expect(fieldHelp({ help: "Keep it." }, true)).toBe("Keep it.");
    expect(fieldHelp({ help: "" }, false)).toBe("");
  });
});

describe("sectionHasContent", () => {
  const settings = { packages: { network: { sections: [{ name: "wg0", type: "interface" }] } } };
  it("shows a peer list only for a tunnel the device has", () => {
    expect(sectionHasContent("wireguard_wg0", settings)).toBe(true);
    expect(sectionHasContent("wireguard_wg1", settings)).toBe(false);
    expect(sectionHasContent("zone", settings)).toBe(true);
  });
});
