import { useId, useMemo, useState } from "react";
import { Search } from "lucide-react";
import { useDialog } from "./dialog";
import { filterItems, groupItems } from "./palette";
import type { PaletteItem } from "./palette";

// Search and commands in one box (Ctrl/⌘ K or /). Reaches pages, tabs, devices and actions.
// It never applies anything: an action that changes a device opens its normal preview.
export function CommandPalette({ items, onClose }: { items: PaletteItem[]; onClose: () => void }) {
  const [query, setQuery] = useState(""),
    [at, setAt] = useState(0),
    ref = useDialog<HTMLDivElement>(onClose),
    listId = useId(),
    titleId = useId(),
    shown = useMemo(() => filterItems(items, query), [items, query]),
    groups = groupItems(shown),
    flat = groups.flatMap((g) => g.items),
    active = Math.min(at, Math.max(flat.length - 1, 0));
  function run(item: PaletteItem | undefined) {
    if (!item) return;
    onClose();
    item.run();
  }
  return (
    <div
      className="ui-sheet-overlay ui-palette-overlay"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div
        ref={ref}
        className="ui-palette"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
      >
        <h2 id={titleId} className="sr-only">
          Search and commands
        </h2>
        <div className="ui-palette-box">
          <Search size={16} aria-hidden="true" />
          <input
            role="combobox"
            aria-expanded="true"
            aria-controls={listId}
            aria-activedescendant={flat[active] ? `${listId}-${flat[active].id}` : undefined}
            aria-label="Search pages, devices and actions"
            placeholder="Search pages, devices and actions"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setAt(0);
            }}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                const n = flat.length;
                if (n) setAt((active + (e.key === "ArrowDown" ? 1 : n - 1)) % n);
              } else if (e.key === "Enter") {
                e.preventDefault();
                run(flat[active]);
              }
            }}
          />
          <kbd aria-hidden="true">Esc</kbd>
        </div>
        <div id={listId} role="listbox" className="ui-palette-list" aria-label="Results">
          {groups.map((g) => (
            <div key={g.group} role="group" aria-label={g.group}>
              <small className="ui-palette-group">{g.group}</small>
              {g.items.map((item) => {
                const on = flat[active]?.id === item.id;
                return (
                  <div
                    key={item.id}
                    id={`${listId}-${item.id}`}
                    role="option"
                    aria-selected={on}
                    className={`ui-palette-item${on ? " on" : ""}`}
                    onMouseMove={() => setAt(flat.indexOf(item))}
                    onClick={() => run(item)}
                  >
                    <span>{item.label}</span>
                    {item.hint && <small>{item.hint}</small>}
                  </div>
                );
              })}
            </div>
          ))}
          {flat.length === 0 && <div className="ui-palette-empty">No matches.</div>}
        </div>
      </div>
    </div>
  );
}
