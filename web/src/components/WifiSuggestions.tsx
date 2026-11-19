import { useEffect, useState } from "react";
import { apiJSON } from "../api";
import type { AdvisorReport, PracticeReport, RoamingReport } from "../types";
import { GuidedCard } from "./ui";
import type { GuidedItem } from "./ui";

// One Suggestions card for the Networks tab (UX7). It only points at advice the page already
// computes (roaming check, best-practice checks, roaming advisor); each action opens the
// section that holds the details and the existing preview-and-apply flow. Reads only.
export default function WifiSuggestions({
  report,
  onOpenRoaming,
  onOpenChecks,
}: {
  report: RoamingReport | null;
  onOpenRoaming: () => void;
  onOpenChecks: () => void;
}) {
  const [practice, setPractice] = useState<PracticeReport | null>(null),
    [advisor, setAdvisor] = useState<AdvisorReport | null>(null);
  useEffect(() => {
    let live = true;
    apiJSON<PracticeReport>("/api/settings/best-practice", "GET", undefined, "")
      .then((r) => live && setPractice(r))
      .catch(() => {});
    apiJSON<AdvisorReport>("/api/wifi/advisor", "GET", undefined, "")
      .then((r) => live && setAdvisor(r))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  const items: GuidedItem[] = [];
  for (const n of report?.networks ?? [])
    if (!n.excluded && !n.uniform)
      items.push({
        id: "differs-" + n.ssid,
        title: `${n.ssid} is not the same on every access point`,
        body: "Phones switch access points more smoothly when every one offers the same Wi-Fi. Nothing changes until you choose.",
        primary: { label: "Review", onClick: onOpenRoaming },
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
          ? ` ${advice.length - 1} more suggestion${advice.length > 2 ? "s" : ""} on the Roaming tab.`
          : ""),
      primary: { label: "See suggestions", onClick: onOpenRoaming },
    });
  const findings = practice?.findings ?? [];
  if (findings.length > 0)
    items.push({
      id: "checks",
      title: `${findings.length} setting${findings.length === 1 ? "" : "s"} worth a look`,
      body: findings[0].title + (findings.length > 1 ? " and more." : "."),
      primary: { label: "Open checks", onClick: onOpenChecks },
    });
  return items.length ? <GuidedCard items={items} /> : null;
}
