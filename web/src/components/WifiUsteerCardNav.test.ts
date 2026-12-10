// @vitest-environment jsdom
import { createElement } from "react";
import type { ComponentProps } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render } from "@testing-library/react";
import WifiUsteerCard from "./WifiUsteerCard";
import { isExpertOnlyPage, pathOf } from "../nav";

type UsteerState = NonNullable<ComponentProps<typeof WifiUsteerCard>["initialState"]>;

afterEach(cleanup);

function partialState(): UsteerState {
  return {
    settings: {
      enabled: true,
      hard_kick: false,
      auto_tune: false,
      auto_tune_acked: false,
      min_connect_snr: 0,
      roam_scan_snr: 0,
      roam_trigger_snr: 0,
      signal_diff_threshold: 0,
      initial_connect_delay: 0,
      updated_at: null,
    },
    devices: [
      {
        device_id: "d1",
        device_name: "AP1",
        status: "partial",
        usteer_installed: true,
        usteer_running: true,
        nrsyncd_installed: false,
        nrsyncd_running: false,
        config_applied: true,
        detail: "Incomplete setup: nrsyncd not ready.",
        checked_at: "2026-12-07T01:00:00Z",
      },
    ],
    history: [],
  } as unknown as UsteerState;
}

describe("WifiUsteerCard Open Extra packages navigation", () => {
  it("navigates to /firmware/packages in Simple mode and marks route as Expert-only (shows banner)", () => {
    window.history.replaceState(null, "", "/wifi");
    const { getByRole, container } = render(
      createElement(WifiUsteerCard, {
        role: "admin",
        simple: true,
        onChanged: () => {},
        initialState: partialState(),
      }),
    );

    expect(container.textContent).toContain("hidden in Simple mode");
    fireEvent.click(getByRole("button", { name: "Open Extra packages" }));
    expect(window.location.pathname).toBe("/firmware/packages");
    expect(pathOf("firmwarePackages")).toBe("/firmware/packages");
    expect(isExpertOnlyPage("firmwarePackages")).toBe(true);
  });

  it("navigates to /firmware/packages in Expert mode with the same button", () => {
    window.history.replaceState(null, "", "/wifi");
    const { getByRole, container } = render(
      createElement(WifiUsteerCard, {
        role: "admin",
        simple: false,
        onChanged: () => {},
        initialState: partialState(),
      }),
    );

    expect(container.textContent).toContain("Updates → Extra packages");
    expect(container.textContent).not.toContain("hidden in Simple mode");
    fireEvent.click(getByRole("button", { name: "Open Extra packages" }));
    expect(window.location.pathname).toBe("/firmware/packages");
  });
});
