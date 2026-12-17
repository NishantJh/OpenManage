import { Suspense, lazy, useEffect, useState } from "react";
import type { ReactNode } from "react";
import { Info } from "lucide-react";
import type { Device, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import DeviceSettings from "../DeviceSettings";
import { Button, Callout, Tabs } from "../ui";
import RouterHubShell from "./RouterHubShell";
import { HubTabHeader, LuciFold } from "./HubTabChrome";

const LOCAL_TAB_META: Record<LocalNetworkTab, { title: string; purpose: string; luci: string }> = {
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
    title: "VLAN",
    purpose: "Plan VLANs across your router and access points before applying.",
    luci: "Network → Interfaces → Devices (Bridge VLAN filtering)",
  },
  "path-test": {
    title: "Path test",
    purpose: "Verify that a VLAN crosses cables and unmanaged switches cleanly.",
    luci: "Network > Diagnostics / Interfaces",
  },
};

const Ipam = lazy(() => import("../Ipam"));
const NetworkPlan = lazy(() => import("../NetworkPlan"));
const NetworkPathTest = lazy(() => import("../NetworkPathTest"));

type LocalNetworkTab = "addresses" | "dhcp" | "segments" | "path-test";

function readLocalTab(): LocalNetworkTab {
  const t = new URLSearchParams(window.location.search).get("tab") ?? "";
  if (t === "dhcp" || t === "segments" || t === "path-test") return t;
  return "addresses";
}

export default function LocalNetworkHub({
  devices,
  role,
  simple,
  onSimpleChange,
  onAddRouter,
  onRefreshDevices,
  fallback,
}: {
  devices: Device[];
  role: Role;
  simple: boolean;
  onSimpleChange: (simple: boolean) => void;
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
  const items = [
    { key: "addresses" as const, label: "Addresses", href: "/local-network" },
    { key: "dhcp" as const, label: "DHCP and DNS", href: "/local-network?tab=dhcp" },
    { key: "segments" as const, label: "VLAN", href: "/local-network?tab=segments" },
    ...(!simple
      ? [{ key: "path-test" as const, label: "Path test", href: "/local-network?tab=path-test" }]
      : []),
  ];
  const tabVisible = items.some((i) => i.key === tab);

  return (
    <div className="ui-page-stack">
      <div className="page-tabs">
        <Tabs label="Local network views" value={tab} onChange={setTab} items={items} />
      </div>
      <HubTabHeader title={meta.title} purpose={meta.purpose} showTitle={!tabVisible} />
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
      </Suspense>
      <LuciFold simple={simple} luciPath={meta.luci} />
    </div>
  );
}
