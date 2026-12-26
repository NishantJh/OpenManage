import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Search, LogOut, KeyRound, Moon, Palette, Sun, Bell, Menu } from "lucide-react";
import type { Device, NetworkState, Role } from "../types";
import {
  adminOnlyPages,
  hubTabLinks,
  navigate,
  pages,
  pathOf,
  sectionOf,
  sections,
  usePage,
} from "../nav";
import { isApOnlyMode } from "../networkMode";
import { useOptionalNetworkState } from "../networkState";
import { shortcutFor } from "../shortcuts";
import Sidebar, { sectionIcons } from "../components/Sidebar";
import SupportLinks from "../components/SupportLinks";
import {
  APPEARANCE_EVENT,
  BottomSheet,
  Button,
  Chevron,
  CommandPalette,
  ModeSwitch,
  ShortcutSheet,
  readAppearancePrefs,
  roleLabel,
  saveAppearancePrefs,
} from "../components/ui";
import type { PaletteItem } from "../components/ui";

// Top bar, sidebar, phone navigation, theme and account menu. Page content goes in children;
// modals go in overlays and render after the page.
export default function AppShell({
  username,
  role,
  devices,
  needsYou,
  devicesNeedYou,
  updatesReady,
  simple,
  onSimpleChange,
  simpleBusy = false,
  onLogout,
  onChangePassword,
  onTwoStep,
  onApiTokens,
  onAddDevice,
  onAddRouter,
  networkState: networkStateProp,
  children,
  overlays,
}: {
  username: string;
  role: Role;
  devices: Device[];
  needsYou: number;
  devicesNeedYou: number;
  updatesReady: number;
  simple: boolean;
  onSimpleChange: (simple: boolean) => void;
  simpleBusy?: boolean;
  onLogout: () => void;
  onChangePassword: () => void;
  onTwoStep: () => void;
  onApiTokens: () => void;
  onAddDevice: () => void;
  onAddRouter?: () => void;
  networkState?: NetworkState | null;
  children: ReactNode;
  overlays: ReactNode;
}) {
  const networkCtx = useOptionalNetworkState();
  const apOnly = isApOnlyMode(
    networkStateProp !== undefined ? networkStateProp : networkCtx?.state,
  );
  const [theme, setTheme] = useState<"light" | "dark">(() =>
    document.documentElement.dataset.theme === "dark" ? "dark" : "light",
  );
  const [accountOpen, setAccountOpen] = useState(false),
    [moreOpen, setMoreOpen] = useState(false),
    [paletteOpen, setPaletteOpen] = useState(false),
    [helpOpen, setHelpOpen] = useState(false);
  // Expert can fold the sidebar to icons; it also folds by itself under 1100 px (CSS).
  const [railPref, setRailPref] = useState(() => {
    try {
      return localStorage.getItem("om_rail") === "1";
    } catch {
      return false;
    }
  });
  const rail = railPref && !simple;
  function toggleRail() {
    const next = !railPref;
    setRailPref(next);
    try {
      localStorage.setItem("om_rail", next ? "1" : "0");
    } catch {
      /* storage may be unavailable */
    }
  }
  // Keyboard shortcuts. `g` waits briefly for the second key.
  const chordRef = useRef(0);
  const keyState = useRef({ simple, toggleRail });
  useEffect(() => {
    keyState.current = { simple, toggleRail };
  });
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if (document.querySelector('[role="dialog"][aria-modal="true"]')) return;
      const action = shortcutFor(e, performance.now() < chordRef.current);
      chordRef.current = 0;
      if (!action) return;
      if (action.type === "chord") chordRef.current = performance.now() + 1500;
      else if (action.type === "palette") setPaletteOpen(true);
      else if (action.type === "help") setHelpOpen(true);
      else if (action.type === "rail") {
        if (!keyState.current.simple) keyState.current.toggleRail();
      } else if (action.type === "go") navigate(pathOf(action.page));
      if (action.type !== "chord") e.preventDefault();
    };
    document.addEventListener("keydown", on);
    return () => document.removeEventListener("keydown", on);
  }, []);
  const accountRef = useRef<HTMLDivElement>(null);
  function toggleTheme() {
    const next = theme === "dark" ? "light" : "dark";
    saveAppearancePrefs({ theme: next });
    setTheme(next);
  }
  useEffect(() => {
    const onAppearance = () => setTheme(readAppearancePrefs().theme);
    window.addEventListener(APPEARANCE_EVENT, onAppearance);
    return () => window.removeEventListener(APPEARANCE_EVENT, onAppearance);
  }, []);
  useEffect(() => {
    const on = (e: PointerEvent) => {
      if (!accountRef.current?.contains(e.target as Node)) setAccountOpen(false);
    };
    document.addEventListener("pointerdown", on);
    return () => document.removeEventListener("pointerdown", on);
  }, []);
  const page = usePage();
  const paletteItems: PaletteItem[] = [
    ...pages
      .filter((x) => !x.path.includes(":") && (role === "admin" || !adminOnlyPages.includes(x.key)))
      .map((x) => ({
        id: "page-" + x.key,
        group: "Go to" as const,
        label: x.label,
        hint: sectionOf(x.key).label === x.label ? undefined : sectionOf(x.key).label,
        run: () => navigate(x.path),
      })),
    ...hubTabLinks
      .filter((t) => role === "admin" || !t.adminOnly)
      .map((t) => ({
        id: t.id,
        group: "Go to" as const,
        label: t.label,
        hint: t.hint,
        keywords: t.keywords,
        run: () => navigate(t.path),
      })),
    ...devices.map((d) => ({
      id: "dev-" + d.id,
      group: "Devices" as const,
      label: d.name,
      hint: d.address,
      keywords: [d.model, d.firmware].join(" "),
      run: () => navigate("/devices/" + d.id),
    })),
    ...(role === "readonly"
      ? []
      : [{ id: "act-add", group: "Actions" as const, label: "Add a device", run: onAddDevice }]),
    {
      id: "act-theme",
      group: "Actions" as const,
      label: theme === "dark" ? "Switch to light theme" : "Switch to dark theme",
      keywords: "appearance mode",
      run: toggleTheme,
    },
    {
      id: "act-color",
      group: "Actions" as const,
      label: "Change background or color",
      keywords: "appearance theme colour accent gray grey black navy white blue teal purple pink",
      run: () => navigate("/preferences?tab=appearance"),
    },
    {
      id: "act-mode",
      group: "Actions" as const,
      label: simple ? "Switch to Expert" : "Switch to Simple",
      keywords: "depth mode",
      run: () => onSimpleChange(!simple),
    },
    {
      id: "act-guest",
      group: "Actions" as const,
      label: "Share guest Wi-Fi",
      run: () => navigate("/guest-wifi"),
    },
    {
      id: "act-backup",
      group: "Actions" as const,
      label: "Back up a device",
      run: () => navigate("/backups"),
    },
    ...(role === "admin"
      ? [
          {
            id: "feat-sqm",
            group: "Actions" as const,
            label: "SQM (smart queue)",
            hint: "Stops lag when the line is busy",
            keywords: "sqm cake bufferbloat lag latency queue router",
            run: () => navigate("/internet?tab=sqm"),
          },
          {
            id: "feat-mesh",
            group: "Actions" as const,
            label: "Mesh: join an access point",
            hint: "Add device",
            keywords: "mesh wds 802.11s backhaul wireless ap wi-fi link",
            run: onAddDevice,
          },
          {
            id: "feat-speed",
            group: "Actions" as const,
            label: "AP speed test",
            hint: "Pick an access point",
            keywords: "iperf throughput speed link ap",
            run: () => navigate("/devices"),
          },
        ]
      : []),
    {
      id: "feat-dfs",
      group: "Actions" as const,
      label: "DFS channels",
      hint: "Wi-Fi",
      keywords: "dfs radar 5ghz channel wi-fi",
      run: () => navigate("/wifi?tab=channels"),
    },
    {
      id: "act-keys",
      group: "Actions" as const,
      label: "Keyboard shortcuts",
      hint: "?",
      run: () => setHelpOpen(true),
    },
    ...(apOnly
      ? [
          ...(role !== "readonly" && onAddRouter
            ? [
                {
                  id: "act-add-router",
                  group: "Actions" as const,
                  label: "Add an OpenWrt router",
                  keywords: "gateway router ap-only setup",
                  run: onAddRouter,
                },
              ]
            : []),
          {
            id: "act-aponly-router-settings",
            group: "Actions" as const,
            label: "Open a port (needs OpenWrt router)",
            hint: "Firewall / DNS",
            keywords: "port forward nat dns firewall router",
            run: () => navigate("/"),
          },
          {
            id: "act-aponly-dhcp",
            group: "Actions" as const,
            label: "DHCP reservations (not managed)",
            hint: "Copy list",
            keywords: "dhcp reservations router copy",
            run: () => navigate("/local-network?tab=reservations"),
          },
        ]
      : []),
  ];
  const initials = username.slice(0, 2).toUpperCase();
  const roleText = roleLabel(role);
  // Bottom bar order from the mockup: Home, Devices, Wi-Fi, Map, then More.
  const phoneKeys = ["home", "devices", "wifi", "map"];
  const phoneSections = phoneKeys.flatMap((k) => sections.filter((x) => x.key === k));
  const moreSections = sections.filter((x) => !["home", "devices", "wifi", "map"].includes(x.key));
  const moreActive = moreSections.some((x) => x.key === sectionOf(page).key);
  return (
    <div className="shell">
      <a className="skip-link" href="#main-content">
        Skip to content
      </a>
      <Sidebar
        devices={devices}
        deviceCount={devices.length}
        devicesNeedYou={devicesNeedYou}
        updatesReady={updatesReady}
        simple={simple}
        rail={rail}
        onToggleRail={simple ? undefined : toggleRail}
      />
      <main className="main">
        <header className="topbar">
          <span className="topbar-section" title={sectionOf(page).label}>
            {sectionOf(page).label}
          </span>
          <button
            type="button"
            className="global-search global-search-btn"
            onClick={() => setPaletteOpen(true)}
          >
            <Search size={16} />
            <span>Search devices, settings, actions</span>
            <kbd className="search-hint" aria-hidden="true">
              {/Mac|iPhone|iPad/.test(navigator.platform) ? "\u2318 K" : "Ctrl K"}
            </kbd>
          </button>
          <div className="top-actions">
            <ModeSwitch simple={simple} onChange={onSimpleChange} busy={simpleBusy} />
            <Button
              id="mobile-search-toggle"
              variant="icon"
              mobileOnly
              ariaLabel="Search devices and pages"
              icon={<Search size={18} />}
              onClick={() => setPaletteOpen(true)}
            />
            <button
              className="icon-btn theme-toggle"
              onClick={toggleTheme}
              aria-pressed={theme === "dark"}
              title={theme === "dark" ? "Switch to light theme" : "Switch to dark theme"}
              aria-label={theme === "dark" ? "Switch to light theme" : "Switch to dark theme"}
            >
              {theme === "dark" ? <Sun size={18} /> : <Moon size={18} />}
            </button>
            <a
              className="icon-btn bell"
              href="/"
              onClick={(e) => {
                e.preventDefault();
                navigate("/");
              }}
              title={needsYou ? needsYou + " need you" : "Nothing needs you now"}
              aria-label={needsYou ? needsYou + " items need you" : "Nothing needs you now"}
            >
              <Bell size={18} />
              {needsYou > 0 && <span className="badge">{needsYou}</span>}
            </a>
            <div className="account" ref={accountRef}>
              <button
                type="button"
                className="account-btn"
                aria-expanded={accountOpen}
                aria-haspopup="menu"
                onClick={() => setAccountOpen((v) => !v)}
              >
                <span className="avatar">{initials}</span>
                <span className="account-name">{username}</span>
                <Chevron size="sm" open={accountOpen} />
              </button>
              {accountOpen && (
                <div className="account-menu" role="menu">
                  <span className="account-role">{roleText}</span>
                  {[
                    {
                      label: "Colors and theme",
                      run: () => navigate("/preferences?tab=appearance"),
                      show: true,
                      icon: <Palette size={14} />,
                    },
                    { label: "Change password", run: onChangePassword, show: true },
                    { label: "Two-step login", run: onTwoStep, show: true },
                    { label: "API tokens", run: onApiTokens, show: role === "admin" },
                  ]
                    .filter((item) => item.show)
                    .map((item) => (
                      <button
                        key={item.label}
                        type="button"
                        role="menuitem"
                        onClick={() => {
                          setAccountOpen(false);
                          item.run();
                        }}
                      >
                        {item.icon ?? <KeyRound size={14} />} {item.label}
                      </button>
                    ))}
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setAccountOpen(false);
                      void onLogout();
                    }}
                  >
                    <LogOut size={14} /> Sign out
                  </button>
                </div>
              )}
            </div>
          </div>
        </header>
        <nav className="mobile-nav" aria-label="Sections">
          {phoneSections.map((x) => (
            <a
              key={x.key}
              href={pathOf(x.pages[0])}
              data-label={x.label}
              className={x.key === sectionOf(page).key ? "active" : ""}
              aria-current={x.key === sectionOf(page).key ? "page" : undefined}
              onClick={(e) => {
                if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                e.preventDefault();
                navigate(pathOf(x.pages[0]));
              }}
            >
              {sectionIcons[x.key]}
              <span>{x.label}</span>
            </a>
          ))}
          <Button
            variant="nav"
            className="mobile-nav-more"
            active={moreActive}
            ariaExpanded={moreOpen}
            ariaHasPopup="dialog"
            onClick={() => setMoreOpen(true)}
            icon={<Menu size={18} />}
          >
            More
          </Button>
        </nav>
        {children}
      </main>
      {overlays}
      {paletteOpen && <CommandPalette items={paletteItems} onClose={() => setPaletteOpen(false)} />}
      {helpOpen && <ShortcutSheet onClose={() => setHelpOpen(false)} />}
      {moreOpen && (
        <BottomSheet title="More" onClose={() => setMoreOpen(false)}>
          <div className="ui-stack">
            {moreSections.map((x) => (
              <Button
                key={x.key}
                variant="ghost"
                icon={sectionIcons[x.key]}
                className="ui-more-link"
                onClick={() => {
                  setMoreOpen(false);
                  navigate(pathOf(x.pages[0]));
                }}
              >
                {x.label}
              </Button>
            ))}
            <div className="support support-mobile">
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
        </BottomSheet>
      )}
    </div>
  );
}
