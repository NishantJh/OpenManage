import { Button } from "./kit";

// The floating bar that appears after the first edit in settings (used by L6-L8).
// Shows how many changes are waiting; Review opens the preview. Nothing is applied here.
export function BasketBar({
  count,
  onReview,
  onDiscard,
}: {
  count: number;
  onReview: () => void;
  onDiscard: () => void;
}) {
  if (count <= 0) return null;
  return (
    <div className="ui-basket" role="region" aria-label="Pending changes">
      <span className="ui-basket-count" key={count} aria-live="polite">
        <strong>{count}</strong> {count === 1 ? "change" : "changes"} waiting
      </span>
      <Button variant="ghost" onClick={onDiscard}>
        Discard
      </Button>
      <Button variant="primary" onClick={onReview}>
        Review
      </Button>
    </div>
  );
}
