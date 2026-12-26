import { useEffect, useState } from "react";
import type { Device, DeviceSettings, Role } from "../../types";
import { apiJSON } from "../../api";
import { offFeatures, type OffFeature } from "./offFeatures";

const NONE: ReadonlySet<OffFeature> = new Set();

// useOffFeatures reads the stored settings of every router and returns the features that are
// off on all of them. `refresh` changes (a tab switch) re-read, so a new setup drops the label.
export function useOffFeatures(devices: Device[], role: Role, refresh: string) {
  const ids = devices
    .filter((d) => d.role === "router" && d.has_key)
    .map((d) => d.id)
    .join(",");
  const [off, setOff] = useState(NONE);
  useEffect(() => {
    if (role !== "admin" || !ids) return;
    let live = true;
    Promise.all(
      ids
        .split(",")
        .map((id) => apiJSON<DeviceSettings>("/api/devices/" + id + "/settings", "GET")),
    )
      .then((all) => {
        const sets = all.map(offFeatures);
        if (live) setOff(new Set([...sets[0]].filter((f) => sets.every((s) => s.has(f)))));
      })
      .catch(() => {
        if (live) setOff(NONE);
      });
    return () => {
      live = false;
    };
  }, [ids, role, refresh]);
  return off;
}
