import { apiFetch } from "./api";

export const STATE_REFRESHED_EVENT = "openmanage:state-refreshed";

// One meaning for every Refresh button that shows device data: read the devices now, store
// what they say, then the caller re-reads the store (docs/device-data.md 3.4). A device id
// reads that one device; no id reads every enrolled device. Failures are not thrown: a
// read-only user or an offline device still gets the stored data re-read by the caller.
export async function readDevicesNow(deviceId?: string): Promise<boolean> {
  const path = deviceId
    ? "/api/devices/" + encodeURIComponent(deviceId) + "/refresh"
    : "/api/network-state/refresh";
  try {
    const r = await apiFetch(path, "POST");
    if (!r.ok) return false;
    window.dispatchEvent(new Event(STATE_REFRESHED_EVENT));
    return true;
  } catch {
    return false;
  }
}
