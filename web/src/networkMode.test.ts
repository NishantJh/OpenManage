import { describe, expect, it } from "vitest";
import {
  AP_ONLY_REASON_ITEMS,
  FOREIGN_ROUTER_ID,
  ROUTER_CAPABILITIES,
  capabilityAllowed,
  capabilityFor,
  capabilityState,
  foreignRouterNode,
  hasManagedDhcp,
  hasManagedRouter,
  isApOnlyMode,
  networkModeOf,
  routerKindOf,
  routerKindWords,
} from "./networkMode";
import type { RouterCapabilityAction } from "./types";

describe("networkMode derivation and dark gate defaults", () => {
  it("defaults to router mode and unknown router_kind when unset or locked", () => {
    expect(networkModeOf(null)).toBe("router");
    expect(networkModeOf(undefined)).toBe("router");
    expect(networkModeOf({})).toBe("router");
    expect(isApOnlyMode(null)).toBe(false);
    expect(isApOnlyMode({ network_mode: "router" })).toBe(false);
    expect(routerKindOf(null)).toBe("unknown");
    expect(routerKindOf({ router_kind: "openwrt" })).toBe("openwrt");
    expect(routerKindOf({ router_kind: "other" })).toBe("other");
  });

  it("recognises ap_only mode only when snapshot says ap_only", () => {
    expect(networkModeOf({ network_mode: "ap_only" })).toBe("ap_only");
    expect(isApOnlyMode({ network_mode: "ap_only" })).toBe(true);
  });

  it("checks managed router and managed DHCP flags cleanly", () => {
    expect(hasManagedRouter([{ role: "access_point" }])).toBe(false);
    expect(hasManagedRouter([{ role: "router" }, { role: "access_point" }])).toBe(true);

    expect(hasManagedDhcp([{ dhcp_host: true }], { network_mode: "router" })).toBe(true);
    expect(hasManagedDhcp([{ dhcp_host: false }], { network_mode: "router" })).toBe(false);
    expect(hasManagedDhcp([{ dhcp_host: true }], { network_mode: "ap_only" })).toBe(false);
  });
});

describe("router capability table", () => {
  const allActions: RouterCapabilityAction[] = ROUTER_CAPABILITIES.map((c) => c.action);

  it("allows every action in router mode with managed DHCP", () => {
    for (const action of allActions) {
      expect(capabilityAllowed(action, "router", true)).toBe(true);
    }
  });

  it("allows router-only actions in router mode without DHCP, while blocking dhcp actions", () => {
    for (const action of allActions) {
      const cap = capabilityFor(action);
      expect(capabilityAllowed(action, "router", false)).toBe(cap.requires !== "dhcp");
    }
  });

  it("blocks every capability action in ap_only mode", () => {
    for (const action of allActions) {
      expect(capabilityAllowed(action, "ap_only", true)).toBe(false);
      expect(capabilityAllowed(action, "ap_only", false)).toBe(false);
    }
  });

  it("returns capability metadata and distinct reasons for Expert lists", () => {
    const res = capabilityState("preview_vlan_apply", { network_mode: "ap_only" }, [
      { dhcp_host: false },
    ]);
    expect(res.allowed).toBe(false);
    expect(res.mode).toBe("ap_only");
    expect(res.capability.requires).toBe("router");
    expect(res.capability.reason).toContain("OpenWrt");

    const normalizedReasons = AP_ONLY_REASON_ITEMS.map((item) => item.reason.trim().toLowerCase());
    expect(new Set(normalizedReasons).size).toBe(normalizedReasons.length);
  });
});

describe("foreignRouterNode and routerKindWords", () => {
  it("returns null in locked/router mode or whenever a managed router is present", () => {
    expect(foreignRouterNode(null, [{ role: "access_point" }])).toBeNull();
    expect(
      foreignRouterNode({ network_mode: "router", router_kind: "other" }, [
        { role: "access_point" },
      ]),
    ).toBeNull();
    expect(
      foreignRouterNode({ network_mode: "ap_only", router_kind: "other" }, [{ role: "router" }]),
    ).toBeNull();
  });

  it("describes the unmanaged foreign router node in ap_only mode with no router", () => {
    const other = foreignRouterNode({ network_mode: "ap_only", router_kind: "other" }, [
      { role: "access_point" },
    ]);
    expect(other).toMatchObject({
      id: FOREIGN_ROUTER_ID,
      name: "Your router (not managed)",
      shortName: "Your router",
      statusLabel: "Not managed",
      kind: "other",
    });

    const owrt = foreignRouterNode({ network_mode: "ap_only", router_kind: "openwrt" }, [
      { role: "access_point" },
    ]);
    expect(owrt?.sub).toContain("OpenWrt");
  });

  it("formats router kind descriptions", () => {
    expect(routerKindWords("openwrt")).toContain("OpenWrt");
    expect(routerKindWords("other")).toContain("not OpenWrt");
    expect(routerKindWords("unknown")).toContain("not checked");
  });
});
