import { describe, expect, it } from "vitest";
import type { ConfigChangeBatchRecord } from "../types";
import { groupHistory } from "./SettingsHistory";

function rec(id: number, label: string): ConfigChangeBatchRecord {
  return {
    id,
    device_id: "d1",
    setting: "settings.batch",
    label,
    old_value: "",
    new_value: "",
    status: "applied",
    detail: "",
    created_at: "2026-12-12T00:00:00Z",
    expires_at: "2026-12-12T00:10:00Z",
    finished_at: "2026-12-12T00:00:01Z",
    changes: [],
  };
}

describe("groupHistory", () => {
  it("collapses consecutive smart queue test batches into one row", () => {
    const rows = groupHistory([
      rec(5, "Smart queue test"),
      rec(4, "Smart queue test"),
      rec(3, "Smart queue test"),
      rec(2, "Settings batch"),
      rec(1, "Smart queue test"),
    ]);
    expect(rows.map((r) => [r.record.id, r.count])).toEqual([
      [5, 3],
      [2, 1],
      [1, 1],
    ]);
  });
});
