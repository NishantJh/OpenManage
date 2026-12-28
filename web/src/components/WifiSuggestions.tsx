import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { apiJSON } from "../api";
import type { AdvisorReport, PracticeReport, RoamingReport } from "../types";
import { Button, Drawer, Illustration } from "./ui";
import { useRoamingExcludedChange } from "./roamingExclude";
import BestPractice from "./BestPractice";
import OptimizePanel from "./optimize/OptimizePanel";
import WifiAdvisor from "./WifiAdvisor";

type Suggestion = {
  id: string;
  title: string;
  body: ReactNode;
  why: ReactNode;
  primary: { label: string; onClick: () => void };
};

// One Suggestions card for the Networks tab (UX7, round 6 W1). It only points at advice the
// page already computes (roaming check, best-practice checks, roaming advisor); each action
// opens the existing preview-and-apply flow in a panel over the card, so the page never moves.
export default function WifiSuggestions({
  report,
  onChanged,
}: {
  report: RoamingReport | null;
  // Something was applied from a panel: read the page's data again.
  onChanged: () => void;
}) {
  const [practice, setPractice] = useState<PracticeReport | null>(null),
    [advisor, setAdvisor] = useState<AdvisorReport | null>(null);
  const [at, setAt] = useState(0),
    [whyOpen, setWhyOpen] = useState(false),
    [open, setOpen] = useState<"fix" | "advice" | "checks" | null>(null),
    [dismissed, setDismissed] = useState(false);
  const readPractice = () =>
    apiJSON<PracticeReport>("/api/settings/best-practice", "GET", undefined, "")
      .then(setPractice)
      .catch(() => {});
  const readAdvisor = () =>
    apiJSON<AdvisorReport>("/api/wifi/advisor", "GET", undefined, "")
      .then(setAdvisor)
      .catch(() => {});
  useEffect(() => {
    void readPractice();
    void readAdvisor();
  }, []);
  useRoamingExcludedChange(() => void readAdvisor());
  function changed() {
    void readPractice();
    void readAdvisor();
    onChanged();
  }
  const items: Suggestion[] = [];
  const nonUniform = (report?.networks ?? []).filter((n) => !n.excluded && !n.uniform);
  for (const n of nonUniform)
    items.push({
      id: "differs-" + n.ssid,
      title: `${n.ssid} is not the same on every access point`,
      body: "Phones switch access points more smoothly when every one offers the same Wi-Fi. Nothing changes until you choose.",
      why: "The roaming check compares the saved settings of every access point. This network has a different name, password or security mode on at least one of them, so a phone may refuse to move to that access point.",
      primary: { label: "Fix roaming automatically", onClick: () => setOpen("fix") },
    });
  const advice = advisor?.suggestions.filter(
    (s) => s.kind === "setting" || s.severity === "warning",
  );
  if (advice && advice.length > 0)
    items.push({
      id: "advisor",
      title: advice[0].title,
      body:
        advice[0].detail +
        (advice.length > 1
          ? ` ${advice.length - 1} more suggestion${advice.length > 2 ? "s" : ""}.`
          : ""),
      why: "The roaming advisor looks at the last week of signal and roaming records from your access points. It suggests a change only where devices kept a weak connection or bounced between access points. It never changes anything by itself.",
      primary: {
        label: nonUniform.length === 0 ? "Fix roaming automatically" : "See suggestions",
        onClick: () => setOpen(nonUniform.length === 0 ? "fix" : "advice"),
      },
    });
  const findings = practice?.findings ?? [];
  if (findings.length > 0)
    items.push({
      id: "checks",
      title: `${findings.length} setting${findings.length === 1 ? "" : "s"} worth a look`,
      body: findings[0].title + (findings.length > 1 ? " and more." : "."),
      why: "Best-practice checks read each device's latest saved settings. They flag risky or unusual combinations, such as an access point that hands out addresses. A simple problem gets a Fix button with a preview and undo.",
      primary: { label: "Open checks", onClick: () => setOpen("checks") },
    });
  // A fix can empty the list; its panel stays open to show the result.
  const panel = open && (
    <Drawer
      title={open === "fix" ? "Fix roaming" : open === "advice" ? "Roaming suggestions" : "Checks"}
      onClose={() => {
        setOpen(null);
        changed();
      }}
    >
      {open === "fix" ? (
        <OptimizePanel role="admin" autoTrigger={1} onDone={changed} />
      ) : open === "advice" ? (
        <WifiAdvisor role="admin" />
      ) : (
        <BestPractice onChanged={changed} />
      )}
    </Drawer>
  );
  if (dismissed || items.length === 0)
    return (
      <>
        {/* Same position as below, so the open panel keeps its state. */}
        {null}
        {panel}
      </>
    );
  const n = items.length,
    i = Math.min(at, n - 1),
    item = items[i];
  function notNow() {
    setWhyOpen(false);
    if (i + 1 < n) setAt(i + 1);
    else setDismissed(true);
  }
  return (
    <>
      <section className="wifi-suggest" aria-label="Suggestions">
        <div className="wifi-suggest-main m-enter" key={item.id}>
          <div className="wifi-suggest-top">
            <span className="wifi-suggest-pager">
              Suggestion {i + 1} of {n}
            </span>
            <span className="wifi-suggest-dots" aria-hidden="true">
              {items.map((it, k) => (
                <i key={it.id} className={k === i ? "on" : ""} />
              ))}
            </span>
          </div>
          <h2>{item.title}</h2>
          <p className="wifi-suggest-body">{item.body}</p>
          <div className="wifi-suggest-actions">
            <Button variant="primary" onClick={item.primary.onClick}>
              {item.primary.label}
            </Button>
            <Button ariaHasPopup="dialog" onClick={() => setWhyOpen(true)}>
              Why?
            </Button>
            <Button variant="ghost" onClick={notNow}>
              Not now
            </Button>
          </div>
        </div>
        <div className="wifi-suggest-art" aria-hidden="true">
          <Illustration name="wifi" size={150} />
        </div>
        {whyOpen && (
          <Drawer
            title="Why this suggestion?"
            onClose={() => setWhyOpen(false)}
            footer={
              <Button variant="primary" onClick={() => setWhyOpen(false)}>
                Close
              </Button>
            }
          >
            <p>{item.why}</p>
            <p className="muted">Nothing changes until you choose an action.</p>
          </Drawer>
        )}
      </section>
      {panel}
    </>
  );
}
