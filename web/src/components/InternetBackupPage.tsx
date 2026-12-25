import { useState } from "react";
import type { Device, Role } from "../types";
import { Button, Callout, Card, Select } from "./ui";
import DeviceSettings from "./DeviceSettings";
import { apiJSON } from "../api";

// The Internet backup page (dual WAN, plan.md 29). It reuses Device settings (focus mode), so
// a change goes through the same basket, review, rollback and Undo. Router only.
export default function InternetBackupPage({
  devices,
  role,
  simple = true,
  onAddRouter,
  onRefreshDevices,
}: {
  devices: Device[];
  role: Role;
  simple?: boolean;
  onAddRouter?: () => void;
  onRefreshDevices?: () => Promise<void>;
}) {
  const [saving, setSaving] = useState("");
  const [error, setError] = useState("");
  const [picked, setPicked] = useState("");
  async function markRouter(id: string) {
    setSaving(id);
    setError("");
    try {
      await apiJSON<Device>("/api/devices/" + id, "PATCH", { role: "router" }, "Could not save");
      await onRefreshDevices?.();
      setPicked(id);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save");
    } finally {
      setSaving("");
    }
  }
  const routers = devices.filter((d) => d.role === "router" && d.has_key);
  const deviceId = routers.some((d) => d.id === picked) ? picked : (routers[0]?.id ?? "");

  if (role !== "admin") {
    return (
      <Card title="Dual WAN">
        <p className="muted">Dual WAN is available to administrators.</p>
      </Card>
    );
  }
  const candidates = devices.filter((d) => d.role !== "router" && d.has_key);
  if (routers.length === 0 && candidates.length > 0) {
    return (
      <Card
        title="Which device is your router?"
        subtitle="A backup internet connection lives on the device that connects you to the internet."
      >
        <ul className="plain-list">
          {candidates.map((d) => (
            <li key={d.id} className="tools port-router-row">
              <span>
                {d.name} <span className="muted">· {d.address}</span>
              </span>
              <Button
                busy={saving === d.id}
                variant="primary"
                disabled={saving !== ""}
                onClick={() => markRouter(d.id)}
              >
                {saving === d.id ? "Saving..." : "This is my router"}
              </Button>
            </li>
          ))}
        </ul>
        {error && <Callout tone="warn">{error}</Callout>}
        <p className="muted">
          This only changes how OpenManage labels it. Nothing is written to the device.
        </p>
      </Card>
    );
  }
  if (routers.length === 0) {
    return (
      <Card
        title="Dual WAN needs an OpenWrt router"
        subtitle="It lives on the device that connects you to the internet."
      >
        <p className="muted">Add your OpenWrt router to set up a second internet connection.</p>
        {onAddRouter && (
          <div className="tools">
            <Button variant="primary" onClick={onAddRouter}>
              Add a router
            </Button>
          </div>
        )}
      </Card>
    );
  }
  return (
    <div className="internet-backup-page">
      {routers.length > 1 && (
        <div className="settings-toolbar">
          <Select
            label="Router"
            value={deviceId}
            onChange={setPicked}
            options={routers.map((d) => ({ value: d.id, label: d.name + " · " + d.address }))}
          />
        </div>
      )}
      {!simple && (
        <Callout tone="info">
          Uses the mwan3 package. Each connection is tested by pinging several internet addresses.
          One lost ping never switches the line.
        </Callout>
      )}
      <DeviceSettings
        key={deviceId}
        devices={devices}
        role={role}
        simple={simple}
        onAddRouter={onAddRouter}
        focus="internet-backup"
        initialDeviceId={deviceId}
      />
    </div>
  );
}
