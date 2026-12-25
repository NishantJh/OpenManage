import type {
  CatalogOption,
  CatalogSection,
  DeviceSettings,
  DeviceSettingsSection,
  PendingSectionOp,
} from "../types";

const plainTextPattern = /^[A-Za-z0-9 ._:/()-]{1,128}$/;

export function isOptionVisible(opt: CatalogOption, values: Record<string, string>): boolean {
  if (!opt.depends || opt.depends.length === 0) return true;
  return opt.depends.every((cond) => cond.in.includes(values[cond.option] ?? ""));
}

export function initialSectionValues(section: CatalogSection): Record<string, string> {
  const out: Record<string, string> = {};
  for (const opt of section.options) {
    if (opt.default !== undefined && opt.default !== "") {
      out[opt.name] = opt.default;
    } else if (opt.options && opt.options.length > 0 && !opt.ref) {
      out[opt.name] = opt.options[0];
    } else {
      out[opt.name] = "";
    }
  }
  return out;
}

export function resolveRefOptions(
  settings: DeviceSettings | null,
  ref: string | undefined,
): { value: string; label: string }[] {
  if (!settings || !ref) return [];
  const [pkg, secType] = ref.split("/");
  const rows = settings.packages[pkg]?.sections.filter((s) => s.type === secType) ?? [];
  const seen = new Set<string>();
  const out: { value: string; label: string }[] = [];
  for (const row of rows) {
    const nameOpt = row.options.find((o) => o.name === "name")?.value;
    const value = nameOpt || row.name;
    if (!value || seen.has(value)) continue;
    seen.add(value);
    out.push({ value, label: nameOpt ? `${nameOpt}` : row.name });
  }
  return out;
}

function validPortNumber(v: string): boolean {
  if (!/^\d+$/.test(v)) return false;
  const n = Number(v);
  return n >= 1 && n <= 65535;
}

function validPortRange(v: string): boolean {
  for (const part of v.trim().split(/\s+/)) {
    const dash = part.indexOf("-");
    if (dash >= 0) {
      const a = part.slice(0, dash);
      const b = part.slice(dash + 1);
      if (!validPortNumber(a) || !validPortNumber(b) || Number(a) > Number(b)) return false;
    } else if (!validPortNumber(part)) {
      return false;
    }
  }
  return true;
}

export function validateSectionOption(opt: CatalogOption, raw: string): string {
  const v = raw.trim();
  if (opt.required && !v) return `${opt.label} is required`;
  if (!v) return "";
  switch (opt.kind) {
    case "port":
      if (!validPortNumber(v)) return `${opt.label} must be a port number between 1 and 65535`;
      return "";
    case "portRange":
      if (!validPortRange(v))
        return `${opt.label} must be a port (e.g. 443) or range (e.g. 8000-8010)`;
      return "";
    case "int": {
      if (!/^-?\d+$/.test(v)) return `${opt.label} must be a whole number`;
      const n = Number(v);
      if (opt.min !== undefined && n < opt.min) return `${opt.label} must be at least ${opt.min}`;
      if (opt.max !== undefined && n > opt.max) return `${opt.label} must be at most ${opt.max}`;
      return "";
    }
    case "bool":
      if (v !== "0" && v !== "1") return `${opt.label} must be On or Off`;
      return "";
    case "enum":
      if (opt.options && opt.options.length > 0 && !opt.options.includes(v)) {
        return `${opt.label} has an unsupported choice`;
      }
      return "";
    case "key":
      if (!/^[A-Za-z0-9+/]{43}=$/.test(v))
        return `${opt.label} must be the 44-character key the other end shows`;
      return "";
    default:
      if (!plainTextPattern.test(v)) return `${opt.label} contains unsupported characters`;
      return "";
  }
}

export function validateSectionDraft(
  section: CatalogSection,
  values: Record<string, string>,
): Record<string, string> {
  const errors: Record<string, string> = {};
  for (const opt of section.options) {
    if (!isOptionVisible(opt, values)) continue;
    const msg = validateSectionOption(opt, values[opt.name] ?? "");
    if (msg) errors[opt.name] = msg;
  }
  return errors;
}

export function sectionRowTitle(section: CatalogSection, row: DeviceSettingsSection): string {
  if (section.title_from) {
    const val = row.options.find((o) => o.name === section.title_from)?.value;
    if (val) return val;
  }
  return row.name;
}

export function matchesSectionQuery(query: string, section: CatalogSection): boolean {
  const needle = query.trim().toLowerCase();
  if (!needle) return true;
  return [
    section.label,
    section.singular,
    section.help,
    section.package,
    section.type,
    `${section.package}.${section.type}`,
    ...section.options.flatMap((o) => [
      o.label,
      o.help,
      o.name,
      `${section.package}.${section.type}.${o.name}`,
      ...Object.values(o.words ?? {}),
    ]),
  ].some((text) => text.toLowerCase().includes(needle));
}

// replacesDefaultRoute mirrors the server check for a route that takes over the default
// route; applying it needs the typed device name.
export function replacesDefaultRoute(sectionType: string, values: Record<string, string>): boolean {
  if (sectionType !== "route" && sectionType !== "route6") return false;
  const target = (values.target ?? "").trim();
  if (!target) return false;
  if (target.includes("/")) {
    const prefix = Number(target.split("/")[1]);
    return prefix === 0;
  }
  if (sectionType === "route6") {
    // "::" and the fully written "0:0:0:0:0:0:0:0" are the same route.
    return target.split(":").every((group) => group === "" || /^0+$/.test(group));
  }
  const netmask = (values.netmask ?? "").trim();
  return target === "0.0.0.0" && (netmask === "0.0.0.0" || netmask === "0");
}

export function isRealSectionID(name: string): boolean {
  return Boolean(name) && !name.startsWith("@");
}

// `uci export` names an anonymous section @type[n]; the server resolves that to the real ID
// from a live read when it plans the change, so a row with either kind of name can be edited.
export function isSectionRef(name: string): boolean {
  return isRealSectionID(name) || /^@[A-Za-z0-9_-]{1,64}\[\d{1,4}\]$/.test(name);
}

export function reorderIds(ids: string[], index: number, direction: "up" | "down"): string[] {
  const target = direction === "up" ? index - 1 : index + 1;
  if (index < 0 || target < 0 || index >= ids.length || target >= ids.length) return ids;
  const next = [...ids];
  const [item] = next.splice(index, 1);
  next.splice(target, 0, item);
  return next;
}

export function sectionOpConflictReason(
  existingOps: PendingSectionOp[],
  candidateKind: PendingSectionOp["op"],
  pkg: string,
  sectionType: string,
): string {
  const sameType = existingOps.filter((o) => o.config === pkg && o.section_type === sectionType);
  if (
    candidateKind === "reorder" &&
    sameType.some((o) => o.op === "add_section" || o.op === "delete_section")
  ) {
    return "Apply or discard pending adds/deletes before reordering this section type.";
  }
  if (
    (candidateKind === "add_section" || candidateKind === "delete_section") &&
    sameType.some((o) => o.op === "reorder")
  ) {
    return "Apply or discard the pending reorder before adding or deleting here.";
  }
  return "";
}

// "Networks" reads "networks" inside a sentence; acronyms such as "IP sets" and "NAT" stay.
export function lowerFirst(label: string): string {
  return /^[A-Z][a-z]/.test(label) ? label[0].toLowerCase() + label.slice(1) : label;
}
