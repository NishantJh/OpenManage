import { focusAttr } from "../focus";
import { DataTable, Button, Callout, StatusPill, shortTime } from "./ui";
import { useEffect, useState } from "react";
import { Info, RefreshCw } from "lucide-react";
import { apiJSON } from "../api";
import type { AdvisorTypeStat, AdvisorReport, AdvisorSuggestion, Role } from "../types";
import OptimizePanel from "./optimize/OptimizePanel";
import RadioPlanPreview from "./RadioPlanPreview";

const when = (s: string) => shortTime(s);

// Read-only roaming advisor: suggestions with their evidence, computed on the server from
// hourly signal summaries, roaming history and the live radio settings. Applying them goes
// through the server optimize run, which changes one access point at a time and can undo.
export default function WifiAdvisor({
  role,
  simple = false,
  autoFixTrigger = 0,
  onAutoFixTriggered,
}: {
  role: Role;
  simple?: boolean;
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
  return (
    <div className="table-card wifi-advisor">
      {/* The advisor's own guided panel leads the tab: its primary action sits in a plain
          header row, not a tinted card (audit P9). */}
      <div id="optimize-panel" tabIndex={-1}>
        <OptimizePanel
          role={role}
          autoTrigger={autoFixTrigger}
          onAutoTriggered={onAutoFixTriggered}
        />
      </div>
      <div className="table-meta">
        <span>
          {report ? (
            <>
              Based on the last 7 days ({report.hours_seen} hours of signal history). Suggestions
              only until you apply them.
            </>
          ) : (
            "Suggestions only; nothing is changed."
          )}
        </span>
        <span className="tools">
          <small className="muted">{updated ? "Updated " + updated : ""}</small>
          <Button variant="secondary" onClick={() => void load()} disabled={loading}>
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
      {report && report.types.length > 0 && (
        <details className="roaming-details">
          <summary>Roaming by device type</summary>
          <small>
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
                render: (t) => `${t.sticky_hours} of ${t.connected_hours} (${t.sticky_percent}%)`,
              },
            ]}
          />
        </details>
      )}
      {report?.suggestions.map((s, i) => (
        <Suggestion key={s.code + i + s.title} s={s} />
      ))}
      {role === "admin" && !simple && (
        <RadioPlanPreview
          onOpenOptimize={() => {
            const el = document.getElementById("optimize-panel");
            el?.scrollIntoView({ behavior: "smooth", block: "start" });
            el?.focus({ preventScroll: true });
          }}
        />
      )}
    </div>
  );
}

function Suggestion({ s }: { s: AdvisorSuggestion }) {
  const ev = s.evidence;
  const clients = ev?.clients ?? [];
  const figures = ev?.figures ?? [];
  const hasSpan = !!ev?.from && !ev.from.startsWith("0001");
  return (
    <div
      className={"advisor-item " + (s.severity === "warning" ? "adv-warn" : "adv-note")}
      {...focusAttr("advisor:" + s.code)}
    >
      <div className="roaming-head">
        <b>{s.title}</b>
        <StatusPill tone={s.severity === "warning" ? "warn" : "info"} dot={false}>
          {s.severity === "warning" ? "Worth fixing" : "Worth a look"}
        </StatusPill>
        <StatusPill tone="mute" dot={false}>
          {s.kind === "physical" ? "Physical" : "Setting"}
        </StatusPill>
      </div>
      <p>{s.detail}</p>
      {s.kind === "setting" && s.setting && (
        <p>
          <b>Suggested setting:</b> {s.setting}
        </p>
      )}
      {s.kind === "physical" && (
        <small>
          {s.title}: informational only — this needs a change in the building, so nothing is applied
          here.
        </small>
      )}
      <details className="roaming-details">
        <summary>Evidence</summary>
        <small>
          {s.title}:{" "}
          {hasSpan && (
            <>
              {when(ev.from)} to {when(ev.to)}.{" "}
            </>
          )}
          Devices affected: {ev?.client_count ?? 0}
          {clients.length > 0 && (
            <>
              {" "}
              (
              {clients
                .map((c) => (c.label ? c.label + " " : "") + (c.mac ?? c.mac_hint))
                .join(", ")}
              {(ev?.client_count ?? 0) > clients.length ? ", …" : ""})
            </>
          )}
          . Access points: {(s.devices ?? []).join(", ")}.
        </small>
        {figures.length > 0 && (
          <small>
            {figures
              .map((f) => f.label + ": " + f.value + (f.unit ? " " + f.unit : ""))
              .join("  |  ")}
          </small>
        )}
      </details>
    </div>
  );
}
