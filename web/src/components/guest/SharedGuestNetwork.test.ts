// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { createElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Device } from "../../types";
import SharedGuestNetwork from "./SharedGuestNetwork";

const ap = (id: string) => ({ id, name: id, role: "access_point", status: "online" }) as Device;

beforeEach(() => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response("[]", { headers: { "Content-Type": "application/json" } })),
  );
});

afterEach(cleanup);

describe("shared guest network devices", () => {
  it("ticks no device by itself when there is a choice", async () => {
    render(
      createElement(SharedGuestNetwork, {
        devices: [ap("AP1"), ap("AP2"), ap("AP3")],
        role: "admin",
      }),
    );
    const boxes = await screen.findAllByRole("checkbox");
    expect(boxes.map((b) => (b as HTMLInputElement).checked)).toEqual([false, false, false]);
  });
  it("ticks the only device", async () => {
    render(createElement(SharedGuestNetwork, { devices: [ap("AP1")], role: "admin" }));
    expect((await screen.findByRole<HTMLInputElement>("checkbox")).checked).toBe(true);
  });
});
