import { describe, expect, it } from "vitest";
import type { DeviceSettings } from "../types";
import {
  buildDualWanOps,
  freePorts,
  handEdited,
  isUnusedMwan3StockSection,
  wanLines,
} from "./dualWanModel";

function settings(
  extra: Record<string, { name: string; type: string; options: Record<string, string> }[]> = {},
): DeviceSettings {
  const mk = (x: { name: string; type: string; options: Record<string, string> }) => ({
    name: x.name,
    type: x.type,
    options: Object.entries(x.options).map(([name, value]) => ({ name, value, secret: false })),
  });
  const base: Record<string, { name: string; type: string; options: Record<string, string> }[]> = {
    network: [
      { name: "lan", type: "interface", options: { proto: "static" } },
      { name: "wan", type: "interface", options: { proto: "dhcp" } },
      { name: "wan6", type: "interface", options: { proto: "dhcpv6" } },
      {
        name: "cfg1",
        type: "device",
        options: { name: "br-lan", type: "bridge", ports: "lan1 lan2 lan3" },
      },
    ],
    firewall: [
      { name: "z1", type: "zone", options: { name: "wan", masq: "1", network: "wan wan6" } },
    ],
    ...extra,
  };
  const packages: DeviceSettings["packages"] = {};
  for (const [k, v] of Object.entries(base)) packages[k] = { version: "", sections: v.map(mk) };
  return { device_id: "d", captured_at: "", read_at: "", read_source: "poll", packages };
}

describe("dual WAN model", () => {
  it("finds internet lines, not the LAN or the IPv6 companion", () => {
    expect(wanLines(settings())).toEqual(["wan"]);
  });
  it("lists LAN bridge ports, never the last one", () => {
    expect(freePorts(settings()).map((p) => p.port)).toEqual(["lan1", "lan2", "lan3"]);
    const one = settings({
      network: [
        { name: "c", type: "device", options: { name: "br-lan", type: "bridge", ports: "lan1" } },
      ],
    });
    expect(freePorts(one)).toEqual([]);
  });
  it("builds failover with a new port", () => {
    const s = settings();
    const port = freePorts(s)[2];
    const ops = buildDualWanOps({
      primary: "wan",
      backup: "wan2",
      mode: "failover",
      newPort: port,
      settings: s,
    });
    const bridge = ops.find((o) => o.config === "network" && o.section_type === "device");
    expect(bridge?.values?.ports).toBe("lan1 lan2");
    const zone = ops.find((o) => o.config === "firewall");
    expect(zone?.values?.network).toBe("wan wan6 wan2");
    const policy = ops.find((o) => o.section_type === "policy");
    expect(policy?.values?.use_member).toBe("om_wan_m1_w1 om_wan2_m2_w1");
    expect(ops.filter((o) => o.section_type === "rule").map((o) => o.section)).toEqual([
      "default_rule_v4",
      "https",
    ]);
    expect(new Set(ops.map((o) => o.id)).size).toBe(ops.length);
  });
  it("adds the PPPoE username to a new backup, never a password", () => {
    const s = settings();
    const ops = buildDualWanOps({
      primary: "wan",
      backup: "wan2",
      mode: "failover",
      newPort: freePorts(s)[2],
      newProto: "pppoe",
      newUsername: "user@isp",
      settings: s,
    });
    const iface = ops.find((o) => o.config === "network" && o.section === "wan2");
    expect(iface?.values?.proto).toBe("pppoe");
    expect(iface?.values?.username).toBe("user@isp");
    expect(JSON.stringify(ops)).not.toContain("password");
  });
  it("edits stock rules and balances at one rank", () => {
    const s = settings({
      mwan3: [
        { name: "default_rule_v4", type: "rule", options: { use_policy: "balanced" } },
        { name: "wan", type: "interface", options: { enabled: "1" } },
      ],
    });
    const ops = buildDualWanOps({ primary: "wan", backup: "wan2", mode: "balance", settings: s });
    expect(ops.find((o) => o.section === "default_rule_v4")?.op).toBe("edit_section");
    expect(ops.find((o) => o.section === "wan")?.op).toBe("edit_section");
    expect(ops.find((o) => o.section === "wan2")?.op).toBe("add_section");
    expect(ops.find((o) => o.section === "om_wan2_m1_w1")?.values?.metric).toBe("1");
    expect(ops.find((o) => o.section_type === "policy")?.section).toBe("om_balanced");
  });
  it("flags a hand-made connection or customised stock wan", () => {
    expect(handEdited(settings())).toBe(false);
    const customName = settings({
      mwan3: [{ name: "mine", type: "interface", options: { enabled: "1" } }],
    });
    expect(handEdited(customName)).toBe(true);
    const stockWan = settings({
      mwan3: [
        {
          name: "wan",
          type: "interface",
          options: { enabled: "1", track_ip: "8.8.4.4 8.8.8.8", reliability: "2" },
        },
      ],
    });
    expect(handEdited(stockWan)).toBe(false);
    const customTrack = settings({
      mwan3: [
        {
          name: "wan",
          type: "interface",
          options: { enabled: "1", track_ip: "1.0.0.1 9.9.9.9", reliability: "2" },
        },
      ],
    });
    expect(handEdited(customTrack)).toBe(true);
    const customRel = settings({
      mwan3: [
        {
          name: "wan",
          type: "interface",
          options: { enabled: "1", track_ip: "8.8.8.8", reliability: "3" },
        },
      ],
    });
    expect(handEdited(customRel)).toBe(true);
    const omManaged = settings({
      mwan3: [
        {
          name: "wan",
          type: "interface",
          options: { enabled: "1", track_ip: "1.1.1.1", reliability: "3", om_managed: "1" },
        },
      ],
    });
    expect(handEdited(omManaged)).toBe(false);
  });
  it("hides and cleans up unused stock mwan3 leftovers", () => {
    const s = settings({
      mwan3: [
        { name: "wan", type: "interface", options: { enabled: "1" } },
        { name: "wan6", type: "interface", options: { enabled: "0" } },
        { name: "wanb", type: "interface", options: { enabled: "0" } },
        { name: "wan_only", type: "policy", options: { use_member: "wan_m1_w3" } },
        { name: "default_rule_v4", type: "rule", options: { use_policy: "balanced" } },
        { name: "default_rule_v6", type: "rule", options: { use_policy: "balanced" } },
      ],
    });
    expect(
      isUnusedMwan3StockSection(s, "interface", { name: "wanb", type: "interface", options: [] }),
    ).toBe(true);
    expect(
      isUnusedMwan3StockSection(s, "interface", { name: "wan", type: "interface", options: [] }),
    ).toBe(false);
    expect(
      isUnusedMwan3StockSection(s, "policy", { name: "wan_only", type: "policy", options: [] }),
    ).toBe(true);
    expect(
      isUnusedMwan3StockSection(s, "rule", { name: "default_rule_v6", type: "rule", options: [] }),
    ).toBe(true);
    const ops = buildDualWanOps({ primary: "wan", backup: "wan2", mode: "failover", settings: s });
    const deleted = ops.filter((o) => o.op === "delete_section").map((o) => o.section);
    expect(deleted).toEqual(
      expect.arrayContaining(["wan6", "wanb", "wan_only", "default_rule_v6"]),
    );
  });
  it("gives each line its own route priority", () => {
    const s = settings();
    const ops = buildDualWanOps({
      primary: "wan",
      backup: "wan2",
      mode: "failover",
      newPort: freePorts(s)[2],
      settings: s,
    });
    expect(ops.find((o) => o.config === "network" && o.section === "wan")?.values?.metric).toBe(
      "10",
    );
    expect(ops.find((o) => o.config === "network" && o.section === "wan2")?.values?.metric).toBe(
      "20",
    );
  });
  it("skips edits that change nothing when run again or switched to both", () => {
    const s = settings();
    const first = buildDualWanOps({
      primary: "wan",
      backup: "wan2",
      mode: "failover",
      newPort: freePorts(s)[2],
      settings: s,
    });
    // Pretend the first plan was applied: build the live config from it.
    const live = settings({
      mwan3: first
        .filter((o) => o.config === "mwan3")
        .map((o) => ({ name: o.section ?? "", type: o.section_type, options: o.values ?? {} })),
    });
    const again = buildDualWanOps({
      primary: "wan",
      backup: "wan2",
      mode: "failover",
      settings: live,
    });
    expect(again.filter((o) => o.config === "mwan3")).toEqual([]);
    const both = buildDualWanOps({
      primary: "wan",
      backup: "wan2",
      mode: "balance",
      settings: live,
    });
    const edits = both.filter((o) => o.op === "edit_section");
    for (const o of edits) expect(Object.keys(o.values ?? {}).length).toBeGreaterThan(0);
    expect(both.some((o) => o.section === "om_balanced" && o.op === "add_section")).toBe(true);
  });
});
