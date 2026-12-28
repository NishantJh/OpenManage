import { useEffect, useState } from "react";
import { AlertTriangle, Clock, RefreshCw, Terminal, Wrench } from "lucide-react";
import type { AuditEvent, Device, MonitoringCheck, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import { can } from "../../permissions";
import ActivityWindow from "../ActivityWindow";
import AuditLog from "../AuditLog";
import InternetHealthCard from "../InternetHealthCard";
import MonitoringHistory from "../MonitoringHistory";
import SettingsLink from "../SettingsLink";
import ToolsTab from "../devices/ToolsTab";
import LanSpeed from "../diagnostics/LanSpeed";
import DnsCheckCard from "../health/DnsCheckCard";
import DnsSpeedCard from "../health/DnsSpeedCard";
import { Button, Callout, Card, EmptyState, Select, Tabs } from "../ui";
import { HubTabHeader, LuciFold } from "./HubTabChrome";

const HEALTH_TAB_META: Record<HealthTab, { title: string; purpose: string; luci: string }> = {
  checks: {
    title: "Checks",
    purpose: "Scheduled reachability checks and recent check history.",
    luci: "Status → Overview",
  },
  activity: {
    title: "Activity",
    purpose: "Who changed what in OpenManage and live device commands.",
    luci: "Status → System Log",
  },
  diagnostics: {
    title: "Diagnostics",
    purpose:
      "Test DNS, paths, ports, packet size and speed between devices, or blink a device LED.",
    luci: "Network → Diagnostics",
  },
};

const HEALTH_TABS = ["checks", "activity", "diagnostics"] as const;
type HealthTab = (typeof HEALTH_TABS)[number];

function readHealthTab(): HealthTab {
  const t = new URLSearchParams(window.location.search).get("tab") ?? "";
  return HEALTH_TABS.includes(t as HealthTab) ? (t as HealthTab) : "checks";
}

export default function HealthHub({
  devices,
  role,
  monitorError,
  monitorHistory,
  onReloadMonitoring,
  audit,
  auditLoading,
  auditError,
  onChanged,
}: {
  devices: Device[];
  role: Role;
  monitorError: string;
  monitorHistory: MonitoringCheck[];
  onReloadMonitoring: () => void;
  audit: AuditEvent[];
  auditLoading: boolean;
  auditError: string;
  onChanged: () => void;
}) {
  const [tab, setTabState] = useState<HealthTab>(readHealthTab);
  const enrolled = devices.filter((d) => d.has_key);
  const [diagPicked, setDiagPicked] = useState("");
  const [activityDeviceId, setActivityDeviceId] = useState("");
  const [activityOpen, setActivityOpen] = useState(false);

  useEffect(() => {
    if (new URLSearchParams(window.location.search).get("tab") === "path-test") {
      navigate("/local-network?tab=path-test");
      return;
    }
    const onPop = () => setTabState(readHealthTab());
    const onHome = (e: Event) => {
      if ((e as CustomEvent).detail === "health") setTabState("checks");
    };
    window.addEventListener("popstate", onPop);
    window.addEventListener(SECTION_HOME_EVENT, onHome);
    return () => {
      window.removeEventListener("popstate", onPop);
      window.removeEventListener(SECTION_HOME_EVENT, onHome);
    };
  }, []);

  function setTab(next: HealthTab) {
    setTabState(next);
    const u = new URL(window.location.href);
    if (next === "checks") u.searchParams.delete("tab");
    else u.searchParams.set("tab", next);
    navigate(u.pathname + u.search + u.hash);
  }

  const diagDevice = enrolled.find((d) => d.id === diagPicked) ?? enrolled[0] ?? null;
  const liveDevice = enrolled.find((d) => d.id === activityDeviceId) ?? enrolled[0] ?? null;
  const noRouterYet = devices.length > 0 && !devices.some((d) => d.role === "router");

  const items: { key: HealthTab; label: string; href: string }[] = [
    { key: "checks", label: "Checks", href: "/health?tab=checks" },
    { key: "activity", label: "Activity", href: "/health?tab=activity" },
    { key: "diagnostics", label: "Diagnostics", href: "/health?tab=diagnostics" },
  ];

  const meta = HEALTH_TAB_META[tab];

  return (
    <div className="ui-page-stack">
      <div className="page-tabs">
        <Tabs label="Health and logs views" value={tab} onChange={setTab} items={items} />
      </div>
      <HubTabHeader purpose={meta.purpose} />
      {tab === "checks" && monitorError && (
        <Callout tone="error" icon={<AlertTriangle size={15} />}>
          <span>{monitorError}</span>
          <Button variant="secondary" size="sm" onClick={onReloadMonitoring}>
            <RefreshCw size={15} /> Retry
          </Button>
        </Callout>
      )}
      {tab === "checks" && (
        <>
          <Card
            icon={<Clock size={16} />}
            tone="indigo"
            title="Scheduled checks"
            subtitle="OpenManage keeps checking your devices even when this page is closed."
          >
            {can("update_monitoring_settings") ? (
              <SettingsLink tab="schedules">The check interval and automatic checks</SettingsLink>
            ) : (
              <p className="muted">
                An administrator sets the check interval and automatic checks.
              </p>
            )}
          </Card>
          {can("get_internet_health") ? (
            <InternetHealthCard role={role} hasAccessPoints={noRouterYet} />
          ) : (
            <Callout tone="info">
              Only administrators and operators can see the Internet history.
            </Callout>
          )}
          <MonitoringHistory monitorHistory={monitorHistory} onRefresh={onReloadMonitoring} />
        </>
      )}
      {tab === "activity" && (
        <>
          {liveDevice && (
            <Card
              icon={<Terminal size={16} />}
              tone="slate"
              title="Live device commands"
              subtitle="Recent fixed commands OpenManage ran on a device."
              action={
                <Button variant="secondary" size="sm" onClick={() => setActivityOpen((v) => !v)}>
                  {activityOpen ? "Hide command log" : "Open command log"}
                </Button>
              }
            >
              {enrolled.length > 1 && (
                <Select
                  label="Device"
                  value={liveDevice.id}
                  onChange={setActivityDeviceId}
                  options={enrolled.map((d) => ({
                    value: d.id,
                    label: `${d.name} · ${d.address}`,
                  }))}
                />
              )}
              <ActivityWindow
                device={liveDevice}
                open={activityOpen}
                onOpenChange={setActivityOpen}
              />
            </Card>
          )}
          <AuditLog
            audit={audit}
            devices={devices}
            role={role}
            auditLoading={auditLoading}
            auditError={auditError}
            onRefresh={onChanged}
          />
        </>
      )}
      {tab === "diagnostics" &&
        (diagDevice ? (
          <div className="ui-page-stack">
            {enrolled.length > 1 && (
              <Card
                icon={<Wrench size={16} />}
                tone="slate"
                title="Device"
                subtitle="Pick the device to run diagnostics on."
              >
                <Select
                  label="Device"
                  value={diagDevice.id}
                  onChange={setDiagPicked}
                  options={enrolled.map((d) => ({
                    value: d.id,
                    label: `${d.name} · ${d.address}`,
                  }))}
                />
              </Card>
            )}
            <ToolsTab key={diagDevice.id} deviceId={diagDevice.id} />
            <LanSpeed
              key={"lan-" + diagDevice.id}
              role={role}
              devices={devices}
              deviceId={diagDevice.id}
            />
          </div>
        ) : (
          <EmptyState
            tone="slate"
            title="Add and connect a device to run diagnostics."
            action={
              <Button variant="primary" size="sm" onClick={() => navigate("/devices")}>
                Open Devices
              </Button>
            }
          />
        ))}
      {tab === "diagnostics" && can("use_dns_tools") && (
        <>
          <DnsSpeedCard />
          <DnsCheckCard />
        </>
      )}
      <LuciFold luciPath={meta.luci} />
    </div>
  );
}
