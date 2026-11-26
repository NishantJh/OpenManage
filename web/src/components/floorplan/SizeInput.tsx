import { useEffect, useState } from "react";
import { TextInput } from "../ui";
import { MAX_SIZE, MIN_SIZE } from "./geometry";
import { fromMetres, round1, toMetres } from "./units";
import type { Unit } from "./units";

// A length field in the chosen unit (the plan itself is in metres) that can be typed into freely
// (empty or half-typed values are kept as text) and only changes the plan once the text is a valid size.
export default function SizeInput({
  label,
  value,
  onCommit,
  unit,
  minM = MIN_SIZE,
  maxM = MAX_SIZE,
}: {
  label: string;
  value: number;
  onCommit: (v: number) => void;
  unit: Unit;
  minM?: number;
  maxM?: number;
}) {
  const show = (m: number) => String(round1(fromMetres(m, unit)));
  const [text, setText] = useState(show(value)),
    [focused, setFocused] = useState(false);
  useEffect(() => {
    if (!focused) setText(show(value));
  }, [value, focused, unit]);
  return (
    <TextInput
      ariaLabel={label}
      type="number"
      inputMode="decimal"
      min={round1(fromMetres(minM, unit))}
      max={round1(fromMetres(maxM, unit))}
      step={unit === "ft" ? 0.25 : 0.1}
      size="sm"
      value={text}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
      onChange={(v) => {
        setText(v);
        const n = Number(v),
          m = toMetres(n, unit);
        if (v !== "" && m >= minM - 1e-6 && m <= maxM + 1e-6) onCommit(m);
      }}
    />
  );
}
