import { useEffect, useRef } from "react";
import { apiJSON } from "../api";

const changed = "om-roaming-excluded";

// Networks the owner never wants roaming added to. Stored on the server; nothing on a device
// changes when this is turned on or off.
export async function setRoamingExcluded(ssid: string, excluded: boolean): Promise<string[]> {
  const r = await apiJSON<{ ssids: string[] }>(
    "/api/wifi/roaming-excluded",
    "PUT",
    { ssid, excluded },
    "Could not save the choice",
  );
  window.dispatchEvent(new Event(changed));
  return r.ssids ?? [];
}

// Lists built from the choice read their data again when it changes, so a finding for a
// network just marked does not stay on screen.
export function useRoamingExcludedChange(reload: () => void) {
  const latest = useRef(reload);
  latest.current = reload;
  useEffect(() => {
    const run = () => latest.current();
    window.addEventListener(changed, run);
    return () => window.removeEventListener(changed, run);
  }, []);
}
