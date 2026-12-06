import type { ReactNode } from "react";
import type { SettingField } from "../types";
import TimezoneInput from "../components/TimezoneInput";
import { Select, TextInput } from "../components/ui";
import { boolOptionLabels, niceLabel, niceValue } from "./settingsHelpers";
import ChannelPicker from "./ChannelPicker";

export default function SettingInput({
  field,
  value,
  disabled,
  onChange,
  inputId,
  describedBy,
  band = "",
  simple = false,
  dfsUnlocked = false,
  dfsAllowed = false,
  dfsRegion = "",
  dfsNote = "",
  rulesSlot,
  onAllowDfs,
  allowDfsBusy = false,
  onRecheckDfs,
}: {
  field: SettingField;
  value: string;
  disabled: boolean;
  onChange: (value: string) => void;
  inputId?: string;
  describedBy?: string;
  band?: string;
  simple?: boolean;
  dfsUnlocked?: boolean;
  dfsAllowed?: boolean;
  dfsRegion?: string;
  dfsNote?: string;
  rulesSlot?: ReactNode;
  onAllowDfs?: () => void;
  allowDfsBusy?: boolean;
  onRecheckDfs?: () => void;
}) {
  if (field.key === "system.timezone")
    return <TimezoneInput value={value} onChange={onChange} disabled={disabled} />;
  if (field.kind === "enum") {
    const options = field.options ?? [];
    return (
      <Select
        ariaLabel={niceLabel(field.label)}
        id={inputId}
        ariaDescribedBy={describedBy}
        value={value}
        disabled={disabled}
        onChange={onChange}
        options={[
          ...(options.includes(value)
            ? []
            : [
                {
                  value,
                  label: value ? niceValue(field.option, value) + " (current)" : "Choose a value",
                  disabled: !value,
                },
              ]),
          ...options.map((option) => ({ value: option, label: niceValue(field.option, option) })),
        ]}
      />
    );
  }
  if (field.kind === "bool") {
    const labels = boolOptionLabels(field.option);
    return (
      <Select
        ariaLabel={niceLabel(field.label)}
        id={inputId}
        ariaDescribedBy={describedBy}
        value={value}
        disabled={disabled}
        onChange={onChange}
        options={[
          ...(["0", "1"].includes(value) ? [] : [{ value, label: "Not set", disabled: true }]),
          ...labels,
        ]}
      />
    );
  }
  if (field.kind === "list")
    return (
      <textarea
        id={inputId}
        aria-label={niceLabel(field.label)}
        aria-describedby={describedBy}
        rows={3}
        maxLength={1024}
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
      />
    );
  const input = (
    <TextInput
      ariaLabel={niceLabel(field.label)}
      id={inputId}
      ariaDescribedBy={describedBy}
      type={field.kind === "int" ? "number" : "text"}
      inputMode={field.kind === "ipv4" ? "decimal" : undefined}
      min={field.min}
      max={field.max}
      step={field.kind === "int" ? 1 : undefined}
      maxLength={1024}
      value={value}
      disabled={disabled}
      onChange={onChange}
    />
  );
  if (field.config === "wireless" && field.option === "channel")
    return (
      <>
        {input}
        <ChannelPicker
          band={band}
          value={value}
          disabled={disabled}
          simple={simple}
          dfsUnlocked={dfsUnlocked}
          dfsAllowed={dfsAllowed}
          dfsRegion={dfsRegion}
          dfsNote={dfsNote}
          rulesSlot={rulesSlot}
          onAllowDfs={onAllowDfs}
          allowDfsBusy={allowDfsBusy}
          onRecheckDfs={onRecheckDfs}
          onChange={onChange}
        />
      </>
    );
  return input;
}
