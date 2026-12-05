import { apiJSON } from "../../api";
import type { WifiPackageUpgrade } from "../../types";

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));
const FINAL = ["done", "failed", "rolled_back", "cancelled"];

// Starts the automatic (Simple mode) Wi-Fi software switch on one device and waits for the end.
// Returns "" when it finished, otherwise a plain sentence for the user. Wi-Fi restarts briefly, so
// callers only run this after an explicit click.
export async function runWifiSwapJob(
  deviceID: string,
  target: string,
  onStep?: (step: string) => void,
): Promise<string> {
  const base = "/api/devices/" + deviceID + "/wifi-package-upgrades";
  const job = await apiJSON<WifiPackageUpgrade>(
    base,
    "POST",
    { auto: true, apply_now: true, acknowledge_wifi_restart: true, target },
    "Could not start the Wi-Fi software update",
  );
  let status: string = job.status,
    detail = job.detail;
  for (let t = 0; t < 400 && !FINAL.includes(status); t++) {
    await sleep(3000);
    const list = await apiJSON<WifiPackageUpgrade[]>(
      base,
      "GET",
      undefined,
      "Could not read the update progress",
    );
    const cur = list.find((j) => j.id === job.id);
    if (cur) {
      status = cur.status;
      detail = cur.detail;
      if (cur.step && onStep) onStep(cur.step);
    }
  }
  if (status === "done") return "";
  return (
    sentence(detail || "The update did not finish") + " The old software was kept or restored."
  );
}

// Makes sure a device message ends like a sentence, so two messages never run together.
export function sentence(t: string): string {
  const s = t.trim();
  return s && !/[.!?]$/.test(s) ? s + "." : s;
}
