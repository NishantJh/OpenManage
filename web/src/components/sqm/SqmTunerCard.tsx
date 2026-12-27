import { LongJobProgress } from "../LongJob";
import { Gauge, RefreshCw } from "lucide-react";
import type { Device, Role, SqmTunerState } from "../../types";
import { Button, Callout, Card, Skeleton, StatusPill, shortTime } from "../ui";
import {
  NEVER_WHILE_BUSY_TEXT,
  formatMbps,
  hasActionableSuggestion,
  modeStatusLabel,
  plainBoundsText,
  plainSuggestionReason,
} from "./sqmTunerHelpers";
import { SqmTunerDetails, SqmTunerModeControls, SqmTunerUndoBanner } from "./SqmTunerControls";
import SqmNightPanel from "./SqmNightPanel";
import { SqmTunerSuggestionForm } from "./SqmTunerSuggestionForm";
import { type AppliedTunerChange, useSqmTuner } from "./useSqmTuner";

export type { AppliedTunerChange } from "./useSqmTuner";
export type SqmTunerVariant = "settings" | "home";

export type SqmTunerCardProps = {
  device: Device;
  role: Role | string;
  variant?: SqmTunerVariant;
  sqmUnlocked: boolean;
  currentUploadKbps?: number;
  initialState?: SqmTunerState | null;
  initialLastApplied?: AppliedTunerChange | null;
  onStateChange?: (state: SqmTunerState | null) => void;
  onLastAppliedChange?: (applied: AppliedTunerChange | null) => void;
  onApplied?: () => void;
  onOpenSettings?: () => void;
};

export default function SqmTunerCard({
  device,
  role,
  variant = "settings",
  sqmUnlocked,
  currentUploadKbps,
  initialState,
  initialLastApplied = null,
  onStateChange,
  onLastAppliedChange,
  onApplied,
  onOpenSettings,
}: SqmTunerCardProps) {
  const tuner = useSqmTuner({
    deviceId: device.id,
    role,
    sqmUnlocked,
    currentUploadKbps,
    initialState,
    initialLastApplied,
    onStateChange,
    onLastAppliedChange,
    onApplied,
  });

  if (!sqmUnlocked || role !== "admin") return null;

  const title = variant === "home" ? "Smooth internet limit" : "Smooth internet tuner";
  const subtitle =
    variant === "home" ? device.name : "Adjusts your speed limit based on measured speed and lag.";

  if (tuner.phase === "loading" && !tuner.state) {
    return (
      <Card
        icon={<Gauge size={17} aria-hidden="true" />}
        tone="teal"
        title={title}
        subtitle={subtitle}
      >
        <Skeleton rows={3} label="Loading tuner settings" />
      </Card>
    );
  }

  if (tuner.phase === "error" && !tuner.state) {
    return (
      <Card
        icon={<Gauge size={17} aria-hidden="true" />}
        tone="teal"
        title={title}
        subtitle={subtitle}
      >
        <Callout tone="error" title="Could not load tuner settings">
          <p>{tuner.error}</p>
          <div className="ui-inline-actions">
            <Button size="sm" variant="secondary" onClick={() => tuner.load()}>
              Try again
            </Button>
          </div>
        </Callout>
      </Card>
    );
  }

  if (!tuner.state) return null;

  const { settings, suggestion } = tuner.state;
  const history = tuner.state.history ?? [];
  const actionable = hasActionableSuggestion(suggestion);

  if (variant === "settings") {
    const lastTest = history.length > 0 ? history[history.length - 1] : undefined;
    const currentDown = suggestion.current_kbps;
    const currentUp = currentUploadKbps ?? 0;
    const ringPct =
      suggestion.max_kbps > 0
        ? Math.min(100, Math.max(0, Math.round((currentDown / suggestion.max_kbps) * 100)))
        : 0;
    const limited = currentDown > 0 || currentUp > 0;
    return (
      <div className="ui-page-stack sqm-tuner-focus">
        <Card
          className="sqm-tuner-hero"
          icon={<Gauge size={17} aria-hidden="true" />}
          tone="teal"
          title={title}
          subtitle={subtitle}
          action={
            <StatusPill tone={settings.mode === "auto" ? "ok" : "mute"}>
              {modeStatusLabel(settings.mode)}
            </StatusPill>
          }
        >
          <div className="sqm-tuner-hero-body">
            <div className="sqm-tuner-ring" aria-hidden="true">
              <svg viewBox="0 0 80 80">
                <circle className="sqm-tuner-ring-track" cx="40" cy="40" r="34" />
                <circle
                  className="sqm-tuner-ring-value"
                  cx="40"
                  cy="40"
                  r="34"
                  strokeDasharray={`${(ringPct / 100) * 213.6} 213.6`}
                />
              </svg>
              <div className="sqm-tuner-ring-label">
                <b>{formatMbps(currentDown)}</b>
                <small>down</small>
              </div>
            </div>
            <div className="sqm-tuner-hero-copy">
              <div className="sqm-tuner-hero-pills">
                <StatusPill tone={limited ? "ok" : "mute"}>
                  {limited ? "Smart queue on" : "Smart queue not set up"}
                </StatusPill>
              </div>
              <div className="sqm-tuner-hero-limits">
                <span>
                  <b>{formatMbps(currentDown)}</b> down
                </span>
                <span>
                  <b>{currentUp > 0 ? formatMbps(currentUp) : "Not set"}</b> up
                </span>
              </div>
              <p className="muted">
                {lastTest ? `Last test ${shortTime(lastTest.tested_at)}` : "No speed test yet."}
              </p>
            </div>
            <Button
              size="sm"
              variant="secondary"
              icon={<RefreshCw size={14} aria-hidden="true" />}
              busy={tuner.busyKind === "run"}
              disabled={tuner.busyKind !== ""}
              onClick={() => tuner.runCheckNow()}
            >
              Check now
            </Button>
          </div>
        </Card>
        <section className="ui-card sqm-tuner-steps">
          <div className="ui-card-body">
            <div className="sqm-tuner-step">
              <span className="sqm-tuner-step-num">1</span>
              <div className="sqm-tuner-step-body">
                <h3>Choose how limits change</h3>
                <SqmTunerModeControls
                  settings={settings}
                  busyKind={tuner.busyKind}
                  onSave={tuner.saveMode}
                  onCheckNow={tuner.runCheckNow}
                  onClearNotice={() => tuner.setNotice(null)}
                  showCheckNow={false}
                />
              </div>
            </div>
            <div className="sqm-tuner-step">
              <span className="sqm-tuner-step-num">2</span>
              <div className="sqm-tuner-step-body">
                <h3>Run a speed test</h3>
                <p className="muted sqm-tuner-rule">{NEVER_WHILE_BUSY_TEXT}</p>
                <div className="ui-cluster">
                  <Button
                    size="sm"
                    variant="secondary"
                    icon={<RefreshCw size={14} aria-hidden="true" />}
                    busy={tuner.busyKind === "run"}
                    disabled={tuner.busyKind !== ""}
                    onClick={() => tuner.runCheckNow()}
                  >
                    Check now
                  </Button>
                  {lastTest && (
                    <span className="muted small">Last test {shortTime(lastTest.tested_at)}</span>
                  )}
                </div>
                <LongJobProgress
                  kind="sqm_tuner"
                  target={device.id}
                  active={tuner.busyKind === "run"}
                />
              </div>
            </div>
            <div className="sqm-tuner-step">
              <span className="sqm-tuner-step-num">3</span>
              <div className="sqm-tuner-step-body">
                <h3>Review the suggestion</h3>
                {tuner.error && <Callout tone="error">{tuner.error}</Callout>}
                {tuner.notice && <Callout tone={tuner.notice.tone}>{tuner.notice.text}</Callout>}
                {tuner.lastApplied && (
                  <SqmTunerUndoBanner
                    lastApplied={tuner.lastApplied}
                    busyKind={tuner.busyKind}
                    onUndo={tuner.undoLimit}
                  />
                )}
                {actionable ? (
                  <SqmTunerSuggestionForm
                    suggestion={suggestion}
                    history={history}
                    currentUploadKbps={currentUploadKbps}
                    variant={variant}
                    busyKind={tuner.busyKind}
                    onApply={tuner.applyLimit}
                    onError={tuner.setError}
                    onOpenSettings={onOpenSettings}
                  />
                ) : (
                  <Callout tone="info">
                    <p>
                      {plainSuggestionReason(suggestion) ||
                        "No speed limit change is suggested right now."}{" "}
                      {plainBoundsText(suggestion)}
                    </p>
                  </Callout>
                )}
              </div>
            </div>
            <SqmTunerDetails settings={settings} suggestion={suggestion} history={history} />
          </div>
        </section>
        <Card
          className="sqm-night-card"
          icon={<Gauge size={17} aria-hidden="true" />}
          tone="cyan"
          title="Find best settings"
          subtitle="Measures your real line speed with smart queue paused, tries a few limits, and shows the best one."
        >
          <SqmNightPanel
            key={`${device.id}:${settings.mode}`}
            deviceId={device.id}
            role={role}
            sqmUnlocked={sqmUnlocked}
            onApplied={onApplied}
            hideHeading
          />
        </Card>
      </div>
    );
  }

  return (
    <Card
      icon={<Gauge size={17} aria-hidden="true" />}
      tone="teal"
      title={title}
      subtitle={subtitle}
      action={
        <StatusPill tone={settings.mode === "auto" ? "ok" : "mute"}>
          {modeStatusLabel(settings.mode)}
        </StatusPill>
      }
      className="sqm-tuner-card"
    >
      <div className="ui-stack">
        <p className="muted sqm-tuner-rule">{NEVER_WHILE_BUSY_TEXT}</p>

        {tuner.error && <Callout tone="error">{tuner.error}</Callout>}
        {tuner.notice && <Callout tone={tuner.notice.tone}>{tuner.notice.text}</Callout>}

        {tuner.lastApplied && (
          <SqmTunerUndoBanner
            lastApplied={tuner.lastApplied}
            busyKind={tuner.busyKind}
            onUndo={tuner.undoLimit}
          />
        )}

        {actionable ? (
          <SqmTunerSuggestionForm
            suggestion={suggestion}
            history={history}
            currentUploadKbps={currentUploadKbps}
            variant={variant}
            busyKind={tuner.busyKind}
            onApply={tuner.applyLimit}
            onError={tuner.setError}
            onOpenSettings={onOpenSettings}
          />
        ) : null}

        <SqmTunerDetails settings={settings} suggestion={suggestion} history={history} />
      </div>
    </Card>
  );
}
