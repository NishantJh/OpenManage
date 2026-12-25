// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Button, Loading } from "./kit";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

function deferred() {
  let done!: () => void;
  return { promise: new Promise<void>((r) => (done = r)), done };
}

describe("Button waits", () => {
  it("spins while the promise is open, ignores a second click, then ends", async () => {
    vi.useFakeTimers();
    const work = deferred();
    const onClick = vi.fn(() => work.promise);
    render(<Button onClick={onClick}>Save</Button>);
    const button = screen.getByRole("button");
    fireEvent.click(button);
    fireEvent.click(button);
    expect(onClick).toHaveBeenCalledTimes(1);
    expect(button.querySelector(".ui-spinner")).toBeNull();
    act(() => void vi.advanceTimersByTime(200));
    expect(button.querySelector(".ui-spinner")).not.toBeNull();
    expect(button.getAttribute("aria-busy")).toBe("true");
    await act(async () => work.done());
    expect(button.querySelector(".ui-spinner")).toBeNull();
  });

  it("shows nothing for work that is not a promise", () => {
    render(<Button onClick={() => 1}>Open</Button>);
    fireEvent.click(screen.getByRole("button"));
    expect(screen.getByRole("button").getAttribute("aria-busy")).toBeNull();
  });

  it("Loading is announced as a status", () => {
    render(<Loading label="Reading…" />);
    expect(screen.getByRole("status").textContent).toBe("Reading…");
  });
});
