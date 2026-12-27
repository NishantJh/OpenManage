import { LongJobProgress } from "./LongJob";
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
import type {
  AdvisorTypeStat,
  AdvisorReport,
  AdvisorSuggestion,
  Role,
  UsteerState,
} from "../types";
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
    [updated, setUpdated] = useState("");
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
          role={role}
          onDone={() => void load()}
        />
      )}
      <div className="roaming-section-pad">
        <h3>Change several at once</h3>
        <div id="optimize-panel">
          <OptimizePanel
            role={role}
            autoTrigger={autoFixTrigger}
            onAutoTriggered={() => {
              document.getElementById("optimize-panel")?.scrollIntoView({ block: "start" });
              onAutoFixTriggered?.();
            }}
            onDone={() => void load()}
          />
        </div>
      </div>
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
          {role === "admin" && <RadioPlanPreview />}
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

// One ordered list of problems, most important first. Review opens the finding with its fix
// right below it; nothing jumps elsewhere on the page.
function SuggestionList({
  groups,
  role,
  onDone,
}: {
  groups: AdvisorSuggestion[][];
  role: Role;
  onDone: () => void;
}) {
  const [open, setOpen] = useState("");
  const sorted = [...groups].sort(
    (a, b) => Number(b[0].severity === "warning") - Number(a[0].severity === "warning"),
  );
  return (
    <div className="advisor-list">
      {sorted.map((g) => {
        const s = g[0];
        const key = g.map((x) => x.code + x.title + (x.setting ?? "") + x.detail).join("|");
        const title =
          (g.length > 1 && sharedText(g)?.title) ||
          (g.length > 1 ? `${s.title} (+${g.length - 1} more)` : s.title);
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
            {open === key && (
              <Suggestion group={g} role={role} onDone={onDone} onClose={() => setOpen("")} />
            )}
          </div>
        );
      })}
    </div>
  );
}

// The fix for one finding: its own changes, or why there is none.
function CardFix({
  group,
  role,
  onDone,
  onClose,
}: {
  group: AdvisorSuggestion[];
  role: Role;
  onDone: () => void;
  onClose: () => void;
}) {
  const items = group.flatMap((g) => g.fix?.items ?? []);
  // In a card for several findings, say which one each reason belongs to.
  const why = [
    ...new Set(
      group.flatMap((g) =>
        g.fix?.why ? [group.length > 1 ? `${g.title}: ${g.fix.why}` : g.fix.why] : [],
      ),
    ),
  ];
  return (
    <>
      {why.map((w) => (
        <Callout tone="info" key={w} icon={<Info size={14} />}>
          {w}
        </Callout>
      ))}
      {items.length > 0 && (
        <OptimizePanel role={role} only={items} onDone={onDone} onClose={onClose} />
      )}
    </>
  );
}

// Neighbour report sync is installed by the steering setup, offered right in its card.
function SyncSetup({ onDone }: { onDone: () => void }) {
  const [busy, setBusy] = useState(false),
    [current, setCurrent] = useState<UsteerState | null>(null),
    [result, setResult] = useState<{ tone: "ok" | "warn" | "error"; text: string } | null>(null);
  useEffect(() => {
    apiJSON<UsteerState>("/api/wifi/usteer", "GET", undefined, "Could not load steering settings")
      .then(setCurrent)
      .catch(() => {
        /* the set-up call reports its own error */
      });
  }, []);
  const off = current?.settings?.enabled === false;
  async function setUp() {
    setBusy(true);
    setResult(null);
    const fallback = "Could not set up neighbour sharing";
    try {
      if (off && current) {
        const st = current.settings;
        setCurrent(
          await apiJSON<UsteerState>(
            "/api/wifi/usteer",
            "PUT",
            {
              enabled: true,
              ask_to_move: st.ask_to_move,
              band_steering: st.band_steering,
              auto_tune: st.auto_tune,
              hard_kick: st.hard_kick,
              acknowledge_hard_kick: Boolean(st.hard_kick_acknowledged_at),
              roam_scan_snr: st.roam_scan_snr,
              roam_trigger_snr: st.roam_trigger_snr,
              min_snr: st.min_snr,
              band_steering_min_snr: st.band_steering_min_snr,
            },
            fallback,
          ),
        );
      }
      const r = await apiJSON<UsteerState>("/api/wifi/usteer/setup", "POST", {}, fallback);
      setResult(
        r.warning
          ? { tone: "warn", text: r.warning }
          : { tone: "ok", text: "Neighbour sharing is set up on the access points." },
      );
      if (!r.warning) onDone();
    } catch (e) {
      setResult({ tone: "error", text: e instanceof Error ? e.message : fallback });
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <p className="muted">
        Installs the helper software on the access points. Wi-Fi does not restart.
        {off && " It also turns on phone guiding, which this needs (gentle hints only)."}
      </p>
      {result && <Callout tone={result.tone}>{result.text}</Callout>}
      <div className="tools">
        <Button size="sm" variant="primary" busy={busy} disabled={busy} onClick={() => setUp()}>
          {off ? "Turn on phone guiding and set up" : "Set up neighbour sharing"}
        </Button>
      </div>
      <LongJobProgress kind="usteer_setup" active={busy} />
    </>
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

function Suggestion({
  group,
  role,
  onDone,
  onClose,
}: {
  group: AdvisorSuggestion[];
  role: Role;
  onDone: () => void;
  onClose: () => void;
}) {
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
          <b>What to do:</b> {[...new Set(group.map((g) => g.setting))].join(" ")}
        </p>
      )}
      {role === "admin" && s.code === "neighbor_sync_missing" && <SyncSetup onDone={onDone} />}
      {role === "admin" && s.fix && (
        <CardFix group={group} role={role} onDone={onDone} onClose={onClose} />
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
