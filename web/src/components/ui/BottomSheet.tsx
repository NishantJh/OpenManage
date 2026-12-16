import { useId } from "react";
import type { ReactNode } from "react";
import { useDialog } from "./dialog";

// A sheet that rises from the bottom edge (phone "More", pickers). Same dialog rules as Drawer.
export function BottomSheet({
  title,
  onClose,
  children,
}: {
  title: ReactNode;
  onClose: () => void;
  children: ReactNode;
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
        className="ui-bottom-sheet"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
      >
        <span className="ui-sheet-grip" aria-hidden="true" />
        <h2 id={titleId} className="ui-sheet-title">
          {title}
        </h2>
        <div className="ui-sheet-body">{children}</div>
      </div>
    </div>
  );
}
