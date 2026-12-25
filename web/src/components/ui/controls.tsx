import { useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import type { KeyboardEvent, ReactNode } from "react";
import { ChevronDown, Eye, EyeOff, Search } from "lucide-react";
import { Button, Chevron, usePending } from "./kit";
import { chooseMenuPlacement, intersectBounds } from "./menuPosition";
import type { MenuAlign, MenuPlacement } from "./menuPosition";

export function Field({
  label,
  help,
  children,
  htmlFor,
}: {
  label: ReactNode;
  help?: ReactNode;
  children: ReactNode;
  htmlFor?: string;
}) {
  return (
    <label className="ui-field" htmlFor={htmlFor}>
      <span className="ui-field-label">{label}</span>
      {children}
      {help && <span className="ui-field-help">{help}</span>}
    </label>
  );
}

export function Select<T extends string>({
  value,
  onChange,
  options,
  label,
  help,
  size = "md",
  disabled = false,
  id,
  name,
  invalid = false,
  ariaDescribedBy,
  ariaLabel,
  title,
}: {
  value: T;
  onChange: (value: T) => void;
  options: { value: T; label: string; disabled?: boolean }[];
  label?: ReactNode;
  help?: ReactNode;
  size?: "sm" | "md";
  disabled?: boolean;
  id?: string;
  name?: string;
  invalid?: boolean;
  ariaDescribedBy?: string;
  ariaLabel?: string;
  title?: string;
}) {
  const auto = useId(),
    selectId = id ?? auto;
  const control = (
    <span className={`ui-select-wrap ui-select-${size}`}>
      <select
        id={selectId}
        name={name}
        className="ui-select"
        value={value}
        disabled={disabled}
        aria-invalid={invalid || undefined}
        aria-describedby={ariaDescribedBy}
        aria-label={label ? undefined : ariaLabel}
        title={title}
        onChange={(e) => onChange(e.target.value as T)}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value} disabled={o.disabled}>
            {o.label}
          </option>
        ))}
      </select>
      <ChevronDown aria-hidden="true" />
    </span>
  );
  return label ? (
    <Field label={label} help={help} htmlFor={selectId}>
      {control}
    </Field>
  ) : (
    control
  );
}

export function TextInput({
  value,
  onChange,
  type = "text",
  placeholder,
  label,
  help,
  size = "md",
  disabled = false,
  invalid = false,
  id,
  name,
  maxLength,
  autoComplete,
  ariaLabel,
  ariaDescribedBy,
  inputMode,
  min,
  max,
  step,
  minLength,
  required = false,
  pattern,
  autoFocus = false,
  readOnly = false,
  onKeyDown,
  onFocus,
  onBlur,
  dataRoom,
}: {
  value: string;
  onChange: (value: string) => void;
  type?: string;
  placeholder?: string;
  label?: ReactNode;
  help?: ReactNode;
  size?: "sm" | "md";
  disabled?: boolean;
  invalid?: boolean;
  id?: string;
  name?: string;
  maxLength?: number;
  autoComplete?: string;
  ariaLabel?: string;
  ariaDescribedBy?: string;
  inputMode?: "text" | "decimal" | "numeric" | "search" | "tel" | "url" | "email";
  min?: number;
  max?: number;
  step?: number;
  minLength?: number;
  required?: boolean;
  pattern?: string;
  autoFocus?: boolean;
  readOnly?: boolean;
  onKeyDown?: (e: KeyboardEvent<HTMLInputElement>) => void;
  onFocus?: () => void;
  onBlur?: () => void;
  dataRoom?: string;
}) {
  const auto = useId(),
    inputId = id ?? auto;
  // Every password field gets a show/hide eye so people can check what they typed.
  const isPassword = type === "password",
    [shown, setShown] = useState(false);
  const input = (
    <input
      id={inputId}
      name={name}
      className={`ui-input ui-input-${size}${isPassword ? " ui-input-pw" : ""}`}
      type={isPassword && shown ? "text" : type}
      value={value}
      placeholder={placeholder}
      disabled={disabled}
      aria-invalid={invalid || undefined}
      aria-label={label ? undefined : ariaLabel}
      aria-describedby={ariaDescribedBy}
      maxLength={maxLength}
      autoComplete={autoComplete}
      inputMode={inputMode}
      min={min}
      max={max}
      step={step}
      minLength={minLength}
      required={required}
      pattern={pattern}
      autoFocus={autoFocus}
      readOnly={readOnly}
      onKeyDown={onKeyDown}
      onFocus={onFocus}
      onBlur={onBlur}
      data-room={dataRoom}
      onChange={(e) => onChange(e.target.value)}
    />
  );
  const control = isPassword ? (
    <span className="ui-pw-wrap">
      {input}
      <button
        type="button"
        className="ui-pw-toggle"
        aria-label={shown ? "Hide password" : "Show password"}
        aria-pressed={shown}
        title={shown ? "Hide password" : "Show password"}
        disabled={disabled}
        onClick={() => setShown((v) => !v)}
      >
        {shown ? <EyeOff size={16} /> : <Eye size={16} />}
      </button>
    </span>
  ) : (
    input
  );
  return label ? (
    <Field label={label} help={help} htmlFor={inputId}>
      {control}
    </Field>
  ) : (
    control
  );
}

export function SearchInput({
  value,
  onChange,
  label = "Search",
  placeholder,
  ariaLabel = label,
}: {
  value: string;
  onChange: (value: string) => void;
  label?: string;
  placeholder?: string;
  ariaLabel?: string;
}) {
  return (
    <div className="ui-search">
      <Search size={15} aria-hidden="true" />
      <input
        className="ui-input ui-input-md"
        type="search"
        aria-label={ariaLabel}
        placeholder={placeholder ?? label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
    </div>
  );
}

export function Checkbox({
  checked,
  onChange,
  label,
  help,
  disabled = false,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: ReactNode;
  help?: ReactNode;
  disabled?: boolean;
}) {
  return (
    <label className="ui-check">
      <input
        type="checkbox"
        checked={checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
      />
      <span>
        <b>{label}</b>
        {help && <small>{help}</small>}
      </span>
    </label>
  );
}

export function TextArea({
  value,
  onChange,
  label,
  help,
  id: idProp,
  rows = 5,
  maxLength,
  placeholder,
  disabled = false,
  invalid = false,
  spellCheck,
  ariaLabel,
}: {
  value: string;
  onChange: (value: string) => void;
  label?: ReactNode;
  help?: ReactNode;
  id?: string;
  rows?: number;
  maxLength?: number;
  placeholder?: string;
  disabled?: boolean;
  invalid?: boolean;
  spellCheck?: boolean;
  ariaLabel?: string;
}) {
  const autoId = useId();
  const id = idProp ?? autoId;
  const control = (
    <textarea
      id={id}
      className={invalid ? "ui-input ui-textarea invalid" : "ui-input ui-textarea"}
      value={value}
      rows={rows}
      maxLength={maxLength}
      placeholder={placeholder}
      disabled={disabled}
      spellCheck={spellCheck}
      aria-invalid={invalid || undefined}
      aria-label={label ? undefined : ariaLabel}
      onChange={(e) => onChange(e.target.value)}
    />
  );
  if (!label && !help) return control;
  return (
    <span className="ui-field">
      {label && (
        <label className="ui-field-label" htmlFor={id}>
          {label}
        </label>
      )}
      {control}
      {help && <span className="ui-field-help">{help}</span>}
    </span>
  );
}

export function FileInput({
  label,
  accept,
  disabled = false,
  onFile,
}: {
  label: string;
  accept?: string;
  disabled?: boolean;
  onFile: (file: File | null) => void;
}) {
  const ref = useRef<HTMLInputElement>(null);
  return (
    <span className="ui-file">
      <input
        ref={ref}
        type="file"
        accept={accept}
        disabled={disabled}
        tabIndex={-1}
        aria-hidden="true"
        onChange={(e) => {
          const f = e.target.files?.[0] ?? null;
          e.target.value = "";
          onFile(f);
        }}
      />
      <Button variant="secondary" disabled={disabled} onClick={() => ref.current?.click()}>
        {label}
      </Button>
    </span>
  );
}

export function Segmented<T extends string>({
  value,
  onChange,
  options,
  label,
}: {
  value: T;
  onChange: (value: T) => void;
  options: { value: T; label: string }[];
  label: string;
}) {
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  function move(e: KeyboardEvent<HTMLElement>, index: number) {
    if (e.altKey || e.ctrlKey || e.metaKey) return;
    let next = -1;
    if (e.key === "ArrowRight" || e.key === "ArrowDown") next = (index + 1) % options.length;
    else if (e.key === "ArrowLeft" || e.key === "ArrowUp")
      next = (index - 1 + options.length) % options.length;
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = options.length - 1;
    if (next < 0) return;
    e.preventDefault();
    onChange(options[next].value);
    refs.current[next]?.focus();
  }
  return (
    <div className="ui-segment" role="radiogroup" aria-label={label}>
      {options.map((o, i) => (
        <button
          key={o.value}
          ref={(el) => {
            refs.current[i] = el;
          }}
          type="button"
          role="radio"
          aria-checked={o.value === value}
          tabIndex={o.value === value ? 0 : -1}
          className={o.value === value ? "on" : ""}
          onClick={() => onChange(o.value)}
          onKeyDown={(e) => move(e, i)}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

export function Menu({
  label,
  icon,
  items,
  className = "",
  ariaLabel,
  footer,
  align = "end",
}: {
  label: ReactNode;
  icon?: ReactNode;
  className?: string;
  ariaLabel?: string;
  footer?: ReactNode;
  align?: MenuAlign;
  /** Return the promise of the work: the menu button spins until it ends. */
  items: { label: string; onSelect: () => unknown; danger?: boolean; disabled?: boolean }[];
}) {
  const [open, setOpen] = useState(false);
  const [pending, track] = usePending();
  const [placement, setPlacement] = useState<MenuPlacement>({ align, side: "bottom", shiftX: 0 });
  const wrap = useRef<HTMLSpanElement>(null),
    trigger = useRef<HTMLButtonElement>(null),
    pop = useRef<HTMLSpanElement>(null),
    itemRefs = useRef<(HTMLButtonElement | null)[]>([]);
  useLayoutEffect(() => {
    if (!open) {
      setPlacement({ align, side: "bottom", shiftX: 0 });
      return;
    }
    const measure = () => {
      const t = trigger.current;
      const p = pop.current;
      if (!t || !p) return;
      const margin = 12;
      let bounds = {
        left: margin,
        top: margin,
        right: window.innerWidth - margin,
        bottom: window.innerHeight - margin,
      };
      for (
        let el = wrap.current?.parentElement ?? null;
        el && el !== document.body;
        el = el.parentElement
      ) {
        const cs = getComputedStyle(el);
        if (cs.overflowX !== "visible" || cs.overflowY !== "visible") {
          const r = el.getBoundingClientRect();
          bounds = intersectBounds(bounds, {
            left: cs.overflowX !== "visible" ? r.left : bounds.left,
            right: cs.overflowX !== "visible" ? r.right : bounds.right,
            top: cs.overflowY !== "visible" ? r.top : bounds.top,
            bottom: cs.overflowY !== "visible" ? r.bottom : bounds.bottom,
          });
        }
      }
      const next = chooseMenuPlacement({
        trigger: t.getBoundingClientRect(),
        panel: { width: p.offsetWidth, height: p.offsetHeight },
        bounds,
        preferredAlign: align,
      });
      if (next.shiftX) p.style.setProperty("--ui-menu-shift", `${next.shiftX}px`);
      else p.style.removeProperty("--ui-menu-shift");
      setPlacement((prev) =>
        prev.align === next.align && prev.side === next.side && prev.shiftX === next.shiftX
          ? prev
          : next,
      );
    };
    measure();
    window.addEventListener("resize", measure);
    window.addEventListener("scroll", measure, true);
    return () => {
      window.removeEventListener("resize", measure);
      window.removeEventListener("scroll", measure, true);
    };
  }, [open, align]);
  useEffect(() => {
    if (!open) return;
    itemRefs.current.find((el) => el && !el.disabled)?.focus();
    const onDown = (e: PointerEvent) => {
      if (!wrap.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopImmediatePropagation();
        setOpen(false);
        trigger.current?.focus();
      }
    };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey, true);
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey, true);
    };
  }, [open]);
  function move(e: KeyboardEvent<HTMLElement>, index: number) {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp" && e.key !== "Home" && e.key !== "End") return;
    e.preventDefault();
    const enabled = items.map((item, i) => (item.disabled ? -1 : i)).filter((i) => i >= 0);
    if (!enabled.length) return;
    const at = enabled.indexOf(index);
    const next =
      e.key === "Home"
        ? enabled[0]
        : e.key === "End"
          ? enabled[enabled.length - 1]
          : enabled[(at + (e.key === "ArrowDown" ? 1 : -1) + enabled.length) % enabled.length];
    itemRefs.current[next]?.focus();
  }
  return (
    <span className={"ui-menu " + className} ref={wrap}>
      <Button
        buttonRef={trigger}
        variant="secondary"
        size="sm"
        icon={pending ? undefined : icon}
        busy={pending && !open}
        ariaLabel={ariaLabel}
        ariaExpanded={open}
        ariaHasPopup={items.length > 0 ? "menu" : undefined}
        onClick={() => setOpen((v) => !v)}
      >
        {label}
        {label ? <Chevron size="sm" /> : null}
      </Button>
      {open && (
        <span
          ref={pop}
          className="ui-menu-pop"
          data-align={placement.align}
          data-side={placement.side}
        >
          {items.length > 0 && (
            <span role="menu">
              {items.map((item, i) => (
                <button
                  key={item.label}
                  ref={(el) => {
                    itemRefs.current[i] = el;
                  }}
                  type="button"
                  role="menuitem"
                  tabIndex={-1}
                  disabled={item.disabled || pending}
                  className={item.danger ? "danger" : ""}
                  onClick={(e) => {
                    setOpen(false);
                    track(e, item.onSelect);
                  }}
                  onKeyDown={(e) => move(e, i)}
                >
                  {item.label}
                </button>
              ))}
            </span>
          )}
          {footer && <span className="ui-menu-footer">{footer}</span>}
        </span>
      )}
    </span>
  );
}

export type RadioChoiceOption<T extends string> = {
  value: T;
  title: ReactNode;
  description?: ReactNode;
  badge?: ReactNode;
  disabled?: boolean;
};

export function RadioChoiceGroup<T extends string>({
  legend,
  name,
  value,
  onChange,
  options,
  disabled = false,
}: {
  legend: ReactNode;
  name?: string;
  value: T;
  onChange: (value: T) => void;
  options: RadioChoiceOption<T>[];
  disabled?: boolean;
}) {
  const autoName = useId();
  const groupName = name ?? autoName;
  return (
    <fieldset className="ui-choice-group">
      <legend className="ui-choice-legend">{legend}</legend>
      <div className="ui-choice-list">
        {options.map((o) => (
          <label key={o.value} className="ui-choice-card">
            <input
              type="radio"
              name={groupName}
              value={o.value}
              checked={o.value === value}
              disabled={disabled || o.disabled}
              onChange={() => onChange(o.value)}
            />
            <span className="ui-choice-body">
              <span className="ui-choice-title">{o.title}</span>
              {o.description && <span className="ui-choice-meta">{o.description}</span>}
            </span>
            {o.badge && <span className="ui-choice-badge">{o.badge}</span>}
          </label>
        ))}
      </div>
    </fieldset>
  );
}
