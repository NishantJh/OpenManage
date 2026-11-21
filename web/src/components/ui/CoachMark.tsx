import { useEffect, useRef, useState } from "react";
import { Lightbulb } from "lucide-react";
import { Button } from "./kit";
import { rectsOverlap, useCoachMark } from "./useCoachMark";

// One dismissible hint per page (UX13), kept in the browser. Wide screens keep it in the page
// flow above the footer, right-aligned, so it never covers content; phones show it above the
// bottom bar. Esc and "Got it" close it, and it hides while a focused control sits under it.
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
  const [covered, setCovered] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  // On phones the card floats above the bottom bar; reserve room so the last rows can scroll
  // clear of it instead of staying hidden behind it.
  useEffect(() => {
    if (!show || empty) return;
    document.documentElement.dataset.coach = "open";
    return () => {
      delete document.documentElement.dataset.coach;
    };
  }, [show, empty]);
  // A page with no data is already explaining the next step; a tip would repeat it. Widgets
  // show their own empty state while data loads (Home's usage chart), so re-check as the page
  // fills in instead of deciding once at mount.
  useEffect(() => {
    if (!show) return;
    const root = document.getElementById("main-content") ?? document.body;
    const check = () => {
      const found = Boolean(root.querySelector(".ui-empty"));
      setEmpty(found);
      if (!found) observer.disconnect();
    };
    const observer = new MutationObserver(check);
    observer.observe(root, { childList: true, subtree: true });
    check();
    return () => observer.disconnect();
  }, [show]);
  useEffect(() => {
    if (!show) return;
    const check = () => {
      const el = document.activeElement as HTMLElement | null;
      const box = ref.current;
      if (!box || !el || el === document.body || box.contains(el)) {
        setCovered(false);
        return;
      }
      const own = box.getBoundingClientRect();
      setCovered(own.width > 0 && rectsOverlap(own, el.getBoundingClientRect()));
    };
    document.addEventListener("focusin", check);
    window.addEventListener("scroll", check, true);
    window.addEventListener("resize", check);
    check();
    return () => {
      document.removeEventListener("focusin", check);
      window.removeEventListener("scroll", check, true);
      window.removeEventListener("resize", check);
    };
  }, [show]);
  if (!show || empty) return null;
  return (
    <div
      ref={ref}
      className={"ui-coach" + (covered ? " ui-coach-covered" : "")}
      role="note"
      aria-label="Tip"
      aria-hidden={covered || undefined}
    >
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
