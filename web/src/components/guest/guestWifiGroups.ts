import type { GuestWifiGroupDevice } from "../../types";

// One entry per device and radio section. The QR card counts devices, not radios, and lists
// the radios under each device.
export type GuestDeviceCount = { name: string; radios: number };

export function devicesByRadio(devices: GuestWifiGroupDevice[]): Map<string, GuestDeviceCount> {
  const out = new Map<string, GuestDeviceCount>();
  for (const d of devices) {
    const entry = out.get(d.device_id) ?? { name: d.device_name, radios: 0 };
    entry.radios++;
    out.set(d.device_id, entry);
  }
  return out;
}
