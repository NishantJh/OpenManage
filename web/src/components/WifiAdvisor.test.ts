// @vitest-environment jsdom
import { createElement } from "react";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import * as api from "../api";
import WifiAdvisor from "./WifiAdvisor";

const item = (id: number, kind: string, device_id: string, title: string) => ({
  id,
  kind,
  device_id,
  title,
  notice: "",
  device_name: "",
  changes: [],
  risk: "disconnect",
  selected: false,
  status: "planned",
});
const run = {
  id: 3,
  status: "previewed",
  expires_at: "2030-01-01T00:00:00Z",
  items: [
    item(1, "power", "d1", "Lower the transmit power on AP1"),
    item(2, "channel", "d3", "Change the channel on AP3"),
  ],
  skipped: [],
  notes: ["No roaming for IoT (your choice)."],
};
const finding = (title: string, fix: unknown) => ({
  code: "sticky_clients",
  kind: "setting",
  severity: "warning",
  title,
  detail: title + " detail.",
  devices: [],
  fix,
  evidence: { from: "", to: "", client_count: 0, clients: [], figures: [] },
});
function mock(suggestions: unknown[]) {
  return vi.spyOn(api, "apiJSON").mockImplementation((async (path: string) => {
    if (path === "/api/wifi/advisor") return { hours_seen: 1, notes: [], types: [], suggestions };
    if (path === "/api/wifi/optimize") return [];
    return run;
  }) as typeof api.apiJSON);
}
const show = () => render(createElement(WifiAdvisor, { role: "admin" }));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("a finding's Review", () => {
  it("opens that finding's own change in the card, already ticked", async () => {
    mock([finding("Devices cling to AP1", { items: [{ kind: "power", device_id: "d1" }] })]);
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Review" }));
    const box = await screen.findByRole("checkbox", { name: /Lower the transmit power on AP1/ });
    // The panel ticks its items in an effect, one render after the box appears.
    await waitFor(() => expect((box as HTMLInputElement).checked).toBe(true));
    expect(box.closest(".advisor-row")).not.toBeNull();
    expect(screen.queryByText("Change the channel on AP3")).toBeNull();
    expect(screen.queryByText(/your choice/)).toBeNull();
    expect(screen.getByRole("button", { name: "Apply 1 change" })).toBeTruthy();
  });

  it("says why when there is nothing to apply, and offers no Apply", async () => {
    const calls = mock([
      finding("Devices cling to AP1", { items: [], why: "AP1 chooses its power by itself." }),
    ]);
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Review" }));
    expect(screen.getByText("AP1 chooses its power by itself.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Apply/ })).toBeNull();
    await waitFor(() =>
      expect(calls.mock.calls.some((c) => c[0] === "/api/wifi/optimize/preview")).toBe(false),
    );
  });
});
