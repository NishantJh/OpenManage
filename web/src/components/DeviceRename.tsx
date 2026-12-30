import { useState } from "react";
import { Pencil } from "lucide-react";
import { Button, TextInput } from "./ui";
import { apiJSON } from "../api";
import type { Device } from "../types";

// Renames the device in OpenManage only (our own record, nothing is written to the device), so it
// works even when no configuration has been read yet.
export default function DeviceRename({
  device,
  onChanged,
}: {
  device: Device;
  onChanged: () => void;
}) {
  const [open, setOpen] = useState(false),
    [name, setName] = useState(device.name),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function save() {
    setBusy(true);
    setError("");
    try {
      await apiJSON<Device>(
        "/api/devices/" + device.id,
        "PATCH",
        { name: name.trim() },
        "Could not rename the device",
      );
      setOpen(false);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not rename the device");
    } finally {
      setBusy(false);
    }
  }
  if (!open)
    return (
      <Button
        size="sm"
        variant="ghost"
        ariaLabel="Rename this device"
        onClick={() => {
          setName(device.name);
          setError("");
          setOpen(true);
        }}
      >
        <Pencil size={14} /> Rename
      </Button>
    );
  return (
    <form
      className="ui-device-rename"
      onSubmit={(e) => {
        e.preventDefault();
        if (name.trim()) void save();
      }}
    >
      <TextInput
        autoFocus
        required
        value={name}
        onChange={setName}
        maxLength={128}
        ariaLabel="Device name (what you want to call it)"
      />
      <Button
        busy={busy}
        size="sm"
        type="submit"
        disabled={busy || !name.trim() || name.trim() === device.name}
      >
        {busy ? "Saving…" : "Save name"}
      </Button>
      <Button size="sm" variant="secondary" disabled={busy} onClick={() => setOpen(false)}>
        Cancel
      </Button>
      {!name.trim() && !error && (
        <span className="health-error" role="alert">
          Give the device a name to save it.
        </span>
      )}
      {error && (
        <span className="health-error" role="alert">
          {error}
        </span>
      )}
    </form>
  );
}
