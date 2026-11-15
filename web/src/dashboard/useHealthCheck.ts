import { useState } from "react";
import type { Dispatch, SetStateAction } from "react";
import { apiJSON } from "../api";
import type { Device, HealthResponse } from "../types";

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
    [healthBusy, setHealthBusy] = useState(false);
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
      setNotice(e instanceof Error ? e.message : "Health check failed");
      setHealthDevice(null);
    } finally {
      setHealthBusy(false);
    }
  }
  return {
    healthDevice,
    setHealthDevice,
    healthResult,
    setHealthResult,
    healthBusy,
    runHealthCheck,
  };
}
