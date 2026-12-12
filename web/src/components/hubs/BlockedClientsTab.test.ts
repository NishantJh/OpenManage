import { describe, expect, it } from "vitest";
import type { DeviceSettings } from "../../types";
import { extractBlockedClients } from "./BlockedClientsTab";

type Opt = { name: string; value: string; secret: boolean };
type Sec = { name: string; type: string; options: Opt[] };

function settings(sections: Sec[]): DeviceSettings {
  return { packages: { firewall: { version: "1", sections } } } as unknown as DeviceSettings;
}

const ipset = (name: string, entries: string): Sec => ({
  name: "set_" + name,
  type: "ipset",
  options: [
    { name: "name", value: name, secret: false },
    { name: "match", value: "mac", secret: false },
    { name: "entry", value: entries, secret: false },
  ],
});

const rule = (name: string, target: string, opts: Opt[] = []): Sec => ({
  name,
  type: "rule",
  options: [{ name: "target", value: target, secret: false }, ...opts],
});

describe("blocked clients", () => {
  it("lists an IP set only when an enabled DROP or REJECT rule uses it", () => {
    const rows = extractBlockedClients(
      settings([
        ipset("blocked", "aa:bb:cc:dd:ee:ff"),
        ipset("unused", "11:22:33:44:55:66"),
        rule("block", "DROP", [{ name: "ipset", value: "blocked", secret: false }]),
        rule("allow", "ACCEPT", [{ name: "ipset", value: "unused", secret: false }]),
      ]),
    );
    expect(rows.map((r) => r.target)).toEqual(["aa:bb:cc:dd:ee:ff", "blocked"]);
  });

  it("skips a disabled DROP rule", () => {
    const rows = extractBlockedClients(
      settings([
        rule("off", "DROP", [
          { name: "src_mac", value: "aa:bb:cc:dd:ee:ff", secret: false },
          { name: "enabled", value: "0", secret: false },
        ]),
        rule("on", "REJECT", [{ name: "src_ip", value: "192.168.1.9", secret: false }]),
      ]),
    );
    expect(rows.map((r) => r.target)).toEqual(["192.168.1.9"]);
  });
});
