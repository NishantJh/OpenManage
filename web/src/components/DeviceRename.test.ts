// @vitest-environment jsdom
import { createElement } from "react";
import type { ComponentProps } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render } from "@testing-library/react";
import DeviceRename from "./DeviceRename";

afterEach(cleanup);

describe("a Save button with nothing to save", () => {
  it("is greyed until the value changes", () => {
    const device = { id: "d1", name: "AP1" } as ComponentProps<typeof DeviceRename>["device"];
    const view = render(createElement(DeviceRename, { device, onChanged: () => {} }));
    fireEvent.click(view.getByRole("button", { name: "Rename this device" }));
    const save = view.getByRole("button", { name: "Save name" }) as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    fireEvent.change(view.getByRole("textbox"), { target: { value: "Hall" } });
    expect(save.disabled).toBe(false);
    fireEvent.change(view.getByRole("textbox"), { target: { value: "AP1" } });
    expect(save.disabled).toBe(true);
  });
});
