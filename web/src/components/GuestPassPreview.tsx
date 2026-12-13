import { useCallback, useEffect, useState } from "react";
import { KeyRound, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import { Button, Callout, useConfirm } from "./ui";
import { can } from "../permissions";
import type { GuestPassPreview as Preview } from "../types";

export type GuestPassDevice = { id: string; name: string };

type DevicePreview = {
  device: GuestPassDevice;
  preview: Preview | null;
  error: string;
};

// Preview of the guest-pass-key switch (E3b) across every device carrying the guest Wi-Fi,
// with a live check and one-click typed hostapd-utils install across all missing devices.
export default function GuestPassPreview({
  devices,
  refreshKey = 0,
}: {
  devices: GuestPassDevice[];
  refreshKey?: number;
}) {
  const [rows, setRows] = useState<DevicePreview[] | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [installing, setInstalling] = useState(false);
  const [installProgress, setInstallProgress] = useState("");
  const [installError, setInstallError] = useState("");
  const [installDone, setInstallDone] = useState("");
  const [tick, setTick] = useState(0);
  const { confirm, dialog } = useConfirm();
  const isAdmin = can("install_guest_hostapd_utils");
  const deviceKey = devices.map((d) => d.id).join(",");

  const loadAll = useCallback(async () => {
    if (devices.length === 0) {
      setRows([]);
      return;
    }
    const results = await Promise.all(
      devices.map(async (device): Promise<DevicePreview> => {
        try {
          const preview = await apiJSON<Preview>(
            "/api/devices/" + encodeURIComponent(device.id) + "/guest-pass",
            "GET",
            undefined,
            "Could not load guest pass keys",
          );
          return { device, preview, error: "" };
        } catch (e) {
          return {
            device,
            preview: null,
            error: e instanceof Error ? e.message : "Could not load guest pass keys",
          };
        }
      }),
    );
    setRows(results);
  }, [deviceKey]);

  useEffect(() => {
    let live = true;
    setRows(null);
    void loadAll().then(() => {
      if (!live) return;
    });
    return () => {
      live = false;
    };
  }, [loadAll, refreshKey, tick]);

  async function checkLive() {
    setRefreshing(true);
    setInstallError("");
    try {
      await apiJSON("/api/network-state/refresh", "POST", undefined, "Could not refresh devices");
      setTick((t) => t + 1);
    } catch (e) {
      setInstallError(e instanceof Error ? e.message : "Could not refresh devices");
    } finally {
      setRefreshing(false);
    }
  }

  async function installMissing(missing: GuestPassDevice[]) {
    if (missing.length === 0) return;
    const names = missing.map((d) => d.name).join(", ");
    const ok = await confirm({
      title: `Install hostapd-utils on ${missing.length === 1 ? missing[0].name : `all ${missing.length} devices`}?`,
      body: `Installs the small official OpenWrt package hostapd-utils on ${names}. Wi-Fi is not restarted.`,
      confirmLabel: missing.length === 1 ? "Install" : `Install on ${missing.length} devices`,
    });
    if (!ok) return;
    setInstalling(true);
    setInstallError("");
    setInstallDone("");
    const failed: string[] = [];
    for (let i = 0; i < missing.length; i++) {
      const d = missing[i];
      setInstallProgress(`Installing hostapd-utils on ${d.name} (${i + 1}/${missing.length})…`);
      try {
        await apiJSON(
          "/api/devices/" + encodeURIComponent(d.id) + "/guest-pass/install-utils",
          "POST",
          undefined,
          `Could not install hostapd-utils on ${d.name}`,
        );
      } catch (e) {
        failed.push(`${d.name}: ${e instanceof Error ? e.message : "install failed"}`);
      }
    }
    setInstalling(false);
    setInstallProgress("");
    if (failed.length > 0) {
      setInstallError(failed.join(" · "));
    } else {
      setInstallDone(`Installed hostapd-utils on ${names}.`);
    }
    setTick((t) => t + 1);
  }

  if (!rows) return <small>Loading…</small>;

  const primary = rows.find((r) => r.preview && r.preview.networks.length > 0) ?? rows[0];
  const missingUtils = rows.filter((r) => r.preview?.needs_hostapd_utils).map((r) => r.device);
  const firstError = rows.find((r) => r.error)?.error;

  return (
    <div className="guest-pass-preview">
      <div className="roaming-head">
        <h3>
          <KeyRound size={14} /> Guest pass keys (preview)
        </h3>
        <Button
          variant="secondary"
          size="sm"
          disabled={refreshing || installing}
          onClick={() => void checkLive()}
        >
          <RefreshCw size={13} className={refreshing ? "spin" : ""} />{" "}
          {refreshing ? "Checking…" : "Check live"}
        </Button>
      </div>
      <small>
        Temporary visitor keys need the guest network on WPA2-PSK with a key file. The network name
        and password never change. Switching reloads the guest radio, so guests may reconnect once.
      </small>
      {firstError && <Callout tone="error">{firstError}</Callout>}
      {installError && <Callout tone="error">{installError}</Callout>}
      {installDone && <Callout tone="ok">{installDone}</Callout>}
      {installProgress && <Callout tone="info">{installProgress}</Callout>}
      {primary?.preview?.note && primary.preview.networks.length === 0 && (
        <div className="notice">{primary.preview.note}</div>
      )}
      {missingUtils.length > 0 && (
        <Callout tone="info">
          <span>
            Guest passes need the small add-on <code>hostapd-utils</code> on{" "}
            {missingUtils.map((d) => d.name).join(", ")}.
          </span>
          {isAdmin && (
            <div className="ui-inline-actions">
              <Button
                variant="primary"
                size="sm"
                busy={installing}
                disabled={installing || refreshing}
                onClick={() => void installMissing(missingUtils)}
              >
                {missingUtils.length === 1
                  ? `Install on ${missingUtils[0].name}`
                  : `Install on all ${missingUtils.length} devices`}
              </Button>
            </div>
          )}
        </Callout>
      )}
      {primary?.preview?.networks.map((n) => (
        <div className="roaming-network" key={n.section}>
          <div className="roaming-head">
            <b>{n.ssid || "(no name)"}</b>
            <small>{n.network}</small>
          </div>
          {!n.available ? (
            <div className="notice">{n.unavailable_reason}</div>
          ) : n.enabled ? (
            <div className="notice">Already set up for pass keys.</div>
          ) : (
            <ul>
              {n.changes.map((c) => (
                <li key={c.option}>
                  {c.label}: <code>{c.old_value || "not set"}</code> → <code>{c.new_value}</code>
                </li>
              ))}
            </ul>
          )}
        </div>
      ))}
      {dialog}
    </div>
  );
}
