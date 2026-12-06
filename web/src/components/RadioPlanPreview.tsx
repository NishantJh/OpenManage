import { useState } from "react";
import { SlidersHorizontal } from "lucide-react";
import { apiJSON } from "../api";
import type { AdvisorRadioBatch, AdvisorRadioItem, AdvisorRadioPlan } from "../types";
import {
  Button,
  Callout,
  DataTable,
  Disclosure,
  EmptyState,
  RefreshButton,
  Skeleton,
  timeAgo,
} from "./ui";

// Read-only preview of the exact channel and power changes "Make my Wi-Fi better" would make.
// It never applies anything; applying stays in the optimize panel, with a backup and undo.
export default function RadioPlanPreview({ onOpenOptimize }: { onOpenOptimize: () => void }) {
  const [plan, setPlan] = useState<AdvisorRadioPlan | null>(null),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(false);
  async function load() {
    setLoading(true);
    setError("");
    try {
      setPlan(
        await apiJSON<AdvisorRadioPlan>(
          "/api/wifi/advisor/radio-plan",
          "GET",
          undefined,
          "Could not build the radio plan",
        ),
      );
    } catch {
      setError("Could not build the radio plan. Try again.");
    } finally {
      setLoading(false);
    }
  }
  const empty = plan && plan.batches.length === 0 && plan.skipped.length === 0;
  return (
    <Disclosure
      title="Exact radio changes"
      icon={<SlidersHorizontal size={16} />}
      onToggle={(open) => {
        if (open && !plan && !loading) void load();
      }}
    >
      <div className="ui-stack">
        <p className="muted">
          Which channels and power levels Make my Wi-Fi better would change. Nothing changes here.
        </p>
        {plan && (
          <div className="ui-controls-row">
            <RefreshButton readDevices onRefresh={load} />
            <small className="muted">
              Built from the last saved settings, {timeAgo(plan.generated_at)}.
            </small>
          </div>
        )}
        {loading && !plan && <Skeleton rows={3} label="Building the radio plan" />}
        {error && (
          <Callout tone="error">
            {error}{" "}
            <Button size="sm" onClick={() => void load()}>
              Try again
            </Button>
          </Callout>
        )}
        {plan && (
          <>
            {plan.batches.map((b: AdvisorRadioBatch) => (
              <div key={b.device_id} className="ui-stack">
                <b>
                  {b.device_name}{" "}
                  <small className="muted">
                    · {b.role === "router" ? "Router" : "Access point"}
                  </small>
                </b>
                <DataTable<AdvisorRadioItem>
                  ariaLabel={"Radio changes for " + b.device_name}
                  rowKey={(i) => i.setting}
                  rows={b.items}
                  columns={[
                    { key: "label", label: "Setting", render: (i) => i.label },
                    {
                      key: "old",
                      label: "Now",
                      render: (i) => <code>{i.old_value || "not set"}</code>,
                    },
                    {
                      key: "new",
                      label: "Suggested",
                      render: (i) => <code>{i.new_value || "removed"}</code>,
                    },
                  ]}
                />
              </div>
            ))}
            {plan.skipped.length > 0 && (
              <Callout tone="info" title="Not changed">
                {plan.skipped.map((s) => (
                  <p key={s.device_name + s.item}>
                    {s.device_name}: {s.item}. {s.reason}
                  </p>
                ))}
              </Callout>
            )}
            {plan.physical.length > 0 && (
              <Callout tone="warn" title="Needs a hand, not a setting">
                {plan.physical.map((t) => (
                  <p key={t}>{t}</p>
                ))}
              </Callout>
            )}
            {plan.notes.map((n) => (
              <p key={n} className="muted">
                {n}
              </p>
            ))}
            {empty && (
              <EmptyState
                picture="success"
                title="No channel or power changes needed. Check again after a few days of use."
              />
            )}
            {!empty && (
              <>
                <p className="muted">
                  To make these changes with a backup and undo, use Make my Wi-Fi better.
                </p>
                <div>
                  <Button onClick={onOpenOptimize}>Open Make my Wi-Fi better</Button>
                </div>
              </>
            )}
          </>
        )}
      </div>
    </Disclosure>
  );
}
