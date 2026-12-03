import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { NetworkStateContext, type NetworkStateValue } from "../networkState";
import type { AttentionItem, DayScore, Device, NetworkState, WifiQualityWord } from "../types";
import { UIPrefsProvider, type UIPrefsController } from "../useUIPrefs";
import type { useAttention } from "./attention/useAttention";
import Home from "./Home";
import HomeHero from "./HomeHero";
import WifiQualityDrawer from "./WifiQualityDrawer";
import {
  buildPoorWifiAttentionItem,
  mergeWifiAttentionItems,
  summarizeWifiQuality,
  wifiQualityWord,
} from "./wifiQuality";

const baseDevice: Device = {
  id: "d1",
  name: "Main router",
  address: "192.168.1.1",
  model: "GL.iNet GL-MT6000",
  firmware: "OpenWrt 24.10.4",
  status: "online",
  last_seen_at: "2026-12-02T12:00:00Z",
  enrollable: false,
  config_drift: false,
  role: "router",
  dhcp_host: true,
  has_key: true,
  wifi_absent: false,
};

function makeDay(overrides: Partial<DayScore> = {}): DayScore {
  return {
    day: "2026-12-01T00:00:00Z",
    client_hours: 96,
    bad_hours_pct: 6.0,
    ping_pong_per_100: 1.2,
    drops_per_100: 1.4,
    score: 7.3,
    enough: true,
    coverage: 94.0,
    stability: 97.4,
    speed: 90.0,
    retries: 95.0,
    quality: 94.9,
    partial: false,
    weakest: "speed",
    word: "good",
    ...overrides,
  };
}

// Mirrors the server's provisional word (wifi_score.go) so fixtures read like real rows.
function serverWord(quality: number): WifiQualityWord {
  return quality >= 80 ? "good" : quality >= 60 ? "fair" : "poor";
}
function makeScoredDay(overrides: Partial<DayScore> & { quality: number }): DayScore {
  return makeDay({ word: serverWord(overrides.quality), ...overrides });
}

function renderHome(opts: { simple: boolean; scores: DayScore[] | null; items?: AttentionItem[] }) {
  const networkState: NetworkState = {
    state_version: 1,
    generated_at: "2026-12-02T12:00:00Z",
    read_at: "2026-12-02T12:00:00Z",
    read_source: "refresh",
    devices: [baseDevice],
    clients: [
      {
        id: "c1",
        label: "Phone",
        name: "Phone",
        mac_hint: "aa:bb:cc:••:••:••",
        hidden: false,
        device_id: "d1",
        interface: "phy0-ap0",
        interface_label: "HomeWiFi · 5 GHz",
        signal_dbm: -55,
        connected: true,
        last_seen: "2026-12-02T12:00:00Z",
        estimated_device_id: "d1",
        placement_confidence: "high",
        signals: [{ device_name: "Main router", smoothed_dbm: -55, connected: true }],
      },
    ],
  };
  const netCtx: NetworkStateValue = {
    state: networkState,
    loading: false,
    error: "",
    refresh: vi.fn(async () => {}),
    version: 1,
  };
  const prefsCtx: UIPrefsController = {
    prefs: {
      simple_mode: opts.simple,
      pins: [],
      home_order: [],
      home_hidden: [],
      table_cols: {},
    },
    simple: opts.simple,
    setSimple: vi.fn(async () => {}),
    busy: false,
    error: "",
    togglePin: vi.fn(async () => {}),
    isPinned: () => false,
    setHomeOrder: vi.fn(async () => {}),
    toggleHomeHidden: vi.fn(async () => {}),
    setTableCols: vi.fn(async () => {}),
  };
  const attention: ReturnType<typeof useAttention> = {
    state: {
      phase: "ready",
      data: {
        items: opts.items ?? [],
        dismissed: [],
        generated_at: "2026-12-02T12:00:00Z",
      },
    },
    reload: vi.fn(async () => {}),
    dismiss: vi.fn(async () => {}),
    restore: vi.fn(async () => {}),
  };
  return renderToStaticMarkup(
    createElement(UIPrefsProvider, {
      value: prefsCtx,
      children: createElement(
        NetworkStateContext.Provider,
        { value: netCtx },
        createElement(Home, {
          username: "demo",
          role: "admin",
          devices: [baseDevice],
          monitoring: true,
          history: [],
          audit: [],
          loading: false,
          onAdd: vi.fn(),
          onPrepare: vi.fn(),
          simple: opts.simple,
          attention,
          onReviewChanges: vi.fn(),
          sqmTunerPreview: { gateOpen: false, state: null },
          initialWifiScores: opts.scores,
        }),
      ),
    }),
  );
}

describe("wifiQualityWord", () => {
  it("never derives a word from the number", () => {
    expect(wifiQualityWord({})).toBeNull();
  });

  it("prefers server word whenever provided", () => {
    expect(wifiQualityWord({ word: "fair" })).toBe("fair");
    expect(wifiQualityWord({ word: "good" })).toBe("good");
    expect(wifiQualityWord({ word: "poor" })).toBe("poor");
  });

  it("returns null when neither word nor quality is available", () => {
    expect(wifiQualityWord({})).toBeNull();
  });
});

describe("summarizeWifiQuality", () => {
  it("picks the latest qualifying day and ignores days without enough hours", () => {
    const olderGood = makeScoredDay({ day: "2026-11-30T00:00:00Z", quality: 92 });
    const latestFair = makeScoredDay({
      day: "2026-12-01T00:00:00Z",
      quality: 71,
      partial: true,
      speed: undefined,
      retries: undefined,
      weakest: "coverage",
      cause: "Some devices had weak signal for hours.",
    });
    const todayIncomplete = makeScoredDay({
      day: "2026-12-02T00:00:00Z",
      client_hours: 18,
      enough: false,
      quality: 10,
    });
    const summary = summarizeWifiQuality([olderGood, latestFair, todayIncomplete]);
    expect(summary).not.toBeNull();
    expect(summary?.word).toBe("fair");
    expect(summary?.label).toBe("Fair");
    expect(summary?.tone).toBe("warn");
    expect(summary?.partial).toBe(true);
    expect(summary?.cause).toBe("Some devices had weak signal for hours.");
    expect(summary?.day).toBe("2026-12-01T00:00:00Z");
    expect(summary?.windowDays).toBe(3);
  });

  it("returns null when no day has enough client-hours or rows are empty/null", () => {
    expect(summarizeWifiQuality(null)).toBeNull();
    expect(summarizeWifiQuality([])).toBeNull();
    expect(
      summarizeWifiQuality([makeScoredDay({ enough: false, client_hours: 12, quality: 50 })]),
    ).toBeNull();
  });
});

describe("poor-score Needs you deduplication", () => {
  const poorSummary = summarizeWifiQuality([
    makeScoredDay({
      day: "2026-12-01T00:00:00Z",
      quality: 48,
      partial: true,
      speed: undefined,
      retries: undefined,
      weakest: "coverage",
      cause: "Some devices had weak signal for hours.",
    }),
  ]);

  it("creates one Needs you item for poor quality and never duplicates on repeated merges", () => {
    const item = buildPoorWifiAttentionItem(poorSummary);
    expect(item).not.toBeNull();
    expect(item?.title).toBe("Wi-Fi quality is poor");
    expect(item?.detail).toBe("Some devices had weak signal for hours.");
    expect(item?.action).toEqual({
      kind: "navigate",
      path: "/wifi",
      label: "Make Wi-Fi better",
    });

    const once = mergeWifiAttentionItems([], poorSummary);
    expect(once).toHaveLength(1);
    const twice = mergeWifiAttentionItems(once, poorSummary);
    expect(twice).toHaveLength(1);
    expect(twice.filter((i) => i.source === "wifi_quality")).toHaveLength(1);
  });

  it("skips adding when the key is already dismissed for the session/day", () => {
    const item = buildPoorWifiAttentionItem(poorSummary)!;
    const dismissed = new Set([item.key]);
    expect(mergeWifiAttentionItems([], poorSummary, dismissed)).toHaveLength(0);
  });
});

describe("Home & HomeHero Wi-Fi quality rendering", () => {
  it("appends lowercase Wi-Fi word to HomeHero fact line only when valid score exists", () => {
    const withWord = renderToStaticMarkup(
      createElement(HomeHero, {
        devices: [baseDevice],
        clientsNow: 4,
        clientsBy: { d1: 4 },
        items: [],
        loading: false,
        wifiQualityWord: "good",
        onFix: vi.fn(),
        onChecks: vi.fn(),
      }),
    );
    expect(withWord).toContain("· Wi-Fi: good");

    const withoutWord = renderToStaticMarkup(
      createElement(HomeHero, {
        devices: [baseDevice],
        clientsNow: 4,
        clientsBy: { d1: 4 },
        items: [],
        loading: false,
        wifiQualityWord: null,
        onFix: vi.fn(),
        onChecks: vi.fn(),
      }),
    );
    expect(withoutWord).not.toContain("Wi-Fi:");
  });

  it("shows no invented word on Home when no day has enough hours", () => {
    const html = renderHome({
      simple: true,
      scores: [makeScoredDay({ enough: false, client_hours: 10, quality: 40 })],
    });
    expect(html).not.toContain("Wi-Fi: Good");
    expect(html).not.toContain("Wi-Fi: Fair");
    expect(html).not.toContain("Wi-Fi: Poor");
    expect(html).not.toContain("· Wi-Fi:");
  });

  it("shows partial notice and one reason in Simple mode without raw metrics or Why? button", () => {
    const html = renderHome({
      simple: true,
      scores: [
        makeScoredDay({
          quality: 71,
          partial: true,
          coverage: 68,
          stability: 74,
          speed: undefined,
          retries: undefined,
          bad_hours_pct: 32,
          cause: "Some devices had weak signal for hours.",
        }),
      ],
    });
    expect(html).toContain("· Wi-Fi: fair");
    expect(html).toContain("Wi-Fi: Fair");
    expect(html).toContain("Based on coverage and stability");
    expect(html).toContain("Some devices had weak signal for hours.");
    expect(html).not.toContain("Why?");
    expect(html).not.toContain("Coverage (40%)");
    expect(html).not.toContain("-72 dBm");
    expect(html).not.toContain("32.0%");
  });

  it("contributes poor-score Needs you item once on Home with Make Wi-Fi better action", () => {
    const html = renderHome({
      simple: true,
      scores: [
        makeScoredDay({
          quality: 52,
          partial: true,
          speed: undefined,
          retries: undefined,
          cause: "Some devices dropped and reconnected often.",
        }),
      ],
    });
    expect(html).toContain("· Wi-Fi: poor");
    expect(html).toContain("Wi-Fi: Poor");
    expect(html).toContain("Wi-Fi quality is poor");
    expect(html).toContain("Some devices dropped and reconnected often.");
    expect(html.match(/Wi-Fi quality is poor/g)).toHaveLength(1);
    expect(html).toContain("Make Wi-Fi better");
  });

  it("shows Why? button in Expert mode and full 4-part details in WifiQualityDrawer", () => {
    const scores = [
      makeScoredDay({
        day: "2026-12-01T00:00:00Z",
        client_hours: 112,
        bad_hours_pct: 56.0,
        drops_per_100: 24.0,
        ping_pong_per_100: 14.0,
        coverage: 44.0,
        stability: 62.0,
        speed: undefined,
        retries: undefined,
        quality: 53.0,
        partial: true,
        weakest: "coverage",
        cause: "Some devices had weak signal for hours.",
      }),
    ];
    const homeExpertHtml = renderHome({ simple: false, scores });
    expect(homeExpertHtml).toContain("Why?");
    expect(homeExpertHtml).toContain("Wi-Fi quality is poor");

    const summary = summarizeWifiQuality(scores)!;
    const drawerHtml = renderToStaticMarkup(
      createElement(WifiQualityDrawer, { summary, onClose: vi.fn() }),
    );
    expect(drawerHtml).toContain("Wi-Fi quality");
    expect(drawerHtml).toContain("Wi-Fi: Poor");
    expect(drawerHtml).toContain("53.0 / 100");
    expect(drawerHtml).toContain("Last 1 days");
    expect(drawerHtml).toContain("112 client-hours");
    expect(drawerHtml).toContain(
      "Based on coverage and stability — speed and retries need station stats from iw.",
    );
    expect(drawerHtml).toContain("Coverage (40%)");
    expect(drawerHtml).toContain("44.0 / 100");
    expect(drawerHtml).toContain("56.0%");
    expect(drawerHtml).toContain("Stability (40%)");
    expect(drawerHtml).toContain("62.0 / 100");
    expect(drawerHtml).toContain("Drops: 24.0 / 100 h");
    expect(drawerHtml).toContain("Ping-pong: 14.0 / 100 h");
    expect(drawerHtml).toContain("Speed (10%)");
    expect(drawerHtml).toContain("Retries (10%)");
    expect(drawerHtml).toContain("No data");
    expect(drawerHtml).toContain("Open Wi-Fi page");
  });
});
