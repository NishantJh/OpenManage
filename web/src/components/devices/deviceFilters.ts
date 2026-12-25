import type { AttentionItem, Device } from "../../types";

// Devices list (UX5): the same chip filters and view choice in Cards and Table.
export type DeviceChip = "all" | "online" | "needs" | "update";
export type DevicesView = "cards" | "table";

export const deviceChips: { key: DeviceChip; label: string }[] = [
  { key: "all", label: "All" },
  { key: "online", label: "Online" },
  { key: "needs", label: "Needs you" },
  { key: "update", label: "Update ready" },
];

export const statusText: Record<Device["status"], string> = {
  online: "Online",
  offline: "Offline",
  degraded: "Degraded",
  unknown: "Not checked yet",
};
export const statusTone: Record<Device["status"], "ok" | "bad" | "warn" | "mute"> = {
  online: "ok",
  offline: "bad",
  degraded: "warn",
  unknown: "mute",
};

// One status pill per device: a change made outside OpenManage outranks the live status.
export function deviceStatus(device: Device): {
  label: string;
  tone: "ok" | "bad" | "warn" | "mute";
} {
  if (device.config_drift) return { label: "Changed", tone: "warn" };
  return { label: statusText[device.status], tone: statusTone[device.status] };
}

// Devices that need the user: the ones the attention feed names (every source but setup hints)
// plus any that are offline, degraded or changed. The sidebar badge, the chip and the tile all
// use this one set, so they always show the same number.
export function needsYouIds(devices: Device[], items: AttentionItem[]): Set<string> {
  const ids = new Set(
    devices
      .filter((d) => d.status === "offline" || d.status === "degraded" || d.config_drift)
      .map((d) => d.id),
  );
  // Some items name a device without its id (advisor items), so a name resolves to an id.
  const idByName = new Map(devices.map((d) => [d.name, d.id]));
  for (const item of items) {
    if (item.source === "setup") continue;
    for (const d of item.devices ?? []) {
      const id = d.id || idByName.get(d.name);
      if (id && devices.some((x) => x.id === id)) ids.add(id);
    }
  }
  return ids;
}

// The attention items already know which devices have a newer release (source "firmware").
export function updateReadyIds(items: AttentionItem[]): Set<string> {
  const ids = new Set<string>();
  for (const item of items)
    if (item.source === "firmware")
      for (const device of item.devices ?? []) if (device.id) ids.add(device.id);
  return ids;
}

export function chipCounts(
  devices: Device[],
  ready: Set<string>,
  needs: Set<string>,
): Record<DeviceChip, number> {
  return {
    all: devices.length,
    online: devices.filter((d) => d.status === "online").length,
    needs: devices.filter((d) => needs.has(d.id)).length,
    update: devices.filter((d) => ready.has(d.id)).length,
  };
}

export function filterByChip(
  devices: Device[],
  chip: DeviceChip,
  ready: Set<string>,
  needs: Set<string>,
): Device[] {
  if (chip === "all") return devices;
  if (chip === "online") return devices.filter((d) => d.status === "online");
  if (chip === "needs") return devices.filter((d) => needs.has(d.id));
  return devices.filter((d) => ready.has(d.id));
}

// `?view=` wins; otherwise Cards on a phone and Table on a wide screen.
export function parseDevicesView(search: string, narrow: boolean): DevicesView {
  const view = new URLSearchParams(search).get("view");
  if (view === "cards" || view === "table") return view;
  return narrow ? "cards" : "table";
}

// "OpenWrt 24.10.4" and "24.10.4" both read as the 24.10 branch.
export function firmwareBranch(firmware: string): [number, number] | null {
  const match = firmware.match(/\b(\d+)\.(\d+)\b/);
  return match ? [Number(match[1]), Number(match[2])] : null;
}

export function newestFirmwareBranch(devices: Device[]): [number, number] | null {
  let newest: [number, number] | null = null;
  for (const device of devices) {
    const branch = firmwareBranch(device.firmware);
    if (!branch) continue;
    if (!newest || branch[0] > newest[0] || (branch[0] === newest[0] && branch[1] > newest[1]))
      newest = branch;
  }
  return newest;
}

// Cards show the bare version ("24.10.4"), as the mockup does; the table keeps the full string.
export function firmwareVersion(firmware: string): string {
  return firmware.replace(/^OpenWrt\s+/i, "");
}

// One small pill for the firmware fact: the store's update notice wins, then the release branch.
export function firmwarePill(
  device: Device,
  ready: Set<string>,
  newest: [number, number] | null,
  checked = true,
): { label: string; tone: "ok" | "warn" | "info" | "mute" } {
  if (ready.has(device.id)) return { label: "Update ready", tone: "info" };
  const branch = firmwareBranch(device.firmware);
  if (!branch) return { label: "Not checked", tone: "mute" };
  if (/\bSNAPSHOT\b/.test(device.firmware)) return { label: "Snapshot", tone: "mute" };
  if (newest && (branch[0] < newest[0] || (branch[0] === newest[0] && branch[1] < newest[1])))
    return { label: "Old", tone: "warn" };
  // "Latest" is only true after a comparison with the release list.
  if (!checked) return { label: "Not checked", tone: "mute" };
  return { label: "Latest", tone: "ok" };
}
