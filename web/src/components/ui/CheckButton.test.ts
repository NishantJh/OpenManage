import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { CheckButtonView, runCheck } from "./CheckButton";
import type { CheckState } from "./CheckButton";

const view = (state: CheckState) =>
  renderToStaticMarkup(
    createElement(CheckButtonView, { state, label: "Check the device", onCheck: () => {} }),
  );

describe("CheckButton", () => {
  it("renders idle state without status messages", () => {
    const html = view({ phase: "idle" });
    expect(html).toContain("Check the device");
    expect(html).not.toContain("Check passed.");
    expect(html).not.toContain('role="alert"');
  });

  it("runs the callback once and passes", async () => {
    const check = vi.fn(async () => {});
    await expect(runCheck(check)).resolves.toEqual({ phase: "ok" });
    expect(check).toHaveBeenCalledTimes(1);
  });

  it("shows a running check", () => {
    const html = view({ phase: "running" });
    expect(html).toContain('aria-busy="true"');
    expect(html).toContain("Checking…");
    expect(html).not.toContain("Check again");
  });

  it("gives the plain reason when the check fails", async () => {
    const check = vi.fn(async () => {
      throw new Error("The device did not answer.");
    });
    await expect(runCheck(check)).resolves.toEqual({
      phase: "failed",
      reason: "The device did not answer.",
    });
    expect(check).toHaveBeenCalledTimes(1);
  });

  it("has a plain reason when the failure carries no message or whitespace", async () => {
    await expect(
      runCheck(async () => {
        throw new Error("   ");
      }),
    ).resolves.toEqual({ phase: "failed", reason: "The check did not finish. Try again." });
  });

  it("renders the passed and failed states with Check again", () => {
    const ok = view({ phase: "ok" });
    expect(ok).toContain("Check passed.");
    expect(ok).toContain("Check again");
    expect(ok).toContain('role="status"');

    const failed = view({ phase: "failed", reason: "The device did not answer." });
    expect(failed).toContain("The device did not answer.");
    expect(failed).toContain("Check again");
    expect(failed).toContain('role="alert"');
  });
});
