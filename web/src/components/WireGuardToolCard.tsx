import { LongJobProgress } from "./LongJob";
import { useEffect, useState } from "react";
import { Shield } from "lucide-react";
import { apiJSON } from "../api";
import type { DeviceStatusSnapshot } from "../types";
import { Button, Callout, Card, Field, TextInput } from "./ui";

// Settings > WireGuard: does this device have the WireGuard tools (package wireguard-tools)?
// Installing a package is an extra change, so the administrator types the device name first.
// The status read that answers the question is the same one as Status > Read now.
export default function WireGuardToolCard({
  deviceId,
  deviceName,
}: {
  deviceId: string;
  deviceName: string;
}) {
  const base = "/api/devices/" + encodeURIComponent(deviceId);
  const [wg, setWg] = useState<DeviceStatusSnapshot["wireguard"]>(undefined);
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let live = true;
    apiJSON<DeviceStatusSnapshot>(base + "/status", "GET", undefined, "Could not load status")
      .then((s) => live && setWg(s.wireguard))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [base]);

  async function check() {
    setBusy(true);
    setError("");
    try {
      const s = await apiJSON<DeviceStatusSnapshot>(
        base + "/status/read",
        "POST",
        undefined,
        "Could not read the device",
      );
      setWg(s.wireguard);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not read the device");
    } finally {
      setBusy(false);
    }
  }

  async function install() {
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        base + "/wireguard/install",
        "POST",
        { confirm_name: typed },
        "Could not install wireguard-tools",
      );
      setTyped("");
      await check();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not install wireguard-tools");
      setBusy(false);
    }
  }

  if (wg?.checked && wg.installed) return null;
  return (
    <Card
      icon={<Shield size={16} aria-hidden="true" />}
      tone="violet"
      title="WireGuard tools"
      subtitle="A tunnel needs the package wireguard-tools on the device."
    >
      {error && <Callout tone="error">{error}</Callout>}
      {!wg?.checked ? (
        <>
          <p>Check whether this device already has the tools.</p>
          <Button variant="secondary" onClick={() => check()} busy={busy}>
            Check this device
          </Button>
        </>
      ) : (
        <>
          <Callout tone="warn">
            wireguard-tools is not installed on this device. Installing adds one small package from
            the device's own software feed.
          </Callout>
          <Field label={`Type the device name (${deviceName}) to confirm`}>
            <TextInput value={typed} onChange={setTyped} disabled={busy} />
          </Field>
          <div className="tools">
            <Button
              variant="primary"
              onClick={() => install()}
              busy={busy}
              disabled={typed !== deviceName}
            >
              Install wireguard-tools
            </Button>
          </div>
          <LongJobProgress kind="wireguard_install" target={deviceId} active={busy} />
        </>
      )}
    </Card>
  );
}
