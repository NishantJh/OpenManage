import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import type {
  Device,
  NetworkState,
  Role,
  SqmApplyResponse,
  SqmOfferState,
  SqmSpeedTest,
} from "../../types";
import SqmOfferCard from "./SqmOfferCard";
import SqmOfferFlow from "./SqmOfferFlow";
import SqmOfferPreview from "./SqmOfferPreview";
import SqmOfferResult from "./SqmOfferResult";
import {
  SQM_OFFER_COPY,
  completeApplyAndCheck,
  eligibleSqmRouter,
  fetchSqmGate,
  gradeTone,
  hasWanUp,
  isAlreadySmooth,
  isSqmAlreadyOn,
  isSqmGateOpen,
  latencyGrade,
  postSqmApply,
  postSqmNotNow,
  runSpeedTestAndPreview,
  shouldShowSqmOffer,
  sqmOfferNeedsFix,
  sqmStaleInterface,
} from "./sqmHelpers";

const routerDevice: Device = {
  id: "d1",
  name: "Main router",
  address: "192.168.1.1",
  model: "GL.iNet GL-MT6000",
  firmware: "OpenWrt 24.10.4",
  status: "online",
  last_seen_at: "2026-11-29T12:00:00Z",
  enrollable: false,
  config_drift: false,
  role: "router",
  dhcp_host: true,
  has_key: true,
  wifi_absent: false,
};

const apDevice: Device = {
  ...routerDevice,
  id: "d2",
  name: "Living room AP",
  address: "192.168.1.2",
  role: "access_point",
  dhcp_host: false,
};

function makeUsageInterface(
  kind: "wan" | "port",
  name: string,
  label: string,
): NonNullable<NetworkState["usage"]>["interfaces"][number] {
  return {
    device_id: "d1",
    device_name: "Main router",
    name,
    kind,
    label,
    port_count: 4,
    uplink_kind: "auto",
    uplink_name: "",
    uplink_port: "",
    uplink_local_port: "eth1",
    rx_bytes: 1000,
    tx_bytes: 500,
    series: [],
    clients: [],
  };
}

function makeNetworkState(overrides: Partial<NetworkState> = {}): NetworkState {
  return {
    generated_at: "2026-11-29T12:00:00Z",
    state_version: 1,
    read_at: "2026-11-29T12:00:00Z",
    read_source: "poll",
    devices: [routerDevice, apDevice],
    clients: [],
    network_mode: "router",
    usage: {
      enabled: true,
      hours: 24,
      interfaces: [makeUsageInterface("wan", "eth1", "WAN")],
    },
    ...overrides,
  };
}

const sampleBeforeSpeed: SqmSpeedTest = {
  down_mbps: 215.4,
  up_mbps: 42.1,
  idle_ms: 14,
  loaded_ms: 68,
  host: "Cloudflare",
  metered: false,
  tested_at: "2026-11-29T12:00:00Z",
  varies: false,
};

const sampleAfterSpeed: SqmSpeedTest = {
  down_mbps: 193.8,
  up_mbps: 37.9,
  idle_ms: 14,
  loaded_ms: 17,
  host: "Cloudflare",
  metered: false,
  tested_at: "2026-11-29T12:02:00Z",
  varies: false,
};

function makeSqmState(overrides: Partial<SqmOfferState> = {}): SqmOfferState {
  return {
    enabled: true,
    installed: false,
    packages: [],
    speed: sampleBeforeSpeed,
    cpu: { cores: 4, model: "ARMv8 Processor rev 4 (mt7986)" },
    stats: {
      known: false,
      sent_bytes: 0,
      sent_packets: 0,
      dropped: 0,
      overlimits: 0,
      requeues: 0,
      backlog_bytes: 0,
      backlog_packets: 0,
    },
    plan: {
      interface: "eth1",
      download_kbps: 193860,
      upload_kbps: 37890,
      qdisc: "cake",
      script: "piece_of_cake.qos",
      overhead: 44,
      link_layer: "ethernet",
      needs_packages: ["sqm-scripts", "kmod-sched-cake"],
      warnings: [],
      notes: [
        "Applying restarts SQM: the internet pauses for a few seconds and Wi-Fi stays connected.",
      ],
      items: [
        {
          key: "sqm.@queue[0].enabled",
          group: "Smart queue",
          label: "SQM on",
          before: "0",
          after: "1",
          reason: "Keeps lag low when someone downloads a lot.",
        },
        {
          key: "firewall.@defaults[0].flow_offloading",
          group: "Speed",
          label: "Flow offloading",
          before: "1",
          after: "0",
          reason: "Offloading bypasses the shaper; this is the trade-off of smooth internet.",
        },
      ],
    },
    grade: {
      letter: "",
      increase_ms: 0,
      detail: "Run a speed test before and after to see the grade.",
    },
    not_now: false,
    offload_on: true,
    warnings: [],
    ...overrides,
  };
}

function stripDetails(html: string): { outside: string; inside: string } {
  const start = html.indexOf('<details class="ui-disclosure"');
  if (start < 0) return { outside: html, inside: "" };
  const closeTag = "</details>";
  const end = html.indexOf(closeTag, start);
  if (end < 0) return { outside: html.slice(0, start), inside: html.slice(start) };
  const after = end + closeTag.length;
  return {
    outside: html.slice(0, start) + html.slice(after),
    inside: html.slice(start, after),
  };
}

function stubBrowserFetch(fetchImpl: typeof fetch) {
  vi.stubGlobal("document", { cookie: "om_csrf=test-csrf" });
  vi.stubGlobal("window", { dispatchEvent: vi.fn() });
  vi.stubGlobal("fetch", fetchImpl);
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("OB4 SQM offer gate and eligibility", () => {
  it("keeps Home, Devices, and Device Overview completely empty when gate is off", () => {
    expect(
      isSqmGateOpen({
        pages: [
          { key: "interfaces", label: "Interfaces", group: "Network", packages: [], fields: [] },
        ],
      }),
    ).toBe(false);
    expect(
      isSqmGateOpen({
        pages: [{ key: "sqm", label: "Smart queue", group: "Network", packages: [], fields: [] }],
      }),
    ).toBe(true);

    const net = makeNetworkState();
    const state = makeSqmState();
    for (const variant of ["home", "devices", "device"] as const) {
      const html = renderToStaticMarkup(
        createElement(SqmOfferCard, {
          role: "admin",
          devices: [routerDevice, apDevice],
          device: variant === "device" ? routerDevice : undefined,
          networkState: net,
          variant,
          initialGateOpen: false,
          initialState: state,
        }),
      );
      expect(html).toBe("");
    }

    expect(
      shouldShowSqmOffer({
        role: "admin",
        gateOpen: false,
        router: routerDevice,
        networkState: net,
        state,
      }),
    ).toBe(false);
  });

  it("force shows the offer on Settings after Not now, never past a closed gate", () => {
    const base = { role: "admin" as const, router: routerDevice, networkState: makeNetworkState() };
    const snoozed = { ...makeSqmState(), not_now: true };
    expect(shouldShowSqmOffer({ ...base, gateOpen: true, state: snoozed })).toBe(false);
    expect(shouldShowSqmOffer({ ...base, gateOpen: true, state: snoozed, force: true })).toBe(true);
    expect(shouldShowSqmOffer({ ...base, gateOpen: false, state: snoozed, force: true })).toBe(
      false,
    );
  });

  it("checks GET /api/config-schema safely without calling device SQM routes while locked", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          pages: [{ key: "system", label: "System", group: "System", packages: [], fields: [] }],
        }),
        {
          status: 200,
          headers: { "Content-Type": "application/json" },
        },
      ),
    );
    stubBrowserFetch(fetchMock as unknown as typeof fetch);

    const openWhenLocked = await fetchSqmGate();
    expect(openWhenLocked).toBe(false);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock.mock.calls[0][0]).toBe("/api/config-schema");

    fetchMock.mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          pages: [{ key: "sqm", label: "Smart queue", group: "Network", packages: [], fields: [] }],
        }),
        {
          status: 200,
          headers: { "Content-Type": "application/json" },
        },
      ),
    );
    expect(await fetchSqmGate()).toBe(true);
  });

  it("hides when not admin, in AP-only mode, offline, missing WAN, or dismissed via Not now; shows the tuner link when already enabled", () => {
    const net = makeNetworkState();
    expect(eligibleSqmRouter("operator" as Role, [routerDevice], net)).toBeNull();
    expect(eligibleSqmRouter("readonly" as Role, [routerDevice], net)).toBeNull();
    expect(
      eligibleSqmRouter("admin", [routerDevice], makeNetworkState({ network_mode: "ap_only" })),
    ).toBeNull();
    expect(eligibleSqmRouter("admin", [{ ...routerDevice, status: "offline" }], net)).toBeNull();
    expect(eligibleSqmRouter("admin", [{ ...routerDevice, has_key: false }], net)).toBeNull();
    expect(eligibleSqmRouter("admin", [routerDevice, apDevice], net, apDevice)).toBeNull();

    // WAN down via usage snapshot (only LAN interface present for router)
    const noWanNet = makeNetworkState({
      usage: {
        enabled: true,
        hours: 24,
        interfaces: [makeUsageInterface("port", "lan1", "LAN 1")],
      },
    });
    expect(hasWanUp("d1", noWanNet)).toBe(false);
    expect(eligibleSqmRouter("admin", [routerDevice], noWanNet)).toBeNull();

    // WAN down via empty plan.interface from backend
    const noWanState = makeSqmState({
      plan: { ...makeSqmState().plan, interface: "" },
    });
    expect(
      shouldShowSqmOffer({
        role: "admin",
        gateOpen: true,
        router: routerDevice,
        networkState: net,
        state: noWanState,
      }),
    ).toBe(false);

    // Not now remembered
    expect(
      shouldShowSqmOffer({
        role: "admin",
        gateOpen: true,
        router: routerDevice,
        networkState: net,
        state: makeSqmState({ not_now: true }),
      }),
    ).toBe(false);

    // SQM already enabled
    const alreadyOn = makeSqmState({
      plan: {
        ...makeSqmState().plan,
        items: [
          {
            key: "sqm.@queue[0].enabled",
            group: "Smart queue",
            label: "SQM on",
            before: "1",
            after: "1",
            reason: "",
          },
        ],
      },
    });
    expect(isSqmAlreadyOn(alreadyOn)).toBe(true);
    const namedSection = makeSqmState({
      plan: {
        ...makeSqmState().plan,
        items: [
          {
            key: "sqm.eth1.enabled",
            group: "Edit smart queue",
            label: "SQM on",
            before: "1",
            after: "1",
            reason: "",
          },
        ],
      },
    });
    expect(isSqmAlreadyOn(namedSection)).toBe(true);
    // An already-on queue keeps the card so it can link to the tuner instead of "Turn on".
    expect(
      shouldShowSqmOffer({
        role: "admin",
        gateOpen: true,
        router: routerDevice,
        networkState: net,
        state: alreadyOn,
      }),
    ).toBe(true);

    // Keep FlowShell open on result even if already enabled after apply
    expect(
      shouldShowSqmOffer({
        role: "admin",
        gateOpen: true,
        router: routerDevice,
        networkState: net,
        state: alreadyOn,
        flowOpen: true,
      }),
    ).toBe(true);
  });
});

describe("SQM offer already-on and shaped tests", () => {
  it("shows the tuner link instead of Turn on when SQM is already on", () => {
    const net = makeNetworkState();
    const on = makeSqmState({ current_down_kbps: 90000, current_up_kbps: 20000 });
    const html = renderToStaticMarkup(
      createElement(SqmOfferCard, {
        role: "admin",
        devices: [routerDevice],
        networkState: net,
        initialGateOpen: true,
        initialState: on,
      }),
    );
    expect(html).toContain("Open the tuner");
    expect(html).not.toContain(">Turn on<");
  });

  it("does not call a shaped test already smooth", () => {
    expect(
      isAlreadySmooth({ ...sampleBeforeSpeed, idle_ms: 10, loaded_ms: 12, shaped: true }),
    ).toBe(false);
    expect(
      isAlreadySmooth({ ...sampleBeforeSpeed, idle_ms: 10, loaded_ms: 12, shaped: false }),
    ).toBe(true);
  });
});

describe("SQM offer stale queue section", () => {
  it("treats an existing queue on the wrong interface as a fix, not a turn-on", () => {
    const stale = makeSqmState({
      plan: {
        ...makeSqmState().plan,
        interface: "wan",
        items: [
          {
            key: "sqm.eth1.interface",
            group: "Edit smart queue",
            label: "Internet interface",
            before: "eth1",
            after: "wan",
            reason: "",
          },
        ],
      },
    });
    expect(sqmStaleInterface(stale)).toEqual({ before: "eth1", after: "wan" });
    expect(sqmOfferNeedsFix(stale)).toBe(true);

    // A new section has an empty before, so it is a normal turn-on.
    const fresh = makeSqmState({
      plan: {
        ...makeSqmState().plan,
        interface: "wan",
        items: [
          {
            key: "sqm.queue.interface",
            group: "Create smart queue",
            label: "Internet interface",
            before: "",
            after: "wan",
            reason: "",
          },
        ],
      },
    });
    expect(sqmStaleInterface(fresh)).toBeNull();
    expect(sqmOfferNeedsFix(fresh)).toBe(false);
  });

  it("shows Fix and the stale interface on the offer card", () => {
    const net = makeNetworkState();
    const stale = makeSqmState({
      plan: {
        ...makeSqmState().plan,
        interface: "wan",
        items: [
          {
            key: "sqm.eth1.interface",
            group: "Edit smart queue",
            label: "Internet interface",
            before: "eth1",
            after: "wan",
            reason: "",
          },
        ],
      },
    });
    const html = renderToStaticMarkup(
      createElement(SqmOfferCard, {
        role: "admin",
        devices: [routerDevice],
        networkState: net,
        initialGateOpen: true,
        initialState: stale,
      }),
    );
    expect(html).toContain(">Fix<");
    expect(html).toContain("eth1");
    expect(html).toContain("wan");
    expect(html).toContain("Check again");
  });
});

describe("OB4 SQM offer card copy, Not now memory, and FlowShell stages", () => {
  it("renders design 7.1 copy and keeps SQM, cake, and rate percentages inside Details only", () => {
    const net = makeNetworkState();
    const state = makeSqmState();

    const closedExplain = renderToStaticMarkup(
      createElement(SqmOfferCard, {
        role: "admin",
        devices: [routerDevice],
        networkState: net,
        initialGateOpen: true,
        initialState: state,
      }),
    );
    expect(closedExplain).toContain(SQM_OFFER_COPY.title);
    expect(closedExplain).toContain(SQM_OFFER_COPY.body);
    expect(closedExplain).toContain("Turn on");
    expect(closedExplain).toContain("Not now");
    expect(closedExplain).toContain("What does this do?");
    expect(closedExplain).not.toContain("SQM");
    expect(closedExplain).not.toContain("cake");
    expect(closedExplain).not.toContain("90%");
    expect(closedExplain).not.toContain("85%");
    expect(closedExplain).toContain('class="ui-btn ui-btn-primary"');
    expect(closedExplain).toContain('class="ui-btn ui-btn-secondary"');
    expect(closedExplain).toContain('class="ui-btn ui-btn-ghost"');

    const openExplain = renderToStaticMarkup(
      createElement(SqmOfferCard, {
        role: "admin",
        devices: [routerDevice],
        networkState: net,
        initialGateOpen: true,
        initialState: state,
        initialExplainOpen: true,
      }),
    );
    const { outside, inside } = stripDetails(openExplain);
    expect(outside).toContain("Large downloads can fill up your router&#x27;s queue");
    expect(outside).not.toContain("SQM");
    expect(outside).not.toContain("cake");
    expect(outside).not.toContain("90%");
    expect(outside).not.toContain("85%");
    expect(inside).toContain("Details");
    expect(inside).toContain("SQM");
    expect(inside).toContain("cake");
    expect(inside).toContain("piece_of_cake.qos");
    expect(inside).toContain("90%");
    expect(inside).toContain("85%");
    expect(inside).toContain("1–3%");
    expect(inside).not.toContain('<details class="ui-disclosure" open');
  });

  it("remembers Not now dismissal via POST /api/devices/{id}/sqm/not-now", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ not_now: true }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
    stubBrowserFetch(fetchMock as unknown as typeof fetch);

    const res = await postSqmNotNow("d1");
    expect(res.not_now).toBe(true);
    expect(fetchMock).toHaveBeenCalledWith(
      `/api/devices/${routerDevice.id}/sqm/not-now`,
      expect.objectContaining({ method: "POST" }),
    );
    expect(
      shouldShowSqmOffer({
        role: "admin",
        gateOpen: true,
        router: routerDevice,
        networkState: makeNetworkState(),
        state: makeSqmState({ not_now: res.not_now }),
      }),
    ).toBe(false);
  });

  it("renders metered-line question first and sends { metered: true } without post-apply test", async () => {
    const state = makeSqmState();
    const step1Default = renderToStaticMarkup(
      createElement(SqmOfferFlow, {
        router: routerDevice,
        initialState: state,
        initialStep: 1,
        initialMetered: "no",
        onApplied: () => {},
        onClose: () => {},
      }),
    );
    expect(step1Default).toContain("Is your internet limited by data?");
    expect(step1Default).toContain("No, unlimited");
    expect(step1Default).toContain("Yes, limited by data");
    expect(step1Default).toContain("about 30 seconds");

    const step1Metered = renderToStaticMarkup(
      createElement(SqmOfferFlow, {
        router: routerDevice,
        initialState: state,
        initialStep: 1,
        initialMetered: "yes",
        onApplied: () => {},
        onClose: () => {},
      }),
    );
    expect(step1Metered).toContain("one capped run, no schedule");

    const step2Progress = renderToStaticMarkup(
      createElement(SqmOfferFlow, {
        router: routerDevice,
        initialState: state,
        initialStep: 2,
        initialMetered: "no",
        onApplied: () => {},
        onClose: () => {},
      }),
    );
    expect(step2Progress).toContain("Running speed test (about 30 seconds)");
    expect(step2Progress).toContain('<progress class="sqm-progress"');

    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            speed: { ...sampleBeforeSpeed, metered: true, loaded_ms: 0 },
            state: makeSqmState(),
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        ),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(makeSqmState()), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      );
    stubBrowserFetch(fetchMock as unknown as typeof fetch);

    const out = await runSpeedTestAndPreview("d1", true);
    expect(out.speed.metered).toBe(true);
    expect(fetchMock.mock.calls[0][0]).toBe(`/api/devices/${routerDevice.id}/sqm/speedtest`);
    expect(fetchMock.mock.calls[0][1]?.body).toBe(JSON.stringify({ metered: true }));
    expect(fetchMock.mock.calls[1][0]).toBe(`/api/devices/${routerDevice.id}/sqm/preview`);

    const applyMock = vi.fn().mockResolvedValueOnce(
      new Response(JSON.stringify({ status: "applied", detail: "ok", change_id: 99 }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
    stubBrowserFetch(applyMock as unknown as typeof fetch);

    const appliedMetered = await completeApplyAndCheck({
      deviceId: "d1",
      acknowledgeDisconnect: true,
      metered: true,
    });
    expect(appliedMetered.apply.status).toBe("applied");
    expect(appliedMetered.afterSpeed).toBeNull();
    expect(applyMock).toHaveBeenCalledTimes(1);
  });

  it("renders plan preview lines, ticked flow-offload trade-off, and disconnect opt-in gate", async () => {
    const state = makeSqmState();
    const previewHtml = renderToStaticMarkup(
      createElement(SqmOfferPreview, {
        routerName: routerDevice.name,
        state,
        offloadAck: true,
        disconnectAck: false,
        applyBusy: false,
        onOffloadAckChange: () => {},
        onDisconnectAckChange: () => {},
        onBack: () => {},
        onApply: () => {},
      }),
    );
    const { outside, inside } = stripDetails(previewHtml);
    expect(outside).toContain("A small speed-control add-on is installed first");
    expect(inside).toContain("sqm-scripts, kmod-sched-cake");
    expect(outside).toContain("internet pauses a few seconds, Wi-Fi stays");
    expect(outside).toContain("Turn off flow offloading while smooth internet runs");
    expect(outside).toContain("trade-off");
    expect(outside).toContain('<label class="ui-check">');
    expect(outside).toContain('checked=""');
    expect(outside).toContain(
      "I understand the internet pauses briefly while these settings apply",
    );
    expect(outside).toContain('disabled=""'); // Apply disabled until disconnectAck is ticked
    expect(outside).not.toContain("SQM");
    expect(outside).not.toContain("90%");

    expect(inside).toContain("Details");
    expect(inside).toContain("SQM · cake (piece_of_cake.qos)");
    expect(inside).toContain("193.9 Mbit/s (193860 kbps)");
    expect(inside).toContain("90%");
    expect(inside).toContain("1–3%");

    // Unticked offload shows warning
    const untickedOffloadHtml = renderToStaticMarkup(
      createElement(SqmOfferPreview, {
        routerName: routerDevice.name,
        state,
        offloadAck: false,
        disconnectAck: true,
        applyBusy: false,
        onOffloadAckChange: () => {},
        onDisconnectAckChange: () => {},
        onBack: () => {},
        onApply: () => {},
      }),
    );
    expect(untickedOffloadHtml).toContain("Leave flow offloading ticked off");

    await expect(postSqmApply("d1", false)).rejects.toThrow("Tick the confirmation");

    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({ status: "applied", detail: "SQM settings applied.", change_id: 901 }),
          {
            status: 200,
            headers: { "Content-Type": "application/json" },
          },
        ),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ speed: sampleAfterSpeed, state: makeSqmState() }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      );
    stubBrowserFetch(fetchMock as unknown as typeof fetch);

    const res = await completeApplyAndCheck({
      deviceId: "d1",
      acknowledgeDisconnect: true,
      metered: false,
    });
    expect(fetchMock.mock.calls[0][0]).toBe(`/api/devices/${routerDevice.id}/sqm/apply`);
    expect(fetchMock.mock.calls[0][1]?.body).toBe(JSON.stringify({ acknowledge_disconnect: true }));
    expect(fetchMock.mock.calls[1][0]).toBe(`/api/devices/${routerDevice.id}/sqm/speedtest`);
    expect(fetchMock.mock.calls[1][1]?.body).toBe(JSON.stringify({ metered: false }));
    expect(res.afterSpeed?.loaded_ms).toBe(17);
  });

  it("computes all A to F latency grades and hides numeric details behind Details in Result card", () => {
    expect(latencyGrade(10, 0).letter).toBe("");
    expect(latencyGrade(10, 15).letter).toBe("A");
    expect(latencyGrade(10, 25).letter).toBe("B");
    expect(latencyGrade(10, 40).letter).toBe("C");
    expect(latencyGrade(10, 70).letter).toBe("D");
    expect(latencyGrade(10, 110).letter).toBe("E");
    expect(latencyGrade(10, 140).letter).toBe("F");

    expect(gradeTone("A")).toBe("ok");
    expect(gradeTone("B")).toBe("ok");
    expect(gradeTone("C")).toBe("warn");
    expect(gradeTone("D")).toBe("warn");
    expect(gradeTone("E")).toBe("bad");
    expect(gradeTone("F")).toBe("bad");
    expect(gradeTone("")).toBe("mute");

    const applyResult: SqmApplyResponse = {
      status: "applied",
      detail: "SQM settings applied.",
      change_id: 901,
    };
    const pairs: [SqmSpeedTest, SqmSpeedTest, string, string][] = [
      [
        { ...sampleBeforeSpeed, idle_ms: 14, loaded_ms: 68 },
        { ...sampleAfterSpeed, idle_ms: 14, loaded_ms: 17 },
        "Grade D",
        "Grade A",
      ],
      [
        { ...sampleBeforeSpeed, idle_ms: 10, loaded_ms: 130 },
        { ...sampleAfterSpeed, idle_ms: 10, loaded_ms: 22 },
        "Grade F",
        "Grade B",
      ],
      [
        { ...sampleBeforeSpeed, idle_ms: 10, loaded_ms: 85 },
        { ...sampleAfterSpeed, idle_ms: 10, loaded_ms: 35 },
        "Grade E",
        "Grade C",
      ],
    ];

    for (const [before, after, expectedBefore, expectedAfter] of pairs) {
      const html = renderToStaticMarkup(
        createElement(SqmOfferResult, {
          routerName: routerDevice.name,
          metered: false,
          beforeSpeed: before,
          afterSpeed: after,
          afterBusy: false,
          afterProgress: 100,
          state: makeSqmState(),
          applyResult,
          onSkipAfter: () => {},
          onRetryAfter: () => {},
          onDone: () => {},
        }),
      );
      const { outside, inside } = stripDetails(html);
      expect(outside).toContain("Before");
      expect(outside).toContain("After");
      expect(outside).toContain(expectedBefore);
      expect(outside).toContain(expectedAfter);
      // The down/up numbers are on the result screen, not only behind Details.
      expect(outside).toContain("Mbit/s");
      expect(outside).toContain("down");
      expect(outside).toContain("up");
      expect(outside).not.toContain("kbps");
      expect(outside).not.toContain("SQM");
      expect(outside).not.toContain("cake");
      expect(outside).not.toContain("90%");

      expect(inside).toContain("Details");
      expect(inside).toContain("Mbit/s");
      expect(inside).toContain("SQM");
      expect(inside).toContain("cake");
      expect(inside).toContain("90%");
      expect(inside).toContain("#901");
    }

    // Equal A -> A does not repeat identical >25-char sentences
    const sameGradeHtml = renderToStaticMarkup(
      createElement(SqmOfferResult, {
        routerName: routerDevice.name,
        metered: false,
        beforeSpeed: { ...sampleBeforeSpeed, idle_ms: 12, loaded_ms: 14 },
        afterSpeed: { ...sampleAfterSpeed, idle_ms: 12, loaded_ms: 14 },
        afterBusy: false,
        afterProgress: 100,
        state: makeSqmState(),
        applyResult,
        onSkipAfter: () => {},
        onRetryAfter: () => {},
        onDone: () => {},
      }),
    );
    expect(sameGradeHtml.match(/Calls and games stay smooth under load\./g)).toHaveLength(1);
    expect(sameGradeHtml).toContain("Lag under load stayed at this same grade.");

    // Metered result card skips grading
    const meteredResultHtml = renderToStaticMarkup(
      createElement(SqmOfferResult, {
        routerName: routerDevice.name,
        metered: true,
        beforeSpeed: { ...sampleBeforeSpeed, metered: true, loaded_ms: 0 },
        afterSpeed: null,
        afterBusy: false,
        afterProgress: 0,
        state: makeSqmState(),
        applyResult,
        onSkipAfter: () => {},
        onRetryAfter: () => {},
        onDone: () => {},
      }),
    );
    expect(meteredResultHtml).toContain("one capped run, no schedule");
  });
});
