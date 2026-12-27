import { Sparkles } from "lucide-react";
import { FOREIGN_ROUTER_ID, hasManagedRouter, routerKindWords } from "../../networkMode";
import type { Device, Role, RouterKind, WifiClient } from "../../types";
import { Button, DeviceArt, DevicePicker, EmptyState, Skeleton, timeAgo } from "../ui";
import { deviceStatus, firmwarePill, firmwareVersion, newestFirmwareBranch } from "./deviceFilters";
import { findRouterCandidate } from "../setup/routerSetupHelpers";
import DeviceTemp from "../DeviceTemp";

function connectedText(device: Device, clients: WifiClient[]): string {
  if (device.status === "offline")
    return device.last_seen_at ? "Last seen " + timeAgo(device.last_seen_at) : "Offline";
  if (device.status === "unknown") return "Not checked yet";
  const count = clients.filter((c) => c.connected && c.device_id === device.id).length;
  return count ? count + (count === 1 ? " client" : " clients") : "No clients seen";
}

export default function DeviceCards({
  devices,
  visible,
  ready,
  firmwareChecked = true,
  clients,
  loading,
  filterActive,
  onOpen,
  onAdd,
  onAddRouter,
  onShowAll,
  apOnly = false,
  routerKind = "unknown",
  role = "readonly",
  routerSetupUnlocked = false,
  onSetupRouter,
}: {
  devices: Device[];
  visible: Device[];
  ready: Set<string>;
  firmwareChecked?: boolean;
  clients: WifiClient[];
  loading: boolean;
  filterActive: boolean;
  onOpen: (id: string) => void;
  onAdd: () => void;
  onAddRouter?: () => void;
  onShowAll: () => void;
  apOnly?: boolean;
  routerKind?: RouterKind;
  role?: Role;
  routerSetupUnlocked?: boolean;
  onSetupRouter?: (device: Device | null) => void;
}) {
  const showRouterSetup = role === "admin" && routerSetupUnlocked && Boolean(onSetupRouter);
  const routerTarget = showRouterSetup ? findRouterCandidate(devices) : null;
  const newest = newestFirmwareBranch(devices);
  const showUnmanagedRouter = apOnly && !hasManagedRouter(devices) && !filterActive;
  const deviceCards = visible.map((device) => {
    const status = deviceStatus(device);
    const pill = firmwarePill(device, ready, newest, firmwareChecked);
    return {
      id: device.id,
      name: device.name,
      model: device.model,
      address: device.address,
      firmware: firmwareVersion(device.firmware),
      role: device.role,
      status: device.status,
      statusLabel: status.label,
      statusTone: status.tone,
      artState: device.config_drift
        ? ("attention" as const)
        : device.status === "offline"
          ? ("offline" as const)
          : device.status === "online"
            ? ("online" as const)
            : ("attention" as const),
      connected: connectedText(device, clients),
      temperature: device.temperature_c === undefined ? undefined : <DeviceTemp device={device} />,
      firmwarePill: pill,
    };
  });
  const cards = showUnmanagedRouter
    ? [
        {
          id: FOREIGN_ROUTER_ID,
          name: "Main router, not managed",
          model: routerKindWords(routerKind),
          role: "router",
          status: "unmanaged",
          statusLabel: "Not managed",
          statusTone: "mute" as const,
          artState: "unmanaged" as const,
          unmanaged: true,
        },
        ...deviceCards,
      ]
    : deviceCards;
  return (
    <div className="device-cards">
      {loading && devices.length === 0 ? (
        <Skeleton rows={4} label="Loading devices" />
      ) : visible.length === 0 ? (
        <EmptyState
          picture="devices"
          tone="indigo"
          title={
            devices.length === 0
              ? "No devices yet. Add your first OpenWrt router or access point."
              : "No devices match this filter."
          }
          action={
            devices.length === 0 ? (
              showRouterSetup ? (
                <div className="device-setup-actions">
                  <Button variant="primary" icon={<Sparkles size={16} />} onClick={onAdd}>
                    Add device
                  </Button>
                  <Button variant="secondary" onClick={() => onSetupRouter?.(null)}>
                    Set up this router
                  </Button>
                </div>
              ) : (
                <Button variant="primary" icon={<Sparkles size={16} />} onClick={onAdd}>
                  Add device
                </Button>
              )
            ) : filterActive ? (
              <Button onClick={onShowAll}>Show all devices</Button>
            ) : undefined
          }
        />
      ) : (
        <DevicePicker devices={cards} onPick={onOpen} />
      )}
      {devices.length > 0 && (
        <section className="device-setup" aria-labelledby="device-setup-title">
          <span className="device-setup-art" aria-hidden="true">
            <DeviceArt kind="router" size={88} />
          </span>
          <div className="device-setup-text">
            <h2 id="device-setup-title">Got a new router or access point?</h2>
            <p>
              Plug it in. OpenManage finds it, asks up to five plain questions and sets it up to
              match your network.
            </p>
          </div>
          <div className="device-setup-actions">
            <Button variant="primary" icon={<Sparkles size={16} />} onClick={onAdd}>
              Set up a new device
            </Button>
            {apOnly && !hasManagedRouter(devices) && onAddRouter && (
              <Button variant="secondary" onClick={onAddRouter}>
                Add an OpenWrt router
              </Button>
            )}
            {showRouterSetup && (
              <Button variant="secondary" onClick={() => onSetupRouter?.(routerTarget)}>
                Set up this router
              </Button>
            )}
          </div>
        </section>
      )}
    </div>
  );
}
