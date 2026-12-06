import { describe, expect, it } from "vitest";
import { finishSetupItems } from "./FinishSetupCard";
import type { FloorPlan, GuestWifiGroups, MonitoringSettings } from "../types";

const mon = (o: Partial<MonitoringSettings>) => o as MonitoringSettings;
const plan = (n: number) =>
  ({ rooms: [], placements: new Array(n).fill({}) }) as unknown as FloorPlan;
const guest = (n: number) => ({ groups: new Array(n).fill({}) }) as unknown as GuestWifiGroups;

describe("finishSetupItems", () => {
  it("marks nothing done on a fresh install", () => {
    const items = finishSetupItems(mon({ backups_enabled: false }), [], plan(0), guest(0));
    expect(items.map((i) => i.done)).toEqual([false, false, false, false]);
  });
  it("ticks each step from stored data", () => {
    const items = finishSetupItems(
      mon({ backups_enabled: true, enabled: true, alert_destination_id: "x" }),
      [{}],
      plan(2),
      guest(1),
    );
    expect(items.every((i) => i.done)).toBe(true);
  });
  it("counts a chat destination as alerts set up", () => {
    const items = finishSetupItems(
      mon({ backups_enabled: false, enabled: true }),
      [{}],
      plan(0),
      guest(0),
    );
    expect(items.find((i) => i.key === "alerts")?.done).toBe(true);
  });
});
