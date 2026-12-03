import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { runConnectionProbe } from "../connectionsApi";
import { NetworkStateContext } from "../networkState";
import type { ConnectionLink, NetworkLink, PortProbeResponse, Role } from "../types";
import {
  CheckConnectionsButton,
  ConnectionConflictsCard,
  ProbeResultsPanel,
} from "./ConnectionsProbe";
import NetworkTopologyPage from "./NetworkTopology";
import { ToastProvider } from "./ui";

function renderPage(role: Role, simple: boolean) {
  return renderToStaticMarkup(
    createElement(
      ToastProvider,
      null,
      createElement(
        NetworkStateContext.Provider,
        {
          value: {
            state: null,
            loading: false,
            error: "",
            refresh: async () => {},
            version: 0,
          },
        },
        createElement(NetworkTopologyPage, { role, simple }),
      ),
    ),
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const sampleProbe: PortProbeResponse = {
  ran_at: new Date().toISOString(),
  probed: 3,
  not_probed: 1,
  links_updated: 2,
  devices: [
    { device_id: "d1", name: "Main router", probed: true, seen_on: 2 },
    { device_id: "d2", name: "Living room AP", probed: true, seen_on: 1 },
    {
      device_id: "d4",
      name: "Garage AP",
      probed: false,
      reason: "Install arping to use this check",
      seen_on: 0,
    },
    { device_id: "d6", name: "Garden AP", probed: false, reason: "no LAN bridge", seen_on: 0 },
  ],
};

const conflictLink: ConnectionLink = {
  child_kind: "device",
  child_id: "d7",
  child_port: "lan1",
  parent_kind: "switch",
  parent_id: "s2",
  parent_port: "port 5",
  medium: "cable",
  state: "conflict",
  confidence: 40,
  source: "poll",
};

describe("N3 Connections Expert probe & conflict table", () => {
  it("shows nothing new in Simple mode on Connections", () => {
    const html = renderPage("admin", true);
    expect(html).toContain("Refresh");
    expect(html).not.toContain("Check connections");
    expect(html).not.toContain("Runs at most once every 5 minutes");
    expect(html).not.toContain("Connection conflicts");
  });

  it("hides Expert probe controls for readonly and operator roles", () => {
    for (const role of ["readonly", "operator"] as const) {
      const html = renderPage(role, false);
      expect(html).not.toContain("Check connections");
      expect(html).not.toContain("Connection conflicts");
    }
  });

  it("shows Check connections and 5-minute limit text in Expert mode for admin", () => {
    const html = renderPage("admin", false);
    expect(html).toContain("Check connections");
    expect(html).toContain("Refresh");
    expect(html).toContain(
      "Runs at most once every 5 minutes. Sends one test frame per device; no client is disconnected.",
    );
  });

  it("renders CheckConnectionsButton idle, disabled, and busy states", () => {
    const idle = renderToStaticMarkup(
      createElement(CheckConnectionsButton, { probing: false, disabled: false, onClick: () => {} }),
    );
    expect(idle).toContain("Check connections");
    expect(idle).toContain("ui-btn-primary");
    expect(idle).not.toContain("disabled");

    const disabledWhileLoading = renderToStaticMarkup(
      createElement(CheckConnectionsButton, { probing: false, disabled: true, onClick: () => {} }),
    );
    expect(disabledWhileLoading).toContain("disabled");

    const busy = renderToStaticMarkup(
      createElement(CheckConnectionsButton, { probing: true, disabled: false, onClick: () => {} }),
    );
    expect(busy).toContain("Checking connections…");
    expect(busy).toContain("disabled");
    expect(busy).toContain('aria-busy="true"');
  });

  it("calls POST /api/network/probe and surfaces 429 and 409 messages", async () => {
    vi.stubGlobal("document", { cookie: "om_csrf=test-token" });
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify(sampleProbe), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: "a connection check ran in the last five minutes. Try again in 240 seconds.",
          }),
          { status: 429, headers: { "Content-Type": "application/json" } },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: "cannot check connections now: Living room AP is busy: another task is running",
          }),
          { status: 409, headers: { "Content-Type": "application/json" } },
        ),
      );
    vi.stubGlobal("fetch", fetchMock);

    const ok = await runConnectionProbe();
    expect(ok.probed).toBe(3);
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/network/probe",
      expect.objectContaining({ method: "POST" }),
    );

    await expect(runConnectionProbe()).rejects.toThrow("last five minutes");
    await expect(runConnectionProbe()).rejects.toThrow("Living room AP is busy");
  });

  it("renders ProbeResultsPanel errors and per-device lines without You set this", () => {
    const err429 = renderToStaticMarkup(
      createElement(ProbeResultsPanel, {
        error: "a connection check ran in the last five minutes. Try again in 240 seconds.",
        result: null,
      }),
    );
    expect(err429).toContain("ui-callout-warn");
    expect(err429).toContain("last five minutes");

    const err409 = renderToStaticMarkup(
      createElement(ProbeResultsPanel, {
        error: "cannot check connections now: Living room AP is busy: another task is running",
        result: null,
      }),
    );
    expect(err409).toContain("Living room AP is busy");

    const html = renderToStaticMarkup(
      createElement(ProbeResultsPanel, { error: "", result: sampleProbe }),
    );
    expect(html).toContain("Probed 3 of 4 devices · 2 links updated");
    expect(html).toContain("Main router");
    expect(html).toContain("Probed");
    expect(html).toContain("Seen on 2 devices");
    expect(html).toContain("Seen on 1 device");
    expect(html).toContain("Garage AP");
    expect(html).toContain("Not probed");
    expect(html).toContain("Install arping to use this check");
    expect(html).toContain("no LAN bridge");
    expect(html).not.toContain("You set this");
  });

  it("renders ConnectionConflictsCard only when conflicts exist and never marks them You set this", () => {
    const names = new Map<string, string>([
      ["device:d7", "Garden AP"],
      ["switch:s2", "Hall switch"],
    ]);
    const nodeName = (kind: string, id: string) => names.get(`${kind}:${id}`);
    const seen = new Map<string, NetworkLink>([
      [
        "d7",
        {
          device_id: "d7",
          device_name: "Garden AP",
          behind_device_id: "d1",
          behind_device_name: "Main router",
          port: "lan2",
          kind: "wired",
        },
      ],
    ]);

    const empty = renderToStaticMarkup(
      createElement(ConnectionConflictsCard, {
        conflicts: [],
        seenByDeviceId: seen,
        nodeName,
        onFix: () => {},
      }),
    );
    expect(empty).toBe("");

    const html = renderToStaticMarkup(
      createElement(ConnectionConflictsCard, {
        conflicts: [conflictLink],
        seenByDeviceId: seen,
        nodeName,
        onFix: () => {},
      }),
    );
    expect(html).toContain("Connection conflicts");
    expect(html).toContain("ui-table");
    expect(html).toContain("Garden AP");
    expect(html).toContain("Hall switch");
    expect(html).toContain("lan1");
    expect(html).toContain("port 5");
    expect(html).toContain("Main router");
    expect(html).toContain("lan2");
    expect(html).toContain("Conflict");
    expect(html).toContain("Fix");
    expect(html).not.toContain("You set this");
  });
});
