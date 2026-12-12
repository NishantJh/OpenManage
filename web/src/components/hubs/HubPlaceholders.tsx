import { Suspense, lazy, useEffect, useState } from "react";
import type { ReactNode } from "react";
import type { Device, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import RoomPresence from "../RoomPresence";
import { Tabs } from "../ui";

const NetworkTopology = lazy(() => import("../NetworkTopology"));
const FloorPlan = lazy(() => import("../floorplan/MapPage"));

const MAP_TABS = ["floor-plan", "picture"] as const;

function readMapTab(): (typeof MAP_TABS)[number] {
  const t = new URLSearchParams(window.location.search).get("tab") ?? "";
  return t === "picture" ? "picture" : "floor-plan";
}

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
  const [tab, setTabState] = useState(readMapTab);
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
