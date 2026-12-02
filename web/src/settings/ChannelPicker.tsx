import { channelChoices } from "../dfsChannels";
import { Button } from "../components/ui";

// ChannelPicker offers the common 5 GHz channels beside the free-text field. It only renders
// when the compile-time DFS gate is open (docs/handoffs/ext-dfs.md): while it is closed the
// settings tab is exactly as before. With the gate open, DFS channels appear only when the
// admin "Allow DFS channels" switch is on; otherwise Simple hides them and Expert shows them
// disabled with the reason.
export type ChannelPickerProps = {
  band: string;
  value: string;
  disabled: boolean;
  simple: boolean;
  dfsUnlocked: boolean;
  dfsAllowed: boolean;
  // Radar region from `iw reg get` (docs/dfs-india.md IN1). UNSET or unknown means the
  // country has no radar rules, so DFS channels cannot start.
  dfsRegion?: string;
  dfsNote?: string;
  onChange: (value: string) => void;
};

export function ChannelPickerView({
  band,
  value,
  disabled,
  simple,
  dfsUnlocked,
  dfsAllowed,
  dfsRegion = "",
  dfsNote = "",
  onChange,
}: ChannelPickerProps) {
  if (!dfsUnlocked) return null;
  const choices = channelChoices(band);
  if (choices.length === 0) return null;
  const noRules = dfsRegion === "UNSET" || dfsRegion === "unknown";
  const allow = dfsAllowed && !noRules;
  const shown = choices.filter((c) => !c.dfs || allow || !simple);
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
      {noRules && (
        <small className="field-help">
          {simple
            ? "DFS is not available with your country setting. A fix is planned."
            : reason + (dfsRegion === "UNSET" ? " The device reports DFS-UNSET." : "")}
        </small>
      )}
      {!noRules && !dfsAllowed && !simple && (
        <small className="field-help">
          DFS channels are disabled. Turn on “Allow DFS channels” in Wi-Fi &gt; Channels to use
          them.
        </small>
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
  return <ChannelPickerView {...props} />;
}
