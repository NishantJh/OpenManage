import { Suspense, lazy, useEffect, useState } from "react";
import type { ReactNode } from "react";
import { AlertTriangle, Clock, Globe, Info, RefreshCw } from "lucide-react";
import type { AuditEvent, Device, MonitoringCheck, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import { isApOnlyMode } from "../../networkMode";
import { useOptionalNetworkState } from "../../networkState";
import { can } from "../../permissions";
import MonitoringHistory from "../MonitoringHistory";
import AuditLog from "../AuditLog";
import SettingsLink from "../SettingsLink";
import NetworkPathTest from "../NetworkPathTest";
import RoomPresence from "../RoomPresence";
import { Button, Callout, Card, Tabs } from "../ui";

const Ipam = lazy(() => import("../Ipam"));
const NetworkTopology = lazy(() => import("../NetworkTopology"));
const NetworkPlan = lazy(() => import("../NetworkPlan"));
const FloorPlan = lazy(() => import("../floorplan/MapPage"));

function readTab(valid: readonly string[], fallback: string): string {
  const t = new URLSearchParams(window.location.search).get("tab") ?? "";
  return valid.includes(t) ? t : fallback;
}

function useUrlTab(valid: readonly string[], fallback: string, sectionKey: string) {
  const [tab, setTabState] = useState(() => readTab(valid, fallback));
  useEffect(() => {
    const onPop = () => setTabState(readTab(valid, fallback));
    const onHome = (e: Event) => {
      if ((e as CustomEvent).detail === sectionKey) setTabState(fallback);
    };
    window.addEventListener("popstate", onPop);
    window.addEventListener(SECTION_HOME_EVENT, onHome);
    return () => {
      window.removeEventListener("popstate", onPop);
      window.removeEventListener(SECTION_HOME_EVENT, onHome);
    };
  }, [fallback, sectionKey, valid]);

  function setTab(next: string) {
    setTabState(next);
    const u = new URL(window.location.href);
    if (next === fallback) u.searchParams.delete("tab");
    else u.searchParams.set("tab", next);
    navigate(u.pathname + u.search + u.hash);
  }
  return [tab, setTab] as const;
}

export function InternetPlaceholder({
  devices,
  role,
  onAddRouter,
}: {
  devices: Device[];
  role: Role;
  onAddRouter?: () => void;
}) {
  const netCtx = useOptionalNetworkState();
  const apOnly = isApOnlyMode(netCtx?.state);
  const router = devices.find((d) => d.role === "router");
  if (apOnly) {
    return (
      <div className="ui-page-stack">
        <Callout tone="info" icon={<Info size={15} />}>
          <span>
            Your main router is not managed by OpenManage. Internet settings stay read-only in
            access-point-only mode.
          </span>
          {/* Adding a router runs bootstrap_device, which is admin-only. Do not offer the
              wizard to a read-only user who cannot finish it. */}
          {onAddRouter && role === "admin" && (
            <Button variant="secondary" size="sm" onClick={onAddRouter}>
              Add OpenWrt router
            </Button>
          )}
        </Callout>
      </div>
    );
  }
  const target = router ? "/settings/" + router.id : "/settings";
  return (
    <div className="ui-page-stack">
      <Callout tone="info" icon={<Globe size={15} />}>
        <span>
          Internet settings (WAN connection, smart queue, Dynamic DNS and IPv6) are moving here. For
          now, edit them in your router&apos;s Settings page.
        </span>
        <Button variant="secondary" size="sm" onClick={() => navigate(target)}>
          {router ? "Open " + router.name + " settings" : "Open device settings"}
        </Button>
      </Callout>
    </div>
  );
}

const HEALTH_TABS = ["checks", "activity", "path-test"] as const;

export function HealthHubPlaceholder({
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
  const [tab, setTab] = useUrlTab(HEALTH_TABS, "checks", "health");
  const items = [
    { key: "checks", label: "Checks", href: "/health?tab=checks" },
    { key: "activity", label: "Activity", href: "/health?tab=activity" },
    ...(!simple ? [{ key: "path-test", label: "Path test", href: "/health?tab=path-test" }] : []),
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
        <AuditLog
          audit={audit}
          devices={devices}
          role={role}
          auditLoading={auditLoading}
          auditError={auditError}
          onRefresh={onChanged}
        />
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
    </div>
  );
}

const MAP_TABS = ["floor-plan", "picture"] as const;

export function MapHub({
  devices,
  role,
  simple,
  onChanged,
  fallback,
}: {
  devices: Device[];
  role: Role;
  simple: boolean;
  onChanged: () => void;
  fallback: ReactNode;
}) {
  const [tab, setTab] = useUrlTab(MAP_TABS, "floor-plan", "map");
  return (
    <div className="ui-page-stack">
      <div className="page-tabs">
        <Tabs
          label="Map views"
          value={tab}
          onChange={setTab}
          items={[
            { key: "floor-plan", label: "Floor plan", href: "/floor-plan" },
            { key: "picture", label: "Network picture", href: "/floor-plan?tab=picture" },
          ]}
        />
      </div>
      <Suspense fallback={fallback}>
        {tab === "picture" ? (
          <NetworkTopology role={role} simple={simple} />
        ) : (
          <FloorPlan
            devices={devices}
            role={role}
            onChanged={onChanged}
            simple={simple}
            presence={<RoomPresence />}
          />
        )}
      </Suspense>
    </div>
  );
}

export function LocalNetworkPlaceholder({
  role,
  simple,
  onAddRouter,
  fallback,
}: {
  role: Role;
  simple: boolean;
  onAddRouter: (address?: string) => void;
  fallback: ReactNode;
}) {
  const [segments, setSegments] = useState(
    () => new URLSearchParams(window.location.search).get("tab") === "segments",
  );
  useEffect(() => {
    const sync = () =>
      setSegments(new URLSearchParams(window.location.search).get("tab") === "segments");
    const onHome = (e: Event) => {
      if ((e as CustomEvent).detail === "localNetwork") setSegments(false);
    };
    window.addEventListener("popstate", sync);
    window.addEventListener(SECTION_HOME_EVENT, onHome);
    return () => {
      window.removeEventListener("popstate", sync);
      window.removeEventListener(SECTION_HOME_EVENT, onHome);
    };
  }, []);
  return (
    <Suspense fallback={fallback}>
      {segments ? (
        <div className="ui-page-stack">
          <Callout tone="info" icon={<Info size={15} />}>
            <span>Showing VLAN segments plan.</span>
            <Button variant="secondary" size="sm" onClick={() => navigate("/local-network")}>
              Back to addresses
            </Button>
          </Callout>
          <NetworkPlan role={role} onAddRouter={onAddRouter} />
        </div>
      ) : (
        <Ipam role={role} simple={simple} onAddRouter={onAddRouter} />
      )}
    </Suspense>
  );
}
