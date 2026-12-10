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
  const [backupAsk, setBackupAsk] = useState<{ d: Device; msg: string } | null>(null);
  const busyRef = useRef(false);
  const deviceRoute = useDeviceRoute();
  async function remove(d: Device, deleteBackups = false) {
    if (busyRef.current) return;
    busyRef.current = true;
    setBackupAsk(null);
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
        setNotice(e.error || "Could not remove device.");
        return;
      }
      if (r.ok) {
        setDevices((prev) => prev.filter((x) => x.id !== d.id));
        setNotice("Device removed.");
        if (deviceRoute?.id === d.id) navigate("/devices");
        void loadAudit();
      } else setNotice("Could not remove device.");
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Could not remove device.");
    } finally {
      busyRef.current = false;
    }
  }
  return { backupAsk, setBackupAsk, remove };
}
