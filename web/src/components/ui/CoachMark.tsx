import { useEffect, useState } from "react";
import { Lightbulb } from "lucide-react";
import { Button } from "./kit";
import { useCoachMark } from "./useCoachMark";

// One dismissible hint per page (UX13), kept in the browser. A corner card, so it never moves
// the page and never covers the page header or its main control. Esc and "Got it" close it.
export default function CoachMark({
  page,
  text,
  enabled,
}: {
  page: string;
  text: string;
  enabled: boolean;
}) {
  const { show, dismiss } = useCoachMark(page, enabled);
  const [empty, setEmpty] = useState(false);
  // A page with no data is already explaining the next step; a tip would repeat it.
  useEffect(() => {
    if (show) setEmpty(Boolean(document.querySelector(".ui-empty")));
  }, [show]);
  if (!show || empty) return null;
  return (
    <div className="ui-coach" role="note" aria-label="Tip">
      <span className="ui-coach-icon" aria-hidden="true">
        <Lightbulb size={16} />
      </span>
      <p>{text}</p>
      <Button variant="ghost" size="sm" onClick={dismiss}>
        Got it
      </Button>
    </div>
  );
}
