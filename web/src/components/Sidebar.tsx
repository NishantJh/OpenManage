import { Fragment } from "react";
import { navigate, pathOf, sectionOf, sections, usePage, advancedPages } from "../nav";
import type { SectionKey } from "../nav";
import {
  House,
  Router,
  MapPinned,
  Download,
  Wifi,
  QrCode,
  History,
  Users,
  ChartColumn,
  Settings2,
  Network,
} from "lucide-react";
import type { ReactNode } from "react";
import SupportLinks from "./SupportLinks";
import type { Tone } from "./ui";

export const sectionIcons: Record<SectionKey, ReactNode> = {
  home: <House size={16} />,
  devices: <Router size={16} />,
  map: <MapPinned size={16} />,
  usage: <ChartColumn size={16} />,
  updates: <Download size={16} />,
  wifi: <Wifi size={16} />,
  guests: <QrCode size={16} />,
  network: <Network size={16} />,
  people: <Users size={16} />,
  activity: <History size={16} />,
  settings: <Settings2 size={16} />,
};
export const sectionTones: Record<SectionKey, Tone> = {
  home: "blue",
  devices: "indigo",
  map: "teal",
  usage: "cyan",
  updates: "orange",
  wifi: "violet",
  guests: "amber",
  network: "green",
  people: "pink",
  activity: "slate",
  settings: "gray",
};
const groupLabel = { overview: "Overview", manage: "Manage" } as const;

export default function Sidebar({
  deviceCount,
  simple = false,
}: {
  deviceCount: number;
  simple?: boolean;
}) {
  const section = sectionOf(usePage());
  // A section with only advanced pages would be hidden too; none today, but keep the rule.
  const visible = sections.filter(
    (s) => !simple || s.pages.some((p) => !advancedPages.includes(p)),
  );
  return (
    <aside className="sidebar">
      <div className="brand">
        <a
          className="brand-link"
          href="/"
          title="OpenManage home"
          onClick={(e) => {
            if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
            e.preventDefault();
            navigate("/");
          }}
        >
          <div className="brand-icon">
            <Router size={21} />
          </div>
          <div>
            <b>OpenManage</b>
            <small>YOUR OPENWRT DEVICES</small>
          </div>
        </a>
      </div>
      <nav aria-label="Main">
        {(["overview", "manage"] as const).map((group) => (
          <Fragment key={group}>
            <div className="nav-group">{groupLabel[group]}</div>
            {visible
              .filter((s) => s.group === group)
              .map((s) => {
                const to = pathOf(s.pages[0]);
                const active = s.key === section.key;
                return (
                  <a
                    key={s.key}
                    href={to}
                    data-label={s.label}
                    className={`tone-${sectionTones[s.key]}${active ? " active" : ""}`}
                    aria-current={active ? "page" : undefined}
                    onClick={(e) => {
                      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                      e.preventDefault();
                      navigate(to);
                    }}
                  >
                    <span className="side-icon">{sectionIcons[s.key]}</span>
                    <span className="side-label">{s.label}</span>
                    {s.key === "devices" && <span className="count">{deviceCount}</span>}
                  </a>
                );
              })}
          </Fragment>
        ))}
      </nav>
      <div className="sidebar-bottom">
        <div className="support">
          <small>Free for personal use</small>
          <SupportLinks />
          <a
            className="support-license"
            href="https://github.com/NishantJh/OpenManage/blob/main/COMMERCIAL.md"
            target="_blank"
            rel="noopener noreferrer"
          >
            Commercial license
          </a>
        </div>
      </div>
    </aside>
  );
}
