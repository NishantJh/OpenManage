import { useEffect, useRef } from "react";
import { apiJSON } from "./api";

// A stored read this new is shown as it is, without asking the device again.
const FRESH_MS = 15_000;

const inFlight = new Map<string, Promise<unknown>>();

export function isFresh(readAt: string | undefined, now = Date.now()): boolean {
  if (!readAt || readAt.startsWith("0001")) return false;
  return now - Date.parse(readAt) < FRESH_MS;
}

// readDevice asks the device for a live read. A second caller while one is running gets the
// same answer, so a device never serves the same read twice at once.
export function readDevice<T>(path: string, failed: string): Promise<T> {
  let running = inFlight.get(path) as Promise<T> | undefined;
  if (!running) {
    running = apiJSON<T>(path, "POST", {}, failed).finally(() => inFlight.delete(path));
    inFlight.set(path, running);
  }
  return running;
}

// useReadOnOpen runs read once per key, after the stored copy has loaded (ready), unless that
// copy is fresh or the signed-in user may not read devices.
export function useReadOnOpen(
  key: string,
  ready: boolean,
  readAt: string | undefined,
  role: string,
  read: () => unknown,
) {
  const done = useRef("");
  useEffect(() => {
    if (!ready || role === "readonly" || done.current === key) return;
    done.current = key;
    if (!isFresh(readAt)) void read();
  });
}
