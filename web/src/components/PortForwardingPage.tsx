import { useState } from "react";
import type { Device, Role } from "../types";
import { Button, Callout, Card, Select } from "./ui";
import DeviceSettings from "./DeviceSettings";
import { apiJSON } from "../api";

// The Port forwarding page: every forward on the router, plus the Open a port card. It reuses
// Device settings (focus mode), so a change goes through the same basket, review, rollback
// and Undo. Router only: an AP has no forwards to manage.
export default function PortForwardingPage({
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
  // A device added without saying what it is shows up as an access point. Let the admin
  // mark the one that connects to the internet, right here.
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
  const [picked, setPicked] = useState("");
  const deviceId = routers.some((d) => d.id === picked) ? picked : (routers[0]?.id ?? "");

  if (role !== "admin") {
    return (
      <Card title="Port forwarding">
        <p className="muted">Port forwarding is available to administrators.</p>
      </Card>
    );
  }
  const candidates = devices.filter((d) => d.role !== "router" && d.has_key);
  if (routers.length === 0 && candidates.length > 0) {
    return (
      <Card
        title="Which device is your router?"
        subtitle="Port forwards live on the device that connects you to the internet."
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
        {onAddRouter && (
          <div className="tools">
            <Button variant="ghost" onClick={onAddRouter}>
              Add a router
            </Button>
          </div>
        )}
      </Card>
    );
  }
  if (routers.length === 0) {
    return (
      <Card
        title="Port forwarding needs an OpenWrt router"
        subtitle="Forwards live on the device that connects you to the internet."
      >
        <p className="muted">
          Add your OpenWrt router to open a port for a game server, camera or other device.
        </p>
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
    <div className="port-forwarding-page">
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
          Forwards use the firewall zones this router defines. Ports 22, 80, 443 and the OpenManage
          port ask for an extra confirmation.
        </Callout>
      )}
      <DeviceSettings
        key={deviceId}
        devices={devices}
        role={role}
        simple={simple}
        onAddRouter={onAddRouter}
        focus="port-forwarding"
        initialDeviceId={deviceId}
      />
    </div>
  );
}
