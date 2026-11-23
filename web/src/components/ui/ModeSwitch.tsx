import { Sparkles, SlidersHorizontal } from "lucide-react";

// Simple | Expert, in the top bar. Same pages, different depth (docs/ui-redesign.md 2.1).
// Arrow keys move between the two, like any radio group.
export function ModeSwitch({
  simple,
  onChange,
  busy = false,
}: {
  simple: boolean;
  onChange: (simple: boolean) => void;
  busy?: boolean;
}) {
  const items = [
    { simple: true, label: "Simple", icon: <Sparkles size={14} aria-hidden /> },
    { simple: false, label: "Expert", icon: <SlidersHorizontal size={14} aria-hidden /> },
  ];
  return (
    <div
      className="ui-mode"
      role="radiogroup"
      aria-label="Depth"
      aria-busy={busy || undefined}
      onKeyDown={(e) => {
        if (["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(e.key)) {
          e.preventDefault();
          onChange(!simple);
        }
      }}
    >
      {items.map((it) => (
        <button
          key={it.label}
          type="button"
          role="radio"
          aria-label={it.label}
          aria-checked={simple === it.simple}
          tabIndex={simple === it.simple ? 0 : -1}
          disabled={busy}
          className={simple === it.simple ? "on" : ""}
          onClick={() => simple !== it.simple && onChange(it.simple)}
        >
          {it.icon}
          <span className="ui-mode-label">{it.label}</span>
        </button>
      ))}
    </div>
  );
}
