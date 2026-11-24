import { describe, expect, it } from "vitest";
import type { DeviceOffloadState } from "../types";
import {
  buildOffloadPreviewLines,
  initialOffloadDrafts,
  needsDisconnectAck,
  offloadStatusBadge,
  usageOffloadNote,
  wifiControlMeta,
  wiredControlMeta,
} from "./fasterRoutingHelpers";

const baseSupported: DeviceOffloadState = {
  device_id: "d1",
  device_name: "Main router",
  role: "router",
  offload: {
    known: true,
    chip: "mediatek,mt7986a",
    engines_present: ["flow_offload", "mtk_ppe", "mtk_wed"],
    engine_active: [],
    build_supports: ["flow_offload", "mtk_ppe", "mtk_wed"],
    flow_offloading: false,
    flow_offloading_hw: false,
    wifi_offload: false,
    sqm_active: false,
  },
  recommendation: {
    wired: "recommend_on",
    wifi: "recommend_on",
    reason: "This chip can route wired traffic in hardware.",
    wifi_reason: "This chip can offload Wi-Fi traffic in hardware.",
    tradeoffs: ["Smart queue (SQM) stops shaping offloaded traffic."],
  },
  supports_wired_software: true,
  supports_wired_hardware: true,
  supports_wifi_hardware: false,
  sqm_config_enabled: false,
  usage_tracking_enabled: false,
};

describe("fasterRoutingHelpers", () => {
  it("derives initial drafts and status badges", () => {
    expect(initialOffloadDrafts(baseSupported)).toEqual({ wired: false, wifi: false });
    expect(offloadStatusBadge(baseSupported)).toEqual({ tone: "mute", label: "Off" });

    const active: DeviceOffloadState = {
      ...baseSupported,
      offload: { ...baseSupported.offload, flow_offloading: true, flow_offloading_hw: true },
    };
    expect(initialOffloadDrafts(active)).toEqual({ wired: true, wifi: false });
    expect(offloadStatusBadge(active)).toEqual({ tone: "ok", label: "On" });
  });

  it("blocks enabling when SQM is active", () => {
    const sqm: DeviceOffloadState = {
      ...baseSupported,
      sqm_config_enabled: true,
      recommendation: {
        ...baseSupported.recommendation,
        wired: "recommend_off",
        wifi: "recommend_off",
      },
    };
    expect(offloadStatusBadge(sqm)).toEqual({ tone: "warn", label: "Blocked by SQM" });
    expect(wiredControlMeta(sqm, true).disabled).toBe(true);
    expect(wifiControlMeta(sqm, true).disabled).toBe(true);
  });

  it("disables unsupported or AP wired toggles with plain reasons", () => {
    const ap: DeviceOffloadState = {
      ...baseSupported,
      role: "access_point",
      recommendation: {
        ...baseSupported.recommendation,
        wired: "not_available",
        wifi: "not_available",
        wifi_reason: "Wi-Fi offload is not supported on this board or firmware build.",
        unsupported_reason:
          "This board or firmware build does not support hardware/NSS offload; nothing was changed.",
      },
    };
    expect(offloadStatusBadge(ap)).toEqual({ tone: "mute", label: "Not available" });
    expect(wiredControlMeta(ap, true).disabled).toBe(true);
    expect(wiredControlMeta(ap, true).reason).toContain("access points");
    expect(wifiControlMeta(ap, true).disabled).toBe(true);
  });

  it("requires disconnect acknowledgement only when enabling Wi-Fi offload", () => {
    expect(needsDisconnectAck(baseSupported, false)).toBe(false);
    expect(needsDisconnectAck(baseSupported, true)).toBe(true);
    const alreadyOn: DeviceOffloadState = {
      ...baseSupported,
      offload: { ...baseSupported.offload, wifi_offload: true },
    };
    expect(needsDisconnectAck(alreadyOn, true)).toBe(false);
  });

  it("formats preview diff lines and usage offload note", () => {
    expect(buildOffloadPreviewLines(baseSupported, true, false)).toEqual([
      "firewall.@defaults[0].flow_offloading: 0 → 1",
      "firewall.@defaults[0].flow_offloading_hw: 0 → 1",
    ]);
    expect(usageOffloadNote({ offload_hardware: true }, 20)).toBe(
      " Offloading hides ~80% of per-device traffic.",
    );
    expect(usageOffloadNote({ offload_software: true }, undefined)).toBe(
      " Flow offload is on, so counters may read low.",
    );
    expect(usageOffloadNote({}, 50)).toBe("");
  });
});
