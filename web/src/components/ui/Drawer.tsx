import { useId } from "react";
import type { ReactNode } from "react";
import { X } from "lucide-react";
import { useDialog } from "./dialog";
import { Button } from "./kit";

// A panel that slides in from the right (or up from the bottom on a phone). Escape closes,
// focus is trapped and returns to the trigger. Render it only while open.
export function Drawer({
  title,
  onClose,
  children,
  footer,
}: {
  title: ReactNode;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
}) {
  const ref = useDialog<HTMLDivElement>(onClose),
    titleId = useId();
  return (
    <div
      className="ui-sheet-overlay"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div
        ref={ref}
        className="ui-drawer"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
      >
        <header className="ui-sheet-head">
          <h2 id={titleId}>{title}</h2>
          <Button variant="icon" ariaLabel="Close" icon={<X size={16} />} onClick={onClose} />
        </header>
        <div className="ui-sheet-body">{children}</div>
        {footer && <footer className="ui-sheet-foot">{footer}</footer>}
      </div>
    </div>
  );
}
