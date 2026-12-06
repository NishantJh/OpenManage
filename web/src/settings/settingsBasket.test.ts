import { describe, expect, it } from "vitest";
import type { ConfigChangeBatchRecord, DeviceSettings, SettingsPageSchema } from "../types";
import {
  buildBatchPreviewPayload,
  computeChangedFields,
  fieldsForPage,
  retargetSqmFields,
  mergeRefreshedSettings,
  pollBatchOutcome,
} from "./settingsBasket";

function sampleSettings(version = "v1", readAt = "2026-11-24T09:00:00Z"): DeviceSettings {
  return {
    device_id: "d1",
    captured_at: readAt,
    read_at: readAt,
    read_source: "poll",
    fields: [
      {
        key: "wireless.home.disabled",
        label: "Wi-Fi",
        kind: "bool",
        editable: true,
        unlock_required: false,
        secret: false,
        risk: "disruptive",
        help: "Toggle Wi-Fi",
        config: "wireless",
        section: "home",
        option: "disabled",
      },
    ],
    packages: {
      system: {
        version,
        sections: [
          {
            name: "@system[0]",
            type: "system",
            options: [{ name: "hostname", value: "router-1", secret: false }],
          },
        ],
      },
      wireless: {
        version: "w1",
        sections: [
          {
            name: "home",
            type: "wifi-iface",
            options: [{ name: "disabled", value: "0", secret: false }],
          },
        ],
      },
    },
  };
}

const samplePages: SettingsPageSchema[] = [
  {
    key: "system",
    label: "System",
    group: "System",
    packages: ["system"],
    fields: [
      {
        key: "system.hostname",
        label: "Hostname",
        kind: "hostname",
        editable: true,
        unlock_required: false,
        secret: false,
        risk: "safe",
        help: "Device name",
        config: "system",
        section: "@system[0]",
        option: "hostname",
      },
    ],
  },
  {
    key: "wireless",
    label: "Wireless",
    group: "Network",
    packages: ["wireless"],
    fields: [],
  },
];

describe("settingsBasket", () => {
  it("batches edits across multiple sub-pages cleanly", () => {
    const settings = sampleSettings();
    const drafts = { "system.hostname": "router-new", "wireless.home.disabled": "1" };
    const changed = computeChangedFields(settings, samplePages, drafts);
    expect(changed.map((f) => f.key)).toEqual(["system.hostname", "wireless.home.disabled"]);

    const payload = buildBatchPreviewPayload({
      settings,
      changedFields: changed,
      drafts,
      unlockedFields: {},
      ackDisruption: true,
      typedName: "",
      needsRouterMoveAck: false,
      ackRouterMove: false,
    });
    expect(payload.base_versions).toEqual({ system: "v1", wireless: "w1" });
    expect(payload.changes).toEqual([
      { setting: "system.hostname", value: "router-new", unlock_existing: false },
      { setting: "wireless.home.disabled", value: "1", unlock_existing: false },
    ]);
    expect(payload.acknowledge_disruption).toBe(true);
  });

  it("keeps unsaved basket drafts when background or stale reload updates settings", () => {
    const initial = sampleSettings("v1", "2026-11-24T09:00:00Z");
    const refreshed = sampleSettings("v2", "2026-11-24T09:01:00Z");
    const drafts = { "system.hostname": "my-typed-draft" };

    const updated = mergeRefreshedSettings(initial, refreshed);
    expect(updated.packages.system.version).toBe("v2");
    expect(computeChangedFields(updated, samplePages, drafts).map((f) => f.key)).toEqual([
      "system.hostname",
    ]);
    expect(drafts["system.hostname"]).toBe("my-typed-draft");
  });

  it("recovers detached apply outcome by polling batch history", async () => {
    let calls = 0;
    const outcome = await pollBatchOutcome(
      async (): Promise<ConfigChangeBatchRecord[]> => {
        calls++;
        return [
          {
            id: 7,
            device_id: "d1",
            setting: "batch",
            label: "Settings batch",
            old_value: "",
            new_value: "",
            status: calls < 2 ? "applying" : "rolled_back",
            detail: "verification failed",
            created_at: "2026-11-24T09:00:00Z",
            expires_at: "2026-11-24T09:10:00Z",
            finished_at: calls < 2 ? null : "2026-11-24T09:01:00Z",
            changes: [],
          },
        ];
      },
      7,
      { maxAttempts: 4, delayMs: 1 },
    );
    expect(calls).toBe(2);
    expect(outcome?.status).toBe("rolled_back");
    expect(outcome?.detail).toBe("verification failed");
  });
});

describe("SQM fields follow the queue section by type", () => {
  const base = sampleSettings();
  const sqmField = {
    ...base.fields![0],
    key: "sqm.@queue[0].enabled",
    config: "sqm",
    section: "@queue[0]",
    option: "enabled",
  };
  const withSqm = (name: string, type = "queue"): DeviceSettings => ({
    ...base,
    packages: {
      ...base.packages,
      sqm: { version: "v1", sections: [{ name, type, options: [] }] },
    },
  });

  it("uses a named section", () => {
    const out = retargetSqmFields([sqmField], withSqm("eth1"));
    expect(out[0].section).toBe("eth1");
    expect(out[0].key).toBe("sqm.eth1.enabled");
  });
  it("keeps the anonymous section", () => {
    expect(fieldsForPage("sqm", withSqm("@queue[0]"), [sqmField])[0].key).toBe(
      "sqm.@queue[0].enabled",
    );
  });
  it("leaves fields alone with no queue section", () => {
    expect(retargetSqmFields([sqmField], withSqm("x", "other"))).toEqual([sqmField]);
  });
});
