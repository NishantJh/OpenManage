// Pure parts of the command palette: item shape and filtering.
export type PaletteGroup = "Go to" | "Devices" | "Actions";
export type PaletteItem = {
  id: string;
  group: PaletteGroup;
  label: string;
  hint?: string; // right-hand text: section, address, key
  keywords?: string;
  run: () => void;
};

const groupOrder: PaletteGroup[] = ["Go to", "Devices", "Actions"];

// Matches every word of the query against label, hint and keywords. A label that starts with
// the query ranks first. Empty query shows pages and actions only (no long device list).
export function filterItems(items: PaletteItem[], query: string, limit = 12): PaletteItem[] {
  const q = query.trim().toLowerCase();
  if (!q) return items.filter((i) => i.group !== "Devices").slice(0, limit);
  const words = q.split(/\s+/);
  const scored: { item: PaletteItem; score: number; order: number }[] = [];
  items.forEach((item, order) => {
    const label = item.label.toLowerCase(),
      hay = `${label} ${item.hint ?? ""} ${item.keywords ?? ""}`.toLowerCase();
    if (!words.every((w) => hay.includes(w))) return;
    scored.push({ item, score: label.startsWith(q) ? 0 : label.includes(q) ? 1 : 2, order });
  });
  scored.sort((a, b) => a.score - b.score || a.order - b.order);
  return scored.slice(0, limit).map((s) => s.item);
}

// Groups keep a fixed order so the list does not jump while typing.
export function groupItems(items: PaletteItem[]): { group: PaletteGroup; items: PaletteItem[] }[] {
  return groupOrder
    .map((group) => ({ group, items: items.filter((i) => i.group === group) }))
    .filter((g) => g.items.length > 0);
}
