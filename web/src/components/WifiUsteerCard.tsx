import { useEffect, useState } from "react";
import { Radio, RefreshCw, RotateCcw, SlidersHorizontal, Undo2 } from "lucide-react";
import { apiJSON } from "../api";
import { navigate, pathOf } from "../nav";
import type { Role, UsteerState } from "../types";
import {
  Button,
  Callout,
  Card,
  Checkbox,
  DataTable,
  Disclosure,
  Field,
  StatusPill,
  TextInput,
  shortTime,
  useAutoClear,
} from "./ui";

const statusTone: Record<string, "ok" | "warn" | "bad" | "mute"> = {
  ok: "ok",
  partial: "warn",
  failed: "bad",
  pending: "mute",
};

const statusLabel: Record<string, string> = {
  ok: "Ready",
  partial: "Partial",
  failed: "Failed",
  pending: "Not set up",
};

function parseSNR(raw: string, min: number, max: number): number | null {
  if (!/^-?\d+$/.test(raw.trim())) return null;
  const n = Number(raw.trim());
  return Number.isInteger(n) && n >= min && n <= max ? n : null;
}

/** Server rejects unknown fields: send only what the apply handler decodes. */
export function usteerTuneApplyBody(s: { setting: string; new_value: number; reason: string }) {
  return { setting: s.setting, new_value: s.new_value, reason: s.reason };
}

export default function WifiUsteerCard({
  role,
  simple = false,
  onChanged,
  initialState,
}: {
  role: Role;
  simple?: boolean;
  onChanged: () => void;
  initialState?: UsteerState;
}) {
  const isAdmin = role === "admin";
  const [state, setState] = useState<UsteerState | null>(initialState ?? null);
  const [loading, setLoading] = useState(!initialState);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [warning, setWarning] = useState(initialState?.warning ?? "");
  const [notice, setNotice] = useState("");

  const [enabled, setEnabled] = useState(initialState?.settings.enabled ?? false);
  const [askToMove, setAskToMove] = useState(initialState?.settings.ask_to_move ?? false);
  const [bandSteering, setBandSteering] = useState(initialState?.settings.band_steering ?? false);
  const [autoTune, setAutoTune] = useState(initialState?.settings.auto_tune ?? false);
  const [hardKick, setHardKick] = useState(initialState?.settings.hard_kick ?? false);
  const [ackKick, setAckKick] = useState(Boolean(initialState?.settings.hard_kick_acknowledged_at));
  const [apply11k, setApply11k] = useState(false);
  const [ack11k, setAck11k] = useState(false);
  const [roamScanSNR, setRoamScanSNR] = useState(
    String(initialState?.settings.roam_scan_snr ?? 25),
  );
  const [roamTriggerSNR, setRoamTriggerSNR] = useState(
    String(initialState?.settings.roam_trigger_snr ?? 20),
  );

  useAutoClear(Boolean(notice), () => setNotice(""));

  function syncDraft(next: UsteerState) {
    setState(next);
    setWarning(next.warning ?? "");
    setEnabled(next.settings.enabled);
    setAskToMove(next.settings.ask_to_move);
    setBandSteering(next.settings.band_steering);
    setAutoTune(next.settings.auto_tune);
    setHardKick(next.settings.hard_kick);
    setAckKick(Boolean(next.settings.hard_kick_acknowledged_at));
    setRoamScanSNR(String(next.settings.roam_scan_snr));
    setRoamTriggerSNR(String(next.settings.roam_trigger_snr));
  }

  async function load() {
    setLoading(true);
    setError("");
    try {
      syncDraft(
        await apiJSON<UsteerState>(
          "/api/wifi/usteer",
          "GET",
          undefined,
          "Could not load steering settings",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load steering settings");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    if (!initialState) void load();
  }, []);

  const triggerNum = parseSNR(roamTriggerSNR, 10, 35);
  const scanNum = parseSNR(roamScanSNR, 15, 45);
  const snrOrderBad = triggerNum !== null && scanNum !== null && triggerNum > scanNum;
  const triggerInvalid = triggerNum === null || snrOrderBad;
  const scanInvalid = scanNum === null || snrOrderBad;
  const hardKickNeedsAck = hardKick && !ackKick;

  const dirty =
    state !== null &&
    (enabled !== state.settings.enabled ||
      askToMove !== state.settings.ask_to_move ||
      bandSteering !== state.settings.band_steering ||
      autoTune !== state.settings.auto_tune ||
      hardKick !== state.settings.hard_kick ||
      roamScanSNR.trim() !== String(state.settings.roam_scan_snr) ||
      roamTriggerSNR.trim() !== String(state.settings.roam_trigger_snr));

  async function callPost(key: string, path: string, body: unknown, msg: string, fallback: string) {
    setBusy(key);
    setError("");
    setWarning("");
    setNotice("");
    try {
      const data = await apiJSON<UsteerState>(path, "POST", body, fallback);
      syncDraft(data);
      setNotice(msg);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : fallback);
    } finally {
      setBusy("");
    }
  }

  async function saveSettings() {
    if (triggerNum === null || scanNum === null || snrOrderBad) {
      setError("Enter valid SNR numbers (trigger 10–35 dB, scan 15–45 dB, trigger ≤ scan).");
      return;
    }
    setBusy("save");
    setError("");
    setWarning("");
    setNotice("");
    try {
      const data = await apiJSON<UsteerState>(
        "/api/wifi/usteer",
        "PUT",
        {
          enabled,
          ask_to_move: askToMove,
          band_steering: bandSteering,
          auto_tune: autoTune,
          hard_kick: hardKick,
          acknowledge_hard_kick: ackKick,
          roam_scan_snr: scanNum,
          roam_trigger_snr: triggerNum,
          min_snr: hardKick ? Math.max(10, state?.settings.min_snr ?? 10) : 0,
          band_steering_min_snr: state?.settings.band_steering_min_snr ?? -60,
        },
        "Could not save steering settings",
      );
      syncDraft(data);
      setNotice("Steering settings saved.");
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save steering settings");
    } finally {
      setBusy("");
    }
  }

  const latestAppliedId = state?.history.find((h) => h.status === "applied")?.id ?? null;

  return (
    <Card
      focusId="usteer-steering"
      icon={<Radio size={16} />}
      tone="indigo"
      title="802.11k neighbour sharing and usteer steering"
      subtitle="Shares neighbour reports across access points (nrsyncd) so usteer and phones see the whole fleet."
      action={
        <Button
          size="sm"
          icon={<RefreshCw size={14} className={loading ? "spin" : ""} />}
          onClick={() => void load()}
          disabled={loading || busy !== ""}
        >
          Refresh
        </Button>
      }
    >
      <div className="ui-stack">
        {error && <Callout tone="error">{error}</Callout>}
        {warning && <Callout tone="warn">{warning}</Callout>}
        {notice && <Callout tone="ok">{notice}</Callout>}
        {state?.auto_tune_paused && <Callout tone="warn">{state.auto_tune_paused}</Callout>}

        {!state ? (
          <p className="muted">
            {loading
              ? "Loading usteer steering settings…"
              : "Could not load settings. Use Refresh to retry."}
          </p>
        ) : (
          <>
            <div className="ui-stack">
              <Checkbox
                label="Manage steering with usteer and 802.11k neighbour sync (nrsyncd)"
                checked={enabled}
                onChange={setEnabled}
                disabled={!isAdmin || busy !== ""}
                help={
                  enabled
                    ? "Observe-only and soft hints by default."
                    : "Off. Any usteer package already on APs remains installed until removed or reconfigured."
                }
              />
              {!simple && (
                <>
                  <Checkbox
                    label="Soft 802.11v roaming requests (ask to move)"
                    checked={askToMove}
                    onChange={setAskToMove}
                    disabled={!isAdmin || !enabled || busy !== ""}
                    help="Lets access points politely suggest a stronger AP to 802.11v devices without dropping them."
                  />
                  <Checkbox
                    label="Prefer 5 GHz / 6 GHz (band steering)"
                    checked={bandSteering}
                    onChange={setBandSteering}
                    disabled={!isAdmin || !enabled || busy !== ""}
                    help="Steers dual-band clients toward 5 GHz and 6 GHz radios when signal strength is good."
                  />
                  <Checkbox
                    label="Auto-tune thresholds daily"
                    checked={autoTune}
                    onChange={setAutoTune}
                    disabled={!isAdmin || !enabled || busy !== ""}
                    help="Makes at most one small threshold step per day (every 3+ days of evidence) and pauses if roaming trouble rises. Never enables hard kick."
                  />
                  <Checkbox
                    label="Hard kick (disconnect weak clients)"
                    checked={hardKick}
                    onChange={(v) => {
                      setHardKick(v);
                      if (!v) setAckKick(false);
                    }}
                    disabled={!isAdmin || !enabled || busy !== ""}
                    help="Off by default. Forces weak devices off an AP; smart-home plugs or older phones may drop."
                  />
                  {hardKick && (
                    <Checkbox
                      checked={ackKick}
                      onChange={setAckKick}
                      disabled={!isAdmin || busy !== ""}
                      label="I understand weak clients may be briefly disconnected when hard kick is enabled."
                    />
                  )}

                  <div className="ui-controls-row">
                    <Field label="Roaming trigger SNR (dB)" help="Higher hints earlier (10–35 dB).">
                      <TextInput
                        type="number"
                        min={10}
                        max={35}
                        value={roamTriggerSNR}
                        onChange={setRoamTriggerSNR}
                        invalid={triggerInvalid}
                        disabled={!isAdmin || !enabled || busy !== ""}
                      />
                    </Field>
                    <Field
                      label="Scan threshold SNR (dB)"
                      help="Scan neighbours below this SNR (15–45 dB)."
                    >
                      <TextInput
                        type="number"
                        min={15}
                        max={45}
                        value={roamScanSNR}
                        onChange={setRoamScanSNR}
                        invalid={scanInvalid}
                        disabled={!isAdmin || !enabled || busy !== ""}
                      />
                    </Field>
                  </div>

                  {isAdmin && enabled && !dirty && (
                    <>
                      <Checkbox
                        label={
                          simple
                            ? "Also help phones switch to the nearest access point"
                            : "Also enable 802.11k (and 802.11v on full wpad) on AP SSIDs"
                        }
                        checked={apply11k}
                        onChange={(v) => {
                          setApply11k(v);
                          if (!v) setAck11k(false);
                        }}
                        disabled={busy !== ""}
                        help={
                          simple
                            ? "Only done where the access point supports it."
                            : "Writes ieee80211k=1 (and bss_transition=1 only where full wpad is confirmed; never writes bss_transition=0 on limited builds)."
                        }
                      />
                      {apply11k && (
                        <Checkbox
                          label={
                            simple
                              ? "Wi-Fi restarts for a moment on each access point. Go ahead."
                              : "I understand updating wireless 802.11k/v options briefly reloads Wi-Fi on each access point."
                          }
                          checked={ack11k}
                          onChange={setAck11k}
                          disabled={busy !== ""}
                        />
                      )}
                    </>
                  )}
                </>
              )}

              {isAdmin && (
                <>
                  {!state.settings.enabled && (
                    <Callout tone="info">
                      Turn on Wi-Fi sign-in before applying it to access points.
                    </Callout>
                  )}
                  {dirty && state.settings.enabled && (
                    <Callout tone="info">
                      Save your changes before applying them to APs.
                    </Callout>
                  )}
                  <div className="tools">
                    <Button
                      variant="secondary"
                      disabled={busy !== "" || hardKickNeedsAck || triggerInvalid || scanInvalid}
                      onClick={() => void saveSettings()}
                    >
                      {busy === "save" ? "Saving…" : "Save steering settings"}
                    </Button>
                    <Button
                      variant="primary"
                      disabled={
                        busy !== "" || !state.settings.enabled || dirty || (apply11k && !ack11k)
                      }
                      onClick={() =>
                        void callPost(
                          "all",
                          "/api/wifi/usteer/setup",
                          {
                            apply_wireless_11k: apply11k,
                            acknowledge_wireless_opt_in: ack11k,
                          },
                          "Applied usteer and 802.11k neighbour sharing (nrsyncd) to access points.",
                          "Could not set up usteer and nrsyncd",
                        )
                      }
                    >
                      {busy === "all" ? "Applying to APs…" : "Install & apply to APs"}
                    </Button>
                  </div>
                </>
              )}
            </div>

            {state.suggestion && (
              <Callout
                tone="info"
                title={`Suggested tuning: ${state.suggestion.label} (${state.suggestion.old_value} → ${state.suggestion.new_value} ${state.suggestion.unit})`}
                icon={<SlidersHorizontal size={14} />}
              >
                <p>{state.suggestion.reason}</p>
                {isAdmin && (
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={busy !== "" || dirty}
                    onClick={() => {
                      const suggestion = state.suggestion;
                      if (!suggestion) return;
                      void callPost(
                        "tune",
                        "/api/wifi/usteer/tune/apply",
                        usteerTuneApplyBody(suggestion),
                        "Applied suggested usteer threshold.",
                        "Could not apply tuning suggestion",
                      );
                    }}
                  >
                    {busy === "tune" ? "Applying…" : "Apply suggested value"}
                  </Button>
                )}
              </Callout>
            )}

            {state.devices.some((d) => d.status !== "ok" && !d.nrsyncd_installed) && (
              <Callout tone="info" title="nrsyncd is not in stock OpenWrt feeds">
                <p>
                  <code>usteer</code> can run now. To finish 802.11k neighbour sync, do one of the
                  following, then click <b>Retry</b> on each device below:
                </p>
                <p>
                  <b>Automatic:</b> allow the OpenManage server HTTPS access to GitHub so it can
                  download pinned <code>nrsyncd</code> v1.0.5 automatically.
                </p>
                <p>
                  <b>Manual / offline:</b> open <b>Updates → Extra packages</b> (
                  {simple
                    ? "an Expert-mode tab hidden in Simple mode — the button below opens it directly"
                    : "Expert mode"}
                  ), upload or add an <code>nrsyncd</code> <code>.apk</code> or <code>.ipk</code>{" "}
                  package for your device architecture, and click <b>Confirm</b> on it before
                  returning here.
                </p>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => navigate(pathOf("firmwarePackages"))}
                >
                  Open Extra packages
                </Button>
              </Callout>
            )}

            <DataTable
              ariaLabel="Per-device usteer and neighbour sync setup"
              rowKey={(d) => d.device_id}
              rows={state.devices}
              empty="No Wi-Fi access points enrolled yet."
              columns={[
                {
                  key: "name",
                  label: "DEVICE",
                  render: (d) => <b className="roaming-nowrap">{d.device_name}</b>,
                },
                {
                  key: "usteer",
                  label: "USTEER",
                  render: (d) =>
                    d.usteer_running ? "Running" : d.usteer_installed ? "Stopped" : "Not installed",
                },
                {
                  key: "nrsyncd",
                  label: "802.11K SYNC",
                  render: (d) =>
                    d.nrsyncd_running
                      ? "Running"
                      : d.nrsyncd_installed
                        ? "Stopped"
                        : "Not installed",
                },
                {
                  key: "status",
                  label: "STATUS",
                  render: (d) => (
                    <StatusPill tone={statusTone[d.status] ?? "mute"}>
                      {statusLabel[d.status] ?? d.status}
                    </StatusPill>
                  ),
                },
                {
                  key: "action",
                  label: "DETAILS",
                  render: (d) => {
                    const showRetry =
                      isAdmin && state.settings.enabled && !dirty && d.status !== "ok";
                    const detailText =
                      d.detail ||
                      (!showRetry
                        ? d.checked_at
                          ? shortTime(d.checked_at)
                          : "Never checked"
                        : "");
                    return (
                      <div className="usteer-detail-cell">
                        {detailText && <small className="muted">{detailText}</small>}
                        {showRetry && (
                          <Button
                            size="sm"
                            variant="secondary"
                            icon={<RotateCcw size={13} />}
                            disabled={busy !== ""}
                            onClick={() =>
                              void callPost(
                                d.device_id,
                                "/api/wifi/usteer/setup",
                                { device_id: d.device_id },
                                "Retried steering setup on device.",
                                "Could not set up usteer and nrsyncd",
                              )
                            }
                          >
                            {busy === d.device_id ? "Retrying…" : "Retry"}
                          </Button>
                        )}
                      </div>
                    );
                  },
                },
              ]}
            />

            {state.history.length > 0 && (
              <Disclosure title="Tuning history" count={state.history.length}>
                <DataTable
                  ariaLabel="usteer tuning history"
                  rowKey={(h) => String(h.id)}
                  rows={state.history}
                  columns={[
                    {
                      key: "change",
                      label: "CHANGE",
                      render: (h) => (
                        <>
                          <b>{h.setting}</b>{" "}
                          <code>
                            {h.old_value} → {h.new_value}
                          </code>
                          {h.reason && <small>{h.reason}</small>}
                        </>
                      ),
                    },
                    { key: "source", label: "SOURCE", render: (h) => h.source },
                    { key: "when", label: "WHEN", render: (h) => shortTime(h.created_at) },
                    {
                      key: "undo",
                      label: "",
                      render: (h) =>
                        isAdmin &&
                        h.id === latestAppliedId &&
                        h.status === "applied" &&
                        h.source !== "undo" ? (
                          <Button
                            size="sm"
                            variant="secondary"
                            icon={<Undo2 size={13} />}
                            disabled={busy !== "" || !state.settings.enabled || dirty}
                            onClick={() =>
                              void callPost(
                                "undo-" + h.id,
                                `/api/wifi/usteer/tune/${h.id}/undo`,
                                {},
                                "Restored previous usteer threshold.",
                                "Could not undo tuning step",
                              )
                            }
                          >
                            Undo
                          </Button>
                        ) : (
                          <small className="muted">{h.status}</small>
                        ),
                    },
                  ]}
                />
              </Disclosure>
            )}
          </>
        )}
      </div>
    </Card>
  );
}
