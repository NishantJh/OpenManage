import { describe, expect, it } from "vitest";
import { activityCategoryLabel, activityKind, activityText, isFeedNoise } from "./activity";
import type { AuditEvent } from "./types";

function event(action: string, extra: Partial<AuditEvent> = {}): AuditEvent {
  return {
    id: 1,
    username: "ana",
    action,
    resource_type: "device",
    resource_id: "",
    details: {},
    created_at: "2026-11-16T09:00:00Z",
    ...extra,
  };
}

const kindCases: [string, string][] = [
  ["backup.create", "backups"],
  ["snapshot.capture", "backups"],
  ["firmware.flash", "firmware"],
  ["wifi.roaming_profile.apply", "wifi"],
  ["radius.auth_accept", "wifi"],
  ["login", "people"],
  ["logout", "people"],
  ["user.create", "people"],
  ["auth.token", "people"],
  ["people.update", "people"],
  ["device.remove", "devices"],
  ["config.apply", "devices"],
  ["settings.batch.apply", "devices"],
  ["shared_settings.apply", "devices"],
  ["something.else", "devices"],
];

describe("activityKind", () => {
  for (const [action, want] of kindCases) {
    it(`puts ${action} in ${want}`, () => {
      expect(activityKind(action)).toBe(want);
    });
  }
});

describe("activityCategoryLabel", () => {
  it("labels the tab names", () => {
    expect(activityCategoryLabel("wifi")).toBe("Wi-Fi");
    expect(activityCategoryLabel("devices")).toBe("Devices");
  });
});

describe("activityText", () => {
  it("gives a sign-in no subject", () => {
    expect(
      activityText(event("login", { resource_id: "d12", details: { name: "Hallway AP" } })),
    ).toBe("ana signed in");
  });

  it("uses the known verb for the action", () => {
    expect(activityText(event("device.enrolled", { details: { name: "Hallway AP" } }))).toBe(
      "ana enrolled Hallway AP",
    );
  });

  it("turns an unknown action into words", () => {
    expect(activityText(event("a.b_c"))).toBe("ana b c");
  });

  it("uses a single unknown word as the verb", () => {
    expect(activityText(event("reboot"))).toBe("ana reboot");
  });

  it("resolves a bare device id through the names map", () => {
    expect(
      activityText(event("device.remove", { resource_id: "d12" }), { d12: "Hallway AP" }),
    ).toBe("ana removed Hallway AP");
  });

  it("shows no subject when a bare id is missing from the names map", () => {
    expect(activityText(event("device.remove", { resource_id: "d12" }))).toBe("ana removed");
  });

  it("treats a UUID resource id as bare", () => {
    const id = "3f0f2a1c-1234-5678-9abc-def012345678";
    expect(activityText(event("device.remove", { resource_id: id }), { [id]: "Attic AP" })).toBe(
      "ana removed Attic AP",
    );
    expect(activityText(event("device.remove", { resource_id: id }))).toBe("ana removed");
  });

  it("prefers a name in details over the resource id", () => {
    expect(
      activityText(event("device.remove", { resource_id: "d12", details: { name: "Kitchen AP" } })),
    ).toBe("ana removed Kitchen AP");
  });

  it("falls back to a device name in details", () => {
    expect(activityText(event("device.remove", { details: { device_name: "Attic AP" } }))).toBe(
      "ana removed Attic AP",
    );
  });
});

describe("activityText plain wording", () => {
  it("says a rename as old to new", () => {
    const e = event("device.rename", { details: { name: "Hall AP", old_name: "ap1" } });
    expect(activityText(e)).toBe("ana renamed ap1 to Hall AP");
  });
  it("keeps a rename without an old name readable", () => {
    expect(activityText(event("device.rename", { details: { name: "Hall AP" } }))).toBe(
      "ana renamed Hall AP",
    );
  });
  it("uses plain words for terse setup lines", () => {
    expect(activityText(event("device.bootstrapped", { details: { name: "Hall AP" } }))).toBe(
      "ana added and connected Hall AP",
    );
    expect(activityText(event("setup.first_run", { resource_type: "user" }))).toBe(
      "ana set up OpenManage",
    );
    expect(
      activityText(event("device.health_check.failed", { details: { name: "Hall AP" } })),
    ).toBe("ana could not check Hall AP");
  });
  it("names scheduled task and startup script changes", () => {
    const d = { resource_id: "d1" };
    expect(
      activityText(
        event("device.tool.tasks", {
          ...d,
          details: {
            name: "Hall AP",
            target: "added scheduled task: restart dnsmasq (30 4 * * *)",
            outcome: "success",
          },
        }),
      ),
    ).toBe("ana added scheduled task: restart dnsmasq (30 4 * * *) on Hall AP");
    expect(
      activityText(
        event("device.tool.startup", {
          ...d,
          details: {
            name: "Hall AP",
            target: "edited the startup script (rc.local), 4 lines",
            outcome: "failed",
          },
        }),
      ),
    ).toBe(
      "ana could not finish this change (edited the startup script (rc.local), 4 lines) on Hall AP",
    );
  });
  it("names the service and action for service changes", () => {
    const d = { resource_id: "d1" };
    expect(
      activityText(
        event("device.tool.service", {
          ...d,
          details: { target: "restart firewall", outcome: "success" },
        }),
        { d1: "Hall AP" },
      ),
    ).toBe("ana restarted the firewall service on Hall AP");
    expect(
      activityText(
        event("device.tool.service", { ...d, details: { target: "stop sqm", outcome: "failed" } }),
        { d1: "Hall AP" },
      ),
    ).toBe("ana could not stop the sqm service on Hall AP");
  });
  it("files first-run setup under people", () => {
    expect(activityKind("setup.first_run")).toBe("people");
  });
});

describe("isFeedNoise", () => {
  it("hides prepared-change rows so one change is one row", () => {
    expect(isFeedNoise("device.config_batch.preview")).toBe(true);
    expect(isFeedNoise("device.config_batch.undo_previewed")).toBe(true);
    expect(isFeedNoise("device.config_batch.applied")).toBe(false);
  });
});
