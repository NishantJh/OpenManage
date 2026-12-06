import { isApOnlyMode } from "../networkMode";
import type {
  Device,
  FirstContactAddressMode,
  FirstContactDisconnect,
  FirstContactFindResult,
  FirstContactFoundDevice,
  FirstContactPlan,
  NetworkState,
} from "../types";

export const EASY_STEPS = [
  "Copy this line",
  "Cable & run it",
  "Plug into router",
  "Add it",
] as const;

export const EXPECTED_TERMINAL_OUTPUT = "Done. Unplug me and plug me into your router.";
export const FIND_POLL_INTERVAL_MS = 5000;
export const FIND_TIPS_AFTER_SEC = 90;
export const FIND_TIMEOUT_SEC = 300;

export type DisconnectPlan = {
  needsOverlapQuestion: boolean;
  answered: boolean;
  subnetOverlaps: boolean | null;
  showDisconnectWarning: boolean;
  skipDisconnectStep: boolean;
};

/** Gate for the dark AP-only 4-step wizard: requires both ap_only network mode and AE1 plan fields. */
export function isEasyApUnlocked(
  networkState: Pick<NetworkState, "network_mode"> | null | undefined,
  plan: FirstContactPlan | null | undefined,
): boolean {
  return (
    isApOnlyMode(networkState) &&
    Boolean(plan?.setup_run_id) &&
    (plan?.address_mode === "follow" || plan?.address_mode === "static")
  );
}

/** Computes whether the PC must leave the home network before cabling to 192.168.1.1. */
export function computeDisconnectPlan(
  pcNeedsDisconnect: FirstContactDisconnect | undefined,
  overlapAnswer: "yes" | "no" | null,
  secondPortOk: boolean,
): DisconnectPlan {
  const needsOverlapQuestion = !pcNeedsDisconnect || pcNeedsDisconnect === "unknown";
  let subnetOverlaps: boolean | null = null;
  if (pcNeedsDisconnect === "yes") subnetOverlaps = true;
  else if (pcNeedsDisconnect === "no") subnetOverlaps = false;
  else if (overlapAnswer === "yes") subnetOverlaps = true;
  else if (overlapAnswer === "no") subnetOverlaps = false;

  const answered = subnetOverlaps !== null;
  const skipDisconnectStep = subnetOverlaps === false && secondPortOk;
  const showDisconnectWarning = answered && !skipDisconnectStep;

  return {
    needsOverlapQuestion,
    answered,
    subnetOverlaps,
    showDisconnectWarning,
    skipDisconnectStep,
  };
}

/** Builds the single ordered Step 2 checklist based on overlap and spare-port state. */
export function buildStep2Instructions({
  subnetOverlaps,
  secondPortOk,
  way,
}: {
  subnetOverlaps: boolean | null;
  secondPortOk: boolean;
  way: "command" | "web";
}): string[] {
  const steps: string[] = [];
  if (subnetOverlaps) {
    steps.push(
      "Leave your home network on this PC first (turn Wi-Fi off and unplug your home network cable) so it does not clash with 192.168.1.1.",
    );
  } else if (!secondPortOk) {
    steps.push(
      "This PC has one network port, so unplug the cable that connects it to your home network first (and turn Wi-Fi off if it is on).",
    );
  }
  if (!secondPortOk) {
    steps.push(
      "While this PC is cabled to the new device it cannot reach OpenManage if OpenManage runs on another computer. That is fine: the line is already copied, and this page keeps its place. Reconnect in the next step.",
    );
  }

  if (subnetOverlaps === false && secondPortOk) {
    steps.push(
      "Keep your home network connected on this PC, and plug a cable from its spare port into a LAN port on the new device. Do not plug the new device into your router yet.",
    );
  } else {
    steps.push(
      "Connect a cable directly between this PC and a LAN port on the new device. Do not plug the new device into your router yet.",
    );
  }

  if (way === "web") {
    steps.push(
      "Follow the device web-page steps you opened to save the lines and restart the device.",
    );
  } else {
    steps.push(
      "Open a terminal on this PC (Windows: PowerShell. Mac and Linux: Terminal), paste the line you copied, and press Enter.",
    );
    steps.push(
      "If it asks whether to continue connecting, type yes. If it asks for a password, just press Enter.",
    );
  }
  return steps;
}

/** Extracts the OM-AP-xxxxxx temporary hostname from the plan lines or run ID. */
export function extractOmApHostname(plan: FirstContactPlan | null | undefined): string {
  const text = `${plan?.block ?? ""}\n${plan?.ssh_command ?? ""}`;
  const match = text.match(/OM-AP-[A-Za-z0-9]+/);
  if (match) return match[0];
  const rawId = (plan?.setup_run_id ?? "").replace(/[^A-Fa-f0-9]/g, "");
  if (rawId.length >= 6) return `OM-AP-${rawId.slice(0, 6).toLowerCase()}`;
  return "OM-AP-xxxxxx";
}

/** Formats elapsed search seconds as M:SS for the Step 3 live lookup status. */
export function formatElapsed(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  const mins = Math.floor(s / 60);
  const secs = s % 60;
  return `${mins}:${String(secs).padStart(2, "0")}`;
}

/** Filters out candidates the user marked as not theirs. */
export function filterVisibleFound(
  found: FirstContactFoundDevice[],
  ignoredMacs: readonly string[],
): FirstContactFoundDevice[] {
  const skip = new Set(ignoredMacs.map((m) => m.toLowerCase()));
  return found.filter((d) => !skip.has(d.mac.toLowerCase()));
}

export type FindPollDisposition = "poll" | "found" | "need_subnet" | "type_address" | "done_empty";

/** Classifies a POST /api/first-contact/find response for H1/H2 async polling. */
export function classifyFindResult(
  res: FirstContactFindResult | null | undefined,
  ignoredMacs: readonly string[],
): { disposition: FindPollDisposition; visible: FirstContactFoundDevice[] } {
  if (!res) return { disposition: "poll", visible: [] };
  const visible = filterVisibleFound(res.found ?? [], ignoredMacs);
  if (visible.length > 0) return { disposition: "found", visible };
  if (res.fallback === "need_subnet") return { disposition: "need_subnet", visible };
  if (res.fallback === "type_address") return { disposition: "type_address", visible };
  if (res.done) return { disposition: "done_empty", visible };
  return { disposition: "poll", visible };
}

/**
 * The server answers `type_address` between two empty scan passes while it still rescans for
 * FIND_TIMEOUT_SEC; inside that window the wizard keeps polling instead of leaving the search.
 */
export function keepPollingAfterTypeAddress(elapsedSec: number): boolean {
  return elapsedSec < FIND_TIMEOUT_SEC;
}

/** Builds the single-hit confirmation prompt required by Step 4. */
export function formatFoundSentence(d: Pick<FirstContactFoundDevice, "mac" | "address">): string {
  return `Found a new OpenWrt device (MAC ${d.mac}) at ${d.address}. Add it?`;
}

// foundDeviceName prefers the device's own hostname, then the temporary OM-AP name the setup
// line sets, then the model. It never falls back to the address.
export function foundDeviceName(
  d: Pick<FirstContactFoundDevice, "hostname" | "model">,
  plan: FirstContactPlan | null | undefined,
): string {
  if (d.hostname) return d.hostname;
  const planned = extractOmApHostname(plan);
  if (planned && planned !== "OM-AP-xxxxxx") return planned;
  return d.model || "OpenWrt access point";
}

// adoptedDeviceName is the name shown after adopt. The stored name is the address when the
// device reported no hostname, so fall back to the found hostname or model.
export function adoptedDeviceName(
  adopted: {
    device: Pick<Device, "name" | "address">;
    found?: Pick<FirstContactFoundDevice, "hostname" | "model"> | null;
  },
  plan: FirstContactPlan | null | undefined,
): string {
  const name = adopted.device.name;
  if (name && name !== adopted.device.address) return name;
  return foundDeviceName(adopted.found ?? { hostname: "", model: "" }, plan);
}

/** Builds the Expert "Keep this address" router reservation line after adopt. */
export function formatKeepAddressLine(
  device: Pick<Device, "address" | "name">,
  found?: Pick<FirstContactFoundDevice, "mac" | "hostname"> | null,
): string {
  const name = device.name || found?.hostname || "access-point";
  const mac = found?.mac || "";
  return [device.address, name, mac].filter(Boolean).join("\t");
}

export function addressModeSummary(mode: FirstContactAddressMode): string {
  return mode === "follow"
    ? "Follow router (recommended): your router assigns the address and OpenManage finds it again by hardware identity if it moves."
    : "Static address: you pick one fixed address outside your router pool and run the classic 3-step manual check.";
}
