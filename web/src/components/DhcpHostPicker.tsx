import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import { Callout } from "./ui";
import type { Device } from "../types";

// Shown on the Addresses page while no device is marked as the DHCP host. Lists the
// devices (routers first) with a switch, so the user never has to find the Role card
// inside a drift warning. Marking only changes where OpenManage reads names from.
export default function DhcpHostPicker({ onChanged }: { onChanged: () => void }) {
  const [devices, setDevices] = useState<Device[] | null>(null),
    [busy, setBusy] = useState(""),
    [error, setError] = useState("");
  useEffect(() => {
    let alive = true;
    apiJSON<Device[]>("/api/devices", "GET", undefined, "Could not load devices")
      .then((d) => alive && setDevices(d))
      .catch((e) => alive && setError(e instanceof Error ? e.message : "Could not load devices"));
    return () => {
      alive = false;
    };
  }, []);
  async function mark(d: Device) {
    setBusy(d.id);
    setError("");
    try {
      const next = await apiJSON<Device>(
        "/api/devices/" + d.id,
        "PATCH",
        { dhcp_host: !d.dhcp_host },
        "Could not save the DHCP host",
      );
      setDevices((cur) => (cur ?? []).map((x) => (x.id === next.id ? next : x)));
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the DHCP host");
    } finally {
      setBusy("");
    }
  }
  if (devices && devices.length === 0) return null;
  const sorted = [...(devices ?? [])].sort(
    (a, b) => Number(b.role === "router") - Number(a.role === "router"),
  );
  return (
    <Callout tone="info">
      <b>Which device hands out addresses (DHCP)?</b>
      <p style={{ margin: "6px 0" }}>
        Switch on the router that runs DHCP. Addresses, reservations and the address check start
        working. Nothing is changed on the device.
      </p>
      {sorted.map((d) => (
        <div key={d.id} style={{ display: "flex", alignItems: "center", gap: 10, margin: "6px 0" }}>
          <button
            type="button"
            role="switch"
            aria-checked={d.dhcp_host}
            aria-label={"DHCP host: " + d.name}
            className={"fp-switch" + (d.dhcp_host ? " on" : "")}
            disabled={busy === d.id}
            onClick={() => void mark(d)}
          >
            <span />
          </button>
          <span>
            {d.name}
            {d.role === "router" ? " (router)" : ""}
          </span>
        </div>
      ))}
      {error && <p className="health-error">{error}</p>}
    </Callout>
  );
}
