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

  it("returns focus to the app landmark when a keyboard shortcut opened the dialog from the page body", () => {
    const main = document.createElement("section");
    main.id = "main-content";
    main.tabIndex = -1;
    document.body.appendChild(main);
    const { unmount } = render(createElement(TestDialog, { label: "Palette", onClose: vi.fn() }));
    unmount();
    expect(document.activeElement).toBe(main);
    main.remove();
  });

  it("traps Tab focus inside the topmost dialog", () => {
    function TwoButtonDialog({ onClose }: { onClose: () => void }) {
      const ref = useDialog<HTMLDivElement>(onClose, true);
      return createElement(
        "div",
        { ref, role: "dialog", "aria-modal": "true", tabIndex: -1 },
        createElement("button", { type: "button" }, "First"),
        createElement("button", { type: "button" }, "Second"),
      );
    }
    const { getByText } = render(createElement(TwoButtonDialog, { onClose: vi.fn() }));
    const first = getByText("First");
    const second = getByText("Second");
    // jsdom has offsetParent === null by default; stub offsetParent so focusable() sees both buttons.
    Object.defineProperty(first, "offsetParent", { value: document.body, configurable: true });
    Object.defineProperty(second, "offsetParent", { value: document.body, configurable: true });

    second.focus();
    fireEvent.keyDown(document, { key: "Tab" });
    expect(document.activeElement).toBe(first);

    fireEvent.keyDown(document, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(second);
  });
});

describe("focus return with an autoFocus field", () => {
  it("goes back to the button that opened the dialog", () => {
    const trigger = document.createElement("button");
    document.body.appendChild(trigger);
    trigger.focus();
    function AutoFocusDialog() {
      const ref = useDialog<HTMLDivElement>(() => {});
      return createElement(
        "div",
        { ref, role: "dialog", tabIndex: -1 },
        createElement("input", { autoFocus: true, "aria-label": "Password" }),
      );
    }
    const { unmount } = render(createElement(AutoFocusDialog));
    unmount();
    expect(document.activeElement).toBe(trigger);
    trigger.remove();
  });
});
