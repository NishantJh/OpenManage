import { useState } from "react";
import type { Dispatch, SetStateAction } from "react";
import { apiJSON } from "../api";
import type { Device, HealthDetail, HealthResponse } from "../types";

export function useHealthCheck({
  setDevices,
  load,
  loadAudit,
  setNotice,
}: {
  setDevices: Dispatch<SetStateAction<Device[]>>;
  load: (silent?: boolean) => Promise<void>;
  loadAudit: () => Promise<void>;
  setNotice: (text: string) => void;
}) {
  const [healthDevice, setHealthDevice] = useState<Device | null>(null),
    [healthResult, setHealthResult] = useState<HealthResponse | null>(null),
    // Kept per device for this tab, so the Overview Health card shows the numbers a check read
    // without asking the device again. Nothing is persisted.
    [healthDetails, setHealthDetails] = useState<Record<string, HealthDetail>>({}),
    [healthBusy, setHealthBusy] = useState(false),
    // Set when a check meets a changed SSH identity; the dialog offers to accept the new key.
    [hostKeyDevice, setHostKeyDevice] = useState<Device | null>(null);
  async function runHealthCheck(d: Device) {
    setHealthDevice(d);
    setHealthResult(null);
    setHealthBusy(true);
    setNotice("");
    try {
      const data = await apiJSON<HealthResponse>(
        "/api/devices/" + d.id + "/health-check",
        "POST",
        undefined,
        "Health check failed",
      );
      setHealthResult(data);
      const detail = data.detail;
      if (detail) setHealthDetails((prev) => ({ ...prev, [d.id]: detail }));
      setDevices((prev) =>
        prev.map((item) =>
          item.id === d.id
            ? { ...item, status: data.status as Device["status"], last_seen_at: data.checked_at }
            : item,
        ),
      );
      void load(true);
      void loadAudit();
    } catch (e) {
      setHealthDevice(null);
      if ((e as { code?: string }).code === "host_key_changed") setHostKeyDevice(d);
      else setNotice(e instanceof Error ? e.message : "Health check failed");
    } finally {
      setHealthBusy(false);
    }
  }
  return {
    healthDevice,
    setHealthDevice,
    healthResult,
    setHealthResult,
    healthDetails,
    healthBusy,
    hostKeyDevice,
    setHostKeyDevice,
    runHealthCheck,
  };
}
