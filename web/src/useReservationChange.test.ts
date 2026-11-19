import { describe, expect, test } from "vitest";
import {
  applyStep,
  emptyReservationState,
  nextReservationState,
  previewStep,
} from "./useReservationChange";
import type { ReservationChangeState } from "./useReservationChange";
import type { DhcpReservationRecord } from "./types";

const record = { id: 7, client_impact: ["Living room TV moves to .61"] } as DhcpReservationRecord;
const state = (patch: Partial<ReservationChangeState>): ReservationChangeState => ({
  ...emptyReservationState,
  ...patch,
});

describe("previewStep", () => {
  test("a 200 preview returns the record and its impact", () => {
    const step = previewStep(true, 200, record, "Could not preview the change", false);
    expect(step).toEqual({ kind: "previewed", record });
  });

  test("a 409 client-impact ack keeps the impact lines and clears the tick", () => {
    const step = previewStep(
      false,
      409,
      { code: "client_impact_ack_required", client_impact: ["Lab printer moves to .70"] },
      "Could not preview the change",
      false,
    );
    expect(step).toEqual({ kind: "impact_ack", impact: ["Lab printer moves to .70"] });
  });

  test("a 409 duplicate-name ack is classified only for callers that allow it", () => {
    const data = { code: "duplicate_name_ack_required", error: "kitchen-speaker exists" };
    expect(previewStep(false, 409, data, "Could not preview the change", true)).toEqual({
      kind: "duplicate_ack",
      message: "kitchen-speaker exists",
    });
    // Without the branch (pool and undo previews) the same 409 is a plain error.
    expect(previewStep(false, 409, data, "Could not preview the undo", false)).toEqual({
      kind: "failed",
      message: "kitchen-speaker exists",
    });
  });

  test("any other failure shows the server text, or the caller's fallback", () => {
    expect(
      previewStep(false, 400, { error: "bad IP" }, "Could not preview the change", true),
    ).toEqual({ kind: "failed", message: "bad IP" });
    expect(previewStep(false, 500, {}, "Could not check the change", false)).toEqual({
      kind: "failed",
      message: "Could not check the change",
    });
  });
});

describe("applyStep", () => {
  test("a 200 apply returns the applied record", () => {
    const applied = { ...record, status: "applied" } as DhcpReservationRecord;
    expect(applyStep(true, applied, "Could not apply the change")).toEqual({
      kind: "applied",
      record: applied,
    });
  });

  test("a failed apply shows the server text, or the caller's fallback", () => {
    expect(applyStep(false, { error: "device offline" }, "Could not apply the change")).toEqual({
      kind: "failed",
      message: "device offline",
    });
    expect(applyStep(false, {}, "Could not apply the undo")).toEqual({
      kind: "failed",
      message: "Could not apply the undo",
    });
  });
});

describe("nextReservationState", () => {
  test("preview -> record and impact; apply -> result and record cleared", () => {
    const s1 = nextReservationState(emptyReservationState, { kind: "previewed", record });
    expect(s1.record).toBe(record);
    expect(s1.impact).toEqual(["Living room TV moves to .61"]);
    const s2 = nextReservationState(s1, {
      kind: "applied",
      record: { ...record, status: "applied" } as DhcpReservationRecord,
    });
    expect(s2.record).toBeNull();
    expect(s2.result?.status).toBe("applied");
    expect(s2.impact).toEqual(["Living room TV moves to .61"]);
  });

  test("each 409 ack resets its own tick", () => {
    const acked = state({ ack: true, dupAck: true });
    const s1 = nextReservationState(acked, { kind: "impact_ack", impact: ["a"] });
    expect(s1.ack).toBe(false);
    expect(s1.dupAck).toBe(true);
    const s2 = nextReservationState(acked, { kind: "duplicate_ack", message: "name used" });
    expect(s2.dupAck).toBe(false);
    expect(s2.ack).toBe(true);
    expect(s2.dupName).toBe("name used");
  });

  test("a failed step only sets the error, keeping the rest", () => {
    const s1 = nextReservationState(state({ record }), { kind: "failed", message: "nope" });
    expect(s1.error).toBe("nope");
    expect(s1.record).toBe(record);
  });
});
