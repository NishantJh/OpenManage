import { useState } from "react";
import type { ReactNode } from "react";
import { Info } from "lucide-react";
import type { Device, Role } from "../../types";
import { apiJSON } from "../../api";
import { isApOnlyMode } from "../../networkMode";
import { useOptionalNetworkState } from "../../networkState";
import { Button, Callout, Card, Select } from "../ui";

// Shared router selector for router-scoped task hubs (Internet, Local network DHCP/DNS, Security).
// Picks the single router automatically, shows a Select when more than one router exists, and
// renders a read-only notice with no fields in AP-only mode.
export default function RouterHubShell({
  hubName,
  apOnlyNote,
  devices,
  role,
  onAddRouter,
  onRefreshDevices,
  children,
}: {
  hubName: string;
  apOnlyNote: string;
  devices: Device[];
  role: Role;
  onAddRouter?: () => void;
  onRefreshDevices?: () => Promise<void>;
  children: (router: Device) => ReactNode;
}) {
  const netCtx = useOptionalNetworkState();
  const apOnly = isApOnlyMode(netCtx?.state);
  const routers = devices.filter((d) => d.role === "router" && d.has_key);
  const [picked, setPicked] = useState("");
  const [saving, setSaving] = useState("");
  const [error, setError] = useState("");

  async function markRouter(id: string) {
    setSaving(id);
    setError("");
    try {
      await apiJSON<Device>("/api/devices/" + id, "PATCH", { role: "router" }, "Could not save");
      await onRefreshDevices?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save");
    } finally {
      setSaving("");
    }
  }

  if (apOnly) {
    return (
      <Callout tone="info" icon={<Info size={15} />}>
        <span>{apOnlyNote}</span>
        {role !== "readonly" && onAddRouter && (
          <Button variant="secondary" size="sm" onClick={onAddRouter}>
            Add OpenWrt router
          </Button>
        )}
      </Callout>
    );
  }

  if (role !== "admin") {
    return (
      <Card title={hubName}>
        <p className="muted">{hubName} settings are available to administrators.</p>
      </Card>
    );
  }

  const candidates = devices.filter((d) => d.role !== "router" && d.has_key);
  if (routers.length === 0 && candidates.length > 0) {
    return (
      <Card
        title="Which device is your router?"
        subtitle={`${hubName} settings live on the device that connects you to the internet.`}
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
        title={`${hubName} needs an OpenWrt router`}
        subtitle="These settings live on the device that connects you to the internet."
      >
        <p className="muted">Add your OpenWrt router to view and edit these settings.</p>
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

  const router = routers.find((d) => d.id === picked) ?? routers[0];
  return (
    <div className="ui-page-stack">
      {routers.length > 1 && (
        <div className="settings-toolbar">
          <Select
            label="Router"
            value={router.id}
            onChange={setPicked}
            options={routers.map((d) => ({ value: d.id, label: d.name + " · " + d.address }))}
          />
        </div>
      )}
      {children(router)}
    </div>
  );
}
