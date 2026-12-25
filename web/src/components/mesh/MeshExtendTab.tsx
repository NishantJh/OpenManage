import { useEffect, useState } from "react";
import { Cable, Network, Radio, Router, Wifi } from "lucide-react";
import type { Device, RoamingReport, Role } from "../../types";
import { navigate } from "../../nav";
import {
  Button,
  Callout,
  Card,
  DataTable,
  KpiTile,
  Select,
  StatusPill,
  WidgetBoundary,
} from "../ui";
import MeshGroupsCard from "./MeshGroupsCard";
import WifiLinkFlow from "./WifiLinkFlow";
import { HubTabHeader, LuciFold } from "../hubs/HubTabChrome";
import { fetchMeshGroups } from "./meshGroupViewHelpers";
import type { MeshGroupList, MeshGroupMemberView } from "./meshGroupTypes";

type DeviceMode = "router" | "cable_ap" | "extender";

function modeOf(device: Device, member?: MeshGroupMemberView): DeviceMode {
  if (device.role === "router") return "router";
  if (member?.backhaul === "wifi") return "extender";
  return "cable_ap";
}

export default function MeshExtendTab({
  devices,
  role,
  simple,
  report,
  onAddDevice,
  onOpenRoaming,
  onChanged,
}: {
  devices: Device[];
  role: Role;
  simple: boolean;
  report: RoamingReport | null;
  onAddDevice?: () => void;
  onOpenRoaming: () => void;
  onChanged: () => void;
}) {
  const isAdmin = role === "admin";
  const [meshList, setMeshList] = useState<MeshGroupList | null>(null);
  const [pickedId, setPickedId] = useState("");
  const [linkFlowDevice, setLinkFlowDevice] = useState<Device | null>(null);

  useEffect(() => {
    let alive = true;
    void fetchMeshGroups()
      .then((data) => {
        if (alive) setMeshList(data);
      })
      .catch(() => {
        if (alive) setMeshList(null);
      });
    return () => {
      alive = false;
    };
  }, [devices]);

  const wifiDevices = devices.filter((d) => !d.wifi_absent);
  const memberByDevice = new Map<string, MeshGroupMemberView>();
  let cableCount = 0;
  let wifiBackhaulCount = 0;
  let weakestDbm: number | null = null;
  let weakestName = "";

  for (const g of meshList?.groups ?? []) {
    for (const m of g.members) {
      memberByDevice.set(m.device_id, m);
      if (m.backhaul === "wifi") wifiBackhaulCount++;
      else cableCount++;
      if (m.link_health?.signal_dbm !== undefined) {
        if (weakestDbm === null || m.link_health.signal_dbm < weakestDbm) {
          weakestDbm = m.link_health.signal_dbm;
          weakestName = m.device_name;
        }
      }
    }
  }

  const activeDevice =
    wifiDevices.find((d) => d.id === pickedId) ??
    wifiDevices.find((d) => d.role !== "router") ??
    wifiDevices[0] ??
    null;
  const activeMode = activeDevice
    ? modeOf(activeDevice, memberByDevice.get(activeDevice.id))
    : "cable_ap";
  const linkCandidate = wifiDevices.find((d) => d.role !== "router" && d.has_key) ?? null;

  const extendCard = (
    <Card
      icon={<Wifi size={16} />}
      tone="violet"
      title="Extend Wi-Fi to a room"
      subtitle="Add another OpenWrt access point by Wi-Fi or cable to cover a weak room."
    >
      <div className="tools">
        <Button
          variant="primary"
          onClick={() => {
            const preferred =
              activeDevice?.role === "access_point" && activeDevice.has_key
                ? activeDevice
                : linkCandidate;
            if (isAdmin && preferred) setLinkFlowDevice(preferred);
            else if (onAddDevice) onAddDevice();
            else navigate("/devices");
          }}
        >
          Extend Wi-Fi
        </Button>
        <Button
          variant="secondary"
          onClick={() => {
            if (onAddDevice) onAddDevice();
            else navigate("/devices");
          }}
        >
          Use a cable instead
        </Button>
      </div>
    </Card>
  );

  const modeOptions: {
    key: DeviceMode;
    title: string;
    desc: string;
    actionLabel: string;
    onAction: () => void;
  }[] = [
    {
      key: "router",
      title: "Main router",
      desc: "Connects directly to your internet provider and hands out addresses.",
      actionLabel: "Open device setup",
      onAction: () => activeDevice && navigate("/devices/" + activeDevice.id),
    },
    {
      key: "cable_ap",
      title: "Cable access point",
      desc: "Plugs into your router or switch with an Ethernet cable for full speed.",
      actionLabel: "Open device setup",
      onAction: () => activeDevice && navigate("/devices/" + activeDevice.id),
    },
    {
      key: "extender",
      title: "Wireless extender",
      desc: "Links to another access point over Wi-Fi when you cannot run a cable.",
      actionLabel: isAdmin && activeDevice?.has_key ? "Link by Wi-Fi" : "Open device",
      onAction: () => {
        if (!activeDevice) return;
        if (isAdmin && activeDevice.has_key) setLinkFlowDevice(activeDevice);
        else navigate("/devices/" + activeDevice.id);
      },
    },
  ];

  const modeCard = (
    <Card
      icon={<Router size={16} />}
      tone="indigo"
      title="Device role and mode"
      subtitle="See how a device joins your Wi-Fi network, or switch it using a guided flow."
    >
      {activeDevice ? (
        <div className="ui-stack">
          {wifiDevices.length > 1 && (
            <Select
              label="Device"
              value={activeDevice.id}
              onChange={setPickedId}
              options={wifiDevices.map((d) => ({
                value: d.id,
                label: `${d.name} · ${d.address}`,
              }))}
            />
          )}
          <div className="ui-grid">
            {modeOptions.map((opt) => {
              const current = opt.key === activeMode;
              const blockedExtender = opt.key === "extender" && activeDevice.role === "router";
              return (
                <Card key={opt.key} title={opt.title} tone={current ? "violet" : "gray"}>
                  <div className="ui-stack">
                    {current && <StatusPill tone="ok">Current mode</StatusPill>}
                    <p className="muted">{opt.desc}</p>
                    {!current && !blockedExtender && (
                      <Button variant="secondary" size="sm" onClick={opt.onAction}>
                        {opt.actionLabel}
                      </Button>
                    )}
                  </div>
                </Card>
              );
            })}
          </div>
          <Callout tone="info">
            Every mode change shows a preview first, warns before reconnecting, and undoes itself in
            60 seconds if contact is lost.
          </Callout>
        </div>
      ) : (
        <p className="muted">Add a Wi-Fi device to view or change its mode.</p>
      )}
    </Card>
  );

  const apListCard = (
    <Card
      icon={<Network size={16} />}
      tone="indigo"
      title="Access points"
      subtitle="Every Wi-Fi device on your network and how it connects upstream."
    >
      <DataTable
        rows={wifiDevices}
        rowKey={(d) => d.id}
        empty="No Wi-Fi access points added yet."
        onRowClick={(d) => navigate("/devices/" + d.id)}
        columns={[
          { key: "name", label: "Device", render: (d) => d.name },
          {
            key: "role",
            label: "Role",
            render: (d) => (
              <StatusPill tone={d.role === "router" ? "info" : "ok"}>
                {d.role === "router" ? "Main router" : "Access point"}
              </StatusPill>
            ),
          },
          {
            key: "link",
            label: "Link",
            render: (d) => {
              const m = memberByDevice.get(d.id);
              if (d.role === "router") return "Main router";
              if (m?.backhaul === "wifi") return "Wi-Fi backhaul";
              return "Cable";
            },
          },
          ...(!simple
            ? [
                {
                  key: "signal",
                  label: "Signal to parent",
                  render: (d: Device) => {
                    const m = memberByDevice.get(d.id);
                    return m?.link_health?.signal_dbm !== undefined
                      ? `${m.link_health.signal_dbm} dBm`
                      : "—";
                  },
                },
                {
                  key: "status",
                  label: "Status",
                  render: (d: Device) => (
                    <StatusPill tone={d.status === "online" ? "ok" : "warn"}>
                      {d.status === "online" ? "Online" : "Offline"}
                    </StatusPill>
                  ),
                },
              ]
            : []),
        ]}
      />
    </Card>
  );

  const roamingCount = report?.networks.length ?? 0;
  const roamingIssues =
    report?.networks.filter((n) => !n.excluded && n.issues.length > 0).length ?? 0;

  return (
    <div className="ui-page-stack">
      <HubTabHeader
        title="Mesh & extend"
        purpose="Extend Wi-Fi to weak rooms, check backhaul links, and manage access point roles."
      />
      <div className="ui-kpi-grid">
        <KpiTile
          icon={<Wifi size={18} />}
          tone="violet"
          label="Access points"
          value={String(wifiDevices.length)}
          footer={
            !simple && (cableCount > 0 || wifiBackhaulCount > 0)
              ? `${cableCount} cable · ${wifiBackhaulCount} Wi-Fi backhaul`
              : "Wi-Fi devices managed"
          }
        />
        <KpiTile
          icon={<Radio size={18} />}
          tone={!report || roamingCount === 0 ? "blue" : roamingIssues > 0 ? "amber" : "teal"}
          label="Roaming"
          value={
            !report
              ? "Not checked"
              : roamingIssues > 0
                ? `${roamingIssues} to check`
                : roamingCount > 0
                  ? "Good"
                  : "Not in use"
          }
          footer={
            !report
              ? "Roaming check unavailable"
              : roamingCount > 0
                ? `${roamingCount} shared network${roamingCount === 1 ? "" : "s"}`
                : "No shared networks yet"
          }
        />
        <KpiTile
          icon={<Cable size={18} />}
          tone={weakestDbm !== null && weakestDbm < -75 ? "amber" : "blue"}
          label="Weakest link"
          value={
            weakestDbm !== null
              ? `${weakestDbm} dBm`
              : !meshList
                ? "Unknown"
                : wifiBackhaulCount > 0
                  ? "No signal data"
                  : "All wired"
          }
          footer={
            weakestName ||
            (!meshList
              ? "Mesh links not loaded"
              : wifiBackhaulCount > 0
                ? "Wi-Fi backhaul without a reading"
                : "No wireless backhaul links")
          }
        />
      </div>

      {simple ? (
        <>
          {extendCard}
          {modeCard}
          {apListCard}
        </>
      ) : (
        <>
          {apListCard}
          {modeCard}
          {extendCard}
        </>
      )}

      <WidgetBoundary name="Mesh">
        <MeshGroupsCard role={role} simple={simple} onOpenRoaming={onOpenRoaming} />
      </WidgetBoundary>

      <LuciFold simple={simple} luciPath="Network → Wireless" />

      {linkFlowDevice && (
        <WifiLinkFlow
          device={linkFlowDevice}
          onClose={() => setLinkFlowDevice(null)}
          onChanged={() => {
            setLinkFlowDevice(null);
            onChanged();
          }}
        />
      )}
    </div>
  );
}
