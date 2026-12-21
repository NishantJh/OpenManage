import { Suspense, lazy, useEffect, useState } from "react";
import type { ReactNode } from "react";
import type { Device, Role } from "../../types";
import { LIVE_CONNECTIONS_PATH, SECTION_HOME_EVENT, navigate } from "../../nav";
import { useSharedUsage } from "../../networkState";
import CountryBlockPanel from "../CountryBlockPanel";
import LiveConnectionsCard from "../LiveConnectionsCard";
import RoomPresence from "../RoomPresence";
import { Card, EmptyState, Tabs } from "../ui";

const NetworkTopology = lazy(() => import("../NetworkTopology"));
const FloorPlan = lazy(() => import("../floorplan/MapPage"));

export const MAP_TABS = ["floor-plan", "picture", "live"] as const;

export function readMapTab(
  search = typeof window !== "undefined" ? window.location.search : "",
): (typeof MAP_TABS)[number] {
  const t = new URLSearchParams(search).get("tab") ?? "";
  if (t === "picture") return "picture";
  if (t === "live") return "live";
  return "floor-plan";
}

export function MapHub({
  devices,
  role,
  simple,
  onChanged,
  onAddRouter,
  fallback,
}: {
  devices: Device[];
  role: Role;
  simple: boolean;
  onChanged: () => void;
  onAddRouter?: () => void;
  fallback: ReactNode;
}) {
  const [tab, setTabState] = useState(readMapTab);
  const usage = useSharedUsage();
  useEffect(() => {
    const onPop = () => setTabState(readMapTab());
    const onHome = (e: Event) => {
      if ((e as CustomEvent).detail === "map") setTabState("floor-plan");
    };
    window.addEventListener("popstate", onPop);
    window.addEventListener(SECTION_HOME_EVENT, onHome);
    return () => {
      window.removeEventListener("popstate", onPop);
      window.removeEventListener(SECTION_HOME_EVENT, onHome);
    };
  }, []);

  function setTab(next: (typeof MAP_TABS)[number]) {
    setTabState(next);
    const u = new URL(window.location.href);
    if (next === "floor-plan") u.searchParams.delete("tab");
    else u.searchParams.set("tab", next);
    navigate(u.pathname + u.search + u.hash);
  }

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
            { key: "live", label: "Live connections", href: LIVE_CONNECTIONS_PATH },
          ]}
        />
      </div>
      {tab === "live" ? (
        <>
          {usage === null ? (
            <p className="muted">Loading.</p>
          ) : role === "admin" && usage.live_connections_enabled ? (
            <LiveConnectionsCard
              role={role}
              enabled={usage.live_connections_enabled}
              devices={devices}
              onAddRouter={onAddRouter}
            />
          ) : (
            <Card
              title="Live connections"
              subtitle="Open connections on the main router right now. Nothing is stored."
            >
              <EmptyState
                title={
                  role === "admin"
                    ? "Live connections are not available yet."
                    : "Live connections are for administrators."
                }
              />
            </Card>
          )}
          {role === "admin" && <CountryBlockPanel />}
        </>
      ) : (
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
      )}
    </div>
  );
}
