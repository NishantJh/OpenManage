// Where an attention item or a diagnosis verdict should open: the exact page, tab and item.
// The server still sends coarse paths (some are old addresses); the app resolves them here, so
// one table decides every card's link. Targets use ?focus=<id> (see focus.ts).
import { deviceTabPath } from "./nav";

type Linkable = { key?: string; action?: { path: string } };

const part = (v: string | undefined) =>
  v?.trim() ? v.trim().replace(/[/ \t\n]/g, "_") : "unknown";

// The same key the server builds for an address conflict (attentionKeyPart), so rows match items.
export function ipamConflictFocus(c: { kind: string; ip?: string; subnet?: string }) {
  return "ipam_conflict:" + part(c.kind) + ":" + part(c.ip) + ":" + part(c.subnet);
}
export function ipamPoolFocus(deviceId: string, cidr: string) {
  return "ipam_pool:" + deviceId + ":" + part(cidr);
}

// Old server paths mean a page and tab that moved.
const legacy: Record<string, string> = {
  "/configuration": "/wifi?tab=roaming&focus=advisor",
  "/monitoring": "/checks",
};

export function resolvePath(path: string) {
  const [base, query] = path.split("?");
  const moved = legacy[base.replace(/\/+$/, "")];
  return moved ? moved + (query ? "&" + query : "") : path;
}

export function attentionPath(item: Linkable): string {
  const key = item.key ?? "";
  const path = item.action?.path ?? "/";
  const [kind, a] = key.split(":");
  const enc = encodeURIComponent;
  switch (kind) {
    case "best_practice":
      // best_practice:<device>:<code>
      return "/wifi?tab=networks&focus=" + enc(key);
    case "advisor":
      return "/wifi?tab=roaming&focus=" + enc("advisor:" + a);
    case "ipam_conflict":
      return a === "more" ? "/addresses?tab=overview" : "/addresses?tab=overview&focus=" + enc(key);
    case "ipam_pool":
      return "/addresses?tab=overview&focus=" + enc(key);
    case "firmware":
      return a ? deviceTabPath(a, "updates") : path;
    case "guest_keys_expired":
      return a ? "/guest-wifi?focus=" + enc("guest_keys:" + a) : "/guest-wifi";
    case "connection":
      // connection:<ask kind>:<subject id>; the Network page card carries the full form.
      return "/network?focus=" + enc(key);
    case "drift":
      return a ? "/devices/" + enc(a) + "?focus=changes" : path;
    case "setup":
      if (a === "monitoring") return "/preferences?tab=schedules&focus=monitoring-schedule";
      if (a === "snapshots") return "/preferences?tab=schedules&focus=snapshot-schedule";
      if (a === "tracking") return "/floor-plan?focus=tracking";
      if (a === "encryption_key") return "/preferences?tab=general";
      return resolvePath(path);
    default:
      return resolvePath(path);
  }
}
