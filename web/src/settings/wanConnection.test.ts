import { describe, expect, it } from "vitest";
import { connectionStatus } from "./WanConnectionView";

describe("connectionStatus", () => {
  it("says Connected only with an internet port and a good reading", () => {
    expect(connectionStatus(true, "online", "working")[0]).toBe("Connected");
    expect(connectionStatus(true, "online", "unknown")[0]).toBe("Not checked");
    expect(connectionStatus(true, "online", "down")[0]).toBe("Internet down");
    expect(connectionStatus(true, "offline", "working")[0]).toBe("Router offline");
    expect(connectionStatus(false, "online", "working")[0]).toBe("Not set up");
  });
});
