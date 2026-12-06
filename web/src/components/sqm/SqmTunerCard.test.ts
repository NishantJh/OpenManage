import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { NetworkStateContext, type NetworkStateValue } from "../../networkState";
import type {
  Device,
  DeviceSettings,
  DeviceSettingsSchema,
  NetworkState,
  SqmTunerState,
} from "../../types";
import { UIPrefsProvider, type UIPrefsController } from "../../useUIPrefs";
import type { useAttention } from "../attention/useAttention";
import DeviceSettingsPage from "../DeviceSettings";
import Home from "../Home";
import SqmTunerCard, { type AppliedTunerChange } from "./SqmTunerCard";
import {
  canSaveTunerSettings,
  clampDownloadKbps,
  currentUploadFromSettings,
  formatMbps,
  formatMbpsNumber,
  hasActionableSuggestion,
  isSqmGateOpen,
  parseUploadKbps,
  plainBoundsText,
  plainSuggestionReason,
  recommendedUploadKbps,
} from "./sqmTunerHelpers";
import { inferPrevUploadKbps } from "./useSqmTuner";

const routerDevice: Device = {
  id: "d1",
  name: "Main router",
  address: "192.168.1.1",
  model: "GL.iNet GL-MT6000",
  firmware: "OpenWrt 24.10.4",
  status: "online",
  last_seen_at: "2026-11-29T17:00:00Z",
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

const raiseState: SqmTunerState = {
  settings: {
    mode: "ask",
    scheduled_tests: false,
    updated_at: "2026-11-29T16:00:00Z",
  },
  suggestion: {
    action: "raise",
    current_kbps: 100000,
    recommended_kbps: 108900,
    min_kbps: 61000,
    max_kbps: 115900,
    reason: "The internet is faster than the limit we set, so a higher rate uses more of it.",
    bounds: "Between 50% and 95% of the best measured speed.",
  },
  history: [
    {
      down_mbps: 120,
      up_mbps: 24,
      idle_ms: 10,
      loaded_ms: 20,
      host: "Cloudflare",
      metered: false,
      tested_at: "2026-11-29T15:00:00Z",
    },
    {
      down_mbps: 122,
      up_mbps: 25,
      idle_ms: 10,
      loaded_ms: 21,
      host: "Cloudflare",
      metered: false,
      tested_at: "2026-11-29T16:00:00Z",
    },
  ],
};

const lowerState: SqmTunerState = {
  settings: {
    mode: "auto",
    scheduled_tests: true,
    updated_at: "2026-11-29T16:00:00Z",
  },
  suggestion: {
    action: "lower",
    current_kbps: 100000,
    recommended_kbps: 95000,
    min_kbps: 60000,
    max_kbps: 114000,
    reason:
      "Calls and games still lag under load, so a slightly lower rate keeps the queue on the router.",
    bounds: "Between 50% and 95% of the best measured speed.",
  },
  history: [
    {
      down_mbps: 120,
      up_mbps: 20,
      idle_ms: 10,
      loaded_ms: 50,
      host: "Cloudflare",
      metered: false,
      tested_at: "2026-11-29T16:00:00Z",
    },
  ],
};

const idleState: SqmTunerState = {
  settings: {
    mode: "ask",
    scheduled_tests: false,
    updated_at: "2026-11-29T16:00:00Z",
  },
  suggestion: {
    action: "",
    current_kbps: 108900,
    recommended_kbps: 0,
    min_kbps: 61000,
    max_kbps: 115900,
    reason: "The set rate matches the measured speed.",
    bounds: "Between 50% and 95% of the best measured speed.",
  },
  history: [],
};

const netState: NetworkState = {
  generated_at: "2026-11-29T17:00:00Z",
  state_version: 1,
  read_at: "2026-11-29T17:00:00Z",
  read_source: "refresh",
  network_mode: "router",
  router_kind: "openwrt",
  devices: [routerDevice, apDevice],
  clients: [],
  user_facts: [],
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

const idleAttention: ReturnType<typeof useAttention> = {
  state: {
    phase: "ready",
    data: { items: [], dismissed: [], generated_at: "2026-11-29T17:00:00Z" },
  },
  reload: async () => {},
  dismiss: async () => {},
  restore: async () => {},
};

function stubBrowser(pathname: string, search: string) {
  vi.stubGlobal("window", {
    location: { pathname, search, href: `http://localhost${pathname}${search}` },
    matchMedia: () => ({
      matches: false,
      addEventListener: () => {},
      removeEventListener: () => {},
    }),
    addEventListener: () => {},
    removeEventListener: () => {},
  });
}

function visibleTextOutsideDetails(html: string): string {
  const beforeDetails = html.split(/<details\b/)[0] ?? "";
  return beforeDetails.replace(/<[^>]+>/g, " ");
}

function assertNoJargonOutsideDetails(html: string) {
  const outsideText = visibleTextOutsideDetails(html);
  expect(outsideText).not.toMatch(/\b(SQM|cake|kbps|tc)\b/i);
  const beforeDetails = html.split(/<details\b/)[0] ?? "";
  const ariaAttrs = [...beforeDetails.matchAll(/\b(?:aria-label|title|placeholder)="([^"]*)"/g)]
    .map((m) => m[1])
    .join(" ");
  expect(ariaAttrs).not.toMatch(/\b(SQM|cake|kbps|tc)\b/i);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("OB5 SQM tuner helpers", () => {
  it("reads the server gate from config-schema pages", () => {
    expect(isSqmGateOpen(null)).toBe(false);
    expect(
      isSqmGateOpen({
        pages: [
          {
            key: "firewall",
            label: "Firewall",
            group: "Network",
            packages: ["firewall"],
            fields: [],
          },
        ],
      }),
    ).toBe(false);
    expect(
      isSqmGateOpen({
        pages: [
          {
            key: "firewall",
            label: "Firewall",
            group: "Network",
            packages: ["firewall"],
            fields: [],
          },
          {
            key: "sqm",
            label: "Smart queue (SQM)",
            group: "Network",
            packages: ["sqm"],
            fields: [],
          },
        ],
      }),
    ).toBe(true);
  });

  it("clamps download limits to 50-95% bounds and scales upload limits", () => {
    expect(formatMbpsNumber(108900)).toBe("108.9");
    expect(formatMbps(100000)).toBe("100 Mbit/s");
    expect(clampDownloadKbps("200", raiseState.suggestion)).toEqual({
      ok: true,
      downloadKbps: 115900,
      clamped: true,
    });
    expect(clampDownloadKbps("10", raiseState.suggestion)).toEqual({
      ok: true,
      downloadKbps: 61000,
      clamped: true,
    });
    expect(clampDownloadKbps("108.9", raiseState.suggestion)).toEqual({
      ok: true,
      downloadKbps: 108900,
      clamped: false,
    });
    expect(clampDownloadKbps("-5", raiseState.suggestion).ok).toBe(false);
    expect(parseUploadKbps("21.78", 108900)).toEqual({ ok: true, uploadKbps: 21780 });
    expect(parseUploadKbps("", 100000)).toEqual({ ok: true, uploadKbps: 25000 });
    expect(recommendedUploadKbps(raiseState.suggestion, 20000)).toBe(21780);
    expect(inferPrevUploadKbps(100000, 20000)).toBe(20000);
    expect(inferPrevUploadKbps(100000, 0)).toBe(25000);
  });

  it("enforces Auto disconnect opt-in before enabling Auto", () => {
    expect(
      canSaveTunerSettings({
        draftMode: "auto",
        savedMode: "ask",
        draftScheduled: false,
        savedScheduled: false,
        ackAuto: false,
      }),
    ).toEqual({ dirty: true, allowed: false });
    expect(
      canSaveTunerSettings({
        draftMode: "auto",
        savedMode: "ask",
        draftScheduled: false,
        savedScheduled: false,
        ackAuto: true,
      }),
    ).toEqual({ dirty: true, allowed: true });
    expect(
      canSaveTunerSettings({
        draftMode: "ask",
        savedMode: "auto",
        draftScheduled: false,
        savedScheduled: false,
        ackAuto: false,
      }),
    ).toEqual({ dirty: true, allowed: true });
  });

  it("keeps plain bounds, never-while-busy, and sanitized reasons free of raw jargon", () => {
    expect(plainBoundsText(raiseState.suggestion)).toContain("50% to 95%");
    expect(plainBoundsText(raiseState.suggestion)).toContain("best measured speed");
    expect(
      plainSuggestionReason({
        ...idleState.suggestion,
        current_kbps: 0,
        reason: "SQM is not set up yet; use the offer first.",
      }),
    ).not.toMatch(/\bSQM\b/i);
    expect(hasActionableSuggestion(raiseState.suggestion)).toBe(true);
    expect(hasActionableSuggestion(lowerState.suggestion)).toBe(true);
    expect(hasActionableSuggestion(idleState.suggestion)).toBe(false);
  });
});

describe("OB5 SqmTunerCard and dark gate parity", () => {
  it("keeps Home byte-for-byte identical when gate is off and renders suggestion only when unlocked", () => {
    const renderHome = (sqmTunerPreview?: Parameters<typeof Home>[0]["sqmTunerPreview"]) =>
      renderToStaticMarkup(
        createElement(
          NetworkStateContext.Provider,
          { value: netValue(netState) },
          createElement(UIPrefsProvider, {
            value: prefsValue(true),
            children: createElement(Home, {
              username: "admin",
              role: "admin",
              devices: [routerDevice, apDevice],
              monitoring: true,
              history: [],
              audit: [],
              loading: false,
              onAdd: () => {},
              onPrepare: () => {},
              simple: true,
              attention: idleAttention,
              onReviewChanges: () => {},
              sqmTunerPreview,
            }),
          }),
        ),
      );

    const baselineHome = renderHome(undefined);
    const gatedOffHome = renderHome({ gateOpen: false, state: raiseState });
    const gatedNoSuggestionHome = renderHome({ gateOpen: true, state: idleState });
    expect(gatedOffHome).toBe(baselineHome);
    expect(gatedNoSuggestionHome).toBe(baselineHome);
    expect(baselineHome).not.toContain(
      "Your internet looks faster than the limit we set. Raise it?",
    );

    const openHome = renderHome({ gateOpen: true, state: raiseState });
    expect(openHome).toContain("Your internet looks faster than the limit we set. Raise it?");
    expect(openHome).toContain("50% to 95%");
    expect(openHome).toContain("never run while the network is busy");
    assertNoJargonOutsideDetails(openHome);
  });

  it("keeps DeviceSettings byte-for-byte identical when gate is off and renders SqmTunerCard on router SQM page when open", () => {
    stubBrowser("/settings/d1", "?page=sqm");
    const lockedSchema: DeviceSettingsSchema = {
      pages: [
        {
          key: "interfaces",
          label: "Interfaces",
          group: "Network",
          packages: ["network"],
          fields: [],
        },
        {
          key: "firewall",
          label: "Firewall",
          group: "Network",
          packages: ["firewall"],
          fields: [],
        },
      ],
      sections: [],
    };
    const unlockedSchema: DeviceSettingsSchema = {
      pages: [
        ...lockedSchema.pages,
        { key: "sqm", label: "Smart queue (SQM)", group: "Network", packages: ["sqm"], fields: [] },
      ],
      sections: [],
    };
    const deviceSettings: DeviceSettings = {
      device_id: "d1",
      captured_at: "2026-11-29T16:00:00Z",
      read_at: "2026-11-29T16:00:00Z",
      read_source: "poll",
      packages: {
        sqm: {
          version: "1",
          sections: [
            {
              name: "@queue[0]",
              type: "queue",
              options: [
                { name: "download", value: "100000", secret: false },
                { name: "upload", value: "20000", secret: false },
              ],
            },
          ],
        },
      },
    };

    expect(currentUploadFromSettings(deviceSettings)).toBe(20000);

    const namedSettings: DeviceSettings = {
      ...deviceSettings,
      packages: {
        sqm: {
          version: "1",
          sections: [
            {
              name: "eth1",
              type: "queue",
              options: [
                { name: "download", value: "90000", secret: false },
                { name: "upload", value: "18000", secret: false },
              ],
            },
          ],
        },
      },
    };
    expect(currentUploadFromSettings(namedSettings)).toBe(18000);

    const lockedDefaultHtml = renderToStaticMarkup(
      createElement(DeviceSettingsPage, {
        devices: [routerDevice, apDevice],
        role: "admin",
        simple: false,
      }),
    );
    const lockedSchemaHtml = renderToStaticMarkup(
      createElement(DeviceSettingsPage, {
        devices: [routerDevice, apDevice],
        role: "admin",
        simple: false,
        initialSchema: lockedSchema,
        initialSettings: deviceSettings,
      }),
    );
    expect(lockedDefaultHtml).not.toContain("Smooth internet tuner");
    expect(lockedSchemaHtml).not.toContain("Smooth internet tuner");

    const unlockedRouterHtml = renderToStaticMarkup(
      createElement(DeviceSettingsPage, {
        devices: [routerDevice, apDevice],
        role: "admin",
        simple: false,
        initialSchema: unlockedSchema,
        initialSettings: deviceSettings,
      }),
    );
    expect(unlockedRouterHtml).toContain("Smooth internet tuner");

    stubBrowser("/settings/d2", "?page=sqm");
    const unlockedApHtml = renderToStaticMarkup(
      createElement(DeviceSettingsPage, {
        devices: [routerDevice, apDevice],
        role: "admin",
        simple: false,
        initialSchema: unlockedSchema,
        initialSettings: deviceSettings,
      }),
    );
    expect(unlockedApHtml).not.toContain("Smooth internet tuner");
  });

  it("renders Ask default (Auto off), Auto on, raise/lower pre-filled values, bounds, never-while-busy, Undo, and keeps raw terms inside Details only", () => {
    expect(
      renderToStaticMarkup(
        createElement(SqmTunerCard, {
          device: routerDevice,
          role: "admin",
          sqmUnlocked: false,
          initialState: raiseState,
        }),
      ),
    ).toBe("");

    expect(
      renderToStaticMarkup(
        createElement(SqmTunerCard, {
          device: routerDevice,
          role: "operator",
          sqmUnlocked: true,
          initialState: raiseState,
        }),
      ),
    ).toBe("");

    const askRaiseHtml = renderToStaticMarkup(
      createElement(SqmTunerCard, {
        device: routerDevice,
        role: "admin",
        variant: "settings",
        sqmUnlocked: true,
        currentUploadKbps: 20000,
        initialState: raiseState,
      }),
    );
    expect(askRaiseHtml).toContain("Ask · Auto off");
    expect(askRaiseHtml).toContain("Auto is off by default.");
    expect(askRaiseHtml).toContain("Your internet looks faster than the limit we set. Raise it?");
    expect(askRaiseHtml).toContain('value="108.9"');
    expect(askRaiseHtml).toContain('value="21.78"');
    expect(askRaiseHtml).toContain("50% to 95%");
    expect(askRaiseHtml).toContain("61 Mbit/s to 115.9 Mbit/s");
    expect(askRaiseHtml).toContain("never run while the network is busy");
    expect(askRaiseHtml).toContain("Check now");
    expect(askRaiseHtml).toContain("Raise limit");
    assertNoJargonOutsideDetails(askRaiseHtml);
    const askInsideDetails = askRaiseHtml.slice((askRaiseHtml.split(/<details\b/)[0] ?? "").length);
    expect(askInsideDetails).toContain("SQM");
    expect(askInsideDetails).toContain("cake");
    expect(askInsideDetails).toContain("kbps");
    expect(askInsideDetails).toContain("tc");

    const autoLowerHtml = renderToStaticMarkup(
      createElement(SqmTunerCard, {
        device: routerDevice,
        role: "admin",
        variant: "settings",
        sqmUnlocked: true,
        currentUploadKbps: 20000,
        initialState: lowerState,
      }),
    );
    expect(autoLowerHtml).toContain("Auto on");
    expect(autoLowerHtml).toContain("Calls and games lag under load. Lower the limit?");
    expect(autoLowerHtml).toContain('value="95"');
    expect(autoLowerHtml).toContain('value="19"');
    expect(autoLowerHtml).toContain("Lower limit");
    assertNoJargonOutsideDetails(autoLowerHtml);

    const appliedChange: AppliedTunerChange = {
      previousDownKbps: 100000,
      previousUpKbps: 20000,
      appliedDownKbps: 108900,
      appliedUpKbps: 21780,
      detail: "Verified over a fresh SSH connection and confirmed.",
    };
    const undoHtml = renderToStaticMarkup(
      createElement(SqmTunerCard, {
        device: routerDevice,
        role: "admin",
        variant: "settings",
        sqmUnlocked: true,
        initialState: idleState,
        initialLastApplied: appliedChange,
      }),
    );
    expect(undoHtml).toContain("Speed limit updated");
    expect(undoHtml).toContain("100 Mbit/s");
    expect(undoHtml).toContain("108.9 Mbit/s");
    expect(undoHtml).toContain("Undo");
    assertNoJargonOutsideDetails(undoHtml);
  });
});
