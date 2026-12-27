import { LongJobProgress } from "./LongJob";
import { useState } from "react";
import { PackagePlus } from "lucide-react";
import { apiJSON } from "../api";
import type { DeviceSettings } from "../types";
import { Button, Callout, Card, Field, TextInput } from "./ui";

// Pages whose settings only exist once an extra package is on the device. The page key is all
// the server needs: it picks the package itself, from a fixed list.
export const SETTINGS_PACKAGE_PAGES: Record<string, { what: string; config: string }> = {
  upnp: { what: "the UPnP service (miniupnpd)", config: "upnpd" },
  ddns: { what: "the Dynamic DNS scripts (ddns-scripts)", config: "ddns" },
  mwan3: { what: "the internet backup tool (mwan3)", config: "mwan3" },
};

// SettingsPackageCard tells the plain reason a page has no values ("this device does not have
// the package") and offers the install. Installing is an extra change, so the administrator
// types the device name first. Other roles see the reason only.
export default function SettingsPackageCard({
  page,
  deviceId,
  deviceName,
  isAdmin,
  onInstalled,
  title,
  className,
}: {
  page: string;
  deviceId: string;
  deviceName: string;
  isAdmin: boolean;
  onInstalled: () => void;
  title?: string;
  className?: string;
}) {
  const info = SETTINGS_PACKAGE_PAGES[page];
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  if (!info) return null;

  async function install() {
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        "/api/devices/" + encodeURIComponent(deviceId) + "/settings-packages/install",
        "POST",
        { page, confirm_name: typed },
        "Could not install the package",
      );
      setTyped("");
      onInstalled();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not install the package");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card
      className={className}
      icon={<PackagePlus size={16} aria-hidden="true" />}
      tone="violet"
      title={title ?? "Not installed on this device"}
      subtitle={`These settings need ${info.what}, which this device does not have yet.`}
    >
      {error && <Callout tone="error">{error}</Callout>}
      {isAdmin ? (
        <>
          <Callout tone="warn">
            Installing adds a small package from the device's own software feed. Nothing else
            changes, and it stays off until you turn it on here.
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
              Install
            </Button>
          </div>
          <LongJobProgress kind="settings_package" target={deviceId} active={busy} />
        </>
      ) : (
        <p>An administrator can install it.</p>
      )}
    </Card>
  );
}

// Pages for features only the device that connects to the internet can use.
export const ROUTER_ONLY_PAGES = new Set(["upnp", "ddns", "wireguard", "mwan3"]);

// looksLikeRouter reads the device's own config: it has an internet-side network (wan) or a
// firewall zone that masquerades. The stored role can be wrong (a new device starts as an
// access point), so the config decides when it says "router".
export function looksLikeRouter(
  role: string | undefined,
  settings: DeviceSettings | null | undefined,
): boolean {
  if (role === "router") return true;
  const ifaces = settings?.packages?.network?.sections ?? [];
  if (ifaces.some((s) => s.type === "interface" && s.name === "wan")) return true;
  const zones = settings?.packages?.firewall?.sections ?? [];
  return zones.some(
    (s) => s.type === "zone" && s.options.some((o) => o.name === "masq" && o.value === "1"),
  );
}
