import { describe, expect, it } from "vitest";
import {
  WIZARD_STEPS,
  buildPlanPayload,
  buildSsidPreviewPayload,
  canAdvanceWizardStep,
  hasBlockingFinding,
  presetPlainDescription,
  sanitizeVlanInterfaceName,
} from "./vlanWizardHelpers";
import type { NetworkPlan } from "../../types";

describe("vlanWizardHelpers", () => {
  it("sanitizes human-typed network names into valid UCI interface IDs", () => {
    expect(sanitizeVlanInterfaceName("Guest-Wifi")).toBe("guest_wifi");
    expect(sanitizeVlanInterfaceName("  guest-wifi  ")).toBe("guest_wifi");
    expect(sanitizeVlanInterfaceName("lan")).toBe("");
    expect(sanitizeVlanInterfaceName("wan")).toBe("");
    expect(sanitizeVlanInterfaceName("123-iot")).toBe("iot");
  });

  it("defines 7 plain-word wizard steps", () => {
    expect(WIZARD_STEPS).toHaveLength(7);
    for (const s of WIZARD_STEPS) {
      expect(s.toLowerCase()).not.toContain("uci");
      expect(s.toLowerCase()).not.toContain("bridge-vlan");
    }
  });

  it("includes V6 access ports and disconnect ack in plan payload only when chosen", () => {
    const basic = buildPlanPayload({
      preset: "guest",
      name: "",
      vlanID: "",
      subnet: "",
      internet: false,
      lanReach: false,
      lanReaches: false,
      homeAssistantIP: "",
      nvrIP: "",
      nvrPorts: "",
      accessPorts: [],
      acknowledgeDisconnect: false,
    });
    expect(basic).toEqual({ preset: "guest" });

    const withPorts = buildPlanPayload({
      preset: "cameras",
      name: "cams",
      vlanID: "40",
      subnet: "192.168.40.0/24",
      internet: false,
      lanReach: false,
      lanReaches: true,
      homeAssistantIP: "",
      nvrIP: "192.168.1.50",
      nvrPorts: "554",
      accessPorts: ["lan2", "lan3"],
      acknowledgeDisconnect: true,
    });
    expect(withPorts.access_ports).toEqual(["lan2", "lan3"]);
    expect(withPorts.acknowledge_disconnect).toBe(true);
    expect(withPorts.vlan_id).toBe(40);
  });

  it("builds V5b router-only and V7 move-existing SSID payloads with required ack", () => {
    const missingAck = buildSsidPreviewPayload({
      targetKind: "router",
      apApplyID: "",
      routerApplyID: "9",
      mode: "move",
      existingSection: "default_radio0",
      ssid: "",
      passphrase: "",
      acknowledgeReconnect: false,
    });
    expect(missingAck.ok).toBe(false);

    const moveRouter = buildSsidPreviewPayload({
      targetKind: "router",
      apApplyID: "",
      routerApplyID: "9",
      mode: "move",
      existingSection: "default_radio0",
      ssid: "",
      passphrase: "",
      acknowledgeReconnect: true,
    });
    expect(moveRouter).toEqual({
      ok: true,
      body: {
        mode: "move",
        router_apply_id: 9,
        existing_section: "default_radio0",
        acknowledge_reconnect: true,
      },
    });

    const moveBySsid = buildSsidPreviewPayload({
      targetKind: "router",
      apApplyID: "",
      routerApplyID: "9",
      mode: "move",
      existingSection: "",
      existingSsid: "Guest-Wifi",
      ssid: "",
      passphrase: "",
      acknowledgeReconnect: true,
    });
    expect(moveBySsid).toEqual({
      ok: true,
      body: {
        mode: "move",
        router_apply_id: 9,
        ssid: "Guest-Wifi",
        acknowledge_reconnect: true,
      },
    });
  });

  it("gates wizard step progression on blockers and router apply", () => {
    const cleanPlan: NetworkPlan = {
      preset: "guest",
      name: "guest",
      vlan_id: 20,
      subnet: "192.168.20.0/24",
      gateway: "192.168.20.1",
      auto_id: true,
      auto_subnet: true,
      read_only: true,
      checked_at: "2026-11-24T00:00:00Z",
      findings: [],
      devices: [],
      switches: [],
    };
    const blockedPlan: NetworkPlan = {
      ...cleanPlan,
      findings: [{ severity: "blocker", code: "subnet_clash", text: "overlap" }],
    };
    expect(hasBlockingFinding(blockedPlan)).toBe(true);
    expect(
      canAdvanceWizardStep(2, {
        plan: blockedPlan,
        routerApply: null,
        apDevices: [],
        apApplies: [],
        ssidApplies: [],
      }),
    ).toBe(false);
    expect(
      canAdvanceWizardStep(2, {
        plan: cleanPlan,
        routerApply: null,
        apDevices: [],
        apApplies: [],
        ssidApplies: [],
      }),
    ).toBe(true);
    expect(
      canAdvanceWizardStep(4, {
        plan: cleanPlan,
        routerApply: null,
        apDevices: [],
        apApplies: [],
        ssidApplies: [],
      }),
    ).toBe(false);
    expect(presetPlainDescription("guest")).toContain("Visitors");
  });
});
