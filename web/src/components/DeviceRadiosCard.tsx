import { useCallback, useEffect, useRef, useState } from "react";
import { Antenna, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { DeviceSettings, Role, WifiClient } from "../types";
import { clientsOnBand, deviceRadios } from "./deviceRadios";
import { Button, Callout, Card, StatusPill, Loading } from "./ui";

// Wi-Fi radios on the device Overview, from the stored wireless configuration (the same read the
// Settings tab uses). No device is contacted, so an offline device still shows its last radios.
export default function DeviceRadiosCard({
  deviceId,
  clients,
  role,
}: {
  deviceId: string;
  clients: WifiClient[];
  role: Role;
}) {
  const [settings, setSettings] = useState<DeviceSettings | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const autoRead = useRef(false);

  // Reads the device's settings into the store (the same read as the Refresh on other pages).
  const readFromDevice = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + encodeURIComponent(deviceId) + "/refresh",
        "POST",
        undefined,
        "Could not read the Wi-Fi settings from the device",
      );
      setSettings(
        await apiJSON<DeviceSettings>(
          "/api/devices/" + encodeURIComponent(deviceId) + "/settings",
          "GET",
          undefined,
          "Could not read the stored Wi-Fi radios",
        ),
      );
    } catch (e) {
      setError(
        e instanceof Error ? e.message : "Could not read the Wi-Fi settings from the device",
      );
    } finally {
      setLoading(false);
    }
  }, [deviceId]);

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      setSettings(
        await apiJSON<DeviceSettings>(
          "/api/devices/" + encodeURIComponent(deviceId) + "/settings",
          "GET",
          undefined,
          "Could not read the stored Wi-Fi radios",
        ),
      );
    } catch (e) {
      // Nothing stored yet (a device just added): read it from the device once, no click needed.
      if ((e as { status?: number }).status === 404 && !autoRead.current) {
        autoRead.current = true;
        await readFromDevice();
        return;
      }
      setError(e instanceof Error ? e.message : "Could not read the stored Wi-Fi radios");
    } finally {
      setLoading(false);
    }
  }, [deviceId, readFromDevice]);

  useEffect(() => {
    autoRead.current = false;
  }, [deviceId]);

  useEffect(() => {
    if (role === "admin") void load();
  }, [load, role]);

  if (role !== "admin") return null;
  const radios = deviceRadios(settings);
  return (
    <Card
      icon={<Antenna size={16} />}
      tone="violet"
      title="Wi-Fi radios"
      subtitle="Band, channel and width, from the stored settings."
      action={
        <Button
          size="sm"
          variant="ghost"
          icon={<RefreshCw size={14} />}
          disabled={loading}
          onClick={() => readFromDevice()}
        >
          {error ? "Retry" : "Refresh"}
        </Button>
      }
    >
      {error && <Callout tone="warn" title={error} />}
      {!error && loading && (
        <p className="muted">
          <Loading label="Reading the stored radios…" />
        </p>
      )}
      {!error && !loading && radios.length === 0 && (
        <p className="muted">No Wi-Fi radios are stored for this device.</p>
      )}
      {!error && !loading && radios.length > 0 && (
        <div className="ui-radio-list">
          {radios.map((radio) => {
            const count = clientsOnBand(clients, radio.bandLabel);
            return (
              <div className="ui-radio-row" key={radio.key}>
                <div className="ui-radio-head">
                  <b>{radio.bandLabel}</b>
                  <StatusPill tone={radio.enabled ? "ok" : "mute"} dot={false}>
                    {radio.enabled ? "On" : "Off"}
                  </StatusPill>
                </div>
                <small className="ui-radio-meta">
                  Channel {radio.channel}
                  {radio.width ? " · " + radio.width + " MHz" : ""} · {count}{" "}
                  {count === 1 ? "client" : "clients"}
                </small>
              </div>
            );
          })}
        </div>
      )}
    </Card>
  );
}
