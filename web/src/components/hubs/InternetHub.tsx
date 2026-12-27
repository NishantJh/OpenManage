import { useEffect, useState } from "react";
import type { Device, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import DeviceSettings from "../DeviceSettings";
import InternetBackupPage from "../InternetBackupPage";
import { Tabs } from "../ui";
import RouterHubShell from "./RouterHubShell";
import { HubTabHeader, LuciFold } from "./HubTabChrome";
import { useOffFeatures } from "./useOffFeatures";

const INTERNET_TAB_META: Record<InternetTab, { title: string; purpose: string; luci: string }> = {
  connection: {
    title: "Connection",
    purpose: "Your WAN interface, login and address.",
    luci: "Network → Interfaces → WAN / WAN6",
  },
  "dual-wan": {
    title: "Dual WAN",
    purpose: "Use a second internet line when the first one fails, or both at once.",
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
  onAddRouter,
  onRefreshDevices,
}: {
  devices: Device[];
  role: Role;
  simple: boolean;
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

  const off = useOffFeatures(devices, role, tab);
  const items: { key: InternetTab; label: string; href: string; off?: boolean }[] = [
    { key: "connection", label: "Connection", href: "/internet" },
    {
      key: "dual-wan",
      label: "Dual WAN",
      href: "/internet?tab=dual-wan",
      off: off.has("dual-wan"),
    },
    { key: "sqm", label: "Speed & smart queue", href: "/internet?tab=sqm" },
    { key: "ddns", label: "Dynamic DNS", href: "/internet?tab=ddns", off: off.has("ddns") },
    { key: "ipv6", label: "IPv6", href: "/internet?tab=ipv6", off: off.has("ipv6") },
  ];

  const meta = INTERNET_TAB_META[tab];

  return (
    <div className="ui-page-stack">
      <div className="page-tabs">
        <Tabs label="Internet views" value={tab} onChange={setTab} items={items} />
      </div>
      <HubTabHeader purpose={meta.purpose} />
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
              <DeviceSettings
                key={`${router.id}:ipv6`}
                devices={devices}
                role={role}
                simple={simple}
                focus="ipv6"
                initialDeviceId={router.id}
                onAddRouter={onAddRouter}
              />
            )}
          </>
        )}
      </RouterHubShell>
      {/* Dual WAN says where it is in LuCI inside its own Fine-tune. */}
      {tab !== "dual-wan" && <LuciFold simple={simple} luciPath={meta.luci} />}
    </div>
  );
}
