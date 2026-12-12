// Keyboard shortcuts (docs/ui-redesign.md 2.2). Pure parts live here so they can be tested.
// Single keys work in both modes, never while typing in a field, and none changes a device.
import type { PageKey } from "./nav";

export type ShortcutAction =
  | { type: "palette" }
  | { type: "help" }
  | { type: "rail" }
  | { type: "chord" }
  | { type: "go"; page: PageKey };

// `g` then one of these keys.
export const goKeys: Record<string, { page: PageKey; label: string }> = {
  h: { page: "home", label: "Home" },
  d: { page: "devices", label: "Devices" },
  w: { page: "wifi", label: "Wi-Fi & mesh" },
  i: { page: "internet", label: "Internet" },
  l: { page: "localNetwork", label: "Local network" },
  a: { page: "localNetwork", label: "Local network" },
  m: { page: "floorplan", label: "Map" },
  u: { page: "firmware", label: "Updates" },
  s: { page: "appSettings", label: "Settings" },
};

export const shortcutList: { keys: string; does: string }[] = [
  { keys: "Ctrl/⌘ K  or  /", does: "Open search and commands" },
  {
    keys: "g then h d w i l m u s",
    does: "Go to Home, Devices, Wi-Fi & mesh, Internet, Local network (also g a), Map, Updates, Settings",
  },
  { keys: "[", does: "Fold or open the sidebar (Expert)" },
  { keys: "?", does: "Show this list" },
  { keys: "Esc", does: "Close what is open" },
];

export function isTyping(t: EventTarget | null): boolean {
  const el = t as HTMLElement | null;
  return !!el && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName));
}

export type KeyLike = {
  key: string;
  ctrlKey: boolean;
  metaKey: boolean;
  altKey: boolean;
  target: EventTarget | null;
};

// Decides what a key press means. `chord` is true right after a `g`. Returns null when the
// key is not ours. Ctrl/⌘ K works even while typing; single keys never do.
export function shortcutFor(e: KeyLike, chord: boolean): ShortcutAction | null {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") return { type: "palette" };
  if (e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target)) return null;
  if (chord) {
    const hit = goKeys[e.key.toLowerCase()];
    return hit ? { type: "go", page: hit.page } : null;
  }
  switch (e.key) {
    case "/":
      return { type: "palette" };
    case "?":
      return { type: "help" };
    case "[":
      return { type: "rail" };
    case "g":
      return { type: "chord" };
  }
  return null;
}
