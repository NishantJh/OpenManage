// @vitest-environment jsdom
import { createElement } from "react";
import { describe, it, expect, afterEach } from "vitest";
import { render, fireEvent, act, cleanup } from "@testing-library/react";
import AdminPasswordPrompt, { askAdminPassword } from "./AdminPasswordPrompt";

afterEach(cleanup);

describe("askAdminPassword concurrent prompts", () => {
  it("cancels the first prompt with null when a second prompt supersedes it", async () => {
    const { getByLabelText, getByRole } = render(createElement(AdminPasswordPrompt));

    let p1!: Promise<string | null>;
    let p2!: Promise<string | null>;
    act(() => {
      p1 = askAdminPassword("First action");
      p2 = askAdminPassword("Second action");
    });

    await expect(p1).resolves.toBeNull();

    const input = getByLabelText("Your password");
    fireEvent.change(input, { target: { value: "admin-secret-pw" } });
    fireEvent.click(getByRole("button", { name: "Confirm" }));

    await expect(p2).resolves.toBe("admin-secret-pw");
  });
});
