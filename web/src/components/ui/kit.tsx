import { Fragment, useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import type { MouseEvent, ReactNode, Ref } from "react";
import { ChevronDown, RefreshCw } from "lucide-react";
import { useDialog } from "./dialog";
import { readDevicesNow } from "../../stateRefresh";
import { focusAttr, focusIdFromURL } from "../../focus";
import { DeviceArt, artKind } from "./DeviceArt";
import type { DeviceArtState } from "./DeviceArt";
import { Illustration } from "./Illustration";
import type { IllustrationName } from "./Illustration";

let lastClick = 0;
if (typeof document !== "undefined")
  document.addEventListener("click", () => (lastClick = Date.now()), true);

const isThenable = (v: unknown): v is PromiseLike<unknown> =>
  typeof (v as PromiseLike<unknown> | null | undefined)?.then === "function";

// One polite live region tells screen readers what a busy control is doing.
let live: HTMLElement | null = null;
function announce(text: string) {
  if (!live?.isConnected) {
    live = document.createElement("div");
    live.className = "sr-only";
    live.setAttribute("aria-live", "polite");
    document.body.append(live);
  }
  live.textContent = text.trim();
}

/** The one "still working" line: spinner plus plain words. Use it for every wait that is
 *  not a button (Button shows its own). The words end with "…". */
export function Loading({
  label = "Loading…",
  className = "",
}: {
  label?: ReactNode;
  className?: string;
}) {
  return (
    <span className={`ui-loading${className ? " " + className : ""}`} role="status">
      <span className="ui-spinner" aria-hidden="true" />
      <span>{label}</span>
    </span>
  );
}

export type Tone =
  | "blue"
  | "green"
  | "amber"
  | "red"
  | "violet"
  | "teal"
  | "gray"
  | "indigo"
  | "cyan"
  | "pink"
  | "orange"
  | "slate";
export type StatusTone = "ok" | "warn" | "bad" | "info" | "mute";

/** The one dropdown/fold-out arrow: a chevron in a small round chip that turns when open.
 *  Open state comes from `open`, or from an ancestor with aria-expanded="true" / details[open]. */
export function Chevron({
  open,
  size = "md",
  up = false,
}: {
  open?: boolean;
  size?: "sm" | "md";
  /** Points up while closed (a bottom sheet that opens upward). */
  up?: boolean;
}) {
  return (
    <span
      className={`ui-chev ui-chev-${size}${up ? " ui-chev-up" : ""}${open ? " is-open" : ""}`}
      aria-hidden="true"
    >
      <ChevronDown strokeWidth={2.75} />
    </span>
  );
}

function toneClass(prefix: string, tone: Tone | StatusTone) {
  return `${prefix}-${tone}`;
}

// Follows the promise a click returns: one run at a time, and `pending` once it is slow
// enough to show (fast work shows nothing, so the control does not flicker).
export function usePending() {
  const running = useRef(false);
  const [pending, setPending] = useState(false);
  function track(e: { preventDefault: () => void }, start: () => unknown) {
    if (running.current) return e.preventDefault();
    const work = start();
    if (!isThenable(work)) return;
    running.current = true;
    const show = setTimeout(() => setPending(true), 150);
    const done = () => {
      clearTimeout(show);
      running.current = false;
      setPending(false);
    };
    void work.then(done, (err) => {
      done();
      throw err;
    });
  }
  return [pending, track] as const;
}

export function Button({
  children,
  variant = "secondary",
  size = "md",
  icon,
  busy = false,
  disabled = false,
  title,
  onClick,
  className = "",
  type = "button",
  ariaExpanded,
  ariaHasPopup,
  ariaLabel,
  ariaPressed,
  ariaCurrent,
  active = false,
  mobileOnly = false,
  id,
  linkTone = "primary",
  buttonRef,
}: {
  children?: ReactNode;
  variant?: "primary" | "secondary" | "ghost" | "danger" | "link" | "nav" | "icon" | "tile";
  size?: "md" | "sm";
  icon?: ReactNode;
  busy?: boolean;
  disabled?: boolean;
  title?: string;
  /** Return the promise of the work to get a spinner and a double-send block for free. */
  onClick?: () => unknown;
  className?: string;
  type?: "button" | "submit";
  ariaExpanded?: boolean;
  ariaHasPopup?: "menu" | "dialog";
  ariaLabel?: string;
  ariaPressed?: boolean;
  ariaCurrent?: "page" | "step" | "location" | "date" | "time" | "true";
  active?: boolean;
  mobileOnly?: boolean;
  id?: string;
  linkTone?: "inherit" | "primary";
  buttonRef?: Ref<HTMLButtonElement>;
}) {
  const [pending, track] = usePending();
  const waiting = busy || pending;
  const own = useRef<HTMLButtonElement | null>(null);
  const width = useRef(0);
  const setRef = useCallback(
    (el: HTMLButtonElement | null) => {
      own.current = el;
      if (typeof buttonRef === "function") buttonRef(el);
      else if (buttonRef) buttonRef.current = el;
    },
    [buttonRef],
  );
  // A button never shrinks when its label changes to the waiting words.
  useLayoutEffect(() => {
    const el = own.current;
    if (!el) return;
    if (!waiting) {
      el.style.minWidth = "";
      width.current = el.offsetWidth;
      return;
    }
    if (width.current) el.style.minWidth = width.current + "px";
    announce(el.textContent || el.getAttribute("aria-label") || "");
  }, [waiting, children]);
  const click = (e: MouseEvent) =>
    track(e, () => (onClick as ((e: MouseEvent) => unknown) | undefined)?.(e));
  return (
    <button
      ref={setRef}
      id={id}
      type={type}
      className={`ui-btn ui-btn-${variant}${variant === "link" && linkTone === "primary" ? " ui-btn-link-primary" : ""}${size === "sm" ? " ui-btn-sm" : ""}${active ? " active" : ""}${mobileOnly ? " ui-btn-mobile-only" : ""}${className ? " " + className : ""}`}
      title={title}
      onClick={click}
      disabled={disabled || busy}
      // Not `disabled`: a dialog opened by this click hands focus back here.
      aria-disabled={pending || undefined}
      aria-busy={waiting || undefined}
      aria-expanded={ariaExpanded}
      aria-haspopup={ariaHasPopup}
      aria-label={ariaLabel}
      aria-pressed={ariaPressed}
      aria-current={ariaCurrent}
    >
      {icon}
      {waiting && <span className="ui-spinner" aria-hidden="true" />}
      {children}
    </button>
  );
}

export function Card({
  icon,
  title,
  subtitle,
  action,
  tone = "blue",
  children,
  className = "",
  focusId,
  collapsible,
}: {
  icon?: ReactNode;
  title: ReactNode;
  subtitle?: ReactNode;
  action?: ReactNode;
  tone?: Tone;
  children: ReactNode;
  className?: string;
  focusId?: string;
  /** Optional choices the user may not want to make now: the card starts folded to its
   *  header (title, one-line subtitle, chevron chip) and remembers the user's choice on
   *  this browser under `id`. */
  collapsible?: { id: string; defaultOpen?: boolean };
}) {
  const bodyId = useId();
  const [open, setOpen] = useState(() => {
    if (!collapsible) return true;
    // A deep link (?focus=<id>) to this card opens it, so the target is not folded away.
    if (focusId && focusIdFromURL() === focusId) return true;
    try {
      const v = localStorage.getItem("om_card_" + collapsible.id);
      if (v === "1" || v === "0") return v === "1";
    } catch {
      // storage blocked: fall back to the default
    }
    return collapsible.defaultOpen ?? false;
  });
  function toggle() {
    const next = !open;
    setOpen(next);
    if (!collapsible) return;
    try {
      localStorage.setItem("om_card_" + collapsible.id, next ? "1" : "0");
    } catch {
      // not remembered; still toggles
    }
  }
  const head = (
    <>
      {icon && <span className={`ui-tile ${toneClass("ui-tile", tone)}`}>{icon}</span>}
      <div className="ui-card-title">
        <h2>{title}</h2>
        {subtitle && <p>{subtitle}</p>}
      </div>
    </>
  );
  return (
    <section
      className={`ui-card${collapsible ? " ui-card-collapsible" : ""}${collapsible && !open ? " is-folded" : ""}${className ? " " + className : ""}`}
      {...focusAttr(focusId)}
    >
      {collapsible ? (
        <header className="ui-card-head">
          <button
            type="button"
            className="ui-card-fold"
            aria-expanded={open}
            aria-controls={open ? bodyId : undefined}
            onClick={toggle}
          >
            {head}
            <Chevron open={open} />
          </button>
          {action && open && <div className="ui-card-action">{action}</div>}
        </header>
      ) : (
        <header className="ui-card-head">
          {head}
          {action && <div className="ui-card-action">{action}</div>}
        </header>
      )}
      {open && (
        <div className="ui-card-body" id={collapsible ? bodyId : undefined}>
          {children}
        </div>
      )}
    </section>
  );
}

export function PageHeader({
  icon,
  title,
  subtitle,
  actions,
  tone = "blue",
}: {
  icon?: ReactNode;
  title: ReactNode;
  subtitle?: ReactNode;
  actions?: ReactNode;
  tone?: Tone;
}) {
  return (
    <div className="ui-page-head">
      {icon && <span className={`ui-tile ui-tile-lg ${toneClass("ui-tile", tone)}`}>{icon}</span>}
      <div className="ui-page-title">
        <h1>{title}</h1>
        {subtitle && <p>{subtitle}</p>}
      </div>
      {actions && <div className="ui-page-actions">{actions}</div>}
    </div>
  );
}

export function KpiTile({
  label,
  value,
  icon,
  tone = "blue",
  footer,
  badge,
  hero = false,
  compact = false,
}: {
  label: ReactNode;
  value: ReactNode;
  icon?: ReactNode;
  tone?: Tone;
  footer?: ReactNode;
  /** A status pill beside the label (a grade). */
  badge?: ReactNode;
  hero?: boolean;
  compact?: boolean;
}) {
  return (
    <div className={`ui-kpi${hero ? " ui-kpi-hero" : ""}${compact ? " ui-kpi-compact" : ""}`}>
      <div className="ui-kpi-top">
        <span className="ui-kpi-label">{label}</span>
        {badge}
        {icon && <span className={`ui-tile ${toneClass("ui-tile", tone)}`}>{icon}</span>}
      </div>
      <div className="ui-kpi-value num">{value}</div>
      {footer && <div className="ui-kpi-foot">{footer}</div>}
    </div>
  );
}

export function StatusPill({
  tone,
  children,
  dot = true,
}: {
  tone: StatusTone;
  children: ReactNode;
  dot?: boolean;
}) {
  return (
    <span className={`ui-pill ${toneClass("ui-pill", tone)}`}>
      {dot && <i aria-hidden="true" />}
      {children}
    </span>
  );
}

export function Toggle({
  label,
  checked,
  onChange,
  disabled = false,
  stateText,
}: {
  label: ReactNode;
  checked: boolean;
  onChange: (next: boolean) => unknown;
  disabled?: boolean;
  stateText?: ReactNode;
}) {
  const [pending, track] = usePending();
  return (
    <div className={`ui-switch${checked ? " on" : ""}${disabled ? " disabled" : ""}`}>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={typeof label === "string" ? label : undefined}
        disabled={disabled}
        onClick={(e) => track(e, () => onChange(!checked))}
        aria-busy={pending || undefined}
      >
        <span />
      </button>
      {pending && <span className="ui-spinner" aria-hidden="true" />}
      <span className="ui-switch-text">
        <b>{label}</b>
        {stateText && <small>{stateText}</small>}
      </span>
    </div>
  );
}

export function Tabs<T extends string>({
  items,
  value,
  onChange,
  label,
}: {
  items: {
    key: T;
    label: string;
    icon?: ReactNode;
    count?: number;
    href?: string;
    /** The feature behind this tab is not set up. */
    off?: boolean;
  }[];
  value: T;
  onChange: (key: T) => void;
  label?: string;
}) {
  return (
    <div className="ui-tabs" role="tablist" aria-label={label}>
      {items.map((item) => {
        const content = (
          <>
            {item.icon}
            {item.label}
            {item.count !== undefined && <span className="ui-tab-count">{item.count}</span>}
            {item.off && <span className="ui-tab-off">Off</span>}
          </>
        );
        return item.href ? (
          <a
            key={item.key}
            href={item.href}
            role="tab"
            aria-selected={item.key === value}
            aria-current={item.key === value ? "page" : undefined}
            className={item.key === value ? "on" : ""}
            onClick={(e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
              e.preventDefault();
              onChange(item.key);
            }}
          >
            {content}
          </a>
        ) : (
          <button
            key={item.key}
            type="button"
            role="tab"
            aria-selected={item.key === value}
            className={item.key === value ? "on" : ""}
            onClick={() => onChange(item.key)}
          >
            {content}
          </button>
        );
      })}
    </div>
  );
}

export function Chips<T extends string>({
  items,
  value,
  onChange,
}: {
  items: { key: T; label: string; count?: number }[];
  value: T;
  onChange: (key: T) => void;
}) {
  return (
    <div className="ui-chips">
      {items.map((item) => (
        <button
          key={item.key}
          type="button"
          className={`ui-chip${item.key === value ? " on" : ""}`}
          aria-pressed={item.key === value}
          onClick={() => onChange(item.key)}
        >
          {item.label}
          {item.count !== undefined && <span className="ui-chip-count">{item.count}</span>}
        </button>
      ))}
    </div>
  );
}

export function ListRow({
  icon,
  title,
  subtitle,
  action,
  tone = "blue",
}: {
  icon?: ReactNode;
  title: ReactNode;
  subtitle?: ReactNode;
  action?: ReactNode;
  tone?: Tone;
}) {
  return (
    <div className="ui-list-row">
      {icon && <span className={`ui-tile ${toneClass("ui-tile", tone)}`}>{icon}</span>}
      <div className="ui-list-grow">
        <b>{title}</b>
        {subtitle && <small>{subtitle}</small>}
      </div>
      {action}
    </div>
  );
}

export function ActivityFeed({
  items,
}: {
  items: {
    id: string | number;
    icon?: ReactNode;
    avatar?: ReactNode;
    text: ReactNode;
    time: ReactNode;
    tone?: string;
    action?: ReactNode;
  }[];
}) {
  return (
    <div className="ui-feed">
      {items.map((item) => (
        <div className={"ui-feed-row" + (item.tone ? " tone-" + item.tone : "")} key={item.id}>
          <span className="ui-feed-avatar">{item.avatar ?? item.icon}</span>
          <div>
            <p>{item.text}</p>
            <small>{item.time}</small>
          </div>
          {item.action}
        </div>
      ))}
    </div>
  );
}

export function Stepper({
  steps,
}: {
  steps: { label: string; state: "done" | "current" | "next" }[];
}) {
  return (
    <ol className="ui-steps">
      {steps.map((step, i) => (
        <li key={step.label} className={`ui-step ${step.state}`}>
          <span className="ui-step-dot">{step.state === "done" ? "✓" : i + 1}</span>
          <span>{step.label}</span>
        </li>
      ))}
    </ol>
  );
}

export function Disclosure({
  title,
  icon,
  count,
  children,
  open = false,
  onToggle,
  className = "",
  plain = false,
}: {
  title: ReactNode;
  icon?: ReactNode;
  count?: number;
  children: ReactNode;
  open?: boolean;
  onToggle?: (open: boolean) => void;
  className?: string;
  plain?: boolean;
}) {
  return (
    <details
      className={
        "ui-disclosure" + (plain ? " ui-disclosure-plain" : "") + (className ? " " + className : "")
      }
      open={open}
      onToggle={
        onToggle ? (e) => onToggle((e.currentTarget as HTMLDetailsElement).open) : undefined
      }
    >
      <summary>
        {icon}
        <span>{title}</span>
        {count !== undefined && <span className="ui-disclosure-count">{count}</span>}
        <span className="ui-disclosure-action">
          <Chevron />
        </span>
      </summary>
      <div className="ui-disclosure-body">{children}</div>
    </details>
  );
}

export function Callout({
  tone = "info",
  title,
  icon,
  children,
  className = "",
  focusId,
}: {
  tone?: "info" | "warn" | "error" | "ok";
  title?: ReactNode;
  icon?: ReactNode;
  children?: ReactNode;
  className?: string;
  focusId?: string;
}) {
  // An error that answers a click must be seen: bring it into view if it is off screen.
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (tone === "error" && Date.now() - lastClick < 30000)
      ref.current?.scrollIntoView?.({ block: "nearest" });
  }, [tone]);
  return (
    <div
      ref={ref}
      className={`ui-callout ui-callout-${tone}${className ? " " + className : ""}`}
      {...focusAttr(focusId)}
      role={tone === "error" ? "alert" : tone === "ok" ? "status" : undefined}
    >
      {icon && <span className="ui-callout-icon">{icon}</span>}
      <div>
        {title && <b className="ui-callout-title">{title}</b>}
        {children}
      </div>
    </div>
  );
}

export function EmptyState({
  icon,
  picture,
  title,
  action,
  tone = "blue",
}: {
  icon?: ReactNode;
  // One picture or one icon, never both. Pictures use the theme tokens and are hidden from
  // assistive tech; the sentence carries the meaning.
  picture?: IllustrationName;
  title: ReactNode;
  action?: ReactNode;
  tone?: Tone;
}) {
  return (
    <div className="ui-empty">
      {picture ? (
        <Illustration name={picture} size={96} />
      ) : (
        icon && <span className={`ui-tile ui-tile-lg ${toneClass("ui-tile", tone)}`}>{icon}</span>
      )}
      <p>{title}</p>
      {action}
    </div>
  );
}

export function DevicePicker({
  devices,
  onPick,
}: {
  devices: {
    id: string;
    name: string;
    model?: string;
    address?: string;
    firmware?: string;
    status?: string;
    role?: string;
    // Devices list extras (UX5); the pickers leave them unset.
    statusLabel?: string;
    statusTone?: StatusTone;
    artState?: DeviceArtState;
    connected?: string;
    temperature?: ReactNode;
    firmwarePill?: { label: string; tone: StatusTone };
    unmanaged?: boolean;
  }[];
  onPick: (id: string) => void;
}) {
  return (
    <div className="ui-device-picker">
      {devices.map((device) => {
        const status = device.status ?? "unknown";
        const kindLabel = device.role === "router" ? "Router" : "Access point";
        const cardInner = (
          <>
            <span className="ui-device-art" aria-hidden={device.unmanaged ? undefined : true}>
              <DeviceArt
                kind={artKind(device.role, device.model)}
                state={
                  device.artState ??
                  (device.unmanaged
                    ? "unmanaged"
                    : status === "offline"
                      ? "offline"
                      : status === "online"
                        ? "online"
                        : "attention")
                }
                size={84}
                label={device.unmanaged ? device.name : undefined}
              />
            </span>
            <span className="ui-device-head">
              <span className="ui-device-name" title={device.name}>
                {device.name}
              </span>
              <StatusPill
                tone={
                  device.statusTone ??
                  (status === "online"
                    ? "ok"
                    : status === "offline"
                      ? "bad"
                      : status === "degraded"
                        ? "warn"
                        : "mute")
                }
                dot={!device.unmanaged}
              >
                {device.statusLabel ??
                  (device.unmanaged
                    ? "Not managed"
                    : status === "online"
                      ? "Online"
                      : status === "offline"
                        ? "Offline"
                        : status === "degraded"
                          ? "Degraded"
                          : status === "unknown"
                            ? "Not checked yet"
                            : status)}
              </StatusPill>
            </span>
            <span className="ui-device-model">
              {device.model && <span title={device.model}>{device.model}</span>}
              <span>{kindLabel}</span>
            </span>
            {(device.address || device.connected || device.firmware) && (
              <span className="ui-device-facts">
                {device.address && (
                  <span className="ui-device-fact">
                    <span>Address</span>
                    <code>{device.address}</code>
                  </span>
                )}
                {device.connected && (
                  <span className="ui-device-fact">
                    <span>Connected</span>
                    <span title={device.connected}>{device.connected}</span>
                  </span>
                )}
                {device.temperature && (
                  <span className="ui-device-fact">
                    <span>Temperature</span>
                    {device.temperature}
                  </span>
                )}
                {device.firmware && (
                  <span className="ui-device-fact">
                    <span>Firmware</span>
                    <span className="ui-device-fact-value">
                      <span title={device.firmware}>{device.firmware}</span>
                      {device.firmwarePill && (
                        <StatusPill tone={device.firmwarePill.tone} dot={false}>
                          {device.firmwarePill.label}
                        </StatusPill>
                      )}
                    </span>
                  </span>
                )}
              </span>
            )}
          </>
        );
        if (device.unmanaged) {
          return (
            <article
              key={device.id}
              className="ui-device-card is-unmanaged"
              aria-label={device.name}
            >
              {cardInner}
            </article>
          );
        }
        return (
          <button
            key={device.id}
            type="button"
            className={"ui-device-card" + (status === "offline" ? " is-offline" : "")}
            onClick={() => onPick(device.id)}
          >
            {cardInner}
          </button>
        );
      })}
    </div>
  );
}

export function Modal({
  title,
  subtitle,
  action,
  children,
  onClose,
  wide = false,
  confirm = false,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
  onClose?: () => void;
  wide?: boolean;
  // Confirm prompts open on top of any other dialog, wizard or sheet.
  confirm?: boolean;
}) {
  const titleId = useId();
  const ref = useDialog<HTMLDivElement>(onClose ?? (() => {}));
  return (
    <div
      className={`ui-modal-overlay${confirm ? " ui-modal-overlay-confirm" : ""}`}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose?.();
      }}
    >
      <div
        ref={ref}
        className={`ui-modal${wide ? " ui-modal-wide" : ""}`}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
      >
        <header className="ui-modal-head">
          <div>
            <h2 id={titleId}>{title}</h2>
            {subtitle && <p>{subtitle}</p>}
          </div>
          {action}
        </header>
        <div className="ui-modal-body">{children}</div>
      </div>
    </div>
  );
}

// Table is the kit's semantic table primitive. Callers keep their own scroll/card wrapper so a
// sortable or plain table keeps the page's layout; the raw <table> lives in the kit only.
export function Table({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <table className={className || undefined}>{children}</table>;
}

// TableSortButton is the sort control inside a table header. It keeps the existing th-sort
// markup and styles, so a header cell can stay a real column header.
export function TableSortButton({
  children,
  active = false,
  title,
  onClick,
}: {
  children: ReactNode;
  active?: boolean;
  title?: string;
  onClick?: () => void;
}) {
  return (
    <button
      type="button"
      className={"ui-th-sort th-sort" + (active ? " on" : "")}
      title={title}
      onClick={onClick}
    >
      {children}
    </button>
  );
}

export function DataTable<T>({
  columns,
  rows,
  rowKey,
  onRowClick,
  footer,
  empty,
  rowExtra,
  ariaLabel,
}: {
  columns: { key: string; label: string; render?: (row: T) => ReactNode; className?: string }[];
  rows: T[];
  rowKey: (row: T) => string | number;
  onRowClick?: (row: T) => void;
  footer?: ReactNode;
  empty?: ReactNode;
  rowExtra?: (row: T) => ReactNode;
  ariaLabel?: string;
}) {
  return (
    // On a phone each row becomes a card (ui.css, .ui-table-stack): the first column is the
    // title and every other cell shows its column label, so nothing hides behind a sideways scroll.
    <div
      className="ui-table-wrap ui-table-stack"
      tabIndex={0}
      role="region"
      aria-label={ariaLabel || "Table"}
    >
      <table className="ui-table" aria-label={ariaLabel}>
        <thead>
          <tr>
            {columns.map((c) => (
              <th key={c.key} className={c.className}>
                {c.label || <span className="sr-only">{c.key}</span>}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 ? (
            <tr>
              <td colSpan={columns.length} className="ui-table-empty">
                {empty ?? "Nothing to show."}
              </td>
            </tr>
          ) : (
            rows.map((row) => (
              <Fragment key={rowKey(row)}>
                <tr
                  onClick={onRowClick ? () => onRowClick(row) : undefined}
                  className={onRowClick ? "clickable" : undefined}
                  tabIndex={onRowClick ? 0 : undefined}
                  role={onRowClick ? "link" : undefined}
                  onKeyDown={
                    onRowClick
                      ? (e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            onRowClick(row);
                          }
                        }
                      : undefined
                  }
                >
                  {columns.map((c) => (
                    <td key={c.key} className={c.className} data-label={c.label}>
                      {c.render
                        ? c.render(row)
                        : String((row as Record<string, unknown>)[c.key] ?? "")}
                    </td>
                  ))}
                </tr>
                {rowExtra?.(row)}
              </Fragment>
            ))
          )}
        </tbody>
      </table>
      {footer && <div className="ui-table-foot">{footer}</div>}
    </div>
  );
}

export function AreaChart({ values, label = "Usage" }: { values: number[]; label?: string }) {
  const id = useId().replace(/:/g, "");
  const w = 640,
    h = 160,
    max = Math.max(1, ...values);
  const points =
    values.length > 1
      ? values.map((v, i) => [(i / (values.length - 1)) * w, h - (v / max) * (h - 16) - 8] as const)
      : [[0, h] as const];
  const line = points
    .map(([x, y], i) => `${i ? "L" : "M"}${x.toFixed(1)} ${y.toFixed(1)}`)
    .join(" ");
  return (
    <svg
      className="ui-chart"
      viewBox={`0 0 ${w} ${h}`}
      role="img"
      aria-label={label}
      preserveAspectRatio="none"
    >
      <defs>
        <linearGradient id={`ui-area-${id}`} x1="0" x2="0" y1="0" y2="1">
          <stop offset="0" stopColor="var(--primary)" stopOpacity=".22" />
          <stop offset="1" stopColor="var(--primary)" stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={`${line} L${w} ${h} L0 ${h} Z`} fill={`url(#ui-area-${id})`} />
      <path d={line} fill="none" stroke="var(--primary)" strokeWidth="2.5" />
    </svg>
  );
}

export function BarStrip({ values, tone = "blue" }: { values: number[]; tone?: Tone }) {
  const max = Math.max(1, ...values);
  return (
    <span className={`ui-bar-strip ${toneClass("ui-tone", tone)}`}>
      {values.map((v, i) => (
        <i key={i} style={{ height: `${Math.max(8, (v / max) * 100)}%` }} />
      ))}
    </span>
  );
}

export function SplitMeter({ down, up }: { down: number; up: number }) {
  const total = Math.max(1, down + up);
  return (
    <span className="ui-split">
      <i style={{ width: `${(down / total) * 100}%` }} />
      <i style={{ width: `${(up / total) * 100}%` }} />
    </span>
  );
}

// A refresh control that always acknowledges the click: it disables, spins and says
// "Refreshing…" for at least half a second, so a fast re-fetch with unchanged data is visible.
export function RefreshButton({
  onRefresh,
  label = "Refresh",
  icon,
  className = "",
  disabled = false,
  readDevices,
}: {
  onRefresh: () => unknown;
  label?: string;
  icon?: ReactNode;
  className?: string;
  disabled?: boolean;
  // Read the devices now and store the answer before onRefresh re-reads the store.
  // true = every enrolled device, a string = that device id.
  readDevices?: boolean | string;
}) {
  const [busy, setBusy] = useState(false);
  async function run() {
    if (busy || disabled) return;
    setBusy(true);
    const started = Date.now();
    try {
      if (readDevices)
        await readDevicesNow(typeof readDevices === "string" ? readDevices : undefined);
      await onRefresh();
    } catch {
      /* the caller shows its own error */
    } finally {
      const left = 550 - (Date.now() - started);
      if (left > 0) await new Promise((r) => setTimeout(r, left));
      setBusy(false);
    }
  }
  return (
    <button
      type="button"
      className={`ui-btn ui-btn-secondary ui-refresh${className ? " " + className : ""}`}
      disabled={disabled || busy}
      aria-busy={busy || undefined}
      onClick={() => void run()}
    >
      {busy ? (
        <span className="ui-spinner" aria-hidden="true" />
      ) : (
        (icon ?? <RefreshCw size={15} />)
      )}
      {busy ? "Refreshing…" : label}
    </button>
  );
}

export function Skeleton({ rows = 3, label = "Loading" }: { rows?: number; label?: string }) {
  return (
    <div className="ui-skeleton" role="status" aria-label={label}>
      {Array.from({ length: rows }, (_, i) => (
        <span key={i} className="ui-skeleton-bar" />
      ))}
    </div>
  );
}
