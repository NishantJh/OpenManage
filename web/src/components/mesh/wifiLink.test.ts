import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import DevicePage from "../DevicePage";
import SetupPreview from "../SetupPreview";
import WifiLinkFlow from "./WifiLinkFlow";
import WifiLinkHealthCard from "./WifiLinkHealthCard";
import {
  affectedClientDisruption,
  apHasNoCable,
  buildMeshPreviewPayload,
  classifyLinkSignal,
  formatCountdown,
  isVerifyReachable,
  resolveRollbackSeconds,
  shouldShowLinkByWifiAction,
  shouldShowLinkHealthCard,
  wifiLinkGateOpen,
} from "./wifiLinkHelpers";
import { NetworkStateContext, type NetworkStateValue } from "../../networkState";
import type { Device, MeshPreview, MeshView, NetworkState, WifiClient } from "../../types";

const apDevice: Device = {
  id: "d3",
  name: "Upstairs AP",
  address: "192.168.1.3",
  model: "TP-Link Archer AX23",
  firmware: "OpenWrt 24.10.4",
  status: "online",
  last_seen_at: "2026-11-29T12:00:00Z",
  enrollable: false,
  config_drift: false,
  role: "access_point",
  dhcp_host: false,
  has_key: true,
  wifi_absent: false,
};

const routerDevice: Device = {
  ...apDevice,
  id: "d1",
  name: "Main router",
  address: "192.168.1.1",
  role: "router",
  dhcp_host: true,
};

const baseNetState: NetworkState = {
  generated_at: "2026-11-29T12:00:00Z",
  state_version: 1,
  read_at: "2026-11-29T12:00:00Z",
  read_source: "refresh",
  devices: [routerDevice, apDevice],
  clients: [],
  links: [],
};

function netCtx(state: NetworkState): NetworkStateValue {
  return {
    state,
    loading: false,
    error: "",
    refresh: async () => {},
    version: state.state_version,
  };
}

function makeMeshView(overrides: Partial<MeshView> = {}): MeshView {
  return {
    ready: true,
    mesh_id: "om-mesh",
    shared_channel: "36",
    suggested_band: "5g",
    blockers: [],
    warnings: [],
    wpad: {
      ready: true,
      message: "All nodes run matching full wpad-mesh-mbedtls builds.",
      target: "wpad-mesh-mbedtls",
      nodes: [
        { device_id: "d2", name: "Living room AP", state: "ok", detail: "wpad-mesh-mbedtls" },
        { device_id: "d3", name: "Upstairs AP", state: "ok", detail: "wpad-mesh-mbedtls" },
      ],
    },
    nodes: [
      {
        device_id: "d2",
        name: "Living room AP",
        role: "ap",
        radio_5g: "radio1",
        radio_2g: "radio0",
        channel_5g: "36",
        mesh_fwding: true,
        stp: true,
        signal_dbm: -56,
        mesh_peers: 1,
        wpad_package: "wpad-mesh-mbedtls",
        wpad_variant: "full",
      },
      {
        device_id: "d3",
        name: "Upstairs AP",
        role: "ap",
        radio_5g: "radio1",
        radio_2g: "radio0",
        channel_5g: "44",
        mesh_fwding: true,
        stp: true,
        signal_dbm: -60,
        mesh_peers: 1,
        wpad_package: "wpad-mesh-mbedtls",
        wpad_variant: "full",
      },
    ],
    link_health: {
      status: "ok",
      signal_dbm: -60,
      peers: 1,
      detail: "The link is up and stable.",
    },
    ...overrides,
  };
}

function renderDevicePage(
  device: Device,
  role: "admin" | "operator" | "readonly",
  meshView?: MeshView | null,
) {
  return renderToStaticMarkup(
    createElement(
      NetworkStateContext.Provider,
      { value: netCtx(baseNetState) },
      createElement(DevicePage, {
        device,
        loading: false,
        tab: "overview",
        role,
        devices: [routerDevice, apDevice],
        savedSettings: null,
        healthBusy: false,
        attentionItems: [],
        simple: true,
        onHealthCheck: () => {},
        onEnroll: () => {},
        onRemove: () => {},
        onReviewChanges: () => {},
        onSetWifiAbsent: () => {},
        onChanged: () => {},
        meshView,
      }),
    ),
  );
}

describe("OB6 Link by Wi-Fi gate-off and entry points", () => {
  beforeAll(() => {
    vi.stubGlobal("window", {
      matchMedia: () => ({
        matches: false,
        addEventListener: () => {},
        removeEventListener: () => {},
      }),
    });
  });

  afterAll(() => {
    vi.unstubAllGlobals();
  });

  it("keeps AP DevicePage and SetupPreview identical and hides health card when wifi_link_enabled is absent or false", () => {
    const absentHtml = renderDevicePage(apDevice, "admin", makeMeshView());
    const falseHtml = renderDevicePage(
      apDevice,
      "admin",
      makeMeshView({
        wifi_link_enabled: false,
        link_health: { status: "down", signal_dbm: -80, peers: 0, detail: "down" },
      }),
    );
    expect(absentHtml).toBe(falseHtml);
    expect(absentHtml).not.toContain("Link by Wi-Fi");
    expect(absentHtml).not.toContain("Wi-Fi link health");

    const setupOffHtml = renderToStaticMarkup(
      createElement(SetupPreview, {
        device: apDevice,
        meshView: makeMeshView(),
        hasCableLink: false,
        initialOpen: true,
        initialStep: 3,
        initialRun: { id: 1, status: "done", detail: "", stages: [] },
      }),
    );
    expect(setupOffHtml).not.toContain("This access point has no cable. Link it by Wi-Fi?");
    expect(setupOffHtml).not.toContain("Link by Wi-Fi");
  });

  it("shows Link by Wi-Fi entry button on AP DevicePage for admin only when unlocked", () => {
    const unlocked = makeMeshView({ wifi_link_enabled: true });
    expect(shouldShowLinkByWifiAction("admin", apDevice, unlocked)).toBe(true);
    expect(shouldShowLinkByWifiAction("operator", apDevice, unlocked)).toBe(false);
    expect(shouldShowLinkByWifiAction("readonly", apDevice, unlocked)).toBe(false);
    expect(shouldShowLinkByWifiAction("admin", routerDevice, unlocked)).toBe(false);

    const adminHtml = renderDevicePage(apDevice, "admin", unlocked);
    expect(adminHtml).toContain("Link by Wi-Fi");
    expect(adminHtml).toContain("Use a cable if you can");

    const opHtml = renderDevicePage(apDevice, "operator", unlocked);
    expect(opHtml).not.toContain("Use a cable if you can");
    expect(opHtml).toContain("Only administrators can link a device by Wi-Fi.");

    const routerHtml = renderDevicePage(routerDevice, "admin", unlocked);
    expect(routerHtml).not.toContain("Use a cable if you can");
    expect(routerHtml).toContain("no Wi-Fi radio");

    // A router the server lists as a mesh node (it has radios) gets the same entry point.
    const withRouterNode = makeMeshView({
      wifi_link_enabled: true,
      nodes: [
        {
          device_id: routerDevice.id,
          name: routerDevice.name,
          role: "router",
          mesh_fwding: false,
          stp: false,
          mesh_peers: 0,
          wpad_variant: "mesh",
        },
      ],
    });
    expect(shouldShowLinkByWifiAction("admin", routerDevice, withRouterNode)).toBe(true);
  });

  it("shows the no-cable Wi-Fi link card in SetupPreview with cable suggested first when unlocked and uncabled", () => {
    const unlocked = makeMeshView({ wifi_link_enabled: true });
    const noCableHtml = renderToStaticMarkup(
      createElement(SetupPreview, {
        device: apDevice,
        meshView: unlocked,
        hasCableLink: false,
        initialOpen: true,
        initialStep: 3,
        initialRun: { id: 1, status: "done", detail: "", stages: [] },
      }),
    );
    expect(noCableHtml).toContain("This access point has no cable. Link it by Wi-Fi?");
    expect(noCableHtml).toContain("Use a cable if you can");
    expect(noCableHtml).toContain("Link by Wi-Fi");

    const cabledHtml = renderToStaticMarkup(
      createElement(SetupPreview, {
        device: apDevice,
        meshView: unlocked,
        hasCableLink: true,
        initialOpen: true,
        initialStep: 3,
        initialRun: { id: 1, status: "done", detail: "", stages: [] },
      }),
    );
    expect(cabledHtml).not.toContain("This access point has no cable. Link it by Wi-Fi?");

    expect(
      apHasNoCable("d3", [
        {
          child_kind: "device",
          child_id: "d3",
          child_port: "lan1",
          parent_kind: "device",
          parent_id: "d1",
          parent_port: "lan1",
          medium: "cable",
          state: "confirmed",
          confidence: 100,
          source: "wiring",
        },
      ]),
    ).toBe(false);
    expect(apHasNoCable("d3", [])).toBe(true);
  });
});

describe("OB6 pre-check states, refusal, and plan preview", () => {
  it("classifies 5 GHz, 2.4 GHz fallback, and weak refusal accurately", () => {
    const v5g = makeMeshView({ wifi_link_enabled: true });
    expect(classifyLinkSignal(v5g, "d3", "d2").status).toBe("ok_5g");

    const v2g = makeMeshView({
      wifi_link_enabled: true,
      suggested_band: "2g",
      shared_channel: "1",
      warnings: [
        "5 GHz signal is weak (-68 dBm); 2.4 GHz mesh backhaul is recommended for reliability.",
      ],
      nodes: [
        { ...makeMeshView().nodes[0], signal_dbm: -56 },
        { ...makeMeshView().nodes[1], signal_dbm: -68 },
      ],
    });
    const fallbackVerdict = classifyLinkSignal(v2g, "d3", "d2");
    expect(fallbackVerdict.status).toBe("fallback_2g");
    expect(fallbackVerdict.refused).toBe(false);

    const vWeak = makeMeshView({
      wifi_link_enabled: true,
      ready: false,
      blockers: ["Signal between nodes is too weak (-81 dBm; need at least -75 dBm)."],
      nodes: [
        { ...makeMeshView().nodes[0], signal_dbm: -56 },
        { ...makeMeshView().nodes[1], signal_dbm: -81 },
      ],
    });
    const weakVerdict = classifyLinkSignal(vWeak, "d3", "d2");
    expect(weakVerdict.status).toBe("too_weak");
    expect(weakVerdict.refused).toBe(true);

    const step1WeakHtml = renderToStaticMarkup(
      createElement(WifiLinkFlow, {
        device: apDevice,
        initialMeshView: vWeak,
        initialStep: 1,
        onClose: () => {},
      }),
    );
    expect(step1WeakHtml.toLowerCase()).toContain("too far, move it or add a cable");
    expect(step1WeakHtml).toContain("Use a cable if you can");
    // Raw terms live under <details> only
    const beforeDetails = step1WeakHtml.split("<details")[0];
    expect(beforeDetails).not.toContain("802.11s");
    expect(beforeDetails).not.toContain("SAE");
    expect(beforeDetails).not.toContain("STP");
    expect(beforeDetails).not.toContain("wpad-mesh-");

    const step1FallbackHtml = renderToStaticMarkup(
      createElement(WifiLinkFlow, {
        device: apDevice,
        initialMeshView: {
          ...v2g,
          warnings: [...v2g.warnings, "Prefer one wireless hop for best throughput."],
        },
        initialStep: 1,
        onClose: () => {},
      }),
    );
    expect(step1FallbackHtml).toContain("Link on 2.4 GHz (slower)");
    expect(step1FallbackHtml).toContain("5 GHz signal is weak (-68 dBm)");
    expect(step1FallbackHtml).toContain("Prefer one wireless hop for best throughput.");
  });

  it("renders plan preview with shared-channel spread notice, sealed key, STP in Details, and disconnect tick", () => {
    const mv = makeMeshView({ wifi_link_enabled: true });
    const preview: MeshPreview = {
      band: "5g",
      channel: "36",
      mesh_id: "om-mesh",
      nodes: mv.nodes,
      blockers: [],
      warnings: [],
      rollback_seconds: 300,
      unplug_required: true,
      notes: ["The mesh key is generated at apply and never shown."],
    };
    const clients: WifiClient[] = [
      {
        id: "c1",
        label: "Phone",
        name: "Phone",
        mac_hint: "…:01:ab",
        hidden: false,
        device_id: "d3",
        interface: "phy1-ap0",
        signal_dbm: -55,
        connected: true,
        last_seen: "2026-11-29T12:00:00Z",
        estimated_device_id: "d3",
        placement_confidence: "high",
        signals: [],
      },
    ];
    expect(affectedClientDisruption(mv.nodes, ["d2", "d3"], "5g", "36", clients)).toEqual([
      { deviceId: "d3", deviceName: "Upstairs AP", clientCount: 1, currentChannel: "44" },
    ]);

    expect(
      buildMeshPreviewPayload({
        deviceIds: ["d2", "d3"],
        meshId: "om-mesh",
        band: "5g",
        channel: "36",
      }),
    ).toMatchObject({
      cable_connected: true,
      acknowledge_disconnect: true,
    });

    const step2Html = renderToStaticMarkup(
      createElement(
        NetworkStateContext.Provider,
        { value: netCtx({ ...baseNetState, clients }) },
        createElement(WifiLinkFlow, {
          device: apDevice,
          initialMeshView: mv,
          initialStep: 2,
          initialPreview: preview,
          onClose: () => {},
        }),
      ),
    );
    expect(step2Html).toContain("Living room AP");
    expect(step2Html).toContain("undoes the automatic channel spread");
    expect(step2Html).toContain("Never shown");
    expect(step2Html).toContain("Upstairs AP (1)");
    const beforeDetails = step2Html.split("<details")[0];
    expect(beforeDetails).not.toContain("STP");
    expect(beforeDetails).not.toContain("802.11s");
    expect(beforeDetails).not.toContain("SAE");
    const afterDetails = step2Html.split("<details")[1] ?? "";
    expect(afterDetails).toContain("STP");
  });
});

describe("OB6 Step 3 countdown, verification, restore, and Link health card", () => {
  it("renders 5-minute countdown, Checking the new link, Keep, and wired restore messages", () => {
    const mv = makeMeshView({ wifi_link_enabled: true });
    expect(resolveRollbackSeconds(undefined)).toBe(300);
    expect(formatCountdown(300)).toBe("5:00");
    expect(formatCountdown(59)).toBe("0:59");
    expect(isVerifyReachable({ status: "online" }, mv)).toBe(true);
    expect(
      isVerifyReachable(
        { status: "online" },
        makeMeshView({ link_health: { status: "down", peers: 0, detail: "down" } }),
      ),
    ).toBe(false);

    const countdownHtml = renderToStaticMarkup(
      createElement(WifiLinkFlow, {
        device: apDevice,
        initialMeshView: mv,
        initialStep: 3,
        initialStep3: { phase: "countdown", secondsLeft: 300, totalSeconds: 300 },
        onClose: () => {},
      }),
    );
    expect(countdownHtml).toContain("Unplug the cable now");
    expect(countdownHtml).toContain("5:00");
    expect(countdownHtml).toContain("300 s");

    const checkingHtml = renderToStaticMarkup(
      createElement(WifiLinkFlow, {
        device: apDevice,
        initialMeshView: mv,
        initialStep: 3,
        initialStep3: { phase: "checking" },
        onClose: () => {},
      }),
    );
    expect(checkingHtml).toContain("Checking the new link");

    const verifiedHtml = renderToStaticMarkup(
      createElement(WifiLinkFlow, {
        device: apDevice,
        initialMeshView: mv,
        initialStep: 3,
        initialStep3: { phase: "verified" },
        onClose: () => {},
      }),
    );
    expect(verifiedHtml).toContain(">Keep<");

    const restoredHtml = renderToStaticMarkup(
      createElement(WifiLinkFlow, {
        device: apDevice,
        initialMeshView: mv,
        initialStep: 3,
        initialStep3: { phase: "restored", reason: "Upstairs AP was not reachable." },
        onClose: () => {},
      }),
    );
    expect(restoredHtml).toContain("wired setup is restored");
    expect(restoredHtml).toContain("plug the cable back in");
  });

  it("shows WifiLinkHealthCard only when gate is open and link_health is weak or down", () => {
    expect(wifiLinkGateOpen(undefined)).toBe(false);
    expect(shouldShowLinkHealthCard(apDevice, makeMeshView({ wifi_link_enabled: true }))).toBe(
      false,
    );

    const weakView = makeMeshView({
      wifi_link_enabled: true,
      link_health: {
        status: "weak",
        signal_dbm: -79,
        peers: 1,
        detail:
          "The link is up but the signal is weak; move the access point closer or add a cable.",
      },
      nodes: [
        { ...makeMeshView().nodes[0], signal_dbm: -56 },
        { ...makeMeshView().nodes[1], signal_dbm: -79, mesh_peers: 1 },
      ],
    });
    const weakHtml = renderToStaticMarkup(
      createElement(WifiLinkHealthCard, {
        device: apDevice,
        role: "admin",
        meshView: weakView,
        onOpenFlow: () => {},
      }),
    );
    expect(weakHtml).toContain("Wi-Fi link health");
    expect(weakHtml).toContain("Weak signal");
    expect(weakHtml).toContain("-79 dBm");

    const downView = makeMeshView({
      wifi_link_enabled: true,
      link_health: {
        status: "down",
        signal_dbm: -64,
        peers: 0,
        detail: "The link is not up; the wired configuration is still in place.",
      },
      nodes: [
        { ...makeMeshView().nodes[0], mesh_peers: 0 },
        { ...makeMeshView().nodes[1], signal_dbm: -64, mesh_peers: 0 },
      ],
    });
    const downHtml = renderToStaticMarkup(
      createElement(WifiLinkHealthCard, {
        device: apDevice,
        role: "readonly",
        meshView: downView,
      }),
    );
    expect(downHtml).toContain("Link down");
    expect(downHtml).toContain("The link is not up");
    expect(downHtml).not.toContain("Check link");
  });
});
