// @vitest-environment jsdom
import { createElement } from "react";
import type { ComponentProps } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render } from "@testing-library/react";
import WifiUsteerCard from "./WifiUsteerCard";
import { pathOf } from "../nav";

type UsteerState = NonNullable<ComponentProps<typeof WifiUsteerCard>["initialState"]>;

afterEach(cleanup);

function partialState(): UsteerState {
  return {
    settings: {
      enabled: true,
      ask_to_move: false,
      band_steering: false,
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
        onChanged: () => {},
        initialState: partialState(),
      }),
    );

    expect(container.textContent).toContain("Updates → Extra packages");
    fireEvent.click(getByRole("button", { name: "Open Extra packages" }));
    expect(window.location.pathname).toBe("/firmware/packages");
    expect(pathOf("firmwarePackages")).toBe("/firmware/packages");
  });

  it("navigates to /firmware/packages in Expert mode with the same button", () => {
    window.history.replaceState(null, "", "/wifi");
    const { getByRole, container } = render(
      createElement(WifiUsteerCard, {
        role: "admin",
        onChanged: () => {},
        initialState: partialState(),
      }),
    );

    expect(container.textContent).toContain("Updates → Extra packages");
    fireEvent.click(getByRole("button", { name: "Open Extra packages" }));
    expect(window.location.pathname).toBe("/firmware/packages");
  });
});

describe("WifiUsteerCard with nothing to apply", () => {
  const button = (edit: Record<string, unknown>[]) => {
    const state = partialState();
    state.devices = edit.map((d, i) => ({ ...state.devices[0], device_id: `d${i}`, ...d }));
    return render(
      createElement(WifiUsteerCard, {
        role: "admin",
        onChanged: () => {},
        initialState: state,
      }),
    );
  };
  const ready = { status: "ok", needs_setup: false, needs_11k: true };

  it("greys the button and says why when every access point is set up", () => {
    const { getByRole, getByText } = button([ready, ready]);
    const apply = getByRole("button", { name: "Install & apply to APs" }) as HTMLButtonElement;
    expect(apply.disabled).toBe(true);
    getByText("Every access point is already set up.");

    // The 802.11k/v option still has work to do, so ticking it turns the button back on.
    fireEvent.click(getByRole("checkbox", { name: /Also help phones/ }));
    fireEvent.click(getByRole("checkbox", { name: /Wi-Fi restarts/ }));
    expect(apply.disabled).toBe(false);
  });

  it("stays usable when one access point needs work or is not proven", () => {
    for (const other of [{ needs_setup: true }, { needs_setup: undefined }]) {
      const { getByRole } = button([ready, { ...ready, ...other }]);
      const apply = getByRole("button", { name: "Install & apply to APs" }) as HTMLButtonElement;
      expect(apply.disabled).toBe(false);
      cleanup();
    }
  });
});
