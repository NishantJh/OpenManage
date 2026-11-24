import { useEffect, useRef, useState } from "react";
import { apiFetch } from "../api";
import { useNetworkState } from "../networkState";
import type { Device } from "../types";

// The device list for the whole app (N5). It follows the shared network state snapshot: one
// fetch, one timer and one server cache for every page. The few hooks that edit a list row right
// after their own request (add, enroll, remove, health) still set it directly; the next snapshot
// replaces it with what the store holds. load() asks the provider to read again.
export function useDevices(setNotice: (text: string) => void) {
  const { state, loading: snapLoading, error: snapError, refresh } = useNetworkState();
  const [devices, setDevices] = useState<Device[]>([]);
  const failed = useRef(false);
  useEffect(() => {
    if (state) setDevices(state.devices);
  }, [state]);
  // A snapshot that cannot be read must not leave old "online" dots on screen.
  useEffect(() => {
    if (snapError && !failed.current) {
      setDevices((prev) => prev.map((d) => ({ ...d, status: "unknown" as const })));
    }
    failed.current = Boolean(snapError);
  }, [snapError]);
  const error = snapError
    ? "Could not reach the API. Check that OpenManage and PostgreSQL are running."
    : "";
  async function load(_silent = false) {
    await refresh();
  }
  async function setWifiAbsent(d: Device, absent: boolean) {
    setNotice("");
    try {
      const r = await apiFetch("/api/devices/" + d.id + "/wifi-absent", "PUT", { absent });
      if (!r.ok) {
        const data = await r.json().catch(() => ({}));
        throw Error(data.error || "Could not save the setting");
      }
      setDevices((prev) => prev.map((x) => (x.id === d.id ? { ...x, wifi_absent: absent } : x)));
      void refresh();
      setNotice(
        absent
          ? "Wi-Fi warnings are hidden for " + d.name + "."
          : "Wi-Fi warnings are shown again for " + d.name + ".",
      );
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Could not save the setting");
    }
  }
  return { devices, setDevices, loading: snapLoading, error, load, setWifiAbsent };
}
