import type {
  ConnectionLink,
  Device,
  HealthResponse,
  MeshNodeView,
  MeshPreview,
  MeshView,
  Role,
  WifiClient,
} from "../../types";

export const DEFAULT_ROLLBACK_SECONDS = 300;
export const SIGNAL_PREFER_2G_DBM = -65;
export const SIGNAL_MIN_DBM = -75;

export type LinkSignalStatus = "ok_5g" | "fallback_2g" | "too_weak" | "unknown";

export type LinkSignalVerdict = {
  status: LinkSignalStatus;
  signalDbm: number | null;
  headline: string;
  detail: string;
  refused: boolean;
};

export type DisruptedApInfo = {
  deviceId: string;
  deviceName: string;
  clientCount: number;
  currentChannel?: string;
};

export function wifiLinkGateOpen(view: MeshView | null | undefined): boolean {
  return Boolean(view?.wifi_link_enabled);
}

// A device can join a mesh when the server lists it as a node: an access point, or a router
// with Wi-Fi radios in its stored config. A router with no radio is never listed.
export function isMeshNode(
  device: Pick<Device, "id" | "role">,
  view: MeshView | null | undefined,
): boolean {
  if (view?.nodes?.some((n) => n.device_id === device.id)) return true;
  return device.role === "access_point";
}

export function shouldShowLinkByWifiAction(
  role: Role,
  device: Pick<Device, "id" | "role" | "has_key">,
  view: MeshView | null | undefined,
): boolean {
  return role === "admin" && isMeshNode(device, view) && device.has_key && wifiLinkGateOpen(view);
}

// Why Link by Wi-Fi is not offered for this device, in plain words; null when it is offered
// (or the feature is off server-side, so there is nothing to explain).
export function linkByWifiUnavailableReason(
  role: Role,
  device: Pick<Device, "id" | "role" | "has_key">,
  view: MeshView | null | undefined,
): string | null {
  if (!wifiLinkGateOpen(view) || shouldShowLinkByWifiAction(role, device, view)) return null;
  if (!isMeshNode(device, view))
    return "This device has no Wi-Fi radio, so it cannot link by Wi-Fi.";
  if (!device.has_key)
    return "OpenManage must manage this device first. Finish adding it with its SSH key.";
  return "Only administrators can link a device by Wi-Fi.";
}

export function shouldShowLinkHealthCard(
  device: Pick<Device, "id" | "role">,
  view: MeshView | null | undefined,
): boolean {
  if (!isMeshNode(device, view) || !wifiLinkGateOpen(view)) return false;
  const st = view?.link_health?.status;
  return st === "down" || st === "weak";
}

export function apHasNoCable(
  deviceId: string,
  links?: ConnectionLink[] | null,
  meshView?: MeshView | null,
  hasCableLink?: boolean,
): boolean {
  if (hasCableLink !== undefined) return !hasCableLink;
  const devLinks = (links ?? []).filter(
    (l) => l.child_kind === "device" && l.child_id === deviceId,
  );
  if (devLinks.some((l) => l.medium === "cable" && l.state !== "unknown")) return false;
  if (devLinks.some((l) => l.medium === "wifi_backhaul")) return true;
  const node = meshView?.nodes.find((n) => n.device_id === deviceId);
  if (node?.mesh_section) return true;
  return devLinks.length === 0;
}

export function candidateParentNodes(
  deviceId: string,
  view: MeshView | null | undefined,
): MeshNodeView[] {
  return (view?.nodes ?? []).filter((n) => n.device_id !== deviceId);
}

export function weakestSignalForPair(
  view: MeshView | null | undefined,
  deviceId: string,
  parentId?: string,
): number | null {
  if (!view) return null;
  const signals: number[] = [];
  for (const n of view.nodes) {
    if ((n.device_id === deviceId || n.device_id === parentId) && n.signal_dbm !== undefined) {
      signals.push(n.signal_dbm);
    }
  }
  if (signals.length > 0) return Math.min(...signals);
  if (view.link_health?.signal_dbm !== undefined) return view.link_health.signal_dbm;
  return null;
}

export function classifyLinkSignal(
  view: MeshView | null | undefined,
  deviceId: string,
  parentId?: string,
): LinkSignalVerdict {
  if (!view) {
    return {
      status: "unknown",
      signalDbm: null,
      headline: "Signal not checked yet",
      detail: "Run a signal check from this access point's final spot.",
      refused: false,
    };
  }
  const sig = weakestSignalForPair(view, deviceId, parentId);
  const weakBlocker = view.blockers.find((b) => /too weak/i.test(b) || /-75\s*dBm/i.test(b));
  if (weakBlocker || (sig !== null && sig < SIGNAL_MIN_DBM)) {
    return {
      status: "too_weak",
      signalDbm: sig,
      headline: "Too far, move it or add a cable",
      detail:
        weakBlocker ||
        `Signal (${sig ?? "?"} dBm) is too weak on both 5 GHz and 2.4 GHz (need at least ${SIGNAL_MIN_DBM} dBm). Too far, move it or add a cable.`,
      refused: true,
    };
  }
  const fallbackWarn = view.warnings.find((w) => /2\.4\s*GHz/i.test(w) || /-65\s*dBm/i.test(w));
  if (
    view.suggested_band === "2g" ||
    Boolean(fallbackWarn) ||
    (sig !== null && sig < SIGNAL_PREFER_2G_DBM)
  ) {
    return {
      status: "fallback_2g",
      signalDbm: sig,
      headline: "Link on 2.4 GHz (slower)",
      detail:
        fallbackWarn || "5 GHz signal is too weak here; 2.4 GHz is available as a slower fallback.",
      refused: false,
    };
  }
  if (sig !== null) {
    return {
      status: "ok_5g",
      signalDbm: sig,
      headline: "5 GHz signal looks good",
      detail: `Measured ${sig} dBm (meets ${SIGNAL_PREFER_2G_DBM} dBm or better for 5 GHz).`,
      refused: false,
    };
  }
  return {
    status: "unknown",
    signalDbm: null,
    headline: "Signal not measured yet",
    detail: "Run Check signal from this access point's final spot.",
    refused: false,
  };
}

export function affectedClientDisruption(
  nodes: MeshNodeView[],
  selectedIds: string[],
  band: "5g" | "2g",
  nextChannel: string,
  clients: WifiClient[],
): DisruptedApInfo[] {
  const out: DisruptedApInfo[] = [];
  for (const id of selectedIds) {
    const node = nodes.find((n) => n.device_id === id);
    if (!node) continue;
    const count = clients.filter((c) => c.connected && c.device_id === id).length;
    if (count === 0) continue;
    const changesChannel =
      band === "2g" || (Boolean(node.channel_5g) && node.channel_5g !== nextChannel);
    if (changesChannel) {
      out.push({
        deviceId: id,
        deviceName: node.name,
        clientCount: count,
        currentChannel: node.channel_5g,
      });
    }
  }
  return out;
}

export function buildMeshPreviewPayload(opts: {
  deviceIds: string[];
  meshId: string;
  band: "5g" | "2g";
  channel: string;
}) {
  return {
    device_ids: opts.deviceIds,
    mesh_id: opts.meshId.trim() || "om-mesh",
    band: opts.band,
    channel: opts.channel,
    encryption: "sae",
    // Preview is read-only dry-run validation; pass true so backend validateMeshApply
    // checks band, channel, wpad, and signal without tripping apply-only ack guards.
    cable_connected: true,
    acknowledge_disconnect: true,
  };
}

export function resolveRollbackSeconds(preview?: MeshPreview | null): number {
  return preview?.rollback_seconds && preview.rollback_seconds > 0
    ? preview.rollback_seconds
    : DEFAULT_ROLLBACK_SECONDS;
}

export function formatCountdown(seconds: number): string {
  const safe = Math.max(0, Math.floor(seconds));
  const mins = Math.floor(safe / 60);
  const secs = safe % 60;
  return `${mins}:${String(secs).padStart(2, "0")}`;
}

export function isVerifyReachable(
  health: Pick<HealthResponse, "status"> | null | undefined,
  meshView: MeshView | null | undefined,
): boolean {
  if (!health) return false;
  const reachable = health.status === "online" || health.status === "ok";
  if (!reachable) return false;
  return meshView?.link_health?.status !== "down";
}
