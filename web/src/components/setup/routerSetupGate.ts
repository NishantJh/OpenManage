import { useEffect, useState } from "react";
import { apiJSON } from "../../api";
import type { DeviceSettingsSchema, Role } from "../../types";

export const ROUTER_SETUP_GATE_FIELD = "network.globals.packet_steering";

const gateCache = new Map<string, boolean>();
const inFlight = new Map<string, Promise<boolean>>();

function searchKey(): string {
  return typeof location !== "undefined" ? location.search : "";
}

export function resetRouterSetupGateCache() {
  gateCache.clear();
  inFlight.clear();
}

export function hasRouterSetupGate(schema?: DeviceSettingsSchema | null): boolean {
  if (!schema?.pages) return false;
  return schema.pages.some((page) =>
    (page.fields ?? []).some((field) => field.key === ROUTER_SETUP_GATE_FIELD),
  );
}

export function loadRouterSetupGate(): Promise<boolean> {
  const key = searchKey();
  if (gateCache.has(key)) return Promise.resolve(gateCache.get(key) === true);
  const pending = inFlight.get(key);
  if (pending) return pending;
  const req = apiJSON<DeviceSettingsSchema>(
    "/api/config-schema",
    "GET",
    undefined,
    "Could not check router setup availability",
  )
    .then((schema) => {
      const unlocked = hasRouterSetupGate(schema);
      gateCache.set(key, unlocked);
      return unlocked;
    })
    .catch(() => {
      gateCache.set(key, false);
      return false;
    })
    .finally(() => {
      inFlight.delete(key);
    });
  inFlight.set(key, req);
  return req;
}

export function useRouterSetupUnlocked(role: Role, override?: boolean): boolean {
  const key = searchKey();
  const [unlocked, setUnlocked] = useState<boolean>(() => {
    if (override !== undefined) return role === "admin" && override;
    if (role !== "admin") return false;
    return gateCache.get(key) === true;
  });

  useEffect(() => {
    if (override !== undefined) {
      setUnlocked(role === "admin" && override);
      return;
    }
    if (role !== "admin") {
      setUnlocked(false);
      return;
    }
    let alive = true;
    void loadRouterSetupGate().then((next) => {
      if (alive) setUnlocked(next);
    });
    return () => {
      alive = false;
    };
  }, [role, override, key]);

  return unlocked;
}
