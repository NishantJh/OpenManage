import { describe, expect, it } from "vitest";
import type { ConnectionLink, NetworkSwitch } from "./types";
import {
  buildConnectionEdges,
  connectionLabel,
  connectionLook,
  resolveDepths,
  switchNodeID,
} from "./topologyGraph";

const link = (over: Partial<ConnectionLink> = {}): ConnectionLink => ({
  child_kind: "device",
  child_id: "d2",
  child_port: "lan1",
  parent_kind: "switch",
  parent_id: "s1",
  parent_port: "port 4",
  medium: "cable",
  state: "confirmed",
  confidence: 100,
  source: "wiring",
  ...over,
});

const sw = (id: string, name: string): NetworkSwitch => ({
  id,
  name,
  address: "",
  port_count: 0,
  notes: "",
  created_at: "",
  updated_at: "",
});

describe("connection confidence words", () => {
  it("uses the four words from docs/connections.md section 3", () => {
    expect(connectionLook({ state: "confirmed", confidence: 100 })).toBe("confirmed");
    expect(connectionLook({ state: "inferred", confidence: 60 })).toBe("seen");
    expect(connectionLook({ state: "inferred", confidence: 59 })).toBe("guess");
    expect(connectionLook({ state: "conflict", confidence: 90 })).toBe("unsure");
    expect(connectionLook({ state: "unknown", confidence: 0 })).toBe("unsure");
  });
});

describe("connection label", () => {
  it("names the port at both ends", () => {
    expect(connectionLabel(link())).toBe("lan1 → port 4");
    expect(connectionLabel(link({ parent_port: "" }))).toBe("lan1 → ?");
    expect(connectionLabel(link({ child_port: "" }))).toBe("? → port 4");
  });
  it("falls back to the medium when neither port is known", () => {
    expect(connectionLabel(link({ child_port: "", parent_port: "" }))).toBe("LAN");
    expect(
      connectionLabel(link({ child_port: "", parent_port: "", medium: "wifi_backhaul" })),
    ).toBe("Wi-Fi backhaul");
  });
});

describe("buildConnectionEdges", () => {
  const switches = [sw("s1", "Garage switch"), sw("s2", "Hall switch")];
  const deviceIDs = new Set(["d1", "d2"]);

  it("draws a switch chained behind another switch", () => {
    const edges = buildConnectionEdges(
      [
        link({ child_kind: "switch", child_id: "s2", parent_kind: "switch", parent_id: "s1" }),
        link({ child_id: "d2", parent_id: "s2", parent_kind: "switch" }),
      ],
      deviceIDs,
      switches,
    );
    expect(edges.get(switchNodeID("Hall switch"))?.parent).toBe(switchNodeID("Garage switch"));
    expect(edges.get("d2")?.parent).toBe(switchNodeID("Hall switch"));
    expect(edges.get("d2")?.label).toBe("lan1 → port 4");
  });

  it("skips a link whose parent is not drawn instead of inventing a line", () => {
    const edges = buildConnectionEdges(
      [link({ child_id: "d9", parent_kind: "device", parent_id: "d404" })],
      deviceIDs,
      switches,
    );
    expect(edges.size).toBe(0);
  });

  it("shows a user-set Wi-Fi backhaul to an access point", () => {
    const edges = buildConnectionEdges(
      [
        link({
          child_id: "d2",
          child_port: "",
          parent_kind: "device",
          parent_id: "d1",
          parent_port: "",
          medium: "wifi_backhaul",
          state: "inferred",
          confidence: 30,
        }),
      ],
      deviceIDs,
      switches,
    );
    expect(edges.get("d2")).toMatchObject({ parent: "d1", look: "guess", label: "Wi-Fi backhaul" });
  });
});

describe("resolveDepths", () => {
  it("puts each hop on its own row", () => {
    const parents = new Map([
      ["router", "internet"],
      ["s2", "s1"],
      ["s1", "router"],
      ["d2", "s2"],
    ]);
    const depth = resolveDepths(parents, ["s1", "s2", "d2", "router"], "internet");
    expect(depth.get("router")).toBe(1);
    expect(depth.get("s1")).toBe(2);
    expect(depth.get("s2")).toBe(3);
    expect(depth.get("d2")).toBe(4);
  });

  it("does not loop on a bad cycle and keeps an unresolved node under the root", () => {
    const parents = new Map([
      ["a", "b"],
      ["b", "a"],
    ]);
    const depth = resolveDepths(parents, ["a", "b", "c"], "internet");
    expect(depth.get("c")).toBe(2);
    expect(depth.get("a")).toBeGreaterThanOrEqual(2);
    expect(depth.get("b")).toBeGreaterThanOrEqual(2);
  });
});
