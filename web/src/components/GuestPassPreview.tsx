import { useCallback, useEffect, useState } from "react";
import { KeyRound, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import { Button, Callout, StatusPill, useConfirm, Loading } from "./ui";
import { can } from "../permissions";
import type { GuestPassChange, GuestPassNetwork, GuestPassPreview as Preview } from "../types";

export type GuestPassDevice = { id: string; name: string };

export type GuestPassReadyTarget = {
  deviceId: string;
  deviceName: string;
  section: string;
  ssid: string;
  network: string;
};

type DevicePreview = {
  device: GuestPassDevice;
  preview: Preview | null;
  error: string;
};

type GroupedGuestPass = {
  key: string;
  ssid: string;
  network: string;
  bands: string[];
  sections: GuestPassNetwork[];
  available: boolean;
  unavailableReason: string;
  enabled: boolean;
  changes: GuestPassChange[];
};

function groupPassNetworks(networks: GuestPassNetwork[]): GroupedGuestPass[] {
  const byKey = new Map<string, GroupedGuestPass>();
  for (const n of networks) {
    const key = `${n.ssid}\0${n.network}`;
    let g = byKey.get(key);
    if (!g) {
      g = {
        key,
        ssid: n.ssid,
        network: n.network,
        bands: [],
        sections: [],
        available: true,
        unavailableReason: "",
        enabled: true,
        changes: [],
      };
      byKey.set(key, g);
    }
    g.sections.push(n);
    if (n.band && !g.bands.includes(n.band)) {
      g.bands.push(n.band);
    }
    if (!n.available) {
      g.available = false;
      if (!g.unavailableReason && n.unavailable_reason) {
        g.unavailableReason = n.unavailable_reason;
      }
    }
    if (!n.enabled) {
      g.enabled = false;
    }
  }
  for (const g of byKey.values()) {
    const seen = new Set<string>();
    for (const s of g.sections) {
      for (const c of s.changes) {
        const sig = `${c.option}\0${c.old_value}\0${c.new_value}`;
        if (!seen.has(sig)) {
          seen.add(sig);
          g.changes.push(c);
        }
      }
    }
  }
  return Array.from(byKey.values());
}

// Setup & readiness view for temporary guest passes across every device carrying the guest Wi-Fi:
// live check, one-click hostapd-utils install, and one-click enable (WPA2-PSK + key file).
export default function GuestPassPreview({
  devices,
  refreshKey = 0,
  onReadyTargets,
  onEnabled,
}: {
  devices: GuestPassDevice[];
  refreshKey?: number;
  onReadyTargets?: (targets: GuestPassReadyTarget[]) => void;
  onEnabled?: () => void;
}) {
  const [rows, setRows] = useState<DevicePreview[] | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [installing, setInstalling] = useState(false);
  const [enabling, setEnabling] = useState("");
  const [progress, setProgress] = useState("");
  const [actionError, setActionError] = useState("");
  const [actionDone, setActionDone] = useState("");
  const [tick, setTick] = useState(0);
  const { confirm, dialog } = useConfirm();
  const isAdmin = can("install_guest_hostapd_utils");
  const canEnable = can("enable_guest_pass");
  const deviceKey = devices.map((d) => d.id).join(",");

  const loadAll = useCallback(async () => {
    if (devices.length === 0) {
      setRows([]);
      onReadyTargets?.([]);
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
    const ready: GuestPassReadyTarget[] = [];
    for (const r of results) {
      if (!r.preview || r.preview.needs_hostapd_utils) continue;
      const seenSsid = new Set<string>();
      for (const n of r.preview.networks) {
        if (!n.available || !n.enabled) continue;
        const k = `${n.ssid}\0${n.network}`;
        if (seenSsid.has(k)) continue;
        seenSsid.add(k);
        ready.push({
          deviceId: r.device.id,
          deviceName: r.device.name,
          section: n.section,
          ssid: n.ssid,
          network: n.network,
        });
      }
    }
    onReadyTargets?.(ready);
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
    setActionError("");
    try {
      await apiJSON("/api/network-state/refresh", "POST", undefined, "Could not refresh devices");
      setTick((t) => t + 1);
    } catch (e) {
      setActionError(e instanceof Error ? e.message : "Could not refresh devices");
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
    setActionError("");
    setActionDone("");
    const failed: string[] = [];
    for (let i = 0; i < missing.length; i++) {
      const d = missing[i];
      setProgress(`Installing hostapd-utils on ${d.name} (${i + 1}/${missing.length})…`);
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
    setProgress("");
    if (failed.length > 0) {
      setActionError(failed.join(" · "));
    } else {
      setActionDone(`Installed hostapd-utils on ${names}.`);
    }
    setTick((t) => t + 1);
  }

  async function enableForGroup(group: GroupedGuestPass) {
    if (!rows) return;
    const targets = rows
      .filter(
        (r) =>
          r.preview &&
          r.preview.networks.some(
            (n) =>
              n.ssid === group.ssid && n.network === group.network && n.available && !n.enabled,
          ),
      )
      .map((r) => r.device);
    if (targets.length === 0) return;
    const names = targets.map((d) => d.name).join(", ");
    const ok = await confirm({
      title: `Enable temporary passes on ${group.ssid || "this guest Wi-Fi"}?`,
      body: `Switches ${group.ssid || "this guest Wi-Fi"} to WPA2-PSK with a key file on ${names}. The network name and password never change; the guest radio reloads once.`,
      confirmLabel:
        targets.length === 1
          ? "Enable temporary passes"
          : `Enable on all ${targets.length} devices`,
    });
    if (!ok) return;
    setEnabling(group.key);
    setActionError("");
    setActionDone("");
    const failed: string[] = [];
    for (let i = 0; i < targets.length; i++) {
      const d = targets[i];
      setProgress(`Enabling temporary passes on ${d.name} (${i + 1}/${targets.length})…`);
      try {
        await apiJSON(
          "/api/devices/" + encodeURIComponent(d.id) + "/guest-pass/enable",
          "POST",
          { ssid: group.ssid },
          `Could not enable temporary passes on ${d.name}`,
        );
      } catch (e) {
        failed.push(`${d.name}: ${e instanceof Error ? e.message : "enable failed"}`);
      }
    }
    setEnabling("");
    setProgress("");
    if (failed.length > 0) {
      setActionError(failed.join(" · "));
    } else {
      setActionDone(`Temporary passes are now enabled for ${group.ssid || "the guest Wi-Fi"}.`);
      onEnabled?.();
    }
    setTick((t) => t + 1);
  }

  if (!rows)
    return (
      <small>
        <Loading />
      </small>
    );

  const primary = rows.find((r) => r.preview && r.preview.networks.length > 0) ?? rows[0];
  const groups = groupPassNetworks(primary?.preview?.networks ?? []);
  const missingUtils = rows.filter((r) => r.preview?.needs_hostapd_utils).map((r) => r.device);
  const firstError = rows.find((r) => r.error)?.error;
  const allReady =
    groups.length > 0 && missingUtils.length === 0 && groups.every((g) => g.available && g.enabled);
  const busy = refreshing || installing || enabling !== "";

  return (
    <div className="guest-pass-preview">
      <div className="roaming-head">
        <h3>
          <KeyRound size={14} /> {allReady ? "Guest pass keys" : "Guest pass setup"}
          {allReady && <StatusPill tone="ok">Ready</StatusPill>}
        </h3>
        <Button
          busy={refreshing}
          variant="secondary"
          size="sm"
          disabled={busy}
          onClick={() => checkLive()}
        >
          <RefreshCw size={13} className={refreshing ? "spin" : ""} />{" "}
          {refreshing ? "Checking…" : "Check live"}
        </Button>
      </div>
      {!allReady && (
        <small>
          Temporary visitor keys need the guest network on WPA2-PSK with a key file. The network
          name and password never change. Switching reloads the guest radio, so guests may reconnect
          once.
        </small>
      )}
      {firstError && <Callout tone="error">{firstError}</Callout>}
      {actionError && <Callout tone="error">{actionError}</Callout>}
      {actionDone && <Callout tone="ok">{actionDone}</Callout>}
      {progress && <Callout tone="info">{progress}</Callout>}
      {primary?.preview?.note && groups.length === 0 && (
        <Callout tone="info">{primary.preview.note}</Callout>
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
                disabled={busy}
                onClick={() => installMissing(missingUtils)}
              >
                {missingUtils.length === 1
                  ? `Install on ${missingUtils[0].name}`
                  : `Install on all ${missingUtils.length} devices`}
              </Button>
            </div>
          )}
        </Callout>
      )}
      {!allReady &&
        groups.map((g) => {
          const bandNote = g.bands.length > 0 ? ` · ${g.bands.join(", ")}` : "";
          return (
            <div className="roaming-network" key={g.key}>
              <div className="roaming-head">
                <div>
                  <b>{g.ssid || "(no name)"}</b>
                  <small>
                    {" "}
                    {g.network}
                    {bandNote}
                  </small>
                </div>
                {g.available && g.enabled && <StatusPill tone="ok">Ready</StatusPill>}
              </div>
              {!g.available ? (
                <Callout tone="info">{g.unavailableReason}</Callout>
              ) : g.enabled ? (
                <p className="muted">Already set up for temporary passes.</p>
              ) : (
                <>
                  <ul>
                    {g.changes.map((c) => (
                      <li key={c.option}>
                        {c.label}: <code>{c.old_value || "not set"}</code> →{" "}
                        <code>{c.new_value}</code>
                      </li>
                    ))}
                  </ul>
                  {canEnable && missingUtils.length === 0 && (
                    <div className="ui-inline-actions">
                      <Button
                        variant="primary"
                        size="sm"
                        busy={enabling === g.key}
                        disabled={busy}
                        onClick={() => enableForGroup(g)}
                      >
                        Enable temporary passes
                      </Button>
                    </div>
                  )}
                </>
              )}
            </div>
          );
        })}
      {dialog}
    </div>
  );
}
