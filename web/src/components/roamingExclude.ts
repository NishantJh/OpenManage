import { apiJSON } from "../api";

// Networks the owner never wants roaming added to. Stored on the server; nothing on a device
// changes when this is turned on or off.
export async function setRoamingExcluded(ssid: string, excluded: boolean): Promise<string[]> {
  const r = await apiJSON<{ ssids: string[] }>(
    "/api/wifi/roaming-excluded",
    "PUT",
    { ssid, excluded },
    "Could not save the choice",
  );
  return r.ssids ?? [];
}
