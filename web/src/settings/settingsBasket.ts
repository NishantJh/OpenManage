import type {
  ConfigChangeBatchRecord,
  DeviceSettings,
  PendingSectionOp,
  SettingField,
  SettingsPageSchema,
} from "../types";
import { rawFieldValue } from "./settingsHelpers";

// The catalog names the SQM section @queue[0], but stock sqm-scripts ships a named section
// (sqm.eth1). Read the section by type, the same pick the server makes: anonymous first,
// then named in name order. With no queue section the fallback stays (shows "Not on this device").
export function sqmQueueSectionName(settings: DeviceSettings | null): string | null {
  const queues = (settings?.packages["sqm"]?.sections ?? []).filter((s) => s.type === "queue");
  const anon = queues.find((s) => s.name.startsWith("@"));
  if (anon) return anon.name;
  const named = queues.map((s) => s.name).sort();
  return named[0] ?? null;
}

export function retargetSqmFields(
  fields: SettingField[],
  settings: DeviceSettings | null,
): SettingField[] {
  const section = sqmQueueSectionName(settings);
  if (!section) return fields;
  return fields.map((f) =>
    f.config === "sqm" ? { ...f, section, key: `sqm.${section}.${f.option}` } : f,
  );
}

export function fieldsForPage(
  pageKey: string,
  settings: DeviceSettings | null,
  fallback?: SettingField[],
): SettingField[] {
  switch (pageKey) {
    case "wireless":
      return settings?.fields ?? [];
    case "interfaces":
      return settings?.interface_fields ?? [];
    case "dhcp":
      return settings?.dhcp_fields ?? [];
    case "firewall":
      return settings?.firewall_fields ?? [];
    case "sqm":
      return retargetSqmFields(fallback ?? [], settings);
    default:
      return fallback ?? [];
  }
}

export function computeChangedFields(
  settings: DeviceSettings | null,
  pages: SettingsPageSchema[],
  drafts: Record<string, string>,
): SettingField[] {
  if (!settings) return [];
  return pages.flatMap((page) =>
    fieldsForPage(page.key, settings, page.fields).filter((f) => {
      const currentValue = rawFieldValue(settings, f);
      return (
        f.editable &&
        currentValue !== null &&
        drafts[f.key] !== undefined &&
        drafts[f.key] !== currentValue
      );
    }),
  );
}

export function buildBaseVersions(settings: DeviceSettings): Record<string, string> {
  return Object.fromEntries(
    Object.entries(settings.packages).map(([name, pkg]) => [name, pkg.version]),
  );
}

export function buildBatchPreviewPayload({
  settings,
  changedFields,
  drafts,
  sectionOps = [],
  normalized,
  unlockedFields,
  ackDisruption,
  typedName,
  needsRouterMoveAck,
  ackRouterMove,
}: {
  settings: DeviceSettings;
  changedFields: SettingField[];
  drafts: Record<string, string>;
  sectionOps?: PendingSectionOp[];
  normalized?: Map<string, string>;
  unlockedFields: Record<string, boolean>;
  ackDisruption: boolean;
  typedName: string;
  needsRouterMoveAck: boolean;
  ackRouterMove: boolean;
}) {
  return {
    base_versions: buildBaseVersions(settings),
    changes: [
      ...changedFields.map((f) => ({
        setting: f.key,
        value: normalized?.get(f.key) ?? drafts[f.key],
        unlock_existing:
          f.unlock_required && rawFieldValue(settings, f) !== ""
            ? Boolean(unlockedFields[f.key])
            : false,
      })),
      ...sectionOps.map((op) => ({
        op: op.op,
        config: op.config,
        section: op.section,
        section_type: op.section_type,
        values: op.values,
        order: op.order,
      })),
    ],
    acknowledge_disruption: ackDisruption,
    confirm_name: typedName,
    acknowledge_router_move: needsRouterMoveAck && ackRouterMove,
  };
}

// Background and stale-409 refreshes update stored settings without touching unsaved drafts.
export function mergeRefreshedSettings(
  current: DeviceSettings | null,
  fresh: DeviceSettings,
): DeviceSettings {
  if (current && current.read_at === fresh.read_at) return current;
  return fresh;
}

export async function pollBatchOutcome(
  fetchHistory: () => Promise<ConfigChangeBatchRecord[]>,
  batchId: number,
  {
    maxAttempts = 40,
    delayMs = 1500,
    signal,
  }: { maxAttempts?: number; delayMs?: number; signal?: AbortSignal } = {},
): Promise<ConfigChangeBatchRecord | null> {
  for (let i = 0; i < maxAttempts; i++) {
    if (signal?.aborted) return null;
    try {
      const list = await fetchHistory();
      const found = list.find((b) => b.id === batchId);
      if (found && found.status !== "previewed" && found.status !== "applying") {
        return found;
      }
    } catch {
      /* ignore transient reconnect errors while the router restarts network/SSH */
    }
    await new Promise<void>((resolve) => {
      const t = setTimeout(resolve, delayMs);
      signal?.addEventListener(
        "abort",
        () => {
          clearTimeout(t);
          resolve();
        },
        { once: true },
      );
    });
  }
  return null;
}
