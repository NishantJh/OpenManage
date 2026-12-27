import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { duration, LongJobView, slowerThanUsual, usualText, type Job } from "./LongJob";

const usual = { runs: 8, low_seconds: 40, high_seconds: 55 };
const start = Date.parse("2026-01-01T10:00:00Z");
const at = (s: number) => new Date(start + s * 1000).toISOString();
const job: Job = {
  id: "j",
  status: "running",
  started_at: at(0),
  devices: [
    { id: "a", name: "AP1", state: "ok", started_at: at(0), finished_at: at(48) },
    { id: "b", name: "AP2", state: "running", step: "Connecting", started_at: at(48) },
    { id: "c", name: "AP3", state: "waiting" },
  ],
};
const html = (j: Job, seconds: number) =>
  renderToStaticMarkup(<LongJobView job={j} usual={usual} now={start + seconds * 1000} />);

describe("long job progress", () => {
  it("names the device, step, time and count", () => {
    const out = html(job, 60);
    expect(out).toContain("Working · 1 min · 1 of 3 devices done");
    expect(out).toContain("Connecting");
    expect(out).toContain("Waiting");
    expect(out).not.toContain("Slower than usual");
  });
  it("says when a device is slower than usual", () => {
    expect(html(job, 48 + 90)).toContain("Slower than usual");
    expect(slowerThanUsual(56, usual)).toBe(false);
    expect(slowerThanUsual(500, null)).toBe(false);
  });
  it("shows failures and unreached devices after it ends", () => {
    const out = html(
      {
        ...job,
        status: "failed",
        finished_at: at(100),
        devices: [{ ...job.devices[1], state: "failed", detail: "No reply." }, job.devices[2]],
      },
      500,
    );
    expect(out).toContain("Finished with problems · 1 min 40 s");
    expect(out).toContain("No reply.");
    expect(out).toContain("Not reached");
  });
  it("never invents a usual time", () => {
    expect(usualText(null)).toContain("after 3 finished runs");
    expect(duration(3700)).toBe("1 h 1 min");
  });
});
