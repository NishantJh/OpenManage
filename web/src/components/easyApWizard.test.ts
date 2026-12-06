import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import AddApWizard from "./AddApWizard";
import PrepareDevice from "./PrepareDevice";
import EasyApStep1, { AddressModeChoice } from "./EasyApStep1";
import EasyApStep2 from "./EasyApStep2";
import EasyApStep3 from "./EasyApStep3";
import EasyApStep4 from "./EasyApStep4";
import {
  EXPECTED_TERMINAL_OUTPUT,
  adoptedDeviceName,
  buildStep2Instructions,
  classifyFindResult,
  keepPollingAfterTypeAddress,
  computeDisconnectPlan,
  extractOmApHostname,
  filterVisibleFound,
  formatElapsed,
  formatFoundSentence,
  formatKeepAddressLine,
  foundDeviceName,
  isEasyApUnlocked,
} from "./firstContactHelpers";
import { NetworkStateContext, type NetworkStateValue } from "../networkState";
import type { Device, FirstContactFoundDevice, FirstContactPlan, NetworkState } from "../types";
import { UIPrefsProvider, type UIPrefsController } from "../useUIPrefs";

const noop = () => {};

const routerNetState: NetworkState = {
  generated_at: "2026-12-01T00:00:00Z",
  state_version: 1,
  read_at: "2026-12-01T00:00:00Z",
  read_source: "refresh",
  network_mode: "router",
  router_kind: "unknown",
  devices: [],
  clients: [],
  user_facts: [],
};

const apOnlyNetState: NetworkState = {
  ...routerNetState,
  network_mode: "ap_only",
  router_kind: "other",
};

const legacyPlan: FirstContactPlan = {
  role: "ap",
  address: "192.168.1.20",
  netmask: "255.255.255.0",
  gateway: "192.168.1.1",
  subnet: "192.168.1.0/24",
  subnets: ["192.168.1.0/24"],
  needs_command: true,
  ssh_command: "ssh root@192.168.1.1 'uci set dhcp.lan.ignore=1; uci commit'",
  block: "uci set dhcp.lan.ignore='1'\nuci commit network",
  undo_command: "ssh root@192.168.1.1 'uci set network.lan.ipaddr=192.168.1.1; uci commit network'",
  luci_paths: [
    {
      version: "24.10",
      verified: false,
      steps: ["Open http://192.168.1.1", "System -> Startup -> Local Startup"],
    },
  ],
  pc_warning: true,
  notes: [],
};

const followPlan: FirstContactPlan = {
  role: "ap",
  address: "",
  netmask: "",
  gateway: "",
  subnet: "",
  subnets: [],
  needs_command: true,
  ssh_command:
    "ssh root@192.168.1.1 'uci set dhcp.lan.ignore=1; uci set network.lan.hostname=OM-AP-123456; uci set network.lan.proto=dhcp'",
  block: [
    "uci set dhcp.lan.ignore='1'",
    "uci set dhcp.lan.dhcpv6='disabled'",
    "uci set dhcp.lan.ra='disabled'",
    "uci set dhcp.lan.ndp='disabled'",
    "uci set network.lan.hostname='OM-AP-123456'",
    "uci set network.lan.proto='dhcp'",
  ].join("\n"),
  undo_command:
    "ssh root@192.168.1.1 'uci set network.lan.proto=static; uci set network.lan.ipaddr=192.168.1.1; uci commit network'",
  luci_paths: [
    {
      version: "24.10",
      verified: false,
      steps: ["Open http://192.168.1.1", "System -> Startup -> Local Startup"],
    },
    {
      version: "25.12",
      verified: false,
      steps: ["Open http://192.168.1.1", "System -> Startup -> Local Startup"],
    },
  ],
  pc_warning: true,
  notes: ["The new device will get its address from your router."],
  address_mode: "follow",
  setup_run_id: "12345678-90ab-cdef-1234-567890abcdef",
  expires_at: "2026-12-01T01:00:00Z",
  pc_needs_disconnect: "yes",
};

const hit1: FirstContactFoundDevice = {
  address: "192.168.1.37",
  mac: "aa:bb:cc:11:22:33",
  hostname: "OM-AP-123456",
  model: "TP-Link Archer AX23",
  host_key_fingerprint: "SHA256:testfingerprint1",
};

const hit2: FirstContactFoundDevice = {
  address: "192.168.1.42",
  mac: "aa:bb:cc:44:55:66",
  hostname: "OM-AP-654321",
  model: "GL.iNet GL-MT3000",
  host_key_fingerprint: "SHA256:testfingerprint2",
};

const adoptedDevice: Device = {
  id: "d-ap-new",
  name: "OM-AP-123456",
  address: "192.168.1.37",
  model: "TP-Link Archer AX23",
  firmware: "OpenWrt 24.10.4",
  status: "online",
  last_seen_at: "2026-12-01T00:00:00Z",
  enrollable: false,
  config_drift: false,
  role: "access_point",
  dhcp_host: false,
  has_key: true,
  wifi_absent: false,
};

function netValue(state: NetworkState): NetworkStateValue {
  return { state, loading: false, error: "", refresh: async () => {}, version: 1 };
}

function prefsValue(simple: boolean): UIPrefsController {
  return {
    prefs: { simple_mode: simple, pins: [], home_order: [], home_hidden: [], table_cols: {} },
    simple,
    setSimple: async () => {},
    busy: false,
    error: "",
    togglePin: async () => {},
    isPinned: () => false,
    toggleHomeHidden: async () => {},
    setHomeOrder: async () => {},
    setTableCols: async () => {},
  };
}

function withProviders(
  state: NetworkState,
  simple: boolean,
  child: ReturnType<typeof createElement>,
) {
  return createElement(
    NetworkStateContext.Provider,
    { value: netValue(state) },
    createElement(UIPrefsProvider, { value: prefsValue(simple), children: child }),
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("firstContactHelpers (AE4 pure logic)", () => {
  it("gates easy flow behind both ap_only mode and AE1 plan fields", () => {
    expect(isEasyApUnlocked(routerNetState, followPlan)).toBe(false);
    expect(isEasyApUnlocked(null, followPlan)).toBe(false);
    expect(isEasyApUnlocked(apOnlyNetState, legacyPlan)).toBe(false);
    expect(isEasyApUnlocked(apOnlyNetState, { ...followPlan, setup_run_id: "" })).toBe(false);
    expect(isEasyApUnlocked(apOnlyNetState, followPlan)).toBe(true);
    expect(isEasyApUnlocked(apOnlyNetState, { ...followPlan, address_mode: "static" })).toBe(true);
  });

  it("computes pc_needs_disconnect and second_port_ok combinations", () => {
    expect(computeDisconnectPlan("unknown", null, false)).toEqual({
      needsOverlapQuestion: true,
      answered: false,
      subnetOverlaps: null,
      showDisconnectWarning: false,
      skipDisconnectStep: false,
    });
    expect(computeDisconnectPlan("unknown", "yes", true)).toEqual({
      needsOverlapQuestion: true,
      answered: true,
      subnetOverlaps: true,
      showDisconnectWarning: true,
      skipDisconnectStep: false,
    });
    expect(computeDisconnectPlan("unknown", "no", true)).toEqual({
      needsOverlapQuestion: true,
      answered: true,
      subnetOverlaps: false,
      showDisconnectWarning: false,
      skipDisconnectStep: true,
    });
    expect(computeDisconnectPlan("no", null, false).showDisconnectWarning).toBe(true);
    expect(computeDisconnectPlan("no", null, true).skipDisconnectStep).toBe(true);
    expect(computeDisconnectPlan("yes", null, true).showDisconnectWarning).toBe(true);
  });

  it("builds Step 2 instructions for disconnect, spare port, and command vs web paths", () => {
    const overlap = buildStep2Instructions({
      subnetOverlaps: true,
      secondPortOk: false,
      way: "command",
    });
    expect(overlap[0]).toContain("Leave your home network on this PC first");
    expect(overlap.some((s) => s.includes("Open a terminal"))).toBe(true);

    const sparePort = buildStep2Instructions({
      subnetOverlaps: false,
      secondPortOk: true,
      way: "web",
    });
    expect(sparePort[0]).toContain("Keep your home network connected on this PC");
    expect(sparePort[sparePort.length - 1]).toContain("device web-page steps");

    const onePort = buildStep2Instructions({
      subnetOverlaps: false,
      secondPortOk: false,
      way: "command",
    });
    expect(onePort[0]).toContain("one network port");
    expect(onePort.some((s) => s.includes("another computer"))).toBe(true);
    expect(sparePort.some((s) => s.includes("another computer"))).toBe(false);

    const overlapSpare = buildStep2Instructions({
      subnetOverlaps: true,
      secondPortOk: true,
      way: "command",
    });
    expect(overlapSpare.some((s) => s.includes("another computer"))).toBe(false);
  });

  it("names a found or adopted device by hostname or model, never the address twice", () => {
    expect(foundDeviceName({ hostname: "OM-AP-123456", model: "Archer AX23" }, followPlan)).toBe(
      "OM-AP-123456",
    );
    expect(foundDeviceName({ hostname: "", model: "Archer AX23" }, followPlan)).toBe(
      "OM-AP-123456",
    );
    expect(foundDeviceName({ hostname: "", model: "Archer AX23" }, null)).toBe("Archer AX23");
    expect(foundDeviceName({ hostname: "", model: "" }, null)).toBe("OpenWrt access point");
    expect(
      adoptedDeviceName(
        {
          device: { name: "192.168.2.130", address: "192.168.2.130" },
          found: { hostname: "OM-AP-123456", model: "" },
        },
        followPlan,
      ),
    ).toBe("OM-AP-123456");
    expect(
      adoptedDeviceName({ device: { name: "Hall AP", address: "192.168.2.130" } }, followPlan),
    ).toBe("Hall AP");
  });

  it("classifies async /find results per H1 and H2", () => {
    expect(classifyFindResult({ found: [], scanned: 64, done: false }, []).disposition).toBe(
      "poll",
    );
    expect(classifyFindResult({ found: [], scanned: 254, done: true }, []).disposition).toBe(
      "done_empty",
    );
    expect(classifyFindResult({ found: [hit1], scanned: 32, done: false }, []).disposition).toBe(
      "found",
    );
    expect(
      classifyFindResult({ found: [hit1], scanned: 32, done: true }, [hit1.mac]).disposition,
    ).toBe("done_empty");
    expect(
      classifyFindResult({ found: [], scanned: 0, done: true, fallback: "need_subnet" }, [])
        .disposition,
    ).toBe("need_subnet");
    expect(
      classifyFindResult({ found: [], scanned: 254, done: true, fallback: "type_address" }, [])
        .disposition,
    ).toBe("type_address");
  });

  it("keeps polling on type_address inside the 5 minute rescan window", () => {
    expect(keepPollingAfterTypeAddress(12)).toBe(true);
    expect(keepPollingAfterTypeAddress(299)).toBe(true);
    expect(keepPollingAfterTypeAddress(300)).toBe(false);
  });

  it("formats hostname, elapsed time, rejected MACs, found sentence, and keep line", () => {
    expect(extractOmApHostname(followPlan)).toBe("OM-AP-123456");
    expect(extractOmApHostname({ ...followPlan, block: "", ssh_command: "" })).toBe("OM-AP-123456");
    expect(formatElapsed(5)).toBe("0:05");
    expect(formatElapsed(95)).toBe("1:35");
    expect(filterVisibleFound([hit1, hit2], ["AA:BB:CC:11:22:33"]).map((d) => d.mac)).toEqual([
      hit2.mac,
    ]);
    expect(formatFoundSentence(hit1)).toBe(
      "Found a new OpenWrt device (MAC aa:bb:cc:11:22:33) at 192.168.1.37. Add it?",
    );
    expect(formatKeepAddressLine(adoptedDevice, hit1)).toBe(
      "192.168.1.37\tOM-AP-123456\taa:bb:cc:11:22:33",
    );
  });
});

describe("Locked vs unlocked parity (PrepareDevice & AddApWizard)", () => {
  it("keeps PrepareDevice classic 3-step HTML byte-identical when gate is locked", () => {
    const renderLocked = (state: NetworkState, step: number, plan: FirstContactPlan | null) =>
      renderToStaticMarkup(
        withProviders(
          state,
          false,
          createElement(PrepareDevice, {
            networkState: state,
            initialStep: step,
            initialPlan: plan,
            onClose: noop,
            onReady: noop,
          }),
        ),
      );

    for (const step of [1, 2, 3]) {
      const routerHtml = renderLocked(routerNetState, step, legacyPlan);
      const apOnlyWithoutAe1Html = renderLocked(apOnlyNetState, step, legacyPlan);
      expect(routerHtml).toBe(apOnlyWithoutAe1Html);
      expect(routerHtml).toContain("Prepare a new device");
      expect(routerHtml).toContain("Run it on the device");
      expect(routerHtml).not.toContain("easy-step-title");
      expect(routerHtml).not.toContain("ap_address_mode");
      expect(routerHtml).not.toContain("Follow router (recommended)");
    }
  });

  it("keeps AddApWizard router mode byte-identical and adds AP-only entry only for new APs", () => {
    const routerHtml = renderToStaticMarkup(
      withProviders(
        routerNetState,
        true,
        createElement(AddApWizard, {
          onClose: noop,
          onAdded: noop,
          onAdvanced: noop,
        }),
      ),
    );
    const apOnlyRouterRoleHtml = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        true,
        createElement(AddApWizard, {
          defaultRole: "router",
          onClose: noop,
          onAdded: noop,
          onAdvanced: noop,
        }),
      ),
    );
    const apOnlyExistingHtml = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        true,
        createElement(AddApWizard, {
          existing: adoptedDevice,
          onClose: noop,
          onAdded: noop,
          onAdvanced: noop,
        }),
      ),
    );
    expect(routerHtml).not.toContain("Prepare a brand-new access point");
    expect(apOnlyRouterRoleHtml).not.toContain("Prepare a brand-new access point");
    expect(apOnlyExistingHtml).not.toContain("Prepare a brand-new access point");

    const apOnlyNewApHtml = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        true,
        createElement(AddApWizard, {
          defaultRole: "access_point",
          onClose: noop,
          onAdded: noop,
          onAdvanced: noop,
        }),
      ),
    );
    expect(apOnlyNewApHtml).toContain("Brand-new access point out of the box?");
    expect(apOnlyNewApHtml).toContain("Prepare a brand-new access point");
    expect(apOnlyNewApHtml).not.toContain("<script");
  });

  it("renders classic static 3-step cards when Expert switches to address_mode=static", () => {
    const html = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        false,
        createElement(PrepareDevice, {
          simple: false,
          initialStep: 1,
          initialAddressMode: "static",
          initialPlan: {
            ...legacyPlan,
            address_mode: "static",
            setup_run_id: followPlan.setup_run_id,
          },
          onClose: noop,
          onReady: noop,
        }),
      ),
    );
    expect(html).toContain("Prepare a new device");
    expect(html).toContain("Address mode");
    expect(html).not.toContain("ap_address_mode");
    expect(html).toContain("Static address");
    expect(html).not.toContain("Looking for it");
  });
});

describe("Easy AP 4-step cards (AE4 unlocked)", () => {
  it("keeps the counter on step 3 while asking for the network range", () => {
    const html = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        true,
        createElement(PrepareDevice, {
          initialStep: 3,
          initialPlan: followPlan,
          initialFindResult: { found: [], scanned: 0, done: true, fallback: "need_subnet" },
          onClose: noop,
          onReady: noop,
        }),
      ),
    );
    expect(html).toContain("Step 3 of 4");
    expect(html).toContain("Tell us your network range");
    expect(html).not.toContain("Step 4 of 4");
  });

  it("shows the type-address fallback on step 3 without moving the counter", () => {
    const html = renderToStaticMarkup(
      withProviders(
        apOnlyNetState,
        true,
        createElement(PrepareDevice, {
          initialStep: 3,
          initialPlan: followPlan,
          initialFallback: "type_address",
          onClose: noop,
          onReady: noop,
        }),
      ),
    );
    expect(html).toContain("Step 3 of 4");
    expect(html).toContain("Find it in your router&#x27;s list");
    expect(html).not.toContain("Looking for it");
  });

  it("renders all 4 progress dots and zero raw buttons across Steps 1-4", () => {
    for (const step of [1, 2, 3, 4]) {
      const html = renderToStaticMarkup(
        withProviders(
          apOnlyNetState,
          true,
          createElement(PrepareDevice, {
            initialStep: step,
            initialPlan: followPlan,
            initialFindResult: step === 4 ? { found: [hit1], scanned: 254, done: true } : null,
            onClose: noop,
            onReady: noop,
          }),
        ),
      );
      expect(html).toContain("Step " + step + " of 4");
      expect(html).toContain("Copy this line");
      expect(html).toContain("Cable &amp; run it");
      expect(html).toContain("Plug into router");
      expect(html).toContain("Add it");
      // Every rendered button except FlowShell's Stop uses the kit .ui-btn class.
      const buttonTagRe = new RegExp("<" + "button\\b[^>]*>", "g");
      const tags = html.match(buttonTagRe) ?? [];
      for (const tag of tags) {
        expect(tag).toMatch(/ui-btn|ui-flow-stop|ui-segment/);
      }
    }
  });

  it("Step 1 handles unknown overlap question, spare port hiding warning, LuCI disclosure, and Simple vs Expert", () => {
    const unknownHtml = renderToStaticMarkup(
      createElement(EasyApStep1, {
        plan: { ...followPlan, pc_needs_disconnect: "unknown" },
        simple: true,
        addressMode: "follow",
        onAddressModeChange: noop,
        disconnect: computeDisconnectPlan("unknown", null, false),
        overlapAnswer: null,
        onOverlapAnswer: noop,
        secondPortOk: false,
        onSecondPortChange: noop,
        version: "24.10",
        onVersionChange: noop,
        onWayChange: noop,
        busy: false,
        error: "",
        onClose: noop,
        onNext: noop,
      }),
    );
    expect(unknownHtml).toContain("Is this PC on a 192.168.1.x network");
    expect(unknownHtml).toContain("Answer the question above");
    expect(unknownHtml).not.toContain("One line to copy");
    expect(unknownHtml).not.toContain("ap_address_mode");

    const noOverlapSparePortHtml = renderToStaticMarkup(
      createElement(EasyApStep1, {
        plan: { ...followPlan, pc_needs_disconnect: "no" },
        simple: true,
        addressMode: "follow",
        onAddressModeChange: noop,
        disconnect: computeDisconnectPlan("no", null, true),
        overlapAnswer: null,
        onOverlapAnswer: noop,
        secondPortOk: true,
        onSecondPortChange: noop,
        version: "24.10",
        onVersionChange: noop,
        onWayChange: noop,
        busy: false,
        error: "",
        onClose: noop,
        onNext: noop,
      }),
    );
    expect(noOverlapSparePortHtml).not.toContain("Is this PC on a 192.168.1.x network");
    expect(noOverlapSparePortHtml).toContain("Does this PC have a spare network port?");
    expect(noOverlapSparePortHtml).not.toContain(
      "You will leave your home network in the next step",
    );
    expect(noOverlapSparePortHtml).toContain("No terminal?");
    expect(noOverlapSparePortHtml).toContain("Lines to paste");
    expect(noOverlapSparePortHtml).toContain("Details");
    // Simple hides UCI/SSH mode choice outside Details; only text inside Details mentions UCI.
    const outsideDetails = noOverlapSparePortHtml.split("Details")[0];
    expect(outsideDetails).not.toContain("UCI");
    expect(outsideDetails).not.toContain("proto dhcp");
    expect(outsideDetails).not.toContain("ap_address_mode");

    const expertHtml = renderToStaticMarkup(
      createElement(AddressModeChoice, {
        addressMode: "follow",
        onChange: noop,
      }),
    );
    expect(expertHtml).toContain("Address mode");
    expect(expertHtml).not.toContain("ap_address_mode");
    expect(expertHtml).toContain("Follow router (recommended)");
    expect(expertHtml).toContain("Static address");
  });

  it("Step 2 shows expected terminal output and computed list", () => {
    const html = renderToStaticMarkup(
      createElement(EasyApStep2, {
        disconnect: computeDisconnectPlan("yes", null, false),
        secondPortOk: false,
        way: "command",
        onBack: noop,
        onNext: noop,
      }),
    );
    expect(html).toContain("Cable your PC to the new device and run it");
    expect(html).toContain(EXPECTED_TERMINAL_OUTPUT);
    expect(html).toContain("Leave your home network on this PC first");
    expect(html).toContain("I ran it");
  });

  it("Step 3 shows LAN warning, live polling before 90s, tips+undo after 90s, done_empty, and 300s timeout", () => {
    const baseProps = {
      plan: followPlan,
      disconnect: computeDisconnectPlan("yes", null, false),
      findBusy: false,
      error: "",
      onBack: noop,
      onCheckNow: noop,
      onRetrySearch: noop,
      onFallbackManual: noop,
    };

    const earlyHtml = renderToStaticMarkup(
      createElement(EasyApStep3, {
        ...baseProps,
        elapsedSec: 15,
        findDone: false,
        lastScanned: 64,
      }),
    );
    expect(earlyHtml).toContain("a LAN port (not the Internet/WAN port)");
    expect(earlyHtml).toContain("Looking for it");
    expect(earlyHtml).toContain("0:15");
    expect(earlyHtml).toContain("64 checked");
    expect(earlyHtml).toContain('class="easy-spinner"');
    expect(earlyHtml).not.toContain("Helpful tips");

    const tipsHtml = renderToStaticMarkup(
      createElement(EasyApStep3, {
        ...baseProps,
        elapsedSec: 95,
        findDone: false,
        lastScanned: 192,
      }),
    );
    expect(tipsHtml).toContain("Helpful tips");
    expect(tipsHtml).toContain("Wait two minutes");
    expect(tipsHtml).toContain("Undo line");
    expect(tipsHtml).toContain("uci set network.lan.proto=static");

    const doneEmptyHtml = renderToStaticMarkup(
      createElement(EasyApStep3, {
        ...baseProps,
        elapsedSec: 25,
        findDone: true,
        lastScanned: 254,
      }),
    );
    expect(doneEmptyHtml).toContain("Nothing found yet");
    expect(doneEmptyHtml).toContain("Checked 254 addresses");
    expect(doneEmptyHtml).toContain("Check again");
    expect(doneEmptyHtml).toContain("Search another network range");

    const timeoutHtml = renderToStaticMarkup(
      createElement(EasyApStep3, {
        ...baseProps,
        elapsedSec: 300,
        findDone: false,
        lastScanned: 254,
      }),
    );
    expect(timeoutHtml).toContain("Did not find it after 5 minutes");
    expect(timeoutHtml).toContain("Try again");
    expect(timeoutHtml).toContain("Search another network range");
  });

  it("Step 4 covers single hit, two-hit chooser, need_subnet (H1), type_address, adopt warning (M4), and Expert Keep this address", () => {
    const common = {
      plan: followPlan,
      selectedMac: "",
      onSelectMac: noop,
      fallbackMode: null,
      adopted: null,
      adoptBusy: false,
      manualAddress: "",
      onManualAddressChange: noop,
      manualAsked: false,
      check: null,
      checkBusy: false,
      error: "",
      onAdopt: noop,
      onRejectOne: noop,
      onRejectAll: noop,
      onManualCheck: noop,
      onManualReady: noop,
      onBackToSearch: noop,
      onFinishAdopted: noop,
    };

    const singleSimple = renderToStaticMarkup(
      createElement(EasyApStep4, { ...common, simple: true, found: [hit1] }),
    );
    expect(singleSimple).toContain(formatFoundSentence(hit1));
    expect(singleSimple).toContain("TP-Link Archer AX23");
    expect(singleSimple).toContain("This is not mine");
    expect(singleSimple).toContain("Add it");
    expect(singleSimple).not.toContain(hit1.host_key_fingerprint);

    const singleExpert = renderToStaticMarkup(
      createElement(EasyApStep4, { ...common, simple: false, found: [hit1] }),
    );
    expect(singleExpert).toContain(hit1.host_key_fingerprint);

    const twoHitsHtml = renderToStaticMarkup(
      createElement(EasyApStep4, {
        ...common,
        simple: true,
        found: [hit1, hit2],
        selectedMac: hit2.mac,
      }),
    );
    expect(twoHitsHtml).toContain("Choose your new access point");
    expect(twoHitsHtml).toContain("Choose");
    expect(twoHitsHtml).toContain("Add it");
    expect(twoHitsHtml).toContain("None of these are mine");
    expect(twoHitsHtml).toContain("OM-AP-123456");
    expect(twoHitsHtml).toContain("OM-AP-654321");
    expect(twoHitsHtml).not.toContain("OpenWrt");

    const needSubnetHtml = renderToStaticMarkup(
      createElement(EasyApStep4, {
        ...common,
        simple: true,
        found: [],
        fallbackMode: "need_subnet",
        subnetInput: "192.168.10.0/24",
        onSwitchToTypeAddress: noop,
      }),
    );
    expect(needSubnetHtml).toContain("What network range does the new device use?");
    expect(needSubnetHtml).toContain("Search that network");
    expect(needSubnetHtml).toContain("Type the device&#x27;s address instead");

    const afterScanHtml = renderToStaticMarkup(
      createElement(EasyApStep4, {
        ...common,
        simple: true,
        found: [],
        fallbackMode: "need_subnet",
        scannedSubnet: "192.168.1.0/24",
        onSwitchToTypeAddress: noop,
      }),
    );
    expect(afterScanHtml).toContain("Nothing answered in 192.168.1.0/24");

    const reAdoptHtml = renderToStaticMarkup(
      createElement(EasyApStep4, {
        ...common,
        simple: true,
        found: [hit1],
        reAdoptOffer: hit1,
        error: "hall-ap already has this hardware address.",
      }),
    );
    expect(reAdoptHtml).toContain("Reconnect and keep backups");

    const typeAddressHtml = renderToStaticMarkup(
      createElement(EasyApStep4, {
        ...common,
        simple: true,
        found: [],
        fallbackMode: "type_address",
        manualAddress: "192.168.1.37",
        check: {
          ok: true,
          steps: [{ key: "ssh", label: "The device answers at 192.168.1.37 (SSH)", ok: true }],
        },
      }),
    );
    expect(typeAddressHtml).toContain("Find it by name");
    expect(typeAddressHtml).toContain("OM-AP-123456");
    expect(typeAddressHtml).toContain("Add this device");

    const simpleWarnAdoptedHtml = renderToStaticMarkup(
      createElement(EasyApStep4, {
        ...common,
        simple: true,
        found: [],
        adopted: {
          device: adoptedDevice,
          found: hit1,
          warning: "Setup key removal read-back failed.",
        },
      }),
    );
    expect(simpleWarnAdoptedHtml).toContain("ui-callout-warn");
    expect(simpleWarnAdoptedHtml).toContain("Setup key removal read-back failed.");
    expect(simpleWarnAdoptedHtml).toContain("Continue to AP setup");
    expect(simpleWarnAdoptedHtml).not.toContain("Keep this address");

    const expertAdoptedHtml = renderToStaticMarkup(
      createElement(EasyApStep4, {
        ...common,
        simple: false,
        found: [],
        adopted: { device: adoptedDevice, found: hit1 },
      }),
    );
    expect(expertAdoptedHtml).toContain("Keep this address");
    expect(expertAdoptedHtml).toContain("192.168.1.37\tOM-AP-123456\taa:bb:cc:11:22:33");
    expect(expertAdoptedHtml).not.toContain("ui-callout-warn");
  });
});

describe("Demo routes for default vs ?ap_only first-contact", () => {
  async function callDemo(search: string, path: string, body?: unknown) {
    vi.resetModules();
    const fetchMock = vi.fn();
    vi.stubGlobal("window", { fetch: fetchMock });
    vi.stubGlobal("location", { search });
    const { installDemo } = await import("../demo");
    installDemo();
    const res = await window.fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: body ? JSON.stringify(body) : undefined,
    });
    return { status: res.status, json: await res.json() };
  }

  it("keeps default demo /api/first-contact/plan free of AE1 fields and blocks find/adopt", async () => {
    const planRes = await callDemo("", "/api/first-contact/plan", { role: "ap" });
    expect(planRes.status).toBe(200);
    expect(planRes.json.setup_run_id).toBeUndefined();
    expect(planRes.json.address_mode).toBeUndefined();

    const findRes = await callDemo("", "/api/first-contact/find", { setup_run_id: "x" });
    expect(findRes.status).toBe(404);

    const adoptRes = await callDemo("", "/api/first-contact/adopt", {
      setup_run_id: "x",
      mac: "aa:bb:cc:11:22:33",
    });
    expect(adoptRes.status).toBe(404);
  });

  it("supports ?ao_find=slow async polling (done:false then found)", async () => {
    vi.resetModules();
    vi.stubGlobal("window", { fetch: vi.fn() });
    vi.stubGlobal("location", { search: "?ap_only&ao_find=slow" });
    const { installDemo } = await import("../demo");
    installDemo();
    const first = await (
      await window.fetch("/api/first-contact/find", {
        method: "POST",
        body: JSON.stringify({ setup_run_id: "r1" }),
      })
    ).json();
    expect(first.done).toBe(false);
    expect(first.found).toHaveLength(0);

    const second = await (
      await window.fetch("/api/first-contact/find", {
        method: "POST",
        body: JSON.stringify({ setup_run_id: "r1" }),
      })
    ).json();
    expect(second.done).toBe(true);
    expect(second.found).toHaveLength(1);
  });

  it("serves follow, static, 1-hit, 2-hit, need_subnet, type_address, and adopt warning under ?ap_only", async () => {
    const followRes = await callDemo("?ap_only", "/api/first-contact/plan", { role: "ap" });
    expect(followRes.json.address_mode).toBe("follow");
    expect(followRes.json.setup_run_id).toBeTruthy();

    const staticRes = await callDemo("?ap_only", "/api/first-contact/plan", {
      role: "ap",
      address_mode: "static",
    });
    expect(staticRes.json.address_mode).toBe("static");
    expect(staticRes.json.address).toBe("192.168.1.20");

    const oneHit = await callDemo("?ap_only", "/api/first-contact/find", {
      setup_run_id: followRes.json.setup_run_id,
    });
    expect(oneHit.json.found).toHaveLength(1);
    expect(oneHit.json.done).toBe(true);

    const twoHits = await callDemo("?ap_only&ao_find=two", "/api/first-contact/find", {
      setup_run_id: followRes.json.setup_run_id,
    });
    expect(twoHits.json.found).toHaveLength(2);

    const needSubnet = await callDemo("?ap_only&ao_find=need_subnet", "/api/first-contact/find", {
      setup_run_id: followRes.json.setup_run_id,
    });
    expect(needSubnet.json.fallback).toBe("need_subnet");

    const needSubnetRetry = await callDemo(
      "?ap_only&ao_find=need_subnet",
      "/api/first-contact/find",
      { setup_run_id: followRes.json.setup_run_id, subnet: "192.168.1.0/24" },
    );
    expect(needSubnetRetry.json.found).toHaveLength(1);

    const noHits = await callDemo("?ap_only&ao_find=none", "/api/first-contact/find", {
      setup_run_id: followRes.json.setup_run_id,
    });
    expect(noHits.json.fallback).toBe("type_address");

    const adoptWarn = await callDemo("?ap_only&ao_adopt_warn", "/api/first-contact/adopt", {
      setup_run_id: followRes.json.setup_run_id,
      mac: oneHit.json.found[0].mac,
    });
    expect(adoptWarn.status).toBe(201);
    expect(adoptWarn.json.warning).toContain("authorized_keys");
  });
});
