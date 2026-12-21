import { useEffect, useState } from "react";

export const pages = [
  { path: "/", key: "home", label: "Home" },
  { path: "/devices", key: "devices", label: "Devices" },
  { path: "/settings", key: "deviceSettings", label: "Device settings" },
  { path: "/backups", key: "backups", label: "Backups" },
  { path: "/usage", key: "usage", label: "Usage" },
  { path: "/preferences", key: "appSettings", label: "Settings" },
  { path: "/floor-plan", key: "floorplan", label: "Map" },
  { path: "/firmware", key: "firmware", label: "Updates" },
  { path: "/firmware/rollouts", key: "firmwareRollouts", label: "Rollouts" },
  { path: "/firmware/software", key: "firmwareSoftware", label: "Software" },
  { path: "/firmware/packages", key: "firmwarePackages", label: "Extra packages" },
  { path: "/wifi", key: "wifi", label: "Wi-Fi & mesh" },
  { path: "/guest-wifi", key: "guestWifi", label: "Guest Wi-Fi" },
  { path: "/internet", key: "internet", label: "Internet" },
  { path: "/local-network", key: "localNetwork", label: "Local network" },
  { path: "/security", key: "security", label: "Security" },
  { path: "/health", key: "health", label: "Health & logs" },
  { path: "/people", key: "people", label: "People" },
  { path: "/devices/:id", key: "device", label: "Device" },
] as const;
export type PageKey = (typeof pages)[number]["key"];

// Live connections is a tab of Map, not a page of its own. Entry points share this path.
export const LIVE_CONNECTIONS_PATH = "/floor-plan?tab=live";

// Pages for experts: hidden from tabs in simple mode, still reachable by direct URL.
export const advancedPages: PageKey[] = ["firmwareSoftware", "firmwareRollouts"];

// isExpertOnlyPage says whether a page is hidden from tabs in Simple mode but still reachable
// by direct URL. The page shows a notice and a switch to Expert mode when opened this way.
export function isExpertOnlyPage(page: PageKey): boolean {
  return advancedPages.includes(page);
}

// Pages only administrators can use (hidden from tabs and the palette for others).
export const adminOnlyPages: PageKey[] = ["deviceSettings", "appSettings", "people"];

export type SectionKey =
  | "home"
  | "devices"
  | "map"
  | "usage"
  | "wifi"
  | "guests"
  | "internet"
  | "localNetwork"
  | "security"
  | "updates"
  | "health"
  | "settings";
export type SectionGroup = "overview" | "network" | "system";
// The sidebar shows sections; a section with several pages shows them as tabs above the page.
export const sections: {
  key: SectionKey;
  label: string;
  group: SectionGroup;
  pages: PageKey[];
  tabs?: PageKey[];
}[] = [
  { key: "home", label: "Home", group: "overview", pages: ["home"] },
  {
    key: "devices",
    label: "Devices",
    group: "overview",
    pages: ["devices", "deviceSettings", "backups", "device"],
    tabs: ["devices"],
  },
  { key: "map", label: "Map", group: "overview", pages: ["floorplan"] },
  { key: "usage", label: "Usage", group: "overview", pages: ["usage"] },
  { key: "wifi", label: "Wi-Fi & mesh", group: "network", pages: ["wifi"] },
  { key: "guests", label: "Guest Wi-Fi", group: "network", pages: ["guestWifi"] },
  { key: "internet", label: "Internet", group: "network", pages: ["internet"] },
  { key: "localNetwork", label: "Local network", group: "network", pages: ["localNetwork"] },
  { key: "security", label: "Security", group: "network", pages: ["security"] },
  {
    key: "updates",
    label: "Updates",
    group: "system",
    pages: ["firmware", "firmwareRollouts", "firmwareSoftware", "firmwarePackages"],
  },
  { key: "health", label: "Health & logs", group: "system", pages: ["health"] },
  {
    key: "settings",
    label: "Settings",
    group: "system",
    pages: ["appSettings", "people"],
    tabs: ["appSettings"],
  },
];
export function sectionOf(page: PageKey) {
  return sections.find((s) => s.pages.includes(page))!;
}
export function pathOf(page: PageKey) {
  return pages.find((p) => p.key === page)!.path;
}

// Hub tabs reachable directly from the command palette.
export const hubTabLinks: {
  id: string;
  label: string;
  hint: string;
  path: string;
  keywords?: string;
  adminOnly?: boolean;
}[] = [
  {
    id: "tab-map-picture",
    label: "Network picture",
    hint: "Map",
    path: "/floor-plan?tab=picture",
    keywords: "connections topology infrastructure ports cables",
  },
  {
    id: "tab-map-live",
    label: "Live connections",
    hint: "Map",
    path: LIVE_CONNECTIONS_PATH,
    keywords: "flows conntrack sessions active connections",
    adminOnly: true,
  },
  { id: "tab-wifi-networks", label: "Networks", hint: "Wi-Fi & mesh", path: "/wifi?tab=networks" },
  {
    id: "tab-wifi-mesh",
    label: "Mesh & extend",
    hint: "Wi-Fi & mesh",
    path: "/wifi?tab=mesh",
    keywords: "mesh backhaul extender access point link by wi-fi",
  },
  { id: "tab-wifi-clients", label: "Clients", hint: "Wi-Fi & mesh", path: "/wifi?tab=clients" },
  { id: "tab-wifi-roaming", label: "Roaming", hint: "Wi-Fi & mesh", path: "/wifi?tab=roaming" },
  { id: "tab-wifi-channels", label: "Channels", hint: "Wi-Fi & mesh", path: "/wifi?tab=channels" },
  {
    id: "tab-wifi-users",
    label: "Wi-Fi users",
    hint: "Wi-Fi & mesh",
    path: "/wifi?tab=users",
    keywords: "radius accounts",
    adminOnly: true,
  },
  {
    id: "tab-internet-connection",
    label: "Connection",
    hint: "Internet",
    path: "/internet",
    keywords: "wan pppoe dhcp provider internet",
    adminOnly: true,
  },
  {
    id: "tab-internet-dual-wan",
    label: "Dual WAN",
    hint: "Internet",
    path: "/internet?tab=dual-wan",
    keywords: "mwan3 failover backup internet",
    adminOnly: true,
  },
  {
    id: "tab-internet-sqm",
    label: "Speed & smart queue",
    hint: "Internet",
    path: "/internet?tab=sqm",
    keywords: "sqm cake bufferbloat lag queue",
    adminOnly: true,
  },
  {
    id: "tab-internet-ddns",
    label: "Dynamic DNS",
    hint: "Internet",
    path: "/internet?tab=ddns",
    keywords: "ddns domain hostname",
    adminOnly: true,
  },
  {
    id: "tab-internet-ipv6",
    label: "IPv6",
    hint: "Internet",
    path: "/internet?tab=ipv6",
    keywords: "wan6 ula prefix ipv6",
    adminOnly: true,
  },
  {
    id: "tab-local-addresses",
    label: "Addresses",
    hint: "Local network",
    path: "/local-network?tab=addresses",
    keywords: "ipam ip leases",
  },
  {
    id: "tab-local-reservations",
    label: "Reservations",
    hint: "Local network",
    path: "/local-network?tab=reservations",
    keywords: "dhcp static lease",
  },
  {
    id: "tab-local-dhcp",
    label: "DHCP and DNS",
    hint: "Local network",
    path: "/local-network?tab=dhcp",
    keywords: "dnsmasq dhcp dns leases upstream resolvers",
    adminOnly: true,
  },
  {
    id: "tab-local-segments",
    label: "VLAN",
    hint: "Local network",
    path: "/local-network?tab=segments",
    keywords: "vlan plan network segments",
  },
  {
    id: "tab-local-path-test",
    label: "Path test",
    hint: "Local network",
    path: "/local-network?tab=path-test",
    keywords: "vlan cable test",
  },
  {
    id: "tab-security-port-forwarding",
    label: "Port forwarding",
    hint: "Security",
    path: "/security?tab=port-forwarding",
    keywords: "nat open port forward",
    adminOnly: true,
  },
  {
    id: "tab-security-firewall",
    label: "Firewall",
    hint: "Security",
    path: "/security?tab=firewall",
    keywords: "zones rules nat ipset firewall",
    adminOnly: true,
  },
  {
    id: "tab-security-upnp",
    label: "UPnP",
    hint: "Security",
    path: "/security?tab=upnp",
    keywords: "miniupnpd automatic port mapping",
    adminOnly: true,
  },
  {
    id: "tab-security-vpn",
    label: "VPN",
    hint: "Security",
    path: "/security?tab=vpn",
    keywords: "wireguard tunnel peer vpn",
    adminOnly: true,
  },
  {
    id: "tab-security-blocked",
    label: "Blocked clients",
    hint: "Security",
    path: "/security?tab=blocked",
    keywords: "block ipset drop reject clients",
    adminOnly: true,
  },
  {
    id: "tab-health-checks",
    label: "Checks",
    hint: "Health & logs",
    path: "/health?tab=checks",
    keywords: "monitoring health history",
  },
  {
    id: "tab-health-activity",
    label: "Activity",
    hint: "Health & logs",
    path: "/health?tab=activity",
    keywords: "audit log access history",
  },
  {
    id: "tab-health-diagnostics",
    label: "Diagnostics",
    hint: "Health & logs",
    path: "/health?tab=diagnostics",
    keywords: "ping traceroute dns tools led locate",
  },
];

// Old addresses still work: the server stored some of them in attention items, and bookmarks may use them.
export const legacyPaths: Record<string, string> = {
  "/configuration": "/wifi",
  "/map": "/floor-plan",
  // People is a tab of Settings now; the old address keeps working.
  "/people": "/preferences?tab=people",
  // Task hubs (H0): moved pages redirect to their new hub and tab.
  "/addresses": "/local-network",
  "/port-forwarding": "/security?tab=port-forwarding",
  "/checks": "/health?tab=checks",
  "/activity": "/health?tab=activity",
  "/network": "/floor-plan?tab=picture",
  "/network/plan": "/local-network?tab=segments",
  "/network/path-test": "/local-network?tab=path-test",
  // Older redirect chains kept working.
  "/monitoring": "/health?tab=checks",
  "/access": "/health?tab=activity",
};

export function mergeLegacyPath(legacy: string, search: string, hash: string): string {
  const mergedSearch =
    legacy.includes("?") && search.startsWith("?") ? "&" + search.slice(1) : search;
  return legacy + mergedSearch + hash;
}

export function resolveLegacyPath(pathname: string, search = "", hash = ""): string | null {
  const legacy = legacyPaths[pathname.replace(/\/+$/, "")];
  return legacy ? mergeLegacyPath(legacy, search, hash) : null;
}

function currentPage(): PageKey {
  const moved = resolveLegacyPath(
    window.location.pathname,
    window.location.search,
    window.location.hash,
  );
  if (moved) window.history.replaceState(null, "", moved);
  if (window.location.pathname.startsWith("/settings/")) return "deviceSettings";
  if (window.location.pathname.replace(/\/+$/, "") === "/firmware/advanced")
    return "firmwareSoftware"; // old combined page
  if (window.location.pathname.startsWith("/devices/")) return "device";
  const p = window.location.pathname.replace(/\/+$/, "") || "/";
  return pages.find((x) => x.path === p)?.key ?? "home";
}

// A sidebar section link asks its page to return to the section's first view, even when the
// address is already the section's first page.
export const SECTION_HOME_EVENT = "openmanage:section-home";

export function navigate(path: string) {
  if (window.location.pathname + window.location.search + window.location.hash !== path)
    window.history.pushState(null, "", path);
  window.dispatchEvent(new PopStateEvent("popstate"));
  window.scrollTo(0, 0);
}

export function usePage(): PageKey {
  const [page, setPage] = useState<PageKey>(currentPage);
  useEffect(() => {
    const on = () => setPage(currentPage());
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  return page;
}

export type DeviceTab = "overview" | "settings" | "status" | "tools" | "backups" | "updates";
export function deviceTabPath(id: string, tab: DeviceTab) {
  return tab === "settings"
    ? "/settings/" + id
    : "/devices/" + id + (tab === "overview" ? "" : "/" + tab);
}
// The device page lives at /devices/<id>[/status|/tools|/backups|/updates]; its settings tab keeps the existing /settings/<id> address.
function parseDeviceRoute(): { id: string; tab: DeviceTab } | null {
  const parts = window.location.pathname
    .replace(/\/+$/, "")
    .split("/")
    .filter(Boolean)
    .map(decodeURIComponent);
  if (parts[0] === "settings" && parts.length === 2) return { id: parts[1], tab: "settings" };
  if (parts[0] === "devices" && parts.length >= 2) {
    const rawTab = parts[2] === "firmware" ? "updates" : parts[2];
    const tab: DeviceTab =
      rawTab === "backups" || rawTab === "updates" || rawTab === "status" || rawTab === "tools"
        ? rawTab
        : "overview";
    return { id: parts[1], tab };
  }
  return null;
}
export function useDeviceRoute(): { id: string; tab: DeviceTab } | null {
  // Parse in this hook instead of deriving from usePage: every device tab maps to the same
  // page key, so a same-key navigation would otherwise not re-render the tab.
  const [route, setRoute] = useState(parseDeviceRoute);
  useEffect(() => {
    const on = () => setRoute(parseDeviceRoute());
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  return route;
}
