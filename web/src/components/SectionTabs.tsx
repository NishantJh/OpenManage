import {
  adminOnlyPages,
  navigate,
  pages,
  pathOf,
  sectionOf,
  useDeviceRoute,
  usePage,
  advancedPages,
  type PageKey,
} from "../nav";
import { Tabs } from "./ui";

// Tabs for the pages inside one sidebar section. Pages only administrators can use are hidden
// for everyone else, and simple mode hides the expert pages. Deep links still open them.
export default function SectionTabs({ role, simple = false }: { role: string; simple?: boolean }) {
  const page = usePage(),
    section = sectionOf(page),
    route = useDeviceRoute();
  const keys = (section.tabs ?? section.pages).filter(
    (k) =>
      k !== "device" &&
      (role === "admin" || !adminOnlyPages.includes(k)) &&
      // Extra packages needs admin or operator; read-only users would get an empty page.
      (k !== "firmwarePackages" || role === "admin" || role === "operator") &&
      (!simple || !advancedPages.includes(k)),
  );
  if (route) return null;
  // Settings carries its own tab row and adds People to it, so the page shows one row (P3).
  if (page === "appSettings" && role === "admin") return null;
  if (keys.length < 2) return null;
  return (
    <div className="page-tabs">
      <Tabs
        label={section.label + " pages"}
        value={(keys.includes(page) ? page : "") as PageKey}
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
