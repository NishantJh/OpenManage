import { useState } from "react";
import { Select, TextInput } from "./ui";
import { COMMON_ZONES, normalizeTimezone } from "../timezone";

// City picker plus a free-text POSIX/UTC-offset field. Only typed input is converted to
// the POSIX string the device needs on blur; a stored POSIX value such as UTC-5:30 must
// keep its sign when the field is focused and left alone.
export default function TimezoneInput({
  value,
  onChange,
  disabled,
}: {
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
}) {
  const [typed, setTyped] = useState(false);
  const selected = COMMON_ZONES.find((z) => z.posix === value.trim())?.id ?? "";
  return (
    <div className="tz-input">
      <Select
        label="Pick a city"
        value={selected}
        disabled={disabled}
        onChange={(v) => {
          const zone = COMMON_ZONES.find((z) => z.id === v);
          if (zone) onChange(zone.posix);
        }}
        options={[
          { value: "", label: "Choose a common time zone…" },
          ...COMMON_ZONES.map((z) => ({ value: z.id, label: z.label })),
        ]}
      />
      <TextInput
        label="Time zone (city or UTC offset)"
        value={value}
        disabled={disabled}
        placeholder="e.g. UTC+5:30"
        onFocus={() => setTyped(false)}
        onBlur={() => {
          if (!typed) return;
          const next = normalizeTimezone(value);
          if (!next.error && next.value !== value) onChange(next.value);
          setTyped(false);
        }}
        onChange={(v) => {
          setTyped(true);
          onChange(v);
        }}
      />
    </div>
  );
}
