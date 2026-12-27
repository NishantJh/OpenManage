// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useWifiRepair } from "./WifiRepair";
import type { AttentionItem } from "../../types";

const item = {
  key: "off_air:d|Guest-Wifi",
  title: "Guest-Wifi is not broadcasting on AP3",
  devices: [{ id: "d", name: "AP3" }],
  action: { kind: "repair", path: "/devices/d", label: "Repair", radio: "radio1" },
} as AttentionItem;

function Harness() {
  const repair = useWifiRepair("admin");
  return createElement(
    "div",
    null,
    createElement("button", { onClick: () => repair.start(item) }, "Repair"),
    repair.dialog,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("Wi-Fi repair", () => {
  it("says who drops, restarts only after that, and shows the result", async () => {
    const calls: string[] = [];
    vi.stubGlobal("fetch", (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      calls.push(`${method} ${url}`);
      const body =
        method === "GET"
          ? { known: true, clients: ["Pixel"] }
          : { detail: "The radio is broadcasting again." };
      return Promise.resolve(new Response(JSON.stringify(body)));
    });
    render(createElement(Harness));
    fireEvent.click(screen.getByText("Repair"));
    expect(await screen.findByText(/Pixel/)).toBeTruthy();
    expect(calls.some((c) => c.startsWith("POST"))).toBe(false);
    fireEvent.click(screen.getByText("Restart radio"));
    expect(await screen.findByText("The radio is broadcasting again.")).toBeTruthy();
    expect(calls).toContain("POST /api/devices/d/wifi-repair");
  });
});
