import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { apiJSON } from "../api";
import { can } from "../permissions";
import type { MonitoringSettings } from "../types";
import { Callout, FeatureOff } from "./ui";

export type TrackingKind = "checks" | "client" | "usage" | "sites";

const KINDS: Record<
  TrackingKind,
  {
    field:
      "enabled" | "client_tracking_enabled" | "usage_tracking_enabled" | "site_history_enabled";
    title: string;
    does: string;
    needs: string;
  }
> = {
  checks: {
    field: "enabled",
    title: "Automatic device checks are off",
    does: "Checks your devices on a schedule, so a device going offline is noticed. Devices are only read, never changed.",
    needs: "Needs an added device.",
  },
  client: {
    field: "client_tracking_enabled",
    title: "Client tracking is off",
    does: "Lists the phones and laptops on your Wi-Fi and which access point each uses. Access points are only read, never changed.",
    needs: "Needs an added access point.",
  },
  usage: {
    field: "usage_tracking_enabled",
    title: "Usage tracking is off",
    does: "Counts traffic per port and per Wi-Fi device, kept for 30 days. Devices are only read, never changed.",
    needs: "Needs an added device. Numbers appear after two readings, 5 minutes apart.",
  },
  sites: {
    field: "site_history_enabled",
    title: "Site history is off",
    does: "Keeps a 14-day list of the main website names each device asked your router for. It stays on this server.",
    needs: "Needs DNS logging on the router.",
  },
};

// Reads whether a tracking switch is on. null means not known (loading or the read failed),
// so callers never claim "off" for something that may be on.
export function useTracking(kind: TrackingKind): [boolean | null, () => void] {
  const [on, setOn] = useState<boolean | null>(null);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    let live = true;
    apiJSON<MonitoringSettings>("/api/monitoring/settings", "GET")
      .then((s) => {
        const v = s[KINDS[kind].field];
        if (live) setOn(typeof v === "boolean" ? v : null);
      })
      .catch(() => {
        if (live) setOn(null);
      });
    return () => {
      live = false;
    };
  }, [kind, tick]);
  return [on, () => setTick((t) => t + 1)];
}

export const turnOnTracking = (kind: TrackingKind) =>
  turnOnMonitoring({ [KINDS[kind].field]: true });

// Turns monitoring switches on, keeping every other setting as it is.
export async function turnOnMonitoring(patch: Partial<MonitoringSettings>) {
  const cur = await apiJSON<MonitoringSettings>(
    "/api/monitoring/settings",
    "GET",
    undefined,
    "Could not read settings",
  );
  await apiJSON(
    "/api/monitoring/settings",
    "PUT",
    { enabled: cur.enabled, interval_seconds: cur.interval_seconds, ...patch },
    "Could not turn it on",
  );
}

// The off card for a tracking switch, with the switch itself.
export default function TrackingOff({
  kind,
  onOn,
  children,
}: {
  kind: TrackingKind;
  onOn: () => void;
  children?: ReactNode;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const k = KINDS[kind];
  const admin = can("update_monitoring_settings");
  async function turnOn() {
    setBusy(true);
    setError("");
    try {
      await turnOnTracking(kind);
      onOn();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not turn it on");
    } finally {
      setBusy(false);
    }
  }
  return (
    <FeatureOff
      title={k.title}
      does={k.does}
      needs={admin ? k.needs : "Ask an administrator to turn it on."}
      turnOn={admin && { busy, onClick: () => void turnOn() }}
    >
      {children}
      {error && <Callout tone="error">{error}</Callout>}
    </FeatureOff>
  );
}
