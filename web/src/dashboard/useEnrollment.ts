import { useState } from "react";
import type { Dispatch, FormEvent, SetStateAction } from "react";
import { apiFetch } from "../api";
import { askAdminPassword } from "../components/AdminPasswordPrompt";
import type { Device } from "../types";

const emptyForm = { username: "root", private_key: "", expected_fingerprint: "" };

export function useEnrollment({
  setDevices,
  loadAudit,
  setNotice,
}: {
  setDevices: Dispatch<SetStateAction<Device[]>>;
  loadAudit: () => Promise<void>;
  setNotice: (text: string) => void;
}) {
  const [enrollingDevice, setEnrollingDevice] = useState<Device | null>(null),
    [enrollForm, setEnrollForm] = useState(emptyForm),
    [enrollSaving, setEnrollSaving] = useState(false),
    [enrollError, setEnrollError] = useState<{ message: string; code?: string } | null>(null);
  function openEnrollment(d: Device) {
    setEnrollForm({ ...emptyForm });
    setEnrollError(null);
    setEnrollingDevice(d);
    setNotice("");
  }
  function closeEnrollment() {
    setEnrollingDevice(null);
    setEnrollError(null);
    setEnrollForm({ ...emptyForm });
  }
  async function enroll(e: FormEvent) {
    e.preventDefault();
    if (!enrollingDevice) return;
    const adminPassword = await askAdminPassword(
      "Giving OpenManage a login for " + enrollingDevice.name + " lets it change the device.",
    );
    if (adminPassword === null) return;
    setEnrollSaving(true);
    setNotice("");
    setEnrollError(null);
    try {
      const r = await apiFetch("/api/devices/" + enrollingDevice.id + "/enroll", "POST", {
        ...enrollForm,
        admin_password: adminPassword,
      });
      const data = await r.json().catch(() => ({}));
      if (!r.ok) {
        setEnrollError({ message: data.error || "SSH enrollment failed", code: data.code });
        return;
      }
      setDevices((prev) =>
        prev.map((d) =>
          d.id === enrollingDevice.id
            ? { ...d, status: "online", last_seen_at: data.updated_at, has_key: true }
            : d,
        ),
      );
      setNotice(
        "SSH authentication verified and credential stored for " + enrollingDevice.name + ".",
      );
      closeEnrollment();
      void loadAudit();
    } catch {
      setEnrollError({
        message: "Could not reach the OpenManage API. Check that the server is running.",
      });
    } finally {
      setEnrollSaving(false);
      setEnrollForm((prev) => ({ ...prev, private_key: "" }));
    }
  }
  return {
    enrollingDevice,
    enrollForm,
    setEnrollForm,
    enrollSaving,
    enrollError,
    openEnrollment,
    closeEnrollment,
    enroll,
  };
}
