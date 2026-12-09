// @vitest-environment jsdom
import { createElement } from "react";
import { cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useDialog } from "./dialog";

afterEach(cleanup);

function TestDialog({
  label,
  onClose,
  enabled = true,
}: {
  label: string;
  onClose: () => void;
  enabled?: boolean;
}) {
  const ref = useDialog<HTMLDivElement>(onClose, enabled);
  return createElement(
    "div",
    { ref, role: "dialog", "aria-label": label, tabIndex: -1 },
    createElement("button", { type: "button" }, `${label} btn`),
  );
}

describe("useDialog stacking and enabled flag", () => {
  it("does not steal focus or handle Escape when disabled (embedded FlowShell)", () => {
    const outside = document.createElement("button");
    outside.textContent = "Outside";
    document.body.appendChild(outside);
    outside.focus();

    const onClose = vi.fn();
    render(createElement(TestDialog, { label: "Inline", onClose, enabled: false }));

    expect(document.activeElement).toBe(outside);
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();

    outside.remove();
  });

  it("closes only the topmost stacked dialog on Escape", () => {
    const closeBottom = vi.fn();
    const closeTop = vi.fn();
    render(
      createElement(
        "div",
        null,
        createElement(TestDialog, { label: "Bottom", onClose: closeBottom }),
        createElement(TestDialog, { label: "Top", onClose: closeTop }),
      ),
    );

    fireEvent.keyDown(document, { key: "Escape" });
    expect(closeTop).toHaveBeenCalledTimes(1);
    expect(closeBottom).not.toHaveBeenCalled();
  });
});
