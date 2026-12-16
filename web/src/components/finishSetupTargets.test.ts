import { describe, expect, it } from "vitest";
import { pages } from "../nav";
import { finishSetupItems } from "./FinishSetupCard";

// Each "Finish setting up" Open button must land on a real page, on the Settings tab that
// holds the control for that task, and that control must exist in the source.
const files = import.meta.glob("./**/*.tsx", {
  query: "?raw",
  import: "default",
  eager: true,
}) as Record<string, string>;
const src = (f: string) => files["./" + f] ?? "";
const settings = src("AppSettings.tsx");

// Source marker proving the target page has the control to do the task.
const control: Record<string, { file: string; marker: string }> = {
  backups: { file: "BackupSettingsCard.tsx", marker: 'label="Scheduled backups"' },
  alerts: { file: "ChatDestinations.tsx", marker: "Add" },
  map: { file: "floorplan/PictureControls.tsx", marker: "Upload image" },
  guest: { file: "GuestWifiPage.tsx", marker: "" },
};

describe("finish setup targets", () => {
  const items = finishSetupItems({ enabled: true } as never, null, null, null);
  for (const i of items) {
    it(i.key + " opens a page with the setup control", () => {
      const u = new URL(i.to, "http://x");
      expect(pages.some((p) => p.path === u.pathname)).toBe(true);
      const c = control[i.key];

      expect(src(c.file)).toContain(c.marker);
      if (u.pathname === "/preferences") {
        const tab = u.searchParams.get("tab");
        expect(tab).toBeTruthy();
        // The tab is built from the component that holds the control.
        const comp = c.file
          .replace(/\.tsx$/, "")
          .split("/")
          .pop()!;
        const at = settings.lastIndexOf(`tab === "${tab}"`);
        const block = at >= 0 ? settings.slice(at) : "";
        expect(block.slice(0, 600)).toContain("<" + comp);
      }
      if (u.searchParams.get("focus"))
        expect(src(c.file)).toContain(`focusId="${u.searchParams.get("focus")}"`);
    });
  }
});

describe("finish setup ticks read real config", () => {
  const done = (key: string, ...a: Parameters<typeof finishSetupItems>) =>
    finishSetupItems(...a).find((i) => i.key === key)!.done;
  it("alerts: needs checks on and a channel; links to the missing half", () => {
    const get = (mon: object, chats: unknown[]) =>
      finishSetupItems(mon as never, chats, null, null).find((i) => i.key === "alerts")!;
    expect(get({ enabled: true }, [{}]).done).toBe(true);
    expect(get({ enabled: true, alert_destination_id: "x" }, []).done).toBe(true);
    expect(get({ enabled: false }, [{}]).done).toBe(false);
    expect(get({ enabled: false }, [{}]).to).toContain("tab=schedules");
    expect(get({ enabled: true }, []).to).toContain("tab=notifications");
  });
  it("the checks link lands on the checks card", () => {
    expect(src("MonitoringScheduleCard.tsx")).toContain('focusId="monitoring-schedule"');
    expect(settings).toContain("<MonitoringScheduleCard");
  });
  it("map: image, room or placement ticks it", () => {
    const plan = (o: object) => ({ rooms: [], placements: [], ...o }) as never;
    expect(done("map", null, null, plan({ rooms: [{}] }), null)).toBe(true);
    expect(done("map", null, null, plan({ image: {} }), null)).toBe(true);
    expect(done("map", null, null, plan({}), null)).toBe(false);
  });
  it("guest: groups or an applied shared network ticks it", () => {
    expect(done("guest", null, null, null, { groups: [{}] } as never)).toBe(true);
    const run = (o: object) => [{ status: "applied", undone: false, ...o }] as never;
    expect(done("guest", null, null, null, { groups: [] }, run({}))).toBe(true);
    expect(done("guest", null, null, null, { groups: [] }, run({ undone: true }))).toBe(false);
  });
});
