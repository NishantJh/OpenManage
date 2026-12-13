import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { UsteerState } from "../types";
import WifiUsteerCard, { usteerTuneApplyBody } from "./WifiUsteerCard";

function makeState(devices: UsteerState["devices"]): UsteerState {
  return {
    settings: {
      enabled: true,
      band_steering: false,
      ask_to_move: true,
      hard_kick: false,
      auto_tune: false,
      roam_scan_snr: 25,
      roam_trigger_snr: 20,
      min_snr: 0,
      band_steering_min_snr: -60,
    },
    devices,
    history: [],
  };
}

describe("WifiUsteerCard", () => {
  it("shows failure detail alongside Retry and renders clear Extra packages guidance", () => {
    const detail =
      "Incomplete setup: nrsyncd (not in stock OpenWrt feeds; give the OpenManage server HTTPS access to GitHub for nrsyncd v1.0.5, or upload and confirm an nrsyncd .apk/.ipk package in Updates → Extra packages (Expert mode), then click Retry) not ready.";
    const html = renderToStaticMarkup(
      createElement(WifiUsteerCard, {
        role: "admin",
        onChanged: () => {},
        initialState: makeState([
          {
            device_id: "d1",
            device_name: "Main router",
            status: "partial",
            usteer_installed: true,
            usteer_running: true,
            nrsyncd_installed: false,
            nrsyncd_running: false,
            config_applied: true,
            detail,
            checked_at: "2026-12-07T01:00:00Z",
          },
        ]),
      }),
    );

    expect(html).toContain("nrsyncd is not in stock OpenWrt feeds");
    expect(html).toContain("Updates → Extra packages");
    expect(html).toContain("Open Extra packages");
    expect(html).not.toContain("Software and packages");
    expect(html).toContain("Confirm");
    expect(html).toContain("Incomplete setup: nrsyncd");
    expect(html).toContain("Retry");
  });

  it("explains in Simple mode that Extra packages is an Expert-mode tab opened directly by the button", () => {
    const html = renderToStaticMarkup(
      createElement(WifiUsteerCard, {
        role: "admin",
        simple: true,
        onChanged: () => {},
        initialState: makeState([
          {
            device_id: "d1",
            device_name: "Main router",
            status: "partial",
            usteer_installed: true,
            usteer_running: true,
            nrsyncd_installed: false,
            nrsyncd_running: false,
            config_applied: true,
            detail: "Incomplete setup: nrsyncd not ready.",
            checked_at: "2026-12-07T01:00:00Z",
          },
        ]),
      }),
    );

    expect(html).toContain("Updates → Extra packages");
    expect(html).toContain("Open Extra packages");
  });

  it("hides nrsyncd callout and Retry when all devices are ready", () => {
    const html = renderToStaticMarkup(
      createElement(WifiUsteerCard, {
        role: "admin",
        onChanged: () => {},
        initialState: makeState([
          {
            device_id: "d2",
            device_name: "Living room AP",
            status: "ok",
            usteer_installed: true,
            usteer_running: true,
            nrsyncd_installed: true,
            nrsyncd_running: true,
            config_applied: true,
            detail: "usteer and 802.11k neighbour sync (nrsyncd) are installed and running.",
            checked_at: "2026-12-07T01:00:00Z",
          },
        ]),
      }),
    );

    expect(html).not.toContain("nrsyncd is not in stock OpenWrt feeds");
    expect(html).not.toContain("Open Extra packages");
    expect(html).toContain(
      "usteer and 802.11k neighbour sync (nrsyncd) are installed and running.",
    );
    expect(html).not.toContain(">Retry<");
  });
});

describe("usteerTuneApplyBody", () => {
  it("sends only fields the server decodes", () => {
    const body = usteerTuneApplyBody({
      setting: "roam_trigger_snr",
      label: "Roaming trigger SNR",
      old_value: 20,
      new_value: 18,
      unit: "dB",
      reason: "r",
      evidence: [],
    } as never);
    expect(Object.keys(body).sort()).toEqual(["new_value", "reason", "setting"]);
  });
});
