import { afterEach, describe, expect, it } from "vitest";
import { plainError, setPlainErrors } from "./plainError";

const notSetUp =
  "OpenManage is not fully set up to manage devices. Ask whoever runs OpenManage to check its setup.";
const savedLogin =
  "OpenManage cannot use the saved login for this device. Ask whoever runs OpenManage, or add the device again.";
const noSettings = "The device did not give its settings. Try again.";
const unreachable = "OpenManage could not reach this device. Check it is on and try again.";
const notApplied = "The device could not apply that. Nothing was changed. Try again.";

afterEach(() => setPlainErrors(false));

describe("plainError", () => {
  it("returns the message unchanged with simple mode off", () => {
    setPlainErrors(false);
    expect(plainError("device not found")).toBe("device not found");
    expect(plainError("encryption key is missing")).toBe("encryption key is missing");
  });

  it("returns an empty message unchanged in simple mode", () => {
    setPlainErrors(true);
    expect(plainError("")).toBe("");
  });

  it("explains a setup problem", () => {
    setPlainErrors(true);
    expect(plainError("the server encryption key is not configured")).toContain(
      "set OPENMANAGE_ENCRYPTION_KEY",
    );
    expect(plainError("SSH operations are disabled")).toBe(notSetUp);
  });

  it("explains a saved login it cannot use", () => {
    setPlainErrors(true);
    expect(plainError("stored SSH credential could not be decrypted")).toBe(savedLogin);
  });

  it("says the device did not give its settings", () => {
    setPlainErrors(true);
    expect(plainError("UCI configuration export failed")).toBe(noSettings);
    expect(plainError("could not read current settings from the device")).toBe(noSettings);
  });

  it("says the device is unreachable", () => {
    setPlainErrors(true);
    expect(plainError("could not open a verified SSH session to the device")).toBe(unreachable);
    expect(plainError("could not open an rpcd session on the device")).toBe(unreachable);
  });

  it("says the change was not applied", () => {
    setPlainErrors(true);
    expect(plainError("the device rejected the uci commit")).toBe(notApplied);
  });

  it("returns a plain message unchanged", () => {
    setPlainErrors(true);
    expect(plainError("Name is required")).toBe("Name is required");
  });

  it("uses the first matching rule", () => {
    setPlainErrors(true);
    expect(plainError("stored SSH credential, and the ssh session was closed")).toBe(savedLogin);
  });

  it("goes back to plain messages when simple mode is turned off", () => {
    setPlainErrors(true);
    expect(plainError("encryption key")).toBe(notSetUp);
    setPlainErrors(false);
    expect(plainError("encryption key")).toBe("encryption key");
  });
});

it("says a refused sign-in is not an unreachable device", () => {
  setPlainErrors(true);
  expect(plainError("SSH connection or pinned host-key verification failed")).toContain("sign in");
  setPlainErrors(false);
});
