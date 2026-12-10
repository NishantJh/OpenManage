import { useRef, useState } from "react";
import type { Dispatch, SetStateAction } from "react";
import { apiFetch } from "../api";
import { navigate, useDeviceRoute } from "../nav";
import type { Device } from "../types";

export function useRemoveDevice({
  setDevices,
  loadAudit,
  setNotice,
}: {
  setDevices: Dispatch<SetStateAction<Device[]>>;
  loadAudit: () => Promise<void>;
  setNotice: (text: string) => void;
}) {
  const [backupAsk, setBackupAsk] = useState<{ d: Device; msg: string; error?: string } | null>(
    null,
  );
  const busyRef = useRef(false);
  const deviceRoute = useDeviceRoute();
  async function remove(d: Device, deleteBackups = false) {
    if (busyRef.current) return;
    busyRef.current = true;
    if (!deleteBackups) setBackupAsk(null);
    else setBackupAsk((prev) => (prev ? { ...prev, error: undefined } : prev));
    try {
      const r = await apiFetch(
        "/api/devices/" + d.id,
        "DELETE",
        deleteBackups ? { confirm_name: d.name, delete_backups: true } : { confirm_name: d.name },
      );
      if (r.status === 409) {
        const e = await r.json().catch(() => ({ error: "" }));
        if (/backup/.test(e.error || "")) {
          setBackupAsk({ d, msg: e.error });
          return;
        }
        const msg = e.error || "Could not remove device.";
        if (deleteBackups) setBackupAsk((prev) => (prev ? { ...prev, error: msg } : prev));
        else setNotice(msg);
        return;
      }
      if (r.ok) {
        setBackupAsk(null);
        setDevices((prev) => prev.filter((x) => x.id !== d.id));
        setNotice("Device removed.");
        if (deviceRoute?.id === d.id) navigate("/devices");
        void loadAudit();
      } else {
        const msg = "Could not remove device.";
        if (deleteBackups) setBackupAsk((prev) => (prev ? { ...prev, error: msg } : prev));
        else setNotice(msg);
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Could not remove device.";
      if (deleteBackups) setBackupAsk((prev) => (prev ? { ...prev, error: msg } : prev));
      else setNotice(msg);
    } finally {
      busyRef.current = false;
    }
  }
  return { backupAsk, setBackupAsk, remove };
}
