import { describe, expect, it } from "vitest";
import type { MeshView } from "../../types";
import { canSubmitMeshApply, meshNodeSummary, validMeshID } from "./meshHelpers";

const readyView: MeshView = {
  ready: true,
  mesh_id: "home-mesh",
  shared_channel: "36",
  suggested_band: "5g",
  blockers: [],
  warnings: [],
  wpad: { ready: true, nodes: [], message: "All nodes match." },
  nodes: [],
};

describe("meshHelpers", () => {
  it("validates mesh IDs strictly", () => {
    expect(validMeshID("home-mesh")).toBe(true);
    expect(validMeshID("ab")).toBe(false);
    expect(validMeshID("bad mesh")).toBe(false);
  });

  it("requires readiness, >=2 nodes, cable check, and reconnect ack", () => {
    expect(
      canSubmitMeshApply({
        view: readyView,
        selectedIDs: ["a", "b"],
        meshID: "home-mesh",
        cableConnected: true,
        ackDisconnect: true,
      }).ok,
    ).toBe(true);

    expect(
      canSubmitMeshApply({
        view: { ...readyView, ready: false, blockers: ["Mixed wpad"] },
        selectedIDs: ["a", "b"],
        meshID: "home-mesh",
        cableConnected: true,
        ackDisconnect: true,
      }).reason,
    ).toBe("Mixed wpad");

    expect(
      canSubmitMeshApply({
        view: readyView,
        selectedIDs: ["a", "b"],
        meshID: "home-mesh",
        cableConnected: false,
        ackDisconnect: true,
      }).ok,
    ).toBe(false);
  });

  it("summarizes signal, STP, and peer count", () => {
    expect(
      meshNodeSummary({
        device_id: "1",
        name: "Hall",
        role: "ap",
        mesh_fwding: true,
        stp: true,
        signal_dbm: -61,
        mesh_peers: 1,
        wpad_variant: "full",
      }),
    ).toBe("-61 dBm · STP on · 1 peer");
  });
  it("no-cable mode needs a cabled node and the typed mesh ID, not the cable tick", () => {
    const base = {
      view: readyView,
      selectedIDs: ["a", "b"],
      meshID: "home-mesh",
      cableConnected: false,
      ackDisconnect: true,
    };
    expect(canSubmitMeshApply({ ...base, noCableIDs: ["b"], typedMeshID: "home-mesh" }).ok).toBe(
      true,
    );
    expect(
      canSubmitMeshApply({ ...base, noCableIDs: [], typedMeshID: "home-mesh" }).reason,
    ).toMatch(/no cable/);
    expect(
      canSubmitMeshApply({ ...base, noCableIDs: ["a", "b"], typedMeshID: "home-mesh" }).reason,
    ).toMatch(/at least one/);
    expect(canSubmitMeshApply({ ...base, noCableIDs: ["b"], typedMeshID: "home" }).reason).toMatch(
      /Type the mesh link ID/,
    );
    expect(
      canSubmitMeshApply({
        ...base,
        noCableIDs: ["b"],
        typedMeshID: "home-mesh",
        ackDisconnect: false,
      }).ok,
    ).toBe(false);
  });
});

import { meshNodeLinkState, meshNoPeerHelp } from "./meshHelpers";

describe("mesh link states", () => {
  it("separates linked, no peer and not linked", () => {
    expect(meshNodeLinkState({ mesh_section: "", mesh_peers: 0 }).label).toBe("Not linked");
    expect(meshNodeLinkState({ mesh_section: "m", mesh_peers: 1 }).label).toBe("Linked");
    const s = meshNodeLinkState({ mesh_section: "m", mesh_peers: 0 });
    expect(s.label).toBe("No wireless peer yet");
    expect(s.tone).toBe("warn");
  });
  it("explains a configured node with no peer", () => {
    expect(meshNoPeerHelp([{ name: "A", mesh_section: "m", mesh_peers: 1 }])).toBe("");
    expect(meshNoPeerHelp([{ name: "A", mesh_section: "m", mesh_peers: 0 }])).toContain(
      "A sees no wireless peer",
    );
  });
});
