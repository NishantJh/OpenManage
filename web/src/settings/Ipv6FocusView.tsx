import { Globe, Route } from "lucide-react";
import type { DeviceSettings } from "../types";
import { Card, StatusPill, Table } from "../components/ui";
import FocusReadRow from "./FocusReadRow";
import { ipv6Summary } from "./ipv6Summary";

// IPv6 focus view (Internet > IPv6, Option C): the two prefixes at a glance, then the
// Expert settings table. The editable fields render below this view.
export default function Ipv6FocusView({
  settings,
  onReload,
  reloading,
  busy,
}: {
  settings: DeviceSettings;
  onReload: () => void | Promise<void>;
  reloading?: boolean;
  busy?: boolean;
}) {
  const v6 = ipv6Summary(settings);
  const delegated = v6.ip6prefix || (v6.wan6 ? "Assigned by provider" : "Not configured");
  const ula = v6.ula || "Not set";
  const wan6Name = v6.wan6 || "WAN6";

  return (
    <div className="ui-page-stack ipv6-focus">
      <FocusReadRow settings={settings} onReload={onReload} disabled={reloading || busy} />
      <div className="ui-grid-2 ipv6-prefix-grid">
        <Card
          className="ipv6-prefix-card"
          icon={<Globe size={17} aria-hidden="true" />}
          tone="indigo"
          title="Delegated prefix"
          subtitle={v6.wan6 ? `From the provider · ${v6.wan6}` : "From the provider"}
        >
          <div className="ipv6-prefix-value">{delegated}</div>
        </Card>
        <Card
          className="ipv6-prefix-card"
          icon={<Route size={17} aria-hidden="true" />}
          tone="violet"
          title="Local ULA prefix"
          subtitle="Private to this site"
        >
          <div className="ipv6-prefix-value">{ula}</div>
        </Card>
      </div>
      <Card
        className="ipv6-settings-card"
        icon={<Globe size={17} aria-hidden="true" />}
        tone="cyan"
        title="IPv6 settings"
        subtitle="Expert view of WAN6 and global options."
        action={<StatusPill tone="info">Expert only</StatusPill>}
      >
        <Table className="settings-focus-table">
          <thead>
            <tr>
              <th>Setting</th>
              <th>Value</th>
              <th>Where</th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <td>
                <b>Request address</b>
              </td>
              <td>{v6.reqaddress || "Automatic"}</td>
              <td className="muted">{wan6Name}</td>
            </tr>
            <tr>
              <td>
                <b>Request prefix</b>
              </td>
              <td>{v6.reqprefix || "Provider decides"}</td>
              <td className="muted">{wan6Name}</td>
            </tr>
            <tr>
              <td>
                <b>IPv6 private prefix (ULA)</b>
              </td>
              <td className="mono">{v6.ula || "Not set"}</td>
              <td className="muted">Globals</td>
            </tr>
          </tbody>
        </Table>
      </Card>
    </div>
  );
}
