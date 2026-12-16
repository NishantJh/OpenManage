// @vitest-environment jsdom
import { createElement, useState } from "react";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import * as api from "../../api";
import type { OptimizeRun } from "../../types";
import OptimizePanel from "./OptimizePanel";

const appliedRun: OptimizeRun = {
  id: 7,
  status: "applied",
  expires_at: "2026-12-16T18:00:00Z",
  items: [
    {
      id: 1,
      kind: "roaming",
      title: "Improve roaming for HomeWiFi",
      notice: "",
      device_name: "",
      ssid: "HomeWiFi",
      changes: [],
      risk: "disconnect",
      selected: false,
      status: "applied",
      detail: "Applied.",
    },
  ],
  skipped: [],
  notes: [],
};

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("OptimizePanel done callback", () => {
  it("reports a finished run once when the parent passes a new callback each render", async () => {
    vi.spyOn(api, "apiJSON").mockResolvedValue(appliedRun);
    let calls = 0;
    function Harness() {
      const [, setRender] = useState(0);
      return createElement(OptimizePanel, {
        role: "admin",
        onDone: () => {
          calls += 1;
          setRender((n) => n + 1);
        },
      });
    }
    render(createElement(Harness));
    fireEvent.click(screen.getByRole("button", { name: "Make my Wi-Fi better" }));
    await waitFor(() => expect(calls).toBe(1));
    await waitFor(() =>
      expect(String(document.body.textContent)).toContain("Done. Check again tomorrow."),
    );
    expect(calls).toBe(1);
  });
});
