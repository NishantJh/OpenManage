import { focusAttr } from "../focus";
import {
  BrandBadge,
  DataTable,
  Button,
  Callout,
  Disclosure,
  FineTune,
  StatusPill,
  shortTime,
} from "./ui";
import { useEffect, useState } from "react";
import { Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import { useRoamingExcludedChange } from "./roamingExclude";
import type { AdvisorTypeStat, AdvisorReport, AdvisorSuggestion, Role } from "../types";
import OptimizePanel from "./optimize/OptimizePanel";
import RadioPlanPreview from "./RadioPlanPreview";

const when = (s: string) => shortTime(s);

// Read-only roaming advisor: suggestions with their evidence, computed on the server from
// hourly signal summaries, roaming history and the live radio settings. Applying them goes
// through the server optimize run, which changes one access point at a time and can undo.
export default function WifiAdvisor({
  role,
  autoFixTrigger = 0,
  onAutoFixTriggered,
}: {
  role: Role;
  autoFixTrigger?: number;
  onAutoFixTriggered?: () => void;
}) {
  const [report, setReport] = useState<AdvisorReport | null>(null),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(true),
    [updated, setUpdated] = useState(""),
    [localTrigger, setLocalTrigger] = useState(0);
  function triggerOptimize() {
    setLocalTrigger((n) => n + 1);
    const el = document.getElementById("optimize-panel");
    el?.scrollIntoView({ behavior: "smooth", block: "start" });
    el?.focus({ preventScroll: true });
  }
  async function load() {
    setLoading(true);
    setError("");
    try {
      setReport(
        await apiJSON<AdvisorReport>(
          "/api/wifi/advisor",
          "GET",
          undefined,
          "Could not load roaming suggestions",
        ),
      );
      setUpdated(shortTime(new Date().toISOString()));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load roaming suggestions");
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, []);
  useRoamingExcludedChange(() => void load());
  return (
    <div className="table-card wifi-advisor">
      {/* The advisor's own guided panel leads the tab: its primary action sits in a plain
          header row, not a tinted card (audit P9). */}
      <div id="optimize-panel" tabIndex={-1}>
        <OptimizePanel
          role={role}
          autoTrigger={autoFixTrigger + localTrigger}
          onAutoTriggered={() => {
            setLocalTrigger(0);
            onAutoFixTriggered?.();
          }}
          onDone={() => void load()}
        />
      </div>
      <div className="advisor-meta">
        <span className="muted">
          {report
            ? `Based on the last 7 days (${report.hours_seen} hours of signal history). Nothing changes until you apply it.`
            : "Suggestions only; nothing is changed."}
        </span>
        <span className="advisor-meta-tools">
          {updated && <span className="muted">Updated {updated}</span>}
          <Button
            busy={loading}
            variant="secondary"
            size="sm"
            onClick={() => load()}
            disabled={loading}
          >
            <RefreshCw size={14} className={loading ? "spin" : ""} />{" "}
            {loading ? "Refreshing…" : "Refresh"}
          </Button>
        </span>
      </div>
      {error && <Callout tone="error">{error}</Callout>}
      {report?.notes.map((n) => (
        <Callout tone="info" key={n} icon={<Info size={14} />}>
          {n}
        </Callout>
      ))}
      {report && report.suggestions.length === 0 && report.notes.length === 0 && !loading && (
        <Callout tone="info" icon={<Info size={14} />}>
          No problems found in the recent signal history.
        </Callout>
      )}
      {role !== "admin" && report?.suggestions.some((s) => s.kind === "setting") && (
        <Callout tone="info" icon={<Info size={14} />}>
          An administrator can apply these settings; this view is read-only.
        </Callout>
      )}
      {report && report.suggestions.length > 0 && (
        <SuggestionList
          groups={groupSuggestions(report.suggestions)}
          onApply={role === "admin" ? triggerOptimize : undefined}
        />
      )}
      <div className="roaming-section-pad">
        <FineTune items={["By device type", "Radio plan"]}>
          {report && report.types.length > 0 && (
            <Disclosure title="Roaming by device type" count={report.types.length}>
              <div className="ui-stack">
                <small className="muted">
                  Type is guessed from each device's name, so renaming a device fixes a wrong guess.
                  "Clinging" means connected to a weak access point while a much stronger one was in
                  range.
                </small>
                <DataTable<AdvisorTypeStat>
                  rowKey={(t) => t.type}
                  rows={report.types}
                  columns={[
                    { key: "type", label: "Type", render: (t) => t.label },
                    { key: "clients", label: "Devices", render: (t) => t.clients },
                    { key: "roams", label: "Roams", render: (t) => t.roams },
                    { key: "bf", label: "Back and forth", render: (t) => t.back_and_forth },
                    {
                      key: "sticky",
                      label: "Clinging hours",
                      render: (t) =>
                        `${t.sticky_hours} of ${t.connected_hours} (${t.sticky_percent}%)`,
                    },
                  ]}
                />
              </div>
            </Disclosure>
          )}
          {role === "admin" && (
            <RadioPlanPreview
              onOpenOptimize={() => {
                const el = document.getElementById("optimize-panel");
                el?.scrollIntoView({ behavior: "smooth", block: "start" });
                el?.focus({ preventScroll: true });
              }}
            />
          )}
        </FineTune>
      </div>
    </div>
  );
}

// One line on why a finding matters, for the closed row.
function firstSentence(group: AdvisorSuggestion[]) {
  const text = (group.length > 1 && sharedText(group)?.text) || group[0].detail;
  return text.split(/(?<=\.)\s/)[0];
}

// The short list: the two findings worth most, each opening into its full card with evidence.
function SuggestionList({
  groups,
  onApply,
}: {
  groups: AdvisorSuggestion[][];
  onApply?: () => void;
}) {
  const [all, setAll] = useState(false);
  const [open, setOpen] = useState("");
  const sorted = [...groups].sort(
    (a, b) => Number(b[0].severity === "warning") - Number(a[0].severity === "warning"),
  );
  const shown = all ? sorted : sorted.slice(0, 2);
  return (
    <div className="advisor-list">
      {shown.map((g) => {
        const s = g[0];
        const key = g.map((x) => x.code + x.title + (x.setting ?? "") + x.detail).join("|");
        const title = (g.length > 1 && sharedText(g)?.title) || s.title;
        return (
          <div className="advisor-row" key={key}>
            <div className="advisor-row-head">
              <b>{title}</b>
              <StatusPill tone={s.severity === "warning" ? "warn" : "info"}>
                {s.severity === "warning" ? "Worth fixing" : "Worth a look"}
              </StatusPill>
              <Button
                size="sm"
                variant="secondary"
                ariaExpanded={open === key}
                onClick={() => setOpen(open === key ? "" : key)}
              >
                {open === key ? "Close" : "Review"}
              </Button>
            </div>
            {open !== key && <small className="muted">{firstSentence(g)}</small>}
            {open === key && <Suggestion group={g} onApply={onApply} />}
          </div>
        );
      })}
      {sorted.length > 2 && (
        <Button size="sm" variant="secondary" onClick={() => setAll(!all)}>
          {all ? "Show fewer" : `Show all ${sorted.length}`}
        </Button>
      )}
    </div>
  );
}

// Same finding on several access points (for example "bounce between AP1 and AP2", "AP1 and
// AP3") reads as one card, so the same advice is not repeated once per pair.
function groupSuggestions(list: AdvisorSuggestion[]): AdvisorSuggestion[][] {
  const groups = new Map<string, AdvisorSuggestion[]>();
  for (const s of list) {
    const k = [s.code, s.kind, s.severity, s.setting ?? ""].join("|");
    groups.set(k, [...(groups.get(k) ?? []), s]);
  }
  return [...groups.values()];
}

// When a group's details differ only by one number ("…, 10 times. …"), say the sentence once
// and list the numbers per pair. Returns null when they differ in other ways.
function sharedText(group: AdvisorSuggestion[]) {
  const re = /^(.*?)(\d+)( times\b.*)$/;
  const m = group.map((g) => re.exec(g.detail));
  if (m.some((x) => !x) || new Set(m.map((x) => x![1] + x![3])).size !== 1) return null;
  let n = 0;
  const first = group[0].title;
  while (n < first.length && group.every((g) => g.title[n] === first[n])) n++;
  const lead = first.slice(0, n).replace(/\S*$/, "");
  if (lead.length < 6) return null;
  return {
    title: /between $/.test(lead) ? lead + "access points" : lead.trim() + ":",
    titleLead: lead,
    text: m[0]![1] + "several" + m[0]![3],
    counts: m.map((x) => x![2]),
  };
}

function Suggestion({ group, onApply }: { group: AdvisorSuggestion[]; onApply?: () => void }) {
  const s = group[0];
  const many = group.length > 1;
  const shared = many ? sharedText(group) : null;
  const spanOf = (g: AdvisorSuggestion) =>
    g.evidence?.from && !g.evidence.from.startsWith("0001")
      ? g.evidence.from + "|" + g.evidence.to
      : "";
  // Several findings often cover the same hours: say the span once, not per finding.
  const sameSpan = many && !!spanOf(s) && group.every((g) => spanOf(g) === spanOf(s));
  return (
    <article
      className={
        "roaming-card " + (s.severity === "warning" ? "roaming-card-warn" : "roaming-card-info")
      }
      {...focusAttr("advisor:" + s.code)}
    >
      <div className="roaming-head">
        <b>{many && shared ? shared.title : s.title}</b>
        <StatusPill tone={s.severity === "warning" ? "warn" : "info"}>
          {s.severity === "warning" ? "Worth fixing" : "Worth a look"}
        </StatusPill>
      </div>
      {many && shared ? (
        <>
          <p>{shared.text}</p>
          <ul className="advisor-also">
            {group.map((g, i) => (
              <li key={g.title}>
                {g.title.startsWith(shared.titleLead)
                  ? g.title.slice(shared.titleLead.length)
                  : g.title}
                : <b>{shared.counts[i]} times</b>
              </li>
            ))}
          </ul>
        </>
      ) : many ? (
        <ul className="advisor-also">
          {group.map((g) => (
            <li key={g.title + g.detail}>
              <b>{g.title}.</b> {g.detail}
            </li>
          ))}
        </ul>
      ) : (
        <p>{s.detail}</p>
      )}
      {s.kind === "setting" && s.setting && (
        <p className="roaming-setting-line">
          <b>Suggested setting:</b> {s.setting}
        </p>
      )}
      {s.kind === "setting" &&
        s.code !== "neighbor_sync_missing" &&
        s.code !== "smart_home_tuning" &&
        s.code !== "type_sticky" &&
        onApply && (
          <div className="tools">
            <Button
              variant={s.severity === "warning" ? "primary" : "secondary"}
              size="sm"
              onClick={onApply}
            >
              Review &amp; apply
            </Button>
          </div>
        )}
      {s.code === "neighbor_sync_missing" && (
        <p>
          <Button
            variant="secondary"
            size="sm"
            onClick={() =>
              document
                .getElementById("steering-setup")
                ?.scrollIntoView({ behavior: "smooth", block: "start" })
            }
          >
            Go to neighbour sharing setup
          </Button>
        </p>
      )}
      {s.kind === "physical" && (
        <small className="muted">
          This needs a change in the building, so nothing is applied here.
        </small>
      )}
      <div className="roaming-card-foot">
        <Disclosure title="Evidence" count={many ? group.length : undefined}>
          <div className="roaming-evidence-stack">
            {sameSpan && (
              <small className="muted">
                {s.title}, and similar: {when(s.evidence.from)} to {when(s.evidence.to)}.
              </small>
            )}
            {group.map((g) => (
              <Evidence key={g.title + g.detail} s={g} showSpan={!sameSpan} />
            ))}
          </div>
        </Disclosure>
      </div>
    </article>
  );
}

function Evidence({ s, showSpan }: { s: AdvisorSuggestion; showSpan: boolean }) {
  const ev = s.evidence;
  const clients = ev?.clients ?? [];
  const figures = ev?.figures ?? [];
  const hasSpan = !!ev?.from && !ev.from.startsWith("0001");
  return (
    <div className="advisor-evidence">
      <small>
        {s.title}:{" "}
        {showSpan && hasSpan && (
          <>
            {when(ev.from)} to {when(ev.to)}.{" "}
          </>
        )}
        {(ev?.client_count ?? 0) > 0 ? (
          <>
            Phones and other devices affected: {ev?.client_count}
            {clients.length > 0 && (
              <>
                {" ("}
                {clients.map((c, i) => (
                  <span key={c.id}>
                    {i > 0 && ", "}
                    {c.label ? c.label + " " : ""}
                    <BrandBadge vendor={c.vendor} />
                    {c.mac ?? c.mac_hint}
                  </span>
                ))}
                {(ev?.client_count ?? 0) > clients.length ? ", …" : ""}
                {")"}
              </>
            )}
            . Access points: {(s.devices ?? []).join(", ")}.
          </>
        ) : (
          <>
            Applies to access points {(s.devices ?? []).join(", ")}. No phone is struggling yet;
            this is a setup tip.
          </>
        )}
      </small>
      {figures.length > 0 && (
        <div className="roaming-metrics">
          {figures.map((f, idx) => (
            <span className="roaming-metric" key={`${f.label}-${idx}`}>
              <span className="roaming-metric-label">{f.label}</span>
              <b>
                {f.value}
                {f.unit ? ` ${f.unit}` : ""}
              </b>
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
