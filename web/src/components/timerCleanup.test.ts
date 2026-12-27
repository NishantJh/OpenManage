// @vitest-environment jsdom
import { createElement } from "react";
import type { ComponentProps } from "react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, cleanup, act } from "@testing-library/react";
import SetupPreview from "./SetupPreview";
import NetworkPlan from "./NetworkPlan";
import { UIPrefsProvider, useUIPrefs } from "../useUIPrefs";
import * as api from "../api";
import type { Device } from "../types";

const sampleDevice = {
  id: "dev-1",
  name: "Hallway AP",
  address: "192.168.1.2",
  role: "access_point",
  capabilities: { wifi_radios: 2 },
} as unknown as Device;

const applyingRun = {
  id: 42,
  device_id: "dev-1",
  status: "applying",
  country: "GB",
  ssids: ["Home"],
  created_at: new Date().toISOString(),
} as unknown as NonNullable<ComponentProps<typeof SetupPreview>["initialRun"]>;

function WrappedNetworkPlan() {
  const controller = useUIPrefs();
  return createElement(UIPrefsProvider, {
    value: controller,
    children: createElement(NetworkPlan, { role: "admin" }),
  });
}

describe("unmount timer cleanup (AUD-029)", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.restoreAllMocks();
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
  });

  it("SetupPreview clears its active polling interval on unmount while applying", async () => {
    vi.spyOn(api, "apiJSON").mockImplementation((path) => {
      if (path.endsWith("/setup-runs")) return Promise.resolve([applyingRun]);
      return Promise.resolve({ plan: { items: [], needs: [] }, next: null });
    });

    const { unmount } = render(
      createElement(SetupPreview, {
        device: sampleDevice,
        inline: true,
        initialRun: applyingRun,
        onDone: vi.fn(),
      }),
    );

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(vi.getTimerCount()).toBeGreaterThan(0);

    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });

  it("NetworkPlan leaves no active timers after unmount", async () => {
    vi.spyOn(api, "apiJSON").mockImplementation((path) => {
      if (path === "/api/preferences/ui") {
        return Promise.resolve({
          fine_tune_open: true,
          pins: [],
          home_order: [],
          home_hidden: [],
          table_cols: {},
        });
      }
      return Promise.resolve([]);
    });

    const { unmount } = render(createElement(WrappedNetworkPlan));

    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
    });

    unmount();
    // jsdom fires one queued "toggle" event for an open <details>. A real poll would schedule again.
    vi.runOnlyPendingTimers();
    expect(vi.getTimerCount()).toBe(0);
  });
});
