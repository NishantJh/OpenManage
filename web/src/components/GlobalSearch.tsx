import { useEffect, useRef, useState } from "react";
import { Search } from "lucide-react";
import { navigate, pages } from "../nav";
import type { Device } from "../types";

// Top-bar search over pages and enrolled devices. Client search belongs to the Wi-Fi page.
export default function GlobalSearch({
  devices,
  autoFocus = false,
  onClose,
}: {
  devices: Device[];
  autoFocus?: boolean;
  onClose?: () => void;
}) {
  const [query, setQuery] = useState(""),
    [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null),
    inputRef = useRef<HTMLInputElement>(null);
  useEffect(() => {
    const on = (e: PointerEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", on);
    return () => document.removeEventListener("pointerdown", on);
  }, []);
  useEffect(() => {
    if (autoFocus) inputRef.current?.focus();
  }, [autoFocus]);
  // "/" or Ctrl/Cmd+K jumps to search, unless the person is typing in a field.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null,
        typing =
          !!t && (t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName));
      const combo = (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k";
      if (!combo && !(e.key === "/" && !typing && !e.ctrlKey && !e.metaKey && !e.altKey)) return;
      const input = inputRef.current;
      if (!input || input.offsetParent === null) return;
      e.preventDefault();
      input.focus();
      input.select();
      setOpen(true);
    };
    document.addEventListener("keydown", on);
    return () => document.removeEventListener("keydown", on);
  }, []);
  const q = query.trim().toLowerCase();
  const pageHits = q
    ? pages.filter((p) => !p.path.includes(":") && p.label.toLowerCase().includes(q)).slice(0, 4)
    : [];
  const deviceHits = q
    ? devices
        .filter((d) => [d.name, d.address, d.model, d.firmware].join(" ").toLowerCase().includes(q))
        .slice(0, 6)
    : [];
  function go(path: string) {
    setOpen(false);
    setQuery("");
    onClose?.();
    navigate(path);
  }
  return (
    <div className="global-search" ref={ref}>
      <Search size={16} />
      <input
        ref={inputRef}
        aria-label="Search devices and pages"
        placeholder="Search devices and pages"
        value={query}
        onChange={(e) => {
          setQuery(e.target.value);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            setOpen(false);
            if (onClose) onClose();
            else e.currentTarget.blur();
          }
          if (e.key === "Enter") {
            const hit = deviceHits[0] ? "/devices/" + deviceHits[0].id : pageHits[0]?.path;
            if (hit) {
              e.preventDefault();
              go(hit);
            }
          }
        }}
      />
      {!query && (
        <kbd className="search-hint" aria-hidden="true">
          /
        </kbd>
      )}
      {open && q && (
        <div className="search-results" role="listbox">
          {pageHits.length > 0 && (
            <div className="search-group">
              <small>Pages</small>
              {pageHits.map((p) => (
                <button
                  key={p.key}
                  type="button"
                  role="option"
                  aria-selected="false"
                  onClick={() => go(p.path)}
                >
                  {p.label}
                </button>
              ))}
            </div>
          )}
          {deviceHits.length > 0 && (
            <div className="search-group">
              <small>Devices</small>
              {deviceHits.map((d) => (
                <button
                  key={d.id}
                  type="button"
                  role="option"
                  aria-selected="false"
                  onClick={() => go("/devices/" + d.id)}
                >
                  <b>{d.name}</b>
                  <span>{d.address}</span>
                </button>
              ))}
            </div>
          )}
          {!pageHits.length && !deviceHits.length && (
            <div className="search-empty">No matches.</div>
          )}
        </div>
      )}
    </div>
  );
}
