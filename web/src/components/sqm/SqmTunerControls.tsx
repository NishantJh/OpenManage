import { useEffect, useState } from "react";
import { RefreshCw, Undo2 } from "lucide-react";
import type { SqmSpeedTest, SqmTunerMode, SqmTunerSettings, SqmTunerSuggestion } from "../../types";
import { Button, Callout, Checkbox, Disclosure, Segmented, shortTime } from "../ui";
import { canSaveTunerSettings, formatMbps, modeDescription } from "./sqmTunerHelpers";
import type { AppliedTunerChange } from "./useSqmTuner";

type ModeControlsProps = {
  settings: SqmTunerSettings;
  busyKind: string;
  onSave: (mode: SqmTunerMode, scheduled: boolean, ackAuto: boolean) => Promise<boolean>;
  onCheckNow: () => Promise<void>;
  onClearNotice: () => void;
  showCheckNow?: boolean;
};

export function SqmTunerModeControls({
  settings,
  busyKind,
  onSave,
  onCheckNow,
  onClearNotice,
  showCheckNow = true,
}: ModeControlsProps) {
  const [draftMode, setDraftMode] = useState<SqmTunerMode>(settings.mode);
  const [draftScheduled, setDraftScheduled] = useState(settings.scheduled_tests);
  const [ackAuto, setAckAuto] = useState(false);

  useEffect(() => {
    setDraftMode(settings.mode);
    setDraftScheduled(settings.scheduled_tests);
    setAckAuto(false);
  }, [settings.mode, settings.scheduled_tests, settings.updated_at]);

  const busy = busyKind !== "";
  const saveCheck = canSaveTunerSettings({
    draftMode,
    savedMode: settings.mode,
    draftScheduled,
    savedScheduled: settings.scheduled_tests,
    ackAuto,
  });

  async function handleSave() {
    if (!saveCheck.allowed) return;
    const saved = await onSave(draftMode, draftScheduled, ackAuto);
    if (saved) setAckAuto(false);
  }

  return (
    <div className="sqm-tuner-section">
      <div className="sqm-tuner-mode-row">
        <Segmented
          label="Automatic tuning mode"
          value={draftMode}
          onChange={(next) => {
            setDraftMode(next);
            if (next !== "auto") setAckAuto(false);
            onClearNotice();
          }}
          options={[
            { value: "ask", label: "Ask first" },
            { value: "auto", label: "Auto within bounds" },
          ]}
        />
        <span className="muted sqm-tuner-mode-note">{modeDescription(draftMode)}</span>
      </div>

      {draftMode === "auto" && settings.mode !== "auto" && (
        <Checkbox
          checked={ackAuto}
          disabled={busy}
          onChange={setAckAuto}
          label="I understand turning Auto on allows automatic limit changes within bounds, which pauses the internet for a few seconds."
        />
      )}

      <Checkbox
        checked={draftScheduled}
        disabled={busy}
        onChange={(checked) => {
          setDraftScheduled(checked);
          onClearNotice();
        }}
        label="Run scheduled speed tests overnight"
        help="Off by default. Only runs off-peak after 5 minutes idle, and never on metered lines."
      />

      <div className="ui-cluster">
        <Button
          size="sm"
          variant="secondary"
          busy={busyKind === "mode"}
          disabled={busy || !saveCheck.allowed}
          onClick={() => void handleSave()}
        >
          Save settings
        </Button>
        {showCheckNow && (
          <Button
            size="sm"
            variant="secondary"
            icon={<RefreshCw size={14} aria-hidden="true" />}
            busy={busyKind === "run"}
            disabled={busy}
            onClick={() => void onCheckNow()}
          >
            Check now
          </Button>
        )}
      </div>
    </div>
  );
}

type UndoBannerProps = {
  lastApplied: AppliedTunerChange;
  busyKind: string;
  onUndo: () => Promise<boolean>;
};

export function SqmTunerUndoBanner({ lastApplied, busyKind, onUndo }: UndoBannerProps) {
  const [ackUndo, setAckUndo] = useState(false);

  useEffect(() => {
    setAckUndo(false);
  }, [lastApplied.appliedDownKbps, lastApplied.previousDownKbps]);

  return (
    <Callout tone="ok" title="Speed limit updated">
      <p>
        Changed download limit from {formatMbps(lastApplied.previousDownKbps)} to{" "}
        {formatMbps(lastApplied.appliedDownKbps)}. {lastApplied.detail ? lastApplied.detail : ""}
      </p>
      <Checkbox
        checked={ackUndo}
        disabled={busyKind !== ""}
        onChange={setAckUndo}
        label="I understand putting the previous limit back pauses the internet for a few seconds."
      />
      <div className="ui-inline-actions">
        <Button
          size="sm"
          variant="secondary"
          icon={<Undo2 size={14} aria-hidden="true" />}
          busy={busyKind === "undo"}
          disabled={busyKind !== "" || !ackUndo}
          onClick={() => void onUndo()}
        >
          Undo
        </Button>
      </div>
    </Callout>
  );
}

type DetailsProps = {
  settings: SqmTunerSettings;
  suggestion: SqmTunerSuggestion;
  history: SqmSpeedTest[];
};

export function SqmTunerDetails({ settings, suggestion, history }: DetailsProps) {
  return (
    <Disclosure title="Details">
      <div className="sqm-tuner-details">
        <p className="muted">
          SQM queue shaping uses <code>cake</code> (<code>piece_of_cake.qos</code>) and{" "}
          <code>tc</code> queue counters.
        </p>
        <dl className="sqm-tuner-dl">
          <div>
            <dt>Current download</dt>
            <dd>{suggestion.current_kbps > 0 ? `${suggestion.current_kbps} kbps` : "Not set"}</dd>
          </div>
          {suggestion.recommended_kbps > 0 && (
            <div>
              <dt>Recommended download</dt>
              <dd>{suggestion.recommended_kbps} kbps</dd>
            </div>
          )}
          {suggestion.max_kbps > 0 && (
            <div>
              <dt>Bounds (50–95%)</dt>
              <dd>
                {suggestion.min_kbps}–{suggestion.max_kbps} kbps
              </dd>
            </div>
          )}
          <div>
            <dt>Tuner mode</dt>
            <dd>
              {settings.mode} · scheduled tests {settings.scheduled_tests ? "on" : "off"}
            </dd>
          </div>
        </dl>
        {history.length > 0 && (
          <div>
            <b>Recent speed tests</b>
            <ul className="sqm-tuner-history">
              {history
                .slice(-5)
                .reverse()
                .map((h, i) => (
                  <li key={`${h.tested_at}-${i}`}>
                    {shortTime(h.tested_at)} · {h.down_mbps.toFixed(1)} / {h.up_mbps.toFixed(1)}{" "}
                    Mbps · idle {h.idle_ms} ms, loaded {h.loaded_ms} ms
                    {h.host ? ` (${h.host})` : ""}
                    {h.metered ? " · metered" : ""}
                    {h.shaped ? " · capped by smart queue" : ""}
                  </li>
                ))}
            </ul>
          </div>
        )}
      </div>
    </Disclosure>
  );
}
