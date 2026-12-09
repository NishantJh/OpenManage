import { describe, expect, it } from "vitest";
import type { CatalogSection, DeviceSettings } from "../types";
import { filterCatalog } from "../components/deviceSettingsCatalog";
import {
  isOptionVisible,
  isSectionRef,
  matchesSectionQuery,
  reorderIds,
  replacesDefaultRoute,
  resolveRefOptions,
  sectionOpConflictReason,
  sectionRowTitle,
  validateSectionOption,
  validateSectionDraft,
} from "./sectionUtils";

const firewallRuleSection: CatalogSection = {
  page: "firewall",
  package: "firewall",
  type: "rule",
  label: "Traffic rules",
  singular: "rule",
  help: "Allow or block traffic.",
  can_add: true,
  can_delete: true,
  ordered: true,
  title_from: "name",
  level: "advanced",
  options: [
    { name: "name", label: "Rule name", help: "Name", kind: "string", required: true },
    {
      name: "src",
      label: "From zone",
      help: "Zone",
      kind: "enum",
      ref: "firewall/zone",
    },
    {
      name: "proto",
      label: "Protocol",
      help: "Protocol",
      kind: "enum",
      options: ["tcp", "udp", "icmp"],
      words: { tcp: "TCP", udp: "UDP", icmp: "Ping (ICMP)" },
    },
    {
      name: "dest_port",
      label: "Destination port",
      help: "Port",
      kind: "portRange",
      depends: [{ option: "proto", in: ["tcp", "udp"] }],
    },
  ],
};

const sampleSettings: DeviceSettings = {
  device_id: "d2",
  captured_at: "2026-11-24T09:00:00Z",
  read_at: "2026-11-24T09:00:00Z",
  read_source: "poll",
  packages: {
    firewall: {
      version: "v1",
      sections: [
        { name: "lan", type: "zone", options: [{ name: "name", value: "lan", secret: false }] },
        { name: "wan", type: "zone", options: [{ name: "name", value: "wan", secret: false }] },
        {
          name: "cfg010001",
          type: "rule",
          options: [
            { name: "name", value: "Allow HTTPS", secret: false },
            { name: "proto", value: "tcp", secret: false },
            { name: "dest_port", value: "443", secret: false },
          ],
        },
        {
          name: "cfg010002",
          type: "rule",
          options: [
            { name: "name", value: "Allow Ping", secret: false },
            { name: "proto", value: "icmp", secret: false },
          ],
        },
      ],
    },
  },
};

describe("sectionUtils", () => {
  it("evaluates Depends visibility and skips hidden option validation", () => {
    const portOpt = firewallRuleSection.options[3];
    expect(isOptionVisible(portOpt, { proto: "tcp" })).toBe(true);
    expect(isOptionVisible(portOpt, { proto: "icmp" })).toBe(false);

    // Invalid port is caught when tcp is active, skipped when hidden by icmp.
    expect(
      validateSectionDraft(firewallRuleSection, {
        name: "Bad port",
        proto: "tcp",
        dest_port: "70000",
      }).dest_port,
    ).toContain("port");
    expect(
      validateSectionDraft(firewallRuleSection, {
        name: "Allow Ping",
        proto: "icmp",
        dest_port: "70000",
      }),
    ).toEqual({});
  });

  it("populates Ref dropdown options from stored packages", () => {
    expect(resolveRefOptions(sampleSettings, "firewall/zone")).toEqual([
      { value: "lan", label: "lan" },
      { value: "wan", label: "wan" },
    ]);
  });

  it("extracts row titles and reorders real section IDs", () => {
    const rows = sampleSettings.packages.firewall.sections.filter((s) => s.type === "rule");
    expect(sectionRowTitle(firewallRuleSection, rows[0])).toBe("Allow HTTPS");
    expect(reorderIds(["cfg010001", "cfg010002"], 1, "up")).toEqual(["cfg010002", "cfg010001"]);
    expect(reorderIds(["cfg010001", "cfg010002"], 0, "up")).toEqual(["cfg010001", "cfg010002"]);
  });

  it("prevents combining reorder with add or delete in the same batch", () => {
    const addOp = {
      id: "1",
      op: "add_section" as const,
      config: "firewall",
      section_type: "rule",
      summary: "Add rule",
    };
    expect(sectionOpConflictReason([addOp], "reorder", "firewall", "rule")).toContain(
      "Apply or discard",
    );
    expect(sectionOpConflictReason([addOp], "delete_section", "firewall", "rule")).toBe("");
  });

  it("matches search by plain label or UCI package/type/option key", () => {
    expect(matchesSectionQuery("traffic rules", firewallRuleSection)).toBe(true);
    expect(matchesSectionQuery("firewall.rule", firewallRuleSection)).toBe(true);
    expect(matchesSectionQuery("dest_port", firewallRuleSection)).toBe(true);
    const pages = filterCatalog(
      [{ key: "firewall", label: "Firewall", group: "Network", fields: [] }],
      "dest_port",
      [firewallRuleSection],
    );
    expect(pages.map((p) => p.key)).toEqual(["firewall"]);
  });

  it("detects a route that replaces the default route", () => {
    expect(replacesDefaultRoute("route", { target: "0.0.0.0/0" })).toBe(true);
    expect(replacesDefaultRoute("route", { target: "0.0.0.0", netmask: "0.0.0.0" })).toBe(true);
    expect(replacesDefaultRoute("route6", { target: "::/0" })).toBe(true);
    expect(replacesDefaultRoute("route", { target: "10.0.0.0/8" })).toBe(false);
    expect(replacesDefaultRoute("redirect", { target: "0.0.0.0/0" })).toBe(false);
  });
});

describe("validateSectionOption key", () => {
  const opt = { name: "public_key", label: "Public key", help: "", kind: "key", required: true };
  it("accepts a base64 WireGuard key with + / and =", () => {
    expect(validateSectionOption(opt, "a+b/" + "A".repeat(39) + "=")).toBe("");
  });
  it("rejects a short key", () => {
    expect(validateSectionOption(opt, "abc=")).not.toBe("");
  });
});

describe("isSectionRef", () => {
  it("accepts real IDs and positional references, refuses the rest", () => {
    expect(isSectionRef("cfg103837")).toBe(true);
    expect(isSectionRef("@redirect[0]")).toBe(true);
    expect(isSectionRef("@redirect[x]")).toBe(false);
    expect(isSectionRef("")).toBe(false);
  });
});
