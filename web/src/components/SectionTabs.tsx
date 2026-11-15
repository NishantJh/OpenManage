import { navigate, pages, pathOf, sectionOf, useDeviceRoute, usePage, advancedPages } from "../nav";
import type { PageKey } from "../nav";
import { Tabs } from "./ui";

const adminOnly: PageKey[] = ["deviceSettings", "appSettings", "people"];

// Tabs for the pages inside one sidebar section. Pages only administrators can use are hidden
// for everyone else, and simple mode hides the expert pages. Deep links still open them.
export default function SectionTabs({ role, simple = false }: { role: string; simple?: boolean }) {
  const page = usePage(),
    section = sectionOf(page),
    route = useDeviceRoute();
  const keys = (section.tabs ?? section.pages).filter(
    (k) =>
      k !== "device" &&
      (role === "admin" || !adminOnly.includes(k)) &&
      (!simple || !advancedPages.includes(k)),
  );
  if (route) return null;
  if (keys.length < 2) return null;
  return (
    <div className="page-tabs">
      <Tabs
        label={section.label + " pages"}
        value={keys.includes(page) ? page : keys[0]}
        onChange={(k) => navigate(pathOf(k))}
        items={keys.map((k) => ({
          key: k,
          label: pages.find((p) => p.key === k)!.label,
          href: pathOf(k),
        }))}
      />
    </div>
  );
}
