import { useState } from "react";
import type { Dispatch, FormEvent, SetStateAction } from "react";
import { apiJSON } from "../api";
import type { Device } from "../types";
import type { DeviceForm } from "../components/AddDeviceModal";

const emptyForm: DeviceForm = { name: "", address: "", model: "", firmware: "" };

// The manual "add a device" form (the advanced path of the setup wizard).
export function useAddDevice({
  setDevices,
  loadAudit,
  setNotice,
}: {
  setDevices: Dispatch<SetStateAction<Device[]>>;
  loadAudit: () => Promise<void>;
  setNotice: (text: string) => void;
}) {
  const [showAdd, setShowAddRaw] = useState(false),
    [form, setForm] = useState<DeviceForm>(emptyForm),
    [saving, setSaving] = useState(false),
    [addError, setAddError] = useState(""),
    [radiusShown, setRadiusShown] = useState<{ device: Device; secret: string } | null>(null);
  function setShowAdd(open: boolean) {
    setAddError("");
    setShowAddRaw(open);
  }
  async function add(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setAddError("");
    setNotice("");
    try {
      const { radius, ...body } = form;
      const data = await apiJSON<Device>("/api/devices", "POST", body, "Could not add device");
      setDevices((prev) => [data, ...prev]);
      setForm(emptyForm);
      setShowAddRaw(false);
      setNotice("Device added to inventory.");
      void loadAudit();
      if (radius) {
        try {
          const sec = await apiJSON<{ secret: string }>(
            "/api/devices/" + data.id + "/radius-secret",
            "POST",
            undefined,
            "Could not create the RADIUS secret",
          );
          setRadiusShown({ device: data, secret: sec.secret });
        } catch {
          setNotice(
            "Added " +
              data.name +
              ", but the RADIUS secret could not be created. Create it on the Configuration page.",
          );
        }
      }
    } catch (e) {
      setAddError(e instanceof Error ? e.message : "Could not add device");
    } finally {
      setSaving(false);
    }
  }
  return { showAdd, setShowAdd, form, setForm, saving, addError, radiusShown, setRadiusShown, add };
}
