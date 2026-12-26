import { useId } from "react";

type Option<T extends string> = { value: T; label: string };

// A named color dot per choice. Native radios give arrow keys and screen reader support.
export function SwatchPicker<T extends string>({
  label,
  help,
  value,
  options,
  onChange,
}: {
  label: string;
  help?: string;
  value: T;
  options: readonly Option<T>[];
  onChange: (next: T) => void;
}) {
  const name = useId();
  return (
    <fieldset className="ui-swatches">
      <legend>{label}</legend>
      <div className="ui-swatch-row">
        {options.map((o) => (
          <label key={o.value} className="ui-swatch">
            <input
              type="radio"
              name={name}
              value={o.value}
              checked={o.value === value}
              onChange={() => onChange(o.value)}
            />
            <span className="ui-swatch-dot" data-swatch={o.value} aria-hidden="true" />
            {o.label}
          </label>
        ))}
      </div>
      {help && <p className="field-help">{help}</p>}
    </fieldset>
  );
}
