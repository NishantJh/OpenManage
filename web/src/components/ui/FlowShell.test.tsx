// @vitest-environment jsdom
import { createElement } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { FlowShell } from "./FlowShell";

afterEach(cleanup);

describe("FlowShell leave prompt", () => {
  it("dismisses the leave prompt on a second Escape instead of ignoring it", () => {
    const onClose = vi.fn();
    render(
      createElement(FlowShell, {
        title: "Test flow",
        steps: ["One", "Two"],
        step: 2,
        dirty: true,
        onClose,
        children: createElement("p", null, "Body"),
      }),
    );
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.getByText("Leave this? What you typed so far is lost.")).toBeTruthy();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByText("Leave this? What you typed so far is lost.")).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
  });
});
