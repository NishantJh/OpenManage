// @vitest-environment jsdom
import { createElement } from "react";
import { render, screen, cleanup } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import IpamCheckQueue from "./IpamCheckQueue";

vi.mock("../api", () => ({ apiJSON: () => Promise.resolve({ items: [] }) }));
afterEach(cleanup);

const queue = (noDhcpHost: boolean) =>
  render(
    createElement(IpamCheckQueue, {
      isAdmin: true,
      noDhcpHost,
      reloadKey: 0,
      onDone: () => {},
      onReserve: () => {},
    }),
  );

it("does not say all good when DHCP could not be checked", async () => {
  queue(true);
  expect(await screen.findByText(/Not fully checked/)).toBeTruthy();
  expect(screen.queryByText(/All good/)).toBeNull();
});

it("says all good when there was something to check", async () => {
  queue(false);
  expect(await screen.findByText(/All good/)).toBeTruthy();
});
