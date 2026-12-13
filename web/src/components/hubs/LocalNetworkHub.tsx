import { Suspense, lazy, useEffect, useState } from "react";
import type { ReactNode } from "react";
import type { Device, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import DeviceSettings from "../DeviceSettings";
import { Tabs } from "../ui";
import RouterHubShell from "./RouterHubShell";
import { HubTabHeader, LuciFold } from "./HubTabChrome";

const LOCAL_TAB_META: Record<
  LocalNetworkTab,
  { title: string; purpose: string; luci: string }
> = {
  addresses: {
    title: "Addresses",
    purpose: "See active IP addresses, leases, reservations and conflicts.",
    luci: "Network → DHCP and DNS → Static Leases / Status → Overview",
  },
  dhcp: {
    title: "DHCP and DNS",
    purpose: "Address pools, local hostnames and upstream DNS resolvers.",
    luci: "Network → DHCP and DNS",
  },
  segments: {
    title: "Segments",
    purpose: "Plan VLANs across your router and access points before applying.",
    luci: "Network → Interfaces → Devices (Bridge VLAN filtering)",
  },
};

const Ipam = lazy(() => import("../Ipam"));
const NetworkPlan = lazy(() => import("../NetworkPlan"));

type LocalNetworkTab = "addresses" | "dhcp" | "segments";

function readLocalTab(): LocalNetworkTab {
  const t = new URLSearchParams(window.location.search).get("tab") ?? "";
  if (t === "dhcp" || t === "segments") return t;
  return "addresses";
}

export default function LocalNetworkHub({
  devices,
  role,
  simple,
  onAddRouter,
  onRefreshDevices,
  fallback,
}: {
  devices: Device[];
  role: Role;
  simple: boolean;
  onAddRouter: (address?: string) => void;
  onRefreshDevices?: () => Promise<void>;
  fallback: ReactNode;
}) {
  const [tab, setTabState] = useState<LocalNetworkTab>(readLocalTab);
  useEffect(() => {
    const onPop = () => setTabState(readLocalTab());
    const onHome = (e: Event) => {
      if ((e as CustomEvent).detail === "localNetwork") setTabState("addresses");
    };
    window.addEventListener("popstate", onPop);
    window.addEventListener(SECTION_HOME_EVENT, onHome);
    return () => {
      window.removeEventListener("popstate", onPop);
      window.removeEventListener(SECTION_HOME_EVENT, onHome);
    };
  }, []);

  function setTab(next: LocalNetworkTab) {
    setTabState(next);
    const u = new URL(window.location.href);
    if (next === "addresses") u.searchParams.delete("tab");
    else u.searchParams.set("tab", next);
    navigate(u.pathname + u.search + u.hash);
  }

  const meta = LOCAL_TAB_META[tab];

  return (
    <div className="ui-page-stack">
      <div className="page-tabs">
        <Tabs
          label="Local network views"
          value={tab}
          onChange={setTab}
          items={[
            { key: "addresses", label: "Addresses", href: "/local-network" },
            { key: "dhcp", label: "DHCP and DNS", href: "/local-network?tab=dhcp" },
            { key: "segments", label: "Segments", href: "/local-network?tab=segments" },
          ]}
        />
      </div>
      <HubTabHeader hub="Local network" title={meta.title} purpose={meta.purpose} />
      <Suspense fallback={fallback}>
        {tab === "addresses" && (
          <Ipam role={role} simple={simple} onAddRouter={onAddRouter} embedded />
        )}
        {tab === "dhcp" && (
          <RouterHubShell
            hubName="DHCP and DNS"
            apOnlyNote="Your main router is not managed by OpenManage. DHCP and DNS settings stay read-only in access-point-only mode."
            devices={devices}
            role={role}
            onAddRouter={() => onAddRouter()}
            onRefreshDevices={onRefreshDevices}
          >
            {(router) => (
              <DeviceSettings
                key={`${router.id}:dhcp`}
                devices={devices}
                role={role}
                simple={simple}
                focus="dhcp"
                initialDeviceId={router.id}
                onAddRouter={() => onAddRouter()}
              />
            )}
          </RouterHubShell>
        )}
        {tab === "segments" && <NetworkPlan role={role} onAddRouter={onAddRouter} />}
      </Suspense>
      <LuciFold simple={simple} luciPath={meta.luci} />
    </div>
  );
}
