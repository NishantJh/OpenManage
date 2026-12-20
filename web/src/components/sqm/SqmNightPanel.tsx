import { useEffect, useState } from "react";
import { MoonStar, Search } from "lucide-react";
import type { Role, SqmNightRun, SqmNightRunStatus } from "../../types";
import { useOptionalUIPrefs } from "../../useUIPrefs";
import { Button, Callout, Checkbox, Disclosure, Field, Select, TextInput, shortTime } from "../ui";
import { formatMbps, formatMbpsNumber } from "./sqmTunerHelpers";
import { useSqmNight } from "./useSqmNight";

export const NIGHT_PAUSE_TEXT =
  "The test pauses smart queue and the internet drops for a few seconds, several times, over about 10 minutes. Wi-Fi stays connected. Your old limits come back if anything fails.";

const hh = (h: number) => `${String(h).padStart(2, "0")}:00`;
const QUIET = "quiet";
const HOURS = [
  { value: QUIET, label: "Quiet hours (automatic)" },
  ...Array.from({ length: 24 }, (_, h) => ({ value: String(h), label: hh(h) })),
];

/** Mbit/s text to kbit/s; "" is automatic (0); null is invalid (0.1 to 1000 Mbit/s). */
export function parseBusyLimit(text: string): number | null {
  const t = text.trim();
  if (t === "") return 0;
  const n = Number(t);
  if (!Number.isFinite(n) || n < 0.1 || n > 1000) return null;
  return Math.round(n * 1000);
}

/** Mbit/s text to kbit/s; "" is not set (0); null is invalid (1 to 100000 Mbit/s). */
export function parsePlanSpeed(text: string): number | null {
  const t = text.trim();
  if (t === "") return 0;
  const n = Number(t);
  if (!Number.isFinite(n) || n < 1 || n > 100000) return null;
  return Math.round(n * 1000);
}

export function quietNote(
  q: { ok: boolean; hour: number; days: number },
  fixedHour: number,
): string {
  const end = (q.hour + 3) % 24;
  return q.ok
    ? `Quietest time on your line: ${hh(q.hour)} to ${hh(end)}, learned from ${q.days} days of usage.`
    : `Still learning your quiet hours (needs about 3 days of usage). Until then tests start at ${hh(fixedHour)}.`;
}

export function nightStatusLabel(s: SqmNightRunStatus): string {
  switch (s) {
    case "running":
      return "Running";
    case "kept":
      return "Best limits kept";
    case "unchanged":
      return "Already the best";
    case "suggested":
      return "Ready to apply";
    case "applied":
      return "Applied";
    case "superseded":
      return "Replaced by a newer test";
    case "skipped":
      return "Skipped, nothing changed";
    case "restore_failed":
      return "Needs a check: old limits not restored";
    default:
      return "Failed, old limits restored";
  }
}

export function browserZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

function lagText(c: { bloat_ms: number; loaded_ms: number }): string {
  return c.loaded_ms > 0 ? `+${c.bloat_ms} ms lag under load` : "lag not measured";
}

export function NightResult({ run }: { run: SqmNightRun }) {
  return (
    <div className="sqm-night-result">
      <p className="muted">
        Your line measured {run.base_down_mbps.toFixed(0)} / {run.base_up_mbps.toFixed(0)} Mbit/s
        with smart queue paused.
        {run.base_bloat_ms > 0 ? ` Without it, lag under load was +${run.base_bloat_ms} ms.` : ""}
      </p>
      <ul className="sqm-tuner-history">
        {run.candidates.map((c) => (
          <li key={c.fraction}>
            {Math.round(c.fraction * 100)}%: {formatMbps(c.down_kbps)} down,{" "}
            {c.error ? `failed (${c.error})` : lagText(c)}
            {c.down_kbps === run.chosen_down_kbps ? " · best" : ""}
          </li>
        ))}
      </ul>
    </div>
  );
}

type Props = {
  deviceId: string;
  role: Role | string;
  sqmUnlocked: boolean;
  onApplied?: () => void;
  hideHeading?: boolean;
};

/** Find best settings (any time, suggest only) and night tune (Auto mode only). */
export default function SqmNightPanel({
  deviceId,
  role,
  sqmUnlocked,
  onApplied,
  hideHeading = false,
}: Props) {
  const night = useSqmNight({ deviceId, role, sqmUnlocked, onApplied });
  const [ackRun, setAckRun] = useState(false);
  const [ackApply, setAckApply] = useState(false);
  const [ackNight, setAckNight] = useState(false);
  const [draftOn, setDraftOn] = useState(false);
  const [draftHour, setDraftHour] = useState(QUIET);
  const [draftLimit, setDraftLimit] = useState("");
  const [draftPlanDown, setDraftPlanDown] = useState("");
  const [draftPlanUp, setDraftPlanUp] = useState("");
  const expert = useOptionalUIPrefs()?.simple === false;
  const st = night.state;

  useEffect(() => {
    if (!st) return;
    setDraftOn(st.settings.night_tune);
    setDraftHour(st.settings.night_hour_auto ? QUIET : String(st.settings.night_hour));
    setDraftLimit(formatMbpsNumber(st.settings.busy_limit_kbps));
    setDraftPlanDown(formatMbpsNumber(st.settings.plan_down_kbps));
    setDraftPlanUp(formatMbpsNumber(st.settings.plan_up_kbps));
    setAckNight(false);
  }, [
    st?.settings.night_tune,
    st?.settings.night_hour,
    st?.settings.night_hour_auto,
    st?.settings.busy_limit_kbps,
    st?.settings.plan_down_kbps,
    st?.settings.plan_up_kbps,
  ]);

  if (!sqmUnlocked || role !== "admin") return null;
  if (!st) return night.error ? <Callout tone="error">{night.error}</Callout> : null;

  const isAuto = st.mode === "auto";
  const zone = st.settings.night_tz !== "UTC" ? st.settings.night_tz : browserZone();
  const suggestion = st.suggestion;
  const lastRun = st.runs[0];
  const draftAuto = draftHour === QUIET;
  const limitKbps = parseBusyLimit(draftLimit);
  const planDownKbps = parsePlanSpeed(draftPlanDown);
  const planUpKbps = parsePlanSpeed(draftPlanUp);
  const planInvalid = planDownKbps === null || planUpKbps === null;
  const changed =
    draftOn !== st.settings.night_tune ||
    draftAuto !== st.settings.night_hour_auto ||
    (!draftAuto && Number(draftHour) !== st.settings.night_hour) ||
    (expert && limitKbps !== null && limitKbps !== st.settings.busy_limit_kbps) ||
    (expert && planDownKbps !== null && planDownKbps !== st.settings.plan_down_kbps) ||
    (expert && planUpKbps !== null && planUpKbps !== st.settings.plan_up_kbps);
  const needAck = draftOn && !st.settings.night_tune;
  const busy = night.busy !== "" || st.running;

  return (
    <div className="sqm-tuner-section sqm-night">
      {!hideHeading && (
        <>
          <h4 className="sqm-tuner-heading">
            <Search size={15} aria-hidden="true" /> Find best settings
          </h4>
          <p className="muted sqm-tuner-reason">
            Measures your real line speed with smart queue paused, tries a few limits, and shows the
            best one. Nothing changes until you apply it.
          </p>
        </>
      )}
      {night.error && <Callout tone="error">{night.error}</Callout>}
      {night.notice && <Callout tone="ok">{night.notice}</Callout>}
      {st.running && (
        <Callout tone="info" title="Testing your line">
          Smart queue is paused for the test and comes back when it ends. This takes about 10
          minutes. You can leave this page.
        </Callout>
      )}
      {!st.running && (
        <>
          <Checkbox
            checked={ackRun}
            disabled={busy}
            onChange={setAckRun}
            label="I understand the internet pauses for a few seconds, several times."
            help={NIGHT_PAUSE_TEXT}
          />
          <div className="ui-cluster">
            <Button
              size="sm"
              variant="secondary"
              icon={<Search size={14} aria-hidden="true" />}
              busy={night.busy === "run"}
              disabled={busy || !ackRun}
              onClick={() => void night.runNow()}
            >
              Find best settings
            </Button>
          </div>
        </>
      )}

      {suggestion && !st.running && (
        <Callout tone="ok" title="Best settings found">
          <p>
            Set download to <b>{formatMbps(suggestion.chosen_down_kbps)}</b> and upload to{" "}
            <b>{formatMbps(suggestion.chosen_up_kbps)}</b> (now{" "}
            {formatMbps(suggestion.prior_down_kbps)} / {formatMbps(suggestion.prior_up_kbps)}).{" "}
            {suggestion.note}
          </p>
          <NightResult run={suggestion} />
          <Checkbox
            checked={ackApply}
            disabled={busy}
            onChange={setAckApply}
            label="I understand applying restarts smart queue and the internet pauses for a few seconds."
          />
          <div className="ui-inline-actions">
            <Button
              size="sm"
              variant="primary"
              busy={night.busy === "apply"}
              disabled={busy || !ackApply}
              onClick={() => void night.applySuggestion(suggestion.id)}
            >
              Apply these limits
            </Button>
          </div>
        </Callout>
      )}

      {lastRun && lastRun.status === "restore_failed" && (
        <Callout tone="error" title="Check smart queue on this device">
          <p>{lastRun.note}</p>
        </Callout>
      )}

      <h4 className="sqm-tuner-heading">
        <MoonStar size={15} aria-hidden="true" /> Night tune
      </h4>
      {isAuto ? (
        <>
          <Checkbox
            checked={draftOn}
            disabled={busy}
            onChange={setDraftOn}
            label="Re-tune smart queue every night"
            help="Runs the same test while the line is quiet and keeps the best limits. Skips a busy night or a metered line."
          />
          <div className="sqm-night-when">
            <Select
              label="Start at"
              value={draftHour}
              onChange={setDraftHour}
              options={HOURS}
              disabled={busy || !draftOn}
            />
            <span className="muted sqm-tuner-mode-note">
              {draftAuto
                ? quietNote(st.quiet, st.settings.night_hour)
                : `Local time (${zone}). The test takes about 10 minutes.`}
            </span>
          </div>
          {expert && (
            <Field
              label="Busy limit (Mbit/s)"
              help={`A test waits while other devices use more than this. Leave empty for automatic (now ${formatMbps(st.busy_limit_kbps)}). Low limits can stop tests from ever running; high ones can lag your household.`}
              htmlFor="sqm-busy-limit"
            >
              <TextInput
                id="sqm-busy-limit"
                name="busy_limit_mbps"
                inputMode="decimal"
                value={draftLimit}
                placeholder="Automatic"
                disabled={busy}
                invalid={limitKbps === null}
                ariaDescribedBy={limitKbps === null ? "sqm-busy-limit-error" : undefined}
                onChange={setDraftLimit}
              />
              {limitKbps === null && (
                <p id="sqm-busy-limit-error" className="sqm-tuner-field-error">
                  Enter a number from 0.1 to 1000 Mbit/s, or clear the field for automatic.
                </p>
              )}
            </Field>
          )}
          {expert && (
            <>
              <Field
                label="Plan speed down (Mbit/s)"
                help="The download speed your internet provider sells. Optional. A test far below it never lowers your limits on its own, and a test above it is capped. Leave empty if unsure."
                htmlFor="sqm-plan-down"
              >
                <TextInput
                  id="sqm-plan-down"
                  name="plan_down_mbps"
                  inputMode="decimal"
                  value={draftPlanDown}
                  placeholder="Not set"
                  disabled={busy}
                  invalid={planDownKbps === null}
                  ariaDescribedBy={planDownKbps === null ? "sqm-plan-error" : undefined}
                  onChange={setDraftPlanDown}
                />
              </Field>
              <Field
                label="Plan speed up (Mbit/s)"
                help="The upload speed your internet provider sells. Optional."
                htmlFor="sqm-plan-up"
              >
                <TextInput
                  id="sqm-plan-up"
                  name="plan_up_mbps"
                  inputMode="decimal"
                  value={draftPlanUp}
                  placeholder="Not set"
                  disabled={busy}
                  invalid={planUpKbps === null}
                  ariaDescribedBy={planUpKbps === null ? "sqm-plan-error" : undefined}
                  onChange={setDraftPlanUp}
                />
              </Field>
              {planInvalid && (
                <p id="sqm-plan-error" className="sqm-tuner-field-error">
                  Enter a number from 1 to 100000 Mbit/s, or clear the field.
                </p>
              )}
            </>
          )}
          {needAck && (
            <Checkbox
              checked={ackNight}
              disabled={busy}
              onChange={setAckNight}
              label="I understand each night run pauses the internet for a few seconds, several times."
            />
          )}
          <div className="ui-cluster">
            <Button
              size="sm"
              variant="secondary"
              busy={night.busy === "save"}
              disabled={
                busy ||
                !changed ||
                (needAck && !ackNight) ||
                (expert && (limitKbps === null || planInvalid))
              }
              onClick={() =>
                void night.saveSettings(
                  {
                    night_tune: draftOn,
                    night_hour: draftAuto ? st.settings.night_hour : Number(draftHour),
                    night_tz: zone,
                    night_hour_auto: draftAuto,
                    busy_limit_kbps:
                      expert && limitKbps !== null ? limitKbps : st.settings.busy_limit_kbps,
                    plan_down_kbps:
                      expert && planDownKbps !== null ? planDownKbps : st.settings.plan_down_kbps,
                    plan_up_kbps:
                      expert && planUpKbps !== null ? planUpKbps : st.settings.plan_up_kbps,
                  },
                  ackNight,
                )
              }
            >
              Save night tune
            </Button>
          </div>
        </>
      ) : (
        <p className="muted sqm-tuner-reason">
          Night tune needs Auto mode: switch the tuner to Auto above, then come back here.
        </p>
      )}

      {st.runs.length > 0 && (
        <Disclosure title="Past tests">
          <ul className="sqm-tuner-history">
            {st.runs.map((r) => (
              <li key={r.id}>
                {shortTime(r.started_at)} · {r.trigger === "schedule" ? "Night" : "On demand"} ·{" "}
                {nightStatusLabel(r.status)}
                {r.chosen_down_kbps > 0 ? ` · ${formatMbps(r.chosen_down_kbps)} down` : ""}
                {r.note ? ` · ${r.note}` : ""}
              </li>
            ))}
          </ul>
        </Disclosure>
      )}
    </div>
  );
}
