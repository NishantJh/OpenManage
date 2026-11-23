import { Button } from "./kit";

// The floating bar that appears after the first edit in settings (UX9).
// Shows how many changes and where they wait; Review opens the preview. Nothing is applied here.
export function BasketBar({
  count,
  deviceName,
  onReview,
  onDiscard,
  busy = false,
}: {
  count: number;
  deviceName?: string;
  onReview: () => void;
  onDiscard: () => void;
  busy?: boolean;
}) {
  if (count <= 0) return null;
  return (
    <div className="ui-basket" role="region" aria-label="Pending changes">
      <span className="ui-basket-count" key={count} aria-live="polite">
        <strong>{count}</strong> {count === 1 ? "change" : "changes"}
        {deviceName ? (
          <span className="ui-basket-device">
            {" "}
            on <b>{deviceName}</b>
          </span>
        ) : (
          " waiting"
        )}
      </span>
      <Button variant="ghost" onClick={onDiscard} disabled={busy}>
        Discard
      </Button>
      <Button variant="primary" onClick={onReview} busy={busy}>
        Review and apply
      </Button>
    </div>
  );
}
