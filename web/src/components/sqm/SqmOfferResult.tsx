import { Button, Callout, Disclosure, StatusPill, Loading } from "../ui";
import type { SqmApplyResponse, SqmOfferState, SqmSpeedTest } from "../../types";
import {
  formatKbps,
  formatSpeedMbps,
  gradeTone,
  latencyGrade,
  speedRatioLabel,
  sqmVerdict,
} from "./sqmHelpers";

export type SqmOfferResultProps = {
  routerName: string;
  metered: boolean;
  beforeSpeed: SqmSpeedTest | null;
  afterSpeed: SqmSpeedTest | null;
  afterBusy: boolean;
  afterProgress: number;
  afterError?: string;
  state: SqmOfferState;
  applyResult: SqmApplyResponse | null;
  initialDetailsOpen?: boolean;
  onSkipAfter: () => void;
  onRetryAfter: () => void;
  onDone: () => void;
  // Offered when the after check shows no gain. Absent in older callers.
  onUndo?: () => void;
  undoBusy?: boolean;
  undoError?: string;
  undone?: boolean;
};

export default function SqmOfferResult({
  routerName,
  metered,
  beforeSpeed,
  afterSpeed,
  afterBusy,
  afterProgress,
  afterError = "",
  state,
  applyResult,
  initialDetailsOpen = false,
  onSkipAfter,
  onRetryAfter,
  onDone,
  onUndo,
  undoBusy = false,
  undoError = "",
  undone = false,
}: SqmOfferResultProps) {
  if (afterBusy) {
    return (
      <div className="sqm-step-body">
        <h3>Measuring lag after turning on smooth internet</h3>
        <p className="muted">
          Running a quick follow-up check on {routerName} to compare busy-link lag before and after.
        </p>
        <progress
          className="sqm-progress"
          value={afterProgress}
          max={100}
          aria-label="Follow-up speed test progress"
        />
        <p className="sqm-progress-status muted" role="status">
          <Loading label="Testing busy-link lag with smooth internet active…" />
        </p>
        <div className="modal-actions">
          <Button onClick={onSkipAfter}>Skip check and show summary</Button>
        </div>
      </div>
    );
  }

  const beforeGrade = beforeSpeed
    ? latencyGrade(beforeSpeed.idle_ms, beforeSpeed.loaded_ms)
    : latencyGrade(0, 0);
  const afterGrade = afterSpeed
    ? latencyGrade(afterSpeed.idle_ms, afterSpeed.loaded_ms)
    : state.grade.letter
      ? state.grade
      : latencyGrade(0, 0);

  const sameLongDetail =
    Boolean(beforeGrade.letter && beforeGrade.letter === afterGrade.letter) &&
    afterGrade.detail.length > 25;
  const afterDescription = sameLongDetail
    ? "Lag under load stayed at this same grade."
    : afterGrade.detail;

  const verdict = metered ? "unknown" : sqmVerdict(beforeSpeed, afterSpeed);
  const worse = verdict === "worse" && !undone;
  const unverified = !metered && verdict === "unknown" && !undone;

  return (
    <div className="sqm-step-body">
      {undone ? (
        <Callout tone="ok" title={`Smooth internet is off again for ${routerName}`}>
          Your router is back to how it was before. You can try again from Settings.
        </Callout>
      ) : worse ? (
        <Callout tone="warn" title="Smooth internet is on, but it did not help">
          The busy-link check scored Grade {afterGrade.letter} after, against Grade{" "}
          {beforeGrade.letter} before. We suggest turning it off. If you keep it, check with an
          online bufferbloat test first.
        </Callout>
      ) : unverified ? (
        <Callout tone="info" title={`Smooth internet is on for ${routerName}`}>
          We could not confirm it helped because the after check did not finish. Try the check
          again, or turn it off if your internet feels slower.
        </Callout>
      ) : (
        <Callout tone="ok" title={`Smooth internet is on for ${routerName}`}>
          Your router now keeps calls and games responsive when other devices download large files.
        </Callout>
      )}

      {metered ? (
        <Callout tone="info">
          Metered line: one capped run, no schedule, so loaded before/after grading stayed off.
          {beforeSpeed && (
            <>
              {" "}
              Measured {formatSpeedMbps(beforeSpeed.down_mbps)} down ·{" "}
              {formatSpeedMbps(beforeSpeed.up_mbps)} up.
            </>
          )}
        </Callout>
      ) : (
        <div className="sqm-grades">
          <div className="sqm-grade-card">
            <span className="sqm-grade-label">Before</span>
            <div className="sqm-grade-badge">
              {beforeGrade.letter ? (
                <StatusPill tone={gradeTone(beforeGrade.letter)}>
                  Grade {beforeGrade.letter}
                </StatusPill>
              ) : (
                <StatusPill tone="mute">Not measured</StatusPill>
              )}
            </div>
            <p className="sqm-grade-detail">{beforeGrade.detail}</p>
            {beforeSpeed && (
              <p className="sqm-grade-detail muted">
                {formatSpeedMbps(beforeSpeed.down_mbps)} down ·{" "}
                {formatSpeedMbps(beforeSpeed.up_mbps)} up
              </p>
            )}
          </div>
          <div className="sqm-grade-card">
            <span className="sqm-grade-label">After</span>
            <div className="sqm-grade-badge">
              {afterGrade.letter ? (
                <StatusPill tone={gradeTone(afterGrade.letter)}>
                  Grade {afterGrade.letter}
                </StatusPill>
              ) : (
                <StatusPill tone="mute">Not measured</StatusPill>
              )}
            </div>
            <p className="sqm-grade-detail">{afterDescription}</p>
            {afterSpeed && (
              <p className="sqm-grade-detail muted">
                {formatSpeedMbps(afterSpeed.down_mbps)} down · {formatSpeedMbps(afterSpeed.up_mbps)}{" "}
                up
              </p>
            )}
          </div>
        </div>
      )}

      {afterError && (
        <Callout tone="warn" title="Could not measure after score">
          <p>{afterError}</p>
          <Button size="sm" variant="secondary" onClick={onRetryAfter}>
            Try after check again
          </Button>
        </Callout>
      )}

      <Disclosure title="Details" open={initialDetailsOpen}>
        <dl className="sqm-details-grid">
          {beforeSpeed && (
            <div>
              <dt>Before speed test</dt>
              <dd>
                {formatSpeedMbps(beforeSpeed.down_mbps)} down ·{" "}
                {formatSpeedMbps(beforeSpeed.up_mbps)} up · idle {beforeSpeed.idle_ms} ms · loaded{" "}
                {beforeSpeed.loaded_ms} ms
                {beforeGrade.letter ? ` (+${beforeGrade.increase_ms} ms)` : ""} · {beforeSpeed.host}
              </dd>
            </div>
          )}
          {afterSpeed && (
            <div>
              <dt>After speed test</dt>
              <dd>
                {formatSpeedMbps(afterSpeed.down_mbps)} down · {formatSpeedMbps(afterSpeed.up_mbps)}{" "}
                up · idle {afterSpeed.idle_ms} ms · loaded {afterSpeed.loaded_ms} ms (+
                {afterGrade.increase_ms} ms) · {afterSpeed.host}
              </dd>
            </div>
          )}
          <div>
            <dt>SQM configuration</dt>
            <dd>
              SQM · {state.plan.qdisc} ({state.plan.script}) ·{" "}
              {formatKbps(state.plan.download_kbps)} down / {formatKbps(state.plan.upload_kbps)} up
              ({speedRatioLabel(beforeSpeed)} limit, plus 1–3% overhead) on{" "}
              {state.plan.interface || "WAN"}
              {applyResult?.change_id ? ` · change #${applyResult.change_id}` : ""}
            </dd>
          </div>
        </dl>
      </Disclosure>

      {undoError && <Callout tone="error">{undoError}</Callout>}

      <div className="modal-actions">
        {(worse || unverified) && onUndo && applyResult?.change_id ? (
          <Button
            busy={undoBusy}
            variant={worse ? "primary" : "secondary"}
            onClick={onUndo}
            disabled={undoBusy}
          >
            {undoBusy ? "Turning off…" : "Turn smooth internet off"}
          </Button>
        ) : null}
        <Button variant={worse && onUndo ? "secondary" : "primary"} onClick={onDone}>
          {worse && onUndo ? "Keep it on" : "Done"}
        </Button>
      </div>
    </div>
  );
}
