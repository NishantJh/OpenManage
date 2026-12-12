import { useEffect, useState } from "react";
import { AlertTriangle, Clock, Info, RefreshCw, Terminal, Wrench } from "lucide-react";
import type { AuditEvent, Device, MonitoringCheck, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import { can } from "../../permissions";
import ActivityWindow from "../ActivityWindow";
import AuditLog from "../AuditLog";
import MonitoringHistory from "../MonitoringHistory";
import NetworkPathTest from "../NetworkPathTest";
import SettingsLink from "../SettingsLink";
import ToolsTab from "../devices/ToolsTab";
import { Button, Callout, Card, EmptyState, Select, Tabs } from "../ui";

const HEALTH_TABS = ["checks", "activity", "path-test", "diagnostics"] as const;
type HealthTab = (typeof HEALTH_TABS)[number];

function readHealthTab(): HealthTab {
  const t = new URLSearchParams(window.location.search).get("tab") ?? "";
  return HEALTH_TABS.includes(t as HealthTab) ? (t as HealthTab) : "checks";
}

export default function HealthHub({
  devices,
  role,
  simple,
  onSimpleChange,
  monitorError,
  monitorHistory,
  onReloadMonitoring,
  audit,
  auditLoading,
  auditError,
  onChanged,
  onAddRouter,
}: {
  devices: Device[];
  role: Role;
  simple: boolean;
  onSimpleChange: (simple: boolean) => void;
  monitorError: string;
  monitorHistory: MonitoringCheck[];
  onReloadMonitoring: () => void;
  audit: AuditEvent[];
  auditLoading: boolean;
  auditError: string;
  onChanged: () => void;
  onAddRouter: (address?: string) => void;
}) {
  const [tab, setTabState] = useState<HealthTab>(readHealthTab);
  const enrolled = devices.filter((d) => d.has_key);
  const [diagPicked, setDiagPicked] = useState("");
  const [activityDeviceId, setActivityDeviceId] = useState("");
  const [activityOpen, setActivityOpen] = useState(false);

  useEffect(() => {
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

  const items: { key: HealthTab; label: string; href: string }[] = [
    { key: "checks", label: "Checks", href: "/health?tab=checks" },
    { key: "activity", label: "Activity", href: "/health?tab=activity" },
    ...(!simple
      ? [{ key: "path-test" as const, label: "Path test", href: "/health?tab=path-test" }]
      : []),
    { key: "diagnostics", label: "Diagnostics", href: "/health?tab=diagnostics" },
  ];

  return (
    <div className="ui-page-stack">
      <div className="page-tabs">
        <Tabs label="Health and logs views" value={tab} onChange={setTab} items={items} />
      </div>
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
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() => setActivityOpen((v) => !v)}
                >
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
      {tab === "path-test" && (
        <>
          {simple && (
            <Callout tone="info" icon={<Info size={15} />}>
              <span>Path test is for Expert mode.</span>
              <Button variant="secondary" size="sm" onClick={() => onSimpleChange(false)}>
                Switch to Expert
              </Button>
            </Callout>
          )}
          <NetworkPathTest role={role} simple={simple} onAddRouter={onAddRouter} />
        </>
      )}
      {tab === "diagnostics" &&
        (diagDevice ? (
          <div className="ui-page-stack">
            <Card
              icon={<Wrench size={16} />}
              tone="slate"
              title="Diagnostics"
              subtitle="Run ping, traceroute, name lookup or blink the device LED."
            >
              {enrolled.length > 1 && (
                <Select
                  label="Device"
                  value={diagDevice.id}
                  onChange={setDiagPicked}
                  options={enrolled.map((d) => ({
                    value: d.id,
                    label: `${d.name} · ${d.address}`,
                  }))}
                />
              )}
            </Card>
            <ToolsTab key={diagDevice.id} deviceId={diagDevice.id} />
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
    </div>
  );
}
