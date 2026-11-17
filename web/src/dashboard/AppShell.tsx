import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Search, LogOut, KeyRound, Moon, Sun, Bell, ChevronDown, Menu } from "lucide-react";
import type { Device } from "../types";
import { navigate, pathOf, sectionOf, sections, usePage } from "../nav";
import Sidebar, { sectionIcons } from "../components/Sidebar";
import GlobalSearch from "../components/GlobalSearch";
import { BottomSheet, Button, ModeSwitch } from "../components/ui";

// Top bar, sidebar, phone navigation, theme and account menu. Page content goes in children;
// modals go in overlays and render after the page.
export default function AppShell({
  username,
  role,
  devices,
  needsYou,
  simple,
  onSimpleChange,
  simpleBusy = false,
  onLogout,
  onChangePassword,
  children,
  overlays,
}: {
  username: string;
  role: string;
  devices: Device[];
  needsYou: number;
  simple: boolean;
  onSimpleChange: (simple: boolean) => void;
  simpleBusy?: boolean;
  onLogout: () => void;
  onChangePassword: () => void;
  children: ReactNode;
  overlays: ReactNode;
}) {
  const [theme, setTheme] = useState<"light" | "dark">(() =>
    document.documentElement.dataset.theme === "dark" ? "dark" : "light",
  );
  const [accountOpen, setAccountOpen] = useState(false),
    [moreOpen, setMoreOpen] = useState(false),
    [searchOpen, setSearchOpen] = useState(false);
  const closeSearch = () => {
    setSearchOpen(false);
    requestAnimationFrame(() => document.getElementById("mobile-search-toggle")?.focus());
  };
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
  const accountRef = useRef<HTMLDivElement>(null);
  function toggleTheme() {
    const next = theme === "dark" ? "light" : "dark";
    document.documentElement.dataset.theme = next;
    try {
      localStorage.setItem("om_theme", next);
    } catch {
      /* storage may be unavailable */
    }
    setTheme(next);
  }
  useEffect(() => {
    document
      .querySelector('meta[name="theme-color"]')
      ?.setAttribute("content", theme === "dark" ? "#080c12" : "#f4f6fb");
  }, [theme]);
  useEffect(() => {
    const on = (e: PointerEvent) => {
      if (!accountRef.current?.contains(e.target as Node)) setAccountOpen(false);
    };
    document.addEventListener("pointerdown", on);
    return () => document.removeEventListener("pointerdown", on);
  }, []);
  const page = usePage();
  const initials = username.slice(0, 2).toUpperCase();
  const roleText =
    role === "admin" ? "Administrator" : role === "operator" ? "Operator" : "Read-only";
  const phoneSections = sections.filter((x) => ["home", "devices", "wifi", "map"].includes(x.key));
  const moreSections = sections.filter((x) => !["home", "devices", "wifi", "map"].includes(x.key));
  const moreActive = moreSections.some((x) => x.key === sectionOf(page).key);
  return (
    <div className="shell">
      <a className="skip-link" href="#main-content">
        Skip to content
      </a>
      <Sidebar
        deviceCount={devices.length}
        simple={simple}
        rail={rail}
        onToggleRail={simple ? undefined : toggleRail}
      />
      <main className="main">
        <header className="topbar">
          <span className="topbar-section">{sectionOf(page).label}</span>
          <GlobalSearch devices={devices} />
          <div className="top-actions">
            <ModeSwitch simple={simple} onChange={onSimpleChange} busy={simpleBusy} />
            <Button
              id="mobile-search-toggle"
              variant="icon"
              mobileOnly
              ariaLabel="Search devices and pages"
              icon={<Search size={18} />}
              onClick={() => setSearchOpen(true)}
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
                <ChevronDown size={14} />
              </button>
              {accountOpen && (
                <div className="account-menu" role="menu">
                  <span className="account-role">{roleText}</span>
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setAccountOpen(false);
                      onChangePassword();
                    }}
                  >
                    <KeyRound size={14} /> Change password
                  </button>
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
        {searchOpen && (
          <div
            className="mobile-search"
            role="search"
            aria-label="Search devices and pages"
            onKeyDown={(e) => {
              if (e.key === "Escape") closeSearch();
            }}
          >
            <GlobalSearch devices={devices} autoFocus onClose={closeSearch} />
            <Button variant="ghost" onClick={closeSearch}>
              Close
            </Button>
          </div>
        )}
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
          </div>
        </BottomSheet>
      )}
    </div>
  );
}
