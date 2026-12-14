import { useEffect, useState } from "react";
import type { Device, Role } from "../../types";
import { SECTION_HOME_EVENT, navigate } from "../../nav";
import DeviceSettings from "../DeviceSettings";
import PortForwardingPage from "../PortForwardingPage";
import { Tabs } from "../ui";
import BlockedClientsTab from "./BlockedClientsTab";
import RouterHubShell from "./RouterHubShell";
import { HubTabHeader, LuciFold } from "./HubTabChrome";

const SECURITY_TAB_META: Record<SecurityTab, { title: string; purpose: string; luci: string }> = {
  "port-forwarding": {
    title: "Port forwarding",
    purpose: "Let something on the internet reach one device on your network.",
    luci: "Network → Firewall → Port Forwards",
  },
  firewall: {
    title: "Firewall",
    purpose: "Traffic zones, rules, NAT and IP sets on your router.",
    luci: "Network → Firewall",
  },
  upnp: {
    title: "UPnP",
    purpose: "Automatic port mapping requests from apps and consoles.",
    luci: "Services → UPnP",
  },
  vpn: {
    title: "VPN",
    purpose: "WireGuard tunnels, peers and keys.",
    luci: "Network → Interfaces (WireGuard)",
  },
  blocked: {
    title: "Blocked clients",
    purpose: "Clients blocked by firewall IP sets or drop rules.",
    luci: "Network → Firewall → IP Sets / Traffic Rules",
  },
};

const SECURITY_TABS = ["port-forwarding", "firewall", "upnp", "vpn", "blocked"] as const;
type SecurityTab = (typeof SECURITY_TABS)[number];

function readSecurityTab(): SecurityTab {
  const t = new URLSearchParams(window.location.search).get("tab") ?? "";
  return SECURITY_TABS.includes(t as SecurityTab) ? (t as SecurityTab) : "port-forwarding";
}

export default function SecurityHub({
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
  const [tab, setTabState] = useState<SecurityTab>(readSecurityTab);
  useEffect(() => {
    const onPop = () => setTabState(readSecurityTab());
    const onHome = (e: Event) => {
      if ((e as CustomEvent).detail === "security") setTabState("port-forwarding");
    };
    window.addEventListener("popstate", onPop);
    window.addEventListener(SECTION_HOME_EVENT, onHome);
    return () => {
      window.removeEventListener("popstate", onPop);
      window.removeEventListener(SECTION_HOME_EVENT, onHome);
    };
  }, []);

  function setTab(next: SecurityTab) {
    setTabState(next);
    const u = new URL(window.location.href);
    if (next === "port-forwarding") u.searchParams.delete("tab");
    else u.searchParams.set("tab", next);
    navigate(u.pathname + u.search + u.hash);
  }

  const meta = SECURITY_TAB_META[tab];

  return (
    <div className="ui-page-stack">
      <div className="page-tabs">
        <Tabs
          label="Security views"
          value={tab}
          onChange={setTab}
          items={[
            { key: "port-forwarding", label: "Port forwarding", href: "/security" },
            { key: "firewall", label: "Firewall", href: "/security?tab=firewall" },
            ...(!simple
              ? [
                  { key: "upnp" as const, label: "UPnP", href: "/security?tab=upnp" },
                  { key: "vpn" as const, label: "VPN", href: "/security?tab=vpn" },
                ]
              : []),
            { key: "blocked", label: "Blocked clients", href: "/security?tab=blocked" },
          ]}
        />
      </div>
      <HubTabHeader hub="Security" title={meta.title} purpose={meta.purpose} />
      {tab === "port-forwarding" ? (
        <PortForwardingPage
          devices={devices}
          role={role}
          simple={simple}
          onAddRouter={onAddRouter}
          onRefreshDevices={onRefreshDevices}
        />
      ) : (
        <RouterHubShell
          hubName="Security"
          apOnlyNote="Your main router is not managed by OpenManage. Firewall, UPnP, VPN and block rules stay read-only in access-point-only mode."
          devices={devices}
          role={role}
          onAddRouter={onAddRouter}
          onRefreshDevices={onRefreshDevices}
        >
          {(router) => (
            <>
              {tab === "firewall" && (
                <DeviceSettings
                  key={`${router.id}:firewall`}
                  devices={devices}
                  role={role}
                  simple={simple}
                  focus="firewall"
                  initialDeviceId={router.id}
                  onAddRouter={onAddRouter}
                />
              )}
              {tab === "upnp" && (
                <DeviceSettings
                  key={`${router.id}:upnp`}
                  devices={devices}
                  role={role}
                  simple={simple}
                  focus="upnp"
                  initialDeviceId={router.id}
                  onAddRouter={onAddRouter}
                />
              )}
              {tab === "vpn" && (
                <DeviceSettings
                  key={`${router.id}:wireguard`}
                  devices={devices}
                  role={role}
                  simple={simple}
                  focus="wireguard"
                  initialDeviceId={router.id}
                  onAddRouter={onAddRouter}
                />
              )}
              {tab === "blocked" && (
                <BlockedClientsTab router={router} onOpenFirewall={() => setTab("firewall")} />
              )}
            </>
          )}
        </RouterHubShell>
      )}
      <LuciFold simple={simple} luciPath={meta.luci} />
    </div>
  );
}
