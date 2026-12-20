import type { DeviceSettings } from "../types";
import { RefreshButton, shortTime } from "../components/ui";
import { sourceWords } from "../stateRefresh";

// Shared read line for the Internet focus views. The tab header already names the page, so
// these views show only when the device was last read and the Reload action.
export default function FocusReadRow({
  settings,
  onReload,
  disabled,
}: {
  settings: DeviceSettings;
  onReload: () => void | Promise<void>;
  disabled?: boolean;
}) {
  return (
    <div className="settings-read settings-focus-read">
      <small>
        Last read from the device {shortTime(settings.read_at)}
        {settings.read_source
          ? ` (${sourceWords(settings.read_source) || settings.read_source})`
          : ""}
      </small>
      <RefreshButton onRefresh={onReload} label="Reload" disabled={disabled} />
    </div>
  );
}
