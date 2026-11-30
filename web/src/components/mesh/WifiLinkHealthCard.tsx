import { Wifi } from "lucide-react";
import type { Device, MeshView, Role } from "../../types";
import { Button, Card, Disclosure, SignalBars, StatusPill } from "../ui";
import { shouldShowLinkHealthCard } from "./wifiLinkHelpers";

export type WifiLinkHealthCardProps = {
  device: Pick<Device, "id" | "name" | "role" | "has_key">;
  role: Role;
  meshView: MeshView | null | undefined;
  onOpenFlow?: () => void;
};

// Step 4 of OB6: shown on an AP device page when the OB6 gate is open and stored
// link_health reports "down" (peer dropped) or "weak" (signal below -75 dBm).
export default function WifiLinkHealthCard({
  device,
  role,
  meshView,
  onOpenFlow,
}: WifiLinkHealthCardProps) {
  if (!shouldShowLinkHealthCard(device, meshView)) return null;
  const health = meshView?.link_health;
  if (!health) return null;

  const isDown = health.status === "down";
  const node = meshView?.nodes.find((n) => n.device_id === device.id);
  const signalDbm = node?.signal_dbm ?? health.signal_dbm;
  const peers = node ? node.mesh_peers : health.peers;
  const canOpen = role === "admin" && device.has_key && Boolean(onOpenFlow);

  return (
    <Card
      icon={<Wifi size={16} aria-hidden="true" />}
      tone={isDown ? "red" : "amber"}
      title="Wi-Fi link health"
      subtitle={isDown ? "The wireless link dropped." : "The wireless signal is weak."}
      action={
        <StatusPill tone={isDown ? "bad" : "warn"}>
          {isDown ? "Link down" : "Weak signal"}
        </StatusPill>
      }
    >
      <div className="ui-stack">
        <p>{health.detail}</p>
        <div className="wifi-link-health-stats">
          <span className="wifi-link-health-stat">
            <span className="muted">Signal</span>
            <span className="wifi-link-signal">
              <SignalBars dbm={signalDbm ?? null} />
              <b className="num">{signalDbm !== undefined ? `${signalDbm} dBm` : "—"}</b>
            </span>
          </span>
          <span className="wifi-link-health-stat">
            <span className="muted">Link peers</span>
            <b className="num">{peers}</b>
          </span>
        </div>
        <p className="muted">
          Move this access point closer or use a cable if you can (signal below -75 dBm can drop).
        </p>
        {canOpen && (
          <div className="ui-inline-actions">
            <Button size="sm" onClick={onOpenFlow}>
              Check link
            </Button>
          </div>
        )}
        <Disclosure title="Details">
          <div className="ui-stack">
            <p className="muted">
              802.11s WPA3-SAE mesh health from stored probes
              {node?.mesh_id ? ` · Mesh ID ${node.mesh_id}` : ""}
              {node ? ` · STP ${node.stp ? "on" : "off"}` : ""}
              {node?.wpad_package ? ` · ${node.wpad_package}` : ""}.
            </p>
          </div>
        </Disclosure>
      </div>
    </Card>
  );
}
