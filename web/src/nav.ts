import { useEffect, useState } from "react";

export const pages = [
  { path: "/", key: "home", label: "Home" },
  { path: "/devices", key: "devices", label: "Devices" },
  { path: "/settings", key: "deviceSettings", label: "Device settings" },
  { path: "/backups", key: "backups", label: "Backups" },
  { path: "/checks", key: "checks", label: "Checks" },
  { path: "/addresses", key: "ipam", label: "Addresses" },
  { path: "/usage", key: "usage", label: "Usage" },
  { path: "/preferences", key: "appSettings", label: "Settings" },
  { path: "/floor-plan", key: "floorplan", label: "Map" },
  { path: "/firmware", key: "firmware", label: "Updates" },
  { path: "/firmware/rollouts", key: "firmwareRollouts", label: "Rollouts" },
  { path: "/firmware/software", key: "firmwareSoftware", label: "Software" },
  { path: "/firmware/packages", key: "firmwarePackages", label: "Extra packages" },
  { path: "/wifi", key: "wifi", label: "Wi-Fi" },
  { path: "/guest-wifi", key: "guestWifi", label: "Guest Wi-Fi" },
  { path: "/port-forwarding", key: "portForwarding", label: "Port forwarding" },
  { path: "/internet-backup", key: "internetBackup", label: "Internet backup" },
  { path: "/network", key: "network", label: "Connections" },
  { path: "/network/plan", key: "networkPlan", label: "VLAN plan" },
  { path: "/network/path-test", key: "networkPathTest", label: "Path test" },
  { path: "/people", key: "people", label: "People" },
  { path: "/activity", key: "activity", label: "Activity" },
  { path: "/devices/:id", key: "device", label: "Device" },
] as const;
export type PageKey = (typeof pages)[number]["key"];

// Pages for experts: hidden from tabs in simple mode, still reachable by direct URL.
export const advancedPages: PageKey[] = [
  "networkPathTest",
  "firmwareSoftware",
  "firmwarePackages",
  "firmwareRollouts",
];

// isExpertOnlyPage says whether a page is hidden from tabs in Simple mode but still reachable
// by direct URL. The page shows a notice and a switch to Expert mode when opened this way.
export function isExpertOnlyPage(page: PageKey): boolean {
  return advancedPages.includes(page);
}

// Pages only administrators can use (hidden from tabs and the palette for others).
export const adminOnlyPages: PageKey[] = [
  "deviceSettings",
  "appSettings",
  "people",
  "portForwarding",
  "internetBackup",
];

export type SectionKey =
  | "home"
  | "devices"
  | "map"
  | "usage"
  | "updates"
  | "wifi"
  | "guests"
  | "portForwarding"
  | "internetBackup"
  | "addresses"
  | "network"
  | "activity"
  | "settings";
export type SectionGroup = "overview" | "network" | "care";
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
    pages: ["devices", "deviceSettings", "backups", "checks", "device"],
    tabs: ["devices", "checks"],
  },
  { key: "map", label: "Map", group: "overview", pages: ["floorplan"] },
  { key: "usage", label: "Usage", group: "overview", pages: ["usage"] },
  { key: "wifi", label: "Wi-Fi", group: "network", pages: ["wifi"] },
  { key: "guests", label: "Guest Wi-Fi", group: "network", pages: ["guestWifi"] },
  { key: "addresses", label: "Addresses", group: "network", pages: ["ipam"] },
  {
    key: "portForwarding",
    label: "Port forwarding",
    group: "network",
    pages: ["portForwarding"],
  },
  {
    key: "internetBackup",
    label: "Internet backup",
    group: "network",
    pages: ["internetBackup"],
  },
  {
    key: "network",
    label: "Connections",
    group: "network",
    pages: ["network", "networkPlan", "networkPathTest"],
    tabs: ["network", "networkPlan", "networkPathTest"],
  },
  {
    key: "updates",
    label: "Updates",
    group: "care",
    pages: ["firmware", "firmwareRollouts", "firmwareSoftware", "firmwarePackages"],
  },
  { key: "activity", label: "Activity", group: "care", pages: ["activity"] },
  {
    key: "settings",
    label: "Settings",
    group: "care",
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

// Old addresses still work: the server stored some of them in attention items, and bookmarks may use them.
const legacyPaths: Record<string, string> = {
  "/configuration": "/wifi",
  "/map": "/floor-plan",
  "/monitoring": "/checks",
  // People is a tab of Settings now; the old address keeps working.
  "/people": "/preferences?tab=people",
};

export function mergeLegacyPath(legacy: string, search: string, hash: string): string {
  const mergedSearch =
    legacy.includes("?") && search.startsWith("?") ? "&" + search.slice(1) : search;
  return legacy + mergedSearch + hash;
}

function currentPage(): PageKey {
  const legacy = legacyPaths[window.location.pathname.replace(/\/+$/, "")];
  if (legacy)
    window.history.replaceState(
      null,
      "",
      mergeLegacyPath(legacy, window.location.search, window.location.hash),
    );
  if (window.location.pathname.replace(/\/+$/, "") === "/access") return "activity"; // old address of the audit log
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
    const tab: DeviceTab =
      parts[2] === "backups" ||
      parts[2] === "updates" ||
      parts[2] === "status" ||
      parts[2] === "tools"
        ? parts[2]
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
