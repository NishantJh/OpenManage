import type { DeviceOffloadState } from "../types";
import type { StatusTone } from "./ui";

export function initialOffloadDrafts(state: DeviceOffloadState): {
  wired: boolean;
  wifi: boolean;
} {
  return {
    wired: state.offload.flow_offloading || state.offload.flow_offloading_hw,
    wifi: state.offload.wifi_offload,
  };
}

export function offloadStatusBadge(state: DeviceOffloadState): {
  tone: StatusTone;
  label: string;
} {
  if (state.offload.sqm_active || state.sqm_config_enabled) {
    return { tone: "warn", label: "Blocked by SQM" };
  }
  if (
    state.offload.flow_offloading ||
    state.offload.flow_offloading_hw ||
    state.offload.wifi_offload
  ) {
    return { tone: "ok", label: "On" };
  }
  if (
    state.recommendation.wired === "not_available" &&
    state.recommendation.wifi === "not_available"
  ) {
    return { tone: "mute", label: "Not available" };
  }
  return { tone: "mute", label: "Off" };
}

export function wiredControlMeta(
  state: DeviceOffloadState,
  canEdit: boolean,
): { disabled: boolean; reason: string } {
  const isOn = state.offload.flow_offloading || state.offload.flow_offloading_hw;
  if (!canEdit) {
    return { disabled: true, reason: "Only administrators can change offload settings." };
  }
  if (state.recommendation.wired === "not_available") {
    return {
      disabled: true,
      reason:
        state.role === "access_point"
          ? "Not available on access points (routers only)."
          : state.recommendation.unsupported_reason || state.recommendation.reason,
    };
  }
  if ((state.offload.sqm_active || state.sqm_config_enabled) && !isOn) {
    return {
      disabled: true,
      reason: "Turn off Smart Queue (SQM) before enabling wired offload.",
    };
  }
  if (state.recommendation.wired === "recommend_on") {
    return {
      disabled: false,
      reason: state.supports_wired_hardware
        ? "Recommended on (hardware acceleration available)."
        : "Recommended on (software flow offload available).",
    };
  }
  if (state.recommendation.wired === "recommend_off") {
    return {
      disabled: false,
      reason: "Recommended off while SQM or per-device stats need every packet.",
    };
  }
  return { disabled: false, reason: "" };
}

export function wifiControlMeta(
  state: DeviceOffloadState,
  canEdit: boolean,
): { disabled: boolean; reason: string } {
  if (!canEdit) {
    return { disabled: true, reason: "Only administrators can change offload settings." };
  }
  if (state.recommendation.wifi === "not_available") {
    return {
      disabled: true,
      reason:
        state.recommendation.wifi_reason ||
        "Wi-Fi offload is not supported on this board or firmware build.",
    };
  }
  if ((state.offload.sqm_active || state.sqm_config_enabled) && !state.offload.wifi_offload) {
    return {
      disabled: true,
      reason: "Turn off Smart Queue (SQM) before enabling Wi-Fi offload.",
    };
  }
  return {
    disabled: false,
    reason:
      state.recommendation.wifi_reason ||
      (state.recommendation.wifi === "recommend_on"
        ? "Recommended on for this wireless chip."
        : "Recommended off while SQM or per-device stats need every packet."),
  };
}

export function needsDisconnectAck(state: DeviceOffloadState, draftWifi: boolean): boolean {
  return draftWifi && !state.offload.wifi_offload;
}

export function buildOffloadPreviewLines(
  state: DeviceOffloadState,
  draftWired: boolean,
  draftWifi: boolean,
): string[] {
  const lines: string[] = [];
  const curSW = state.offload.flow_offloading;
  const curHW = state.offload.flow_offloading_hw;
  const wantHW = draftWired && state.supports_wired_hardware;
  if (draftWired !== curSW) {
    lines.push(
      `firewall.@defaults[0].flow_offloading: ${curSW ? "1" : "0"} → ${draftWired ? "1" : "0"}`,
    );
  }
  if (wantHW !== curHW) {
    lines.push(
      `firewall.@defaults[0].flow_offloading_hw: ${curHW ? "1" : "0"} → ${wantHW ? "1" : "0"}`,
    );
  }
  if (draftWifi !== state.offload.wifi_offload) {
    lines.push(
      `Wi-Fi hardware offload: ${state.offload.wifi_offload ? "on" : "off"} → ${draftWifi ? "on" : "off"}`,
    );
  }
  return lines;
}

export function usageOffloadNote(
  usage?: { offload_software?: boolean; offload_hardware?: boolean } | null,
  matchedPercent?: number,
): string {
  if (!usage?.offload_hardware && !usage?.offload_software) return "";
  if (matchedPercent !== undefined) {
    const hidden = Math.max(0, 100 - Math.round(matchedPercent));
    return ` Offloading hides ~${hidden}% of per-device traffic.`;
  }
  return usage.offload_hardware
    ? " Hardware offload is on, so counters may read low."
    : " Flow offload is on, so counters may read low.";
}
