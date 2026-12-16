import { useEffect, useState } from "react";
import { Info } from "lucide-react";
import type { Device, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import DeviceSettings from "../DeviceSettings";
import InternetBackupPage from "../InternetBackupPage";
import { Button, Callout, Tabs } from "../ui";
import RouterHubShell from "./RouterHubShell";
import { HubTabHeader, LuciFold } from "./HubTabChrome";

const INTERNET_TAB_META: Record<InternetTab, { title: string; purpose: string; luci: string }> = {
  connection: {
    title: "Connection",
    purpose: "Your WAN interface, login and address.",
    luci: "Network → Interfaces → WAN / WAN6",
  },
  "dual-wan": {
    title: "Dual WAN",
    purpose: "Failover or load balancing across a second internet line.",
    luci: "Network → MultiWAN Manager (mwan3)",
  },
  sqm: {
    title: "Speed & smart queue",
    purpose: "Keep calls and games smooth when your connection is busy.",
    luci: "Network → SQM QoS",
  },
  ddns: {
    title: "Dynamic DNS",
    purpose: "Keep a domain name pointed at your changing home IP address.",
    luci: "Services → Dynamic DNS",
  },
  ipv6: {
    title: "IPv6",
    purpose: "WAN6 delegation and local IPv6 ULA prefix settings.",
    luci: "Network → Interfaces → WAN6 & Global network options",
  },
};

const INTERNET_TABS = ["connection", "dual-wan", "sqm", "ddns", "ipv6"] as const;
type InternetTab = (typeof INTERNET_TABS)[number];

function readInternetTab(): InternetTab {
  const t = new URLSearchParams(window.location.search).get("tab") ?? "";
  return INTERNET_TABS.includes(t as InternetTab) ? (t as InternetTab) : "connection";
}

export default function InternetHub({
  devices,
  role,
  simple,
  onSimpleChange,
  onAddRouter,
  onRefreshDevices,
}: {
  devices: Device[];
  role: Role;
  simple: boolean;
  onSimpleChange: (simple: boolean) => void;
  onAddRouter?: () => void;
  onRefreshDevices?: () => Promise<void>;
}) {
  const [tab, setTabState] = useState<InternetTab>(readInternetTab);
  useEffect(() => {
    const onPop = () => setTabState(readInternetTab());
    const onHome = (e: Event) => {
      if ((e as CustomEvent).detail === "internet") setTabState("connection");
    };
    window.addEventListener("popstate", onPop);
    window.addEventListener(SECTION_HOME_EVENT, onHome);
    return () => {
      window.removeEventListener("popstate", onPop);
      window.removeEventListener(SECTION_HOME_EVENT, onHome);
    };
  }, []);

  function setTab(next: InternetTab) {
    setTabState(next);
    const u = new URL(window.location.href);
    if (next === "connection") u.searchParams.delete("tab");
    else u.searchParams.set("tab", next);
    navigate(u.pathname + u.search + u.hash);
  }

  const items: { key: InternetTab; label: string; href: string }[] = [
    { key: "connection", label: "Connection", href: "/internet" },
    ...(!simple
      ? [{ key: "dual-wan" as const, label: "Dual WAN", href: "/internet?tab=dual-wan" }]
      : []),
    { key: "sqm", label: "Speed & smart queue", href: "/internet?tab=sqm" },
    ...(!simple
      ? [{ key: "ddns" as const, label: "Dynamic DNS", href: "/internet?tab=ddns" }]
      : []),
    ...(!simple ? [{ key: "ipv6" as const, label: "IPv6", href: "/internet?tab=ipv6" }] : []),
  ];

  const meta = INTERNET_TAB_META[tab];
  const tabVisible = items.some((i) => i.key === tab);

  return (
    <div className="ui-page-stack">
      <div className="page-tabs">
        <Tabs label="Internet views" value={tab} onChange={setTab} items={items} />
      </div>
      <HubTabHeader title={meta.title} purpose={meta.purpose} showTitle={!tabVisible} />
      <RouterHubShell
        hubName="Internet"
        apOnlyNote="Your main router is not managed by OpenManage. Internet settings stay read-only in access-point-only mode."
        devices={devices}
        role={role}
        onAddRouter={onAddRouter}
        onRefreshDevices={onRefreshDevices}
      >
        {(router) => (
          <>
            {tab === "connection" && (
              <DeviceSettings
                key={`${router.id}:wan`}
                devices={devices}
                role={role}
                simple={simple}
                focus="wan"
                initialDeviceId={router.id}
                onAddRouter={onAddRouter}
              />
            )}
            {tab === "dual-wan" && (
              <InternetBackupPage
                devices={devices}
                role={role}
                simple={simple}
                onAddRouter={onAddRouter}
                onRefreshDevices={onRefreshDevices}
              />
            )}
            {tab === "sqm" && (
              <DeviceSettings
                key={`${router.id}:sqm`}
                devices={devices}
                role={role}
                simple={simple}
                focus="sqm"
                initialDeviceId={router.id}
                onAddRouter={onAddRouter}
              />
            )}
            {tab === "ddns" && (
              <DeviceSettings
                key={`${router.id}:ddns`}
                devices={devices}
                role={role}
                simple={simple}
                focus="ddns"
                initialDeviceId={router.id}
                onAddRouter={onAddRouter}
              />
            )}
            {tab === "ipv6" && (
              <div className="ui-page-stack">
                {simple && (
                  <Callout tone="info" icon={<Info size={15} />}>
                    <span>IPv6 settings are for Expert mode.</span>
                    <Button variant="secondary" size="sm" onClick={() => onSimpleChange(false)}>
                      Switch to Expert
                    </Button>
                  </Callout>
                )}
                <DeviceSettings
                  key={`${router.id}:ipv6`}
                  devices={devices}
                  role={role}
                  simple={false}
                  focus="ipv6"
                  initialDeviceId={router.id}
                  onAddRouter={onAddRouter}
                />
              </div>
            )}
          </>
        )}
      </RouterHubShell>
      <LuciFold simple={simple} luciPath={meta.luci} />
    </div>
  );
}
