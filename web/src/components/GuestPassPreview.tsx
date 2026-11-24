import { useEffect, useState } from "react";
import { KeyRound } from "lucide-react";
import { apiJSON } from "../api";
import { Button } from "./ui";
import { navigate } from "../nav";
import type { GuestPassPreview as Preview } from "../types";

// Preview of the guest-pass-key switch (E3b). Read-only: shows what would change on the
// device's guest network. Applying arrives with the create-key step after a lab test.
export default function GuestPassPreview({ deviceID }: { deviceID: string }) {
  const [data, setData] = useState<Preview | null>(null),
    [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    setData(null);
    setError("");
    apiJSON<Preview>(
      "/api/devices/" + encodeURIComponent(deviceID) + "/guest-pass",
      "GET",
      undefined,
      "Could not load guest pass keys",
    )
      .then((d) => {
        if (live) setData(d);
      })
      .catch((e) => {
        if (live) setError(e instanceof Error ? e.message : "Could not load guest pass keys");
      });
    return () => {
      live = false;
    };
  }, [deviceID]);
  if (error) return <div className="error">{error}</div>;
  if (!data) return <small>Loading...</small>;
  return (
    <div className="guest-pass-preview">
      <h3>
        <KeyRound size={14} /> Guest pass keys (preview)
      </h3>
      <small>
        Temporary visitor keys need the guest network on WPA2-PSK with a key file. The network name
        and password never change. Switching reloads the guest radio, so guests may reconnect once.
        Nothing is applied yet: this only shows the plan.
      </small>
      {data.note && <div className="notice">{data.note}</div>}
      {data.needs_hostapd_utils && (
        <div className="notice">
          {data.hostapd_utils_note}{" "}
          <Button variant="secondary" size="sm" onClick={() => navigate("/firmware/packages")}>
            Open Extra packages
          </Button>
        </div>
      )}
      {data.networks.map((n) => (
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
    </div>
  );
}
