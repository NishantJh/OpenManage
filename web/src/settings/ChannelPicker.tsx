import type { ReactNode } from "react";
import { channelChoices } from "../dfsChannels";
import { Button } from "../components/ui";
import { usePlain } from "../useUIPrefs";

// ChannelPicker offers the common 5 GHz channels beside the free-text field. It only renders
// when the compile-time DFS gate is open (docs/handoffs/ext-dfs.md): while it is closed the
// settings tab is exactly as before. With the gate open, DFS channels appear only when the
// admin "Allow DFS channels" switch is on; otherwise Simple hides them and Expert shows them
// disabled with the reason.
export type ChannelPickerProps = {
  band: string;
  value: string;
  disabled: boolean;
  dfsUnlocked: boolean;
  dfsAllowed: boolean;
  // Radar region from `iw reg get` (docs/dfs-india.md IN1). UNSET or unknown means the
  // country has no radar rules, so DFS channels cannot start.
  dfsRegion?: string;
  dfsNote?: string;
  // Shown under a radio with no radar rules: the fix card, or why DFS is off and how to share a
  // solution (components/DfsRulesCard).
  rulesSlot?: ReactNode;
  // Turns on the admin "Allow DFS channels" switch. Offered as a button when it is off.
  onAllowDfs?: () => void;
  allowDfsBusy?: boolean;
  // Reads the radar rules again. Offered when they could not be read (not when the country has none).
  onRecheckDfs?: () => void;
  onChange: (value: string) => void;
  // Plain wording, and DFS channels hidden until they can be used. False shows the technical view.
  plain?: boolean;
};

export function ChannelPickerView({
  plain = true,
  band,
  value,
  disabled,
  dfsUnlocked,
  dfsAllowed,
  dfsRegion = "",
  dfsNote = "",
  rulesSlot,
  onAllowDfs,
  allowDfsBusy = false,
  onRecheckDfs,
  onChange,
}: ChannelPickerProps) {
  if (!dfsUnlocked) return null;
  const choices = channelChoices(band);
  if (choices.length === 0) return null;
  const noRules = dfsRegion === "UNSET" || dfsRegion === "unknown";
  const allow = dfsAllowed && !noRules;
  const needsSwitch = !noRules && !dfsAllowed;
  const shown = choices.filter((c) => !c.dfs || allow || !plain);
  const reason = noRules
    ? dfsNote ||
      (dfsRegion === "UNSET"
        ? "This device's country has no radar rules in its regulatory database, so DFS channels cannot be used."
        : "OpenManage could not read this device's radar rules, so DFS channels cannot be used.")
    : "Turn on Allow DFS channels in Wi-Fi > Channels to use this channel.";
  return (
    <div className="settings-channel-picker">
      <span className="settings-channel-picker-label">Common channels</span>
      <div className="settings-channel-chips" role="group" aria-label="Common channels">
        <Button
          size="sm"
          className={`ui-chip${value === "auto" ? " on" : ""}`}
          ariaPressed={value === "auto"}
          disabled={disabled}
          onClick={() => onChange("auto")}
        >
          Auto
        </Button>
        {shown.map(({ channel, dfs }) => {
          const key = String(channel);
          const blocked = disabled || (dfs && !allow);
          return (
            <Button
              key={key}
              size="sm"
              className={`ui-chip${value === key ? " on" : ""}${dfs ? " dfs" : ""}`}
              ariaPressed={value === key}
              ariaLabel={
                dfs ? `Channel ${channel}, radar check about 1 minute` : `Channel ${channel}`
              }
              title={dfs && !allow ? reason : undefined}
              disabled={blocked}
              onClick={() => onChange(key)}
            >
              {channel}
              {dfs && <span className="settings-channel-badge">radar</span>}
            </Button>
          );
        })}
      </div>
      {noRules && !rulesSlot && (
        <small className="field-help">
          {plain
            ? dfsRegion === "UNSET"
              ? "DFS is not available with your country setting."
              : "OpenManage could not read this device's radar rules, so DFS channels are off. Check that the device is online, then check again."
            : reason + (dfsRegion === "UNSET" ? " The device reports DFS-UNSET." : "")}
        </small>
      )}
      {dfsRegion === "unknown" && onRecheckDfs && (
        <Button size="sm" variant="secondary" onClick={onRecheckDfs}>
          Check again
        </Button>
      )}
      {noRules && rulesSlot}
      {needsSwitch && (
        <div className="settings-dfs-prompt">
          <small className="field-help">
            DFS channels (marked “radar”) are switched off. They give more room and less
            interference, but the radio stays silent for about a minute while it checks for radar.
          </small>
          {onAllowDfs && (
            <Button size="sm" variant="primary" busy={allowDfsBusy} onClick={onAllowDfs}>
              Turn on DFS channels
            </Button>
          )}
        </div>
      )}
      {!noRules && dfsAllowed && (
        <small className="field-help">
          Channels marked “radar” stay silent for about a minute while they check for radar. The
          device refuses a channel it reports unavailable.
        </small>
      )}
    </div>
  );
}

export default function ChannelPicker(props: ChannelPickerProps) {
  return <ChannelPickerView plain={usePlain()} {...props} />;
}
