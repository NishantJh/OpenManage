import { describe, expect, it } from "vitest";
import { buildMove, canDropOn, canMove, moveTargets, parseNodeId, sameParent } from "./infraMove";
import type { InfraModel, InfraNode } from "./infraModel";

const n = (id: string, kind: InfraNode["kind"], children: InfraNode[] = []): InfraNode => ({
  id,
  kind,
  title: id,
  lines: [],
  children,
  search: id,
});
const model = {
  wans: [],
  tiles: [],
  online: 0,
  hasVpn: false,
  hasSsid: false,
  hasChannel: false,
  root: {
    ...n("device:r1", "router", [
      n("port:lan1", "port", [n("switch:s1", "switch", [n("device:ap2", "ap")])]),
      n("port:lan2", "port", [n("device:ap1", "ap")]),
    ]),
    deviceId: "r1",
  },
} as InfraModel;

describe("infraMove", () => {
  it("parses ids", () => {
    expect(parseNodeId("switch:s1")).toEqual({ kind: "switch", id: "s1" });
    expect(parseNodeId("port:lan1")).toBeNull();
    expect(parseNodeId("device:ap1:radio:5 GHz")).toBeNull();
  });
  it("keeps the router and plugs fixed", () => {
    expect(canMove(model, "device:r1")).toBe(false);
    expect(canMove(model, "port:lan1")).toBe(false);
    expect(canMove(model, "device:ap1")).toBe(true);
  });
  it("blocks self and descendants", () => {
    expect(canDropOn(model, "switch:s1", "switch:s1")).toBe(false);
    expect(canDropOn(model, "switch:s1", "device:ap2")).toBe(false);
    expect(canDropOn(model, "device:ap2", "switch:s1")).toBe(true);
  });
  it("builds a plug move", () => {
    expect(buildMove(model, "device:ap1", "port:lan1")).toEqual({
      child_kind: "device",
      child_id: "ap1",
      child_port: "",
      parent_kind: "device",
      parent_id: "r1",
      parent_port: "lan1",
      medium: "cable",
    });
  });
  it("builds a card move with unknown port", () => {
    const m = buildMove(model, "device:ap1", "switch:s1");
    expect(m?.parent_kind).toBe("switch");
    expect(m?.parent_port).toBe("");
  });
  it("lists targets without the card's own branch", () => {
    const ids = moveTargets(model, "switch:s1").map((t) => t.id);
    expect(ids).toEqual(["port:lan1", "port:lan2", "device:ap1"]);
  });
  it("sees a drop on the current parent as a no-op", () => {
    const input = buildMove(model, "device:ap1", "port:lan2")!;
    const prev = { ...input, state: "confirmed", confidence: 100, source: "user" } as never;
    expect(sameParent(input, prev)).toBe(true);
    expect(sameParent(buildMove(model, "device:ap1", "port:lan1")!, prev)).toBe(false);
    expect(sameParent(input, undefined)).toBe(false);
  });
});
