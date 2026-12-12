import { useEffect, useState } from "react";
import { Globe, Info } from "lucide-react";
import type { Device, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import DeviceSettings from "../DeviceSettings";
import { Button, Callout, Card, Tabs } from "../ui";
import RouterHubShell from "./RouterHubShell";

const INTERNET_TABS = ["connection", "dual-wan", "sqm", "ddns", "ipv6"] as const;
type InternetTab = (typeof INTERNET_TABS)[number];

// Gate for Dual WAN UI (D4, docs/dev/design/dual-wan.md). Stays closed until D4 lands.
const dualWanUnlocked = false;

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
    { key: "dual-wan", label: "Dual WAN", href: "/internet?tab=dual-wan" },
    { key: "sqm", label: "Speed & smart queue", href: "/internet?tab=sqm" },
    { key: "ddns", label: "Dynamic DNS", href: "/internet?tab=ddns" },
    ...(!simple ? [{ key: "ipv6" as const, label: "IPv6", href: "/internet?tab=ipv6" }] : []),
  ];

  return (
    <div className="ui-page-stack">
      <div className="page-tabs">
        <Tabs label="Internet views" value={tab} onChange={setTab} items={items} />
      </div>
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
            {tab === "dual-wan" && !dualWanUnlocked && (
              <Card
                icon={<Globe size={16} />}
                tone="blue"
                title="Dual WAN — Coming soon"
                subtitle="Automatic failover and load balancing across two internet connections."
              >
                <p className="muted">
                  Second-WAN failover and load balancing via mwan3 will appear here once Dual WAN
                  support is ready.
                </p>
              </Card>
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
    </div>
  );
}
