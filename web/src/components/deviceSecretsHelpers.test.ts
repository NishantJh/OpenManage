import { describe, expect, it } from "vitest";
import type { DeviceSettings } from "../types";
import { listSecretTargets, validSecretInput } from "./deviceSecretsHelpers";

const sec = (name: string, type: string, opts: Record<string, string>) => ({
  name,
  type,
  options: Object.entries(opts).map(([n, value]) => ({ name: n, value, secret: true })),
});
const settings = {
  packages: {
    network: {
      version: "v",
      sections: [
        sec("wan", "interface", { proto: "pppoe", password: "x" }),
        sec("lan", "interface", { proto: "static", password: "x" }),
        sec("wg0", "interface", { proto: "wireguard", private_key: "k" }),
      ],
    },
    wireless: {
      version: "v",
      sections: [
        sec("w1", "wifi-iface", { key: "abc", r0kh: "a" }),
        sec("w2", "wifi-iface", { wpa_psk_file: "/f", r1kh: "a" }),
      ],
    },
    snmpd: { version: "v", sections: [sec("@x[0]", "x", { community: "c" })] },
    ddns: { version: "v", sections: [sec("d", "service", { password: "p" })] },
  },
} as unknown as DeviceSettings;

describe("listSecretTargets", () => {
  it("lists only supported options", () => {
    const keys = listSecretTargets(settings).map((t) => t.key);
    expect(keys).toEqual([
      "network|wan|password",
      "network|wg0|private_key",
      "wireless|w1|r0kh",
      "ddns|d|password",
    ]);
  });
  it("flags password re-check and disconnects", () => {
    const t = listSecretTargets(settings);
    expect(t.find((x) => x.option === "private_key")?.needsPassword).toBe(true);
    expect(t.find((x) => x.config === "ddns")?.disconnects).toBe(false);
  });
  it("offers a key card for a new tunnel with no key yet", () => {
    const fresh = {
      packages: {
        network: { version: "v", sections: [sec("wg1", "interface", { proto: "wireguard" })] },
      },
    } as unknown as DeviceSettings;
    expect(listSecretTargets(fresh).map((t) => t.key)).toEqual(["network|wg1|private_key"]);
  });
  it("handles missing settings", () => {
    expect(listSecretTargets(null)).toEqual([]);
  });
});

describe("validSecretInput", () => {
  it("rejects empty and non-printable", () => {
    expect(validSecretInput("ddns", "password", "")).toBe(false);
    expect(validSecretInput("ddns", "password", "é")).toBe(false);
    expect(validSecretInput("ddns", "password", "ok")).toBe(true);
  });
});

describe("looksLikeRouter", () => {
  it("trusts the router role and the device's own wan network", async () => {
    const { looksLikeRouter } = await import("./SettingsPackageCard");
    expect(looksLikeRouter("router", null)).toBe(true);
    expect(looksLikeRouter("access_point", null)).toBe(false);
    const withWan = {
      packages: {
        network: { version: "v", sections: [sec("wan", "interface", { proto: "dhcp" })] },
      },
    } as unknown as DeviceSettings;
    expect(looksLikeRouter("access_point", withWan)).toBe(true);
  });
});
