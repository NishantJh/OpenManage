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
  onChange: (value: string) => void;
};

export function ChannelPickerView({
  band,
  value,
  disabled,
  simple,
  dfsUnlocked,
  dfsAllowed,
  onChange,
}: ChannelPickerProps) {
  if (!dfsUnlocked) return null;
  const choices = channelChoices(band);
  if (choices.length === 0) return null;
  const shown = choices.filter((c) => !c.dfs || dfsAllowed || !simple);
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
          const blocked = disabled || (dfs && !dfsAllowed);
          return (
            <Button
              key={key}
              size="sm"
              className={`ui-chip${value === key ? " on" : ""}${dfs ? " dfs" : ""}`}
              ariaPressed={value === key}
              ariaLabel={
                dfs ? `Channel ${channel}, radar check about 1 minute` : `Channel ${channel}`
              }
              title={
                dfs && !dfsAllowed
                  ? "Turn on Allow DFS channels in Wi-Fi > Channels to use this channel."
                  : undefined
              }
              disabled={blocked}
              onClick={() => onChange(key)}
            >
              {channel}
              {dfs && <span className="settings-channel-badge">radar</span>}
            </Button>
          );
        })}
      </div>
      {!dfsAllowed && !simple && (
        <small className="field-help">
          DFS channels are disabled. Turn on “Allow DFS channels” in Wi-Fi &gt; Channels to use
          them.
        </small>
      )}
      {dfsAllowed && (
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
