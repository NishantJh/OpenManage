import type { CatalogSection, SettingField } from "../types";

// Left catalog and right panel helpers for the device Settings tab. The catalog itself comes
// from the server; these functions only group, order and search it.

export const catalogGroupOrder = ["System", "Network", "Services", "Expert"];

// The server keeps the LuCI groups. The page shows System, Network, Services and Expert.
export function catalogGroupName(group: string) {
  if (group === "Advanced") return "Expert";
  if (group === "Software") return "System";
  return group;
}

export function orderCatalog<T extends { group: string }>(pages: T[]) {
  const rank = (group: string) => {
    const at = catalogGroupOrder.indexOf(catalogGroupName(group));
    return at < 0 ? catalogGroupOrder.length : at;
  };
  return pages
    .map((page, index) => ({ page, index }))
    .sort((a, b) => rank(a.page.group) - rank(b.page.group) || a.index - b.index)
    .map((entry) => entry.page);
}

type SearchablePage = {
  key?: string;
  label: string;
  group: string;
  fields: Pick<SettingField, "key" | "label" | "help">[];
};

// Search matches plain labels, help text and UCI package/type/option names across fields and sections.
export function filterCatalog<T extends SearchablePage>(
  pages: T[],
  query: string,
  sections: CatalogSection[] = [],
) {
  const needle = query.trim().toLowerCase();
  if (!needle) return pages;
  return pages.filter((page) => {
    const pageSections = page.key ? sections.filter((s) => s.page === page.key) : [];
    const haystack = [
      page.label,
      page.group,
      ...page.fields.flatMap((f) => [f.label, f.help ?? "", f.key]),
      ...pageSections.flatMap((s) => [
        s.label,
        s.singular,
        s.help,
        s.package,
        s.type,
        `${s.package}.${s.type}`,
        ...s.options.flatMap((o) => [
          o.label,
          o.help,
          o.name,
          `${s.package}.${s.type}.${o.name}`,
          ...Object.values(o.words ?? {}),
        ]),
      ]),
    ];
    return haystack.some((text) => text.toLowerCase().includes(needle));
  });
}

const knownSections: Record<string, string> = {
  lan: "LAN",
  wan: "Internet (WAN)",
  wan6: "Internet (WAN, IPv6)",
  guest: "Guest",
  loopback: "Loopback",
  globals: "Global options",
};

function titleSection(group: string) {
  return group
    .replace(/^@/, "")
    .replace(/\[[^\]]*\]$/, "")
    .replace(/[_-]+/g, " ")
    .replace(/\b[a-z]/g, (letter) => letter.toUpperCase());
}

// A field group on a live device is the UCI section it belongs to. The panel tab uses a plain
// name for that section; rows stay in the catalog order.
export function sectionLabel(pageKey: string, group: string) {
  if (pageKey === "dhcp") {
    return group.includes("dnsmasq") ? "Names" : "Addresses handed out";
  }
  if (pageKey === "wireless") {
    // The radio itself is the section named radioN. A Wi-Fi network on it is named after the
    // radio too (default_radio0, wifinet0 ...), so it gets its own plain label, not "Radio N".
    const radio = /^radio(\d+)$/.exec(group);
    if (radio) return "Radio " + (Number(radio[1]) + 1);
    const onRadio = /radio(\d+)/.exec(group);
    if (onRadio) return "Wi-Fi on radio " + (Number(onRadio[1]) + 1);
    if (group.startsWith("@wifi-iface")) return "Wi-Fi networks";
    return titleSection(group);
  }
  if (pageKey === "firewall") return (knownSections[group] ?? titleSection(group)) + " zone";
  return knownSections[group] ?? titleSection(group);
}

// A raw UCI path such as "network.lan.proto" is never a label in Simple mode. The first
// segment must start with a letter, so an address such as 192.168.1.1 is not mistaken for one.
const uciPathPattern = /^[a-z][a-z0-9_]*(?:\.[a-z0-9_@[\]-]+){2,}$/i;

export function isRawUciPath(text: string): boolean {
  return uciPathPattern.test(text.trim());
}

// fieldLabel is the plain label a settings row shows. A missing label, or a raw UCI path in
// Simple mode, falls back to the section name; Expert mode keeps the path as secondary text.
export function fieldLabel(
  pageKey: string,
  field: Pick<SettingField, "key" | "label" | "group" | "section">,
  simple: boolean,
): string {
  const label = field.label?.trim() ?? "";
  if (label && !(simple && isRawUciPath(label))) return label;
  if (!simple) return label || field.key;
  const section = field.group || field.section;
  return section ? sectionLabel(pageKey, section) : "Setting";
}

// fieldHelp keeps a Simple-mode row from showing an empty help line.
export function fieldHelp(field: Pick<SettingField, "help">, simple: boolean): string {
  const help = field.help?.trim() ?? "";
  if (help) return help;
  return simple ? "Shown as it is on the device." : "";
}

export type PanelSection = { key: string; label: string };

// The right panel gets a tab row only when every field has a section and there are at least
// two sections, so a page the catalog has not grouped keeps one plain list.
export function panelSections(pageKey: string, fields: SettingField[]): PanelSection[] {
  if (!fields.length || fields.some((field) => !field.group)) return [];
  const keys: string[] = [];
  for (const field of fields)
    if (field.group && !keys.includes(field.group)) keys.push(field.group);
  if (keys.length < 2) return [];
  keys.sort((a, b) => {
    if (pageKey !== "dhcp") return 0;
    return Number(a.includes("dnsmasq")) - Number(b.includes("dnsmasq"));
  });
  const labels = keys.map((key) => sectionLabel(pageKey, key));
  return keys.map((key, index) => ({
    key,
    label: labels.indexOf(labels[index]) === index ? labels[index] : labels[index] + " · " + key,
  }));
}

// The catalog offers peer lists for wg0..wgN. Show one only when the device has that tunnel
// or already has peers on it, so a page is not four empty cards. Other types always show.
export function sectionHasContent(
  type: string,
  settings:
    | { packages?: Record<string, { sections?: { name: string; type: string }[] }> }
    | null
    | undefined,
): boolean {
  const m = /^wireguard_(.+)$/.exec(type);
  if (!m) return true;
  const secs = settings?.packages?.network?.sections ?? [];
  return secs.some((s) => s.type === type || (s.type === "interface" && s.name === m[1]));
}
