import { Fragment } from "react";
import {
  navigate,
  pathOf,
  sectionOf,
  sections,
  usePage,
  advancedPages,
  SECTION_HOME_EVENT,
} from "../nav";
import type { SectionKey } from "../nav";
import {
  House,
  Router,
  MapPinned,
  Download,
  Wifi,
  QrCode,
  History,
  Hash,
  PanelLeftClose,
  PanelLeftOpen,
  ChartColumn,
  Settings2,
  Network,
  Pin,
  DoorOpen,
  Split,
} from "lucide-react";
import type { ReactNode } from "react";
import type { Device } from "../types";
import { useUIPrefsContext } from "../useUIPrefs";
import SupportLinks from "./SupportLinks";
import { Button, Checkbox, Disclosure } from "./ui";
import type { Tone } from "./ui";

export const sectionIcons: Record<SectionKey, ReactNode> = {
  home: <House size={16} />,
  devices: <Router size={16} />,
  map: <MapPinned size={16} />,
  usage: <ChartColumn size={16} />,
  updates: <Download size={16} />,
  wifi: <Wifi size={16} />,
  guests: <QrCode size={16} />,
  portForwarding: <DoorOpen size={16} />,
  internetBackup: <Split size={16} />,
  network: <Network size={16} />,
  addresses: <Hash size={16} />,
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
  portForwarding: "teal",
  internetBackup: "green",
  network: "green",
  addresses: "pink",
  activity: "slate",
  settings: "gray",
};
const groupLabel = { overview: "Overview", network: "Network", care: "Care" } as const;

export default function Sidebar({
  devices,
  deviceCount,
  needsYou,
  updatesReady,
  simple = false,
  rail = false,
  onToggleRail,
}: {
  devices: Device[];
  deviceCount: number;
  needsYou: number;
  updatesReady: number;
  simple?: boolean;
  rail?: boolean;
  onToggleRail?: () => void;
}) {
  const section = sectionOf(usePage());
  const ui = useUIPrefsContext();
  const { prefs, togglePin, isPinned } = ui;
  // A section with only advanced pages would be hidden too; none today, but keep the rule.
  const visible = sections.filter(
    (s) => !simple || s.pages.some((p) => !advancedPages.includes(p)),
  );
  const pinnedPages = simple ? [] : sections.filter((s) => isPinned("page-" + s.key));
  const pinnedDevices = simple ? [] : devices.filter((d) => isPinned("dev-" + d.id));
  return (
    <aside className={`sidebar${rail ? " sidebar-rail" : ""}`}>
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
        {!simple && (pinnedPages.length > 0 || pinnedDevices.length > 0) && (
          <>
            <div className="nav-group">Pinned</div>
            {pinnedPages.map((s) => {
              const to = pathOf(s.pages[0]);
              const active = s.key === section.key;
              return (
                <a
                  key={"pin-" + s.key}
                  href={to}
                  className={`side-pinned tone-${sectionTones[s.key]}${active ? " active" : ""}`}
                  aria-current={active ? "page" : undefined}
                  onClick={(e) => {
                    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                    e.preventDefault();
                    window.dispatchEvent(new CustomEvent(SECTION_HOME_EVENT, { detail: s.key }));
                    navigate(to);
                  }}
                >
                  <span className="side-icon">{sectionIcons[s.key]}</span>
                  <span className="side-label">{s.label}</span>
                </a>
              );
            })}
            {pinnedDevices.map((d) => (
              <a
                key={"pin-dev-" + d.id}
                href={"/devices/" + d.id}
                className="side-pinned tone-indigo"
                onClick={(e) => {
                  if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                  e.preventDefault();
                  navigate("/devices/" + d.id);
                }}
              >
                <span className="side-icon">
                  <Router size={16} />
                </span>
                <span className="side-label">{d.name}</span>
              </a>
            ))}
          </>
        )}
        {(["overview", "network", "care"] as const).map((group) => (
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
                      window.dispatchEvent(new CustomEvent(SECTION_HOME_EVENT, { detail: s.key }));
                      navigate(to);
                    }}
                  >
                    <span className="side-icon">{sectionIcons[s.key]}</span>
                    <span className="side-label">{s.label}</span>
                    {s.key === "devices" &&
                      (needsYou > 0 ? (
                        <span
                          className="count count-attention"
                          title={needsYou + " need you"}
                          aria-label={needsYou + " need you"}
                        >
                          {needsYou}
                        </span>
                      ) : (
                        <span className="count">{deviceCount}</span>
                      ))}
                    {s.key === "updates" && updatesReady > 0 && (
                      <span
                        className="count count-attention"
                        title={updatesReady + " ready"}
                        aria-label={updatesReady + " ready"}
                      >
                        {updatesReady}
                      </span>
                    )}
                  </a>
                );
              })}
          </Fragment>
        ))}
      </nav>
      <div className="sidebar-bottom">
        {!simple && !rail && (
          <Disclosure
            className="side-pin-editor"
            title="Pin to sidebar"
            count={prefs.pins.length || undefined}
            icon={<Pin size={16} />}
          >
            <div className="side-pin-list">
              {sections.map((s) => (
                <Checkbox
                  key={"pin-" + s.key}
                  checked={isPinned("page-" + s.key)}
                  onChange={() => void togglePin("page-" + s.key)}
                  label={s.label}
                />
              ))}
              {devices.map((d) => (
                <Checkbox
                  key={"pin-dev-" + d.id}
                  checked={isPinned("dev-" + d.id)}
                  onChange={() => void togglePin("dev-" + d.id)}
                  label={d.name}
                />
              ))}
            </div>
          </Disclosure>
        )}
        {onToggleRail && (
          <Button
            variant="icon"
            className="rail-toggle"
            ariaPressed={rail}
            ariaLabel={rail ? "Expand the sidebar" : "Collapse the sidebar"}
            title={rail ? "Expand the sidebar" : "Collapse the sidebar"}
            onClick={onToggleRail}
            icon={rail ? <PanelLeftOpen size={16} /> : <PanelLeftClose size={16} />}
          >
            {rail ? null : <span className="rail-toggle-label">Collapse sidebar</span>}
          </Button>
        )}
        <div className="support">
          <small>
            Free for personal use ·{" "}
            <a
              className="support-license"
              href="https://github.com/NishantJh/OpenManage/blob/main/COMMERCIAL.md"
              target="_blank"
              rel="noopener noreferrer"
            >
              Commercial license
            </a>
          </small>
          <SupportLinks />
        </div>
      </div>
    </aside>
  );
}
