import { useState } from "react";
import { apiFetch } from "../api";
import type { Device } from "../types";

// The device list for the whole app, plus the one change that only edits a list row.
export function useDevices(setNotice: (text: string) => void) {
  const [devices, setDevices] = useState<Device[]>([]),
    [loading, setLoading] = useState(true),
    [error, setError] = useState("");
  async function load(silent = false) {
    if (!silent) setLoading(true);
    setError("");
    try {
      const r = await apiFetch("/api/devices");
      if (!r.ok) throw Error();
      setDevices(await r.json());
    } catch {
      setDevices((prev) => prev.map((d) => ({ ...d, status: "unknown" as const })));
      setError("Could not reach the API. Check that OpenManage and PostgreSQL are running.");
    } finally {
      if (!silent) setLoading(false);
    }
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
      setNotice(
        absent
          ? "Wi-Fi warnings are hidden for " + d.name + "."
          : "Wi-Fi warnings are shown again for " + d.name + ".",
      );
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Could not save the setting");
    }
  }
  return { devices, setDevices, loading, error, load, setWifiAbsent };
}
