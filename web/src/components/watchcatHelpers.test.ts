import { describe, expect, it } from "vitest";
import { validateWatchcatForm, watchcatFormFromStatus } from "./watchcatHelpers";
import type { WatchcatStatus } from "../types";

const baseStatus: WatchcatStatus = {
  device_id: "d1",
  device_name: "Router",
  role: "router",
  installed: true,
  has_wan: true,
  default_ping_host: "1.1.1.1",
  enabled: false,
  ping_host: "1.1.1.1",
  period_minutes: 30,
  ping_period_minutes: 1,
  force_delay_seconds: 60,
  restarts_24h: 0,
  tripped: false,
};

describe("watchcatHelpers", () => {
  it("builds form defaults from stored watchcat status", () => {
    expect(watchcatFormFromStatus(baseStatus)).toEqual({
      enabled: false,
      pingHost: "1.1.1.1",
      periodMinutes: "30",
      pingPeriodMinutes: "1",
      forceDelaySeconds: "60",
    });
  });

  it("refuses periods under 10 min and tripped 3-restart breaker", () => {
    const form = { ...watchcatFormFromStatus(baseStatus), enabled: true, periodMinutes: "5" };
    const shortRes = validateWatchcatForm(form, baseStatus);
    expect(shortRes.ok).toBe(false);

    const trippedRes = validateWatchcatForm(
      { ...watchcatFormFromStatus(baseStatus), enabled: true },
      { ...baseStatus, restarts_24h: 3, tripped: true },
    );
    expect(trippedRes.ok).toBe(false);
  });

  it("accepts bounded enable and disable payloads", () => {
    expect(
      validateWatchcatForm({ ...watchcatFormFromStatus(baseStatus), enabled: false }, baseStatus),
    ).toEqual({ ok: true, payload: { enabled: false } });

    expect(
      validateWatchcatForm(
        { ...watchcatFormFromStatus(baseStatus), enabled: true, pingHost: "9.9.9.9" },
        baseStatus,
      ),
    ).toEqual({
      ok: true,
      payload: {
        enabled: true,
        ping_host: "9.9.9.9",
        period_minutes: 30,
        ping_period_minutes: 1,
        force_delay_seconds: 60,
      },
    });
  });
});
