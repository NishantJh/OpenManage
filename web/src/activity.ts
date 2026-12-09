import type { AuditEvent } from "./types";

const verbs: Record<string, string> = {
  login: "signed in",
  logout: "signed out",
  "user.create": "added user",
  "user.update": "changed user",
  "user.disable": "turned off user",
  "device.create": "added",
  "device.enrolled": "enrolled",
  "device.bootstrapped": "added and connected",
  "device.rename": "renamed",
  "device.update_role": "changed the role or name of",
  "device.health_check": "checked",
  "device.health_check.failed": "could not check",
  "device.host_key_accepted": "accepted the new SSH key of",
  "setup.first_run": "set up OpenManage",
  "device.remove": "removed",
  "device.removed": "removed",
  "backup.create": "saved a backup of",
  "backup.restore": "restored a backup of",
  "snapshot.capture": "captured a snapshot of",
  "monitoring.check": "checked",
  "settings.batch.apply": "changed settings on",
  "config.apply": "changed settings on",
  "config.change": "changed settings on",
  "firmware.flash": "flashed",
  "firmware.upgrade": "updated the firmware on",
  "ipam.reservation.create": "reserved an address for",
  "ipam.reservation.update": "changed a reservation for",
  "ipam.reservation.remove": "removed a reservation for",
  "radius.auth_accept": "signed in to Wi-Fi",
  "shared_settings.apply": "applied fleet settings to",
  "wifi.roaming_profile.apply": "turned on roaming helpers for",
  "wifi.auto_channel.apply": "changed the channel on",
  "device.maintenance.reboot": "rebooted",
  "device.maintenance.factory_reset": "reset to factory settings",
  "device.setup.start": "started setup of",
  "device.setup.done": "set up",
  "device.setup.partial": "set up (with a leftover difference)",
  "device.setup.failed": "tried to set up",
  "device.config_snapshot": "read the settings of",
  "device.config_snapshot.failed": "could not read the settings of",
  "device.config_drift.acknowledge": "kept the outside changes on",
  "device.setup.undone": "undid the setup of",
  "device.config_batch.preview": "prepared a settings change for",
  "device.config_batch.undo_previewed": "prepared an undo for",
  "device.config_batch.applied": "applied a settings change on",
  "device.config_batch.rolled_back": "rolled back a settings change on",
  "device.config_batch.failed": "could not apply a settings change on",
};

// The sentence split in two so a feed can set the object name in bold.
// names maps a device id to its name; a bare id or resource type is never shown as the subject.
export function activityParts(
  e: AuditEvent,
  names: Record<string, string> = {},
): { before: string; subject: string } {
  const detail = e.details ?? {};
  const raw = String(
    detail.name ??
      detail.device_name ??
      detail.ssid ??
      detail.hostname ??
      detail.label ??
      e.resource_id ??
      "",
  ).trim();
  const bare = /^d\d+$/i.test(raw) || /^[0-9a-f]{8}-[0-9a-f-]{27}$/i.test(raw);
  const noSubject = e.action === "login" || e.action === "logout" || e.action.startsWith("auth.");
  const subject = noSubject ? "" : bare ? (names[raw] ?? "") : raw;
  if (e.action === "device.rename" && typeof detail.old_name === "string" && detail.old_name)
    return { before: `${e.username} renamed ${detail.old_name} to`, subject };
  if (e.action === "device.tool.service" && typeof detail.target === "string") {
    const [act, svc] = detail.target.split(" ");
    const past: Record<string, string> = {
      start: "started",
      stop: "stopped",
      restart: "restarted",
      reload: "reloaded",
      enable: "turned on at boot",
      disable: "turned off at boot",
    };
    if (act && svc && past[act]) {
      const failed = detail.outcome === "failed";
      const phrase = failed ? `could not ${act}` : past[act];
      return { before: `${e.username} ${phrase} the ${svc} service on`, subject };
    }
  }
  if (
    (e.action === "device.tool.tasks" || e.action === "device.tool.startup") &&
    typeof detail.target === "string" &&
    detail.target
  ) {
    // The server writes a plain description, for example "added scheduled task: restart dnsmasq".
    if (detail.outcome === "failed")
      return {
        before: `${e.username} could not finish this change (${detail.target}) on`,
        subject,
      };
    if (detail.outcome === "started")
      return { before: `${e.username} started this change (${detail.target}) on`, subject };
    return { before: `${e.username} ${detail.target} on`, subject };
  }
  const words = e.action.split(/[._]/).filter(Boolean);
  const tail = words.slice(1).join(" ").replace(/_/g, " ");
  const verb = verbs[e.action] ?? (tail || words[0] || "did something");
  return { before: `${e.username} ${verb}`, subject };
}

export function activityText(e: AuditEvent, names: Record<string, string> = {}): string {
  const { before, subject } = activityParts(e, names);
  return `${before}${subject ? " " + subject : ""}`;
}

export type ActivityKind =
  "all" | "devices" | "backups" | "firmware" | "wifi" | "people" | "changed";

export function activityKind(action: string): Exclude<ActivityKind, "all"> {
  if (action.startsWith("backup.") || action.startsWith("snapshot.")) return "backups";
  if (action.startsWith("firmware.")) return "firmware";
  if (action.startsWith("wifi.") || action.startsWith("radius.")) return "wifi";
  if (
    action === "login" ||
    action === "logout" ||
    action.startsWith("user.") ||
    action.startsWith("setup.") ||
    action.startsWith("auth.") ||
    action.startsWith("people.")
  )
    return "people";
  if (
    action.startsWith("device.") ||
    action.startsWith("config.") ||
    action.startsWith("settings.") ||
    action.startsWith("shared_settings.")
  )
    return "devices";
  return "devices";
}

export function activityCategoryLabel(kind: Exclude<ActivityKind, "all">): string {
  if (kind === "wifi") return "Wi-Fi";
  if (kind === "changed") return "Changed outside";
  return kind[0].toUpperCase() + kind.slice(1);
}

// Preparing a change is not an action: the apply row that follows is the one a user cares about.
// Listing both made every settings change show twice.
export function isFeedNoise(action: string): boolean {
  return (
    action === "device.config_batch.preview" || action === "device.config_batch.undo_previewed"
  );
}
