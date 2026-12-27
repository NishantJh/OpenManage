import { LongJobProgress } from "./LongJob";
import { useState } from "react";
import { PackagePlus } from "lucide-react";
import { apiJSON } from "../api";
import type { Device } from "../types";
import { Button, Callout, Card, Field, Select, TextInput } from "./ui";

// Installs packages by name from the device's own software feed. The server checks the names,
// refuses anything that would change other installed packages, and needs the typed device name.
export default function FeedInstallCard({
  devices,
  deviceId,
  onDevice,
  onInstalled,
}: {
  devices: Device[];
  deviceId: string;
  // Set where the page has no device picker of its own.
  onDevice?: (id: string) => void;
  onInstalled: () => void;
}) {
  const [names, setNames] = useState(""),
    [typed, setTyped] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [done, setDone] = useState("");
  const device = devices.find((d) => d.id === deviceId);

  async function install() {
    if (!device) return;
    setBusy(true);
    setError("");
    setDone("");
    const base = "/api/devices/" + encodeURIComponent(device.id);
    try {
      const out = await apiJSON<{ installed: string[] }>(
        base + "/feed-packages/install",
        "POST",
        { packages: names, confirm_name: typed },
        "Could not install the packages",
      );
      setDone("Installed " + out.installed.join(", ") + " on " + device.name + ".");
      setNames("");
      setTyped("");
      // Store what the device has now. The install already succeeded if this read fails.
      await apiJSON(
        base + "/firmware-inventory",
        "POST",
        undefined,
        "Could not read the device",
      ).catch(() => {});
      onInstalled();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not install the packages");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card
      className="feed-install"
      icon={<PackagePlus size={16} aria-hidden="true" />}
      tone="blue"
      title="Install from the software feed"
      subtitle="Official packages, installed on the device now."
      action={
        onDevice && (
          <Select
            ariaLabel="Device to install on"
            value={deviceId}
            onChange={(id) => {
              setTyped("");
              setError("");
              setDone("");
              onDevice(id);
            }}
            disabled={!devices.length || busy}
            options={devices.map((d) => ({ value: d.id, label: d.name }))}
          />
        )
      }
    >
      <div className="upgrade-body">
        {error && <Callout tone="error">{error}</Callout>}
        {done && <Callout tone="ok">{done}</Callout>}
        {!device ? (
          <p className="empty-line">Enroll a device to install packages on it.</p>
        ) : (
          <>
            <div className="ui-controls-row">
              <Field label="Package names" help="Such as htop or luci-app-statistics.">
                <TextInput value={names} onChange={setNames} placeholder="htop" disabled={busy} />
              </Field>
              <Field label="Device name" help={"Type " + device.name + " to confirm."}>
                <TextInput
                  value={typed}
                  onChange={setTyped}
                  placeholder={device.name}
                  disabled={busy}
                />
              </Field>
            </div>
            <div className="tools">
              <Button
                variant="primary"
                busy={busy}
                disabled={!names.trim() || typed !== device.name}
                onClick={() => install()}
              >
                Install
              </Button>
            </div>
            <LongJobProgress kind="feed_install" target={device.id} active={busy} />
          </>
        )}
      </div>
    </Card>
  );
}
