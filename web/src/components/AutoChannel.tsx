import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, Info, Radio, Undo2 } from "lucide-react";
import { apiJSON } from "../api";
import type { AutoChannelRadar, AutoChannelRadio, AutoChannelStatus } from "../types";
import { radarLine } from "./radarLine";
import { DfsRulesCard } from "./DfsRulesCard";
import { Button, Callout, Checkbox, Field, StatusPill, TextInput, shortTime, Loading } from "./ui";
import { useAutoChannelPreview } from "./useAutoChannelPreview";
import { usePlain } from "../useUIPrefs";

const bandLabel: Record<string, string> = { "5g": "5 GHz", "6g": "6 GHz" };
const actionText: Record<string, string> = {
  keep: "Staying put",
  waiting: "Waiting to confirm",
  cooldown: "Resting after a change",
  deferred: "Waiting for devices to leave",
  change: "Will change",
  skip: "Left alone",
};
const actionTone: Record<string, "ok" | "warn" | "mute"> = {
  keep: "ok",
  change: "warn",
  waiting: "warn",
  deferred: "warn",
  cooldown: "mute",
  skip: "mute",
};
const DROP_WARNING =
  "Devices connected to a radio lose Wi-Fi for a few seconds each time its channel changes, and for about a minute on a DFS channel (if you allow DFS). Changes happen only inside the change window (default 02:00 to 05:00 local time) unless you turn the window off. SSIDs and passwords never change.";

function RadioRow({ r, radar }: { r: AutoChannelRadio; radar?: AutoChannelRadar[] }) {
  return (
    <article className="roaming-net-card">
      <div className="roaming-head">
        <b>{r.device_name}</b>
        <StatusPill tone={actionTone[r.action] ?? "mute"}>
          {actionText[r.action] ?? r.action}
        </StatusPill>
      </div>
      <div className="roaming-metrics">
        <span className="roaming-metric">
          <span className="roaming-metric-label">Band</span>
          <b>{bandLabel[r.band] ?? r.band}</b>
        </span>
        <span className="roaming-metric">
          <span className="roaming-metric-label">Channel</span>
          <b>
            {r.channel || "?"}
            {r.action === "change" && r.target ? ` → ${r.target}` : ""}
          </b>
        </span>
      </div>
      {r.reason && <p>{r.reason}</p>}
      {r.dfs_note && <small className="muted">{r.dfs_note}</small>}
      {radar?.map((ev) => (
        <small className="muted" key={ev.channel}>
          {radarLine(ev)}
        </small>
      ))}
    </article>
  );
}

// Admin-only. Optional, off by default: re-picks 5 GHz and 6 GHz channels every hour by congestion.
export default function AutoChannel({
  onChanged,
  onChecked,
}: {
  onChanged?: () => void;
  onChecked?: () => void;
}) {
  const plain = usePlain();
  const [st, setSt] = useState<AutoChannelStatus | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState(false),
    [ack, setAck] = useState(false);
  const [rulesOn, setRulesOn] = useState<{ msg: string; names: string[] }>({ msg: "", names: [] }),
    [dfs, setDfs] = useState(false),
    [quiet, setQuiet] = useState(false),
    [qs, setQs] = useState("00:00"),
    [qe, setQe] = useState("06:00"),
    [win, setWin] = useState(true),
    [ws, setWs] = useState("02:00"),
    [we, setWe] = useState("05:00"),
    [wtz, setWtz] = useState("");
  const { state: checkState, start: checkChannels, reset: resetCheck } = useAutoChannelPreview();
  const wasChecking = useRef(false);
  useEffect(() => {
    if (wasChecking.current && !checkState.checking) onChecked?.();
    wasChecking.current = checkState.checking;
  }, [checkState.checking, onChecked]);
  const load = useCallback(async () => {
    try {
      const s = await apiJSON<AutoChannelStatus>(
        "/api/wifi/auto-channel",
        "GET",
        undefined,
        "Could not load auto channel",
      );
      setSt(s);
      setDfs(s.settings.allow_dfs);
      setQuiet(s.settings.quiet_enabled);
      setQs(s.settings.quiet_start);
      setQe(s.settings.quiet_end);
      setWin(s.settings.window_enabled);
      setWs(s.settings.window_start);
      setWe(s.settings.window_end);
      // No zone saved yet: offer this browser's zone, which is where the admin lives.
      setWtz(s.settings.window_tz || Intl.DateTimeFormat().resolvedOptions().timeZone || "");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load auto channel");
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  const unchanged =
    !!st &&
    dfs === st.settings.allow_dfs &&
    quiet === st.settings.quiet_enabled &&
    qs === st.settings.quiet_start &&
    qe === st.settings.quiet_end &&
    win === st.settings.window_enabled &&
    ws === st.settings.window_start &&
    we === st.settings.window_end &&
    wtz === st.settings.window_tz;
  async function save(enabled: boolean, acknowledged: boolean) {
    setBusy(true);
    setError("");
    try {
      await apiJSON(
        "/api/wifi/auto-channel",
        "PUT",
        {
          enabled,
          allow_dfs: dfs,
          quiet_enabled: quiet,
          quiet_start: qs,
          quiet_end: qe,
          window_enabled: win,
          window_start: ws,
          window_end: we,
          window_tz: wtz,
          acknowledged_drop: acknowledged,
        },
        "Could not save auto channel",
      );
      setConfirming(false);
      setAck(false);
      resetCheck();
      await load();
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save auto channel");
    } finally {
      setBusy(false);
    }
  }
  async function check() {
    setError("");
    await checkChannels();
  }
  async function revert(id: number) {
    setBusy(true);
    setError("");
    try {
      await apiJSON(`/api/wifi/auto-channel/changes/${id}/revert`, "POST", {}, "Could not revert");
      await load();
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not revert");
    } finally {
      setBusy(false);
    }
  }
  if (!st)
    return (
      <div className="table-card wifi-roaming">
        {error ? (
          <Callout tone="error">{error}</Callout>
        ) : (
          <div className="table-meta">
            <span>
              <Loading />
            </span>
          </div>
        )}
      </div>
    );
  const on = st.settings.enabled;
  const unlocked = st.dfs_unlocked;
  // A radio whose country has no radar rules cannot start a DFS channel. The switch then has
  // no effect for that radio; Simple says so in one calm line, Expert names the fact.
  const noRulesRadios = st.radios.filter(
    (r) => r.dfs_region === "UNSET" || r.dfs_region === "unknown",
  );
  const noRules = noRulesRadios[0];
  const noRulesNames = [...new Set(noRulesRadios.map((r) => r.device_name))].join(", ");
  // One fix card per device (radios of a device share one country).
  const fixRadios = noRulesRadios.filter(
    (r, i, all) => r.dfs_fix && all.findIndex((o) => o.device_id === r.device_id) === i,
  );
  const preview = checkState.preview;
  return (
    <div className="table-card wifi-roaming">
      <header className="ui-card-head">
        <span className="ui-tile ui-tile-teal">
          <Radio size={16} aria-hidden="true" />
        </span>
        <div className="ui-card-title">
          <h2>Auto channel</h2>
          <p>
            Optional, off by default. Re-picks 5 GHz and 6 GHz channels every hour by congestion.
          </p>
        </div>
      </header>
      <div className="table-meta">
        <span>
          Every hour OpenManage checks how busy each 5 GHz and 6 GHz channel is and, only when
          another channel is clearly better, moves the radio to it. Access points that can hear each
          other are given different channels. The main router's own Wi-Fi radios are included,
          always after the access points; every change has the same{" "}
          {unlocked && dfs ? "3 minute" : "60 second"} automatic rollback.
        </span>
      </div>
      {(error || checkState.error) && <Callout tone="error">{error || checkState.error}</Callout>}
      {checkState.checking && (
        <Callout tone="info" icon={<Info size={14} />}>
          Checking every radio. This can take a few minutes; you can leave this page and the result
          is kept.
        </Callout>
      )}
      <Callout tone="warn" icon={<AlertTriangle size={14} />}>
        {DROP_WARNING}
      </Callout>
      {st.paused && on && (
        <Callout tone="info" icon={<Info size={14} />}>
          {st.paused}
        </Callout>
      )}
      <div className="roaming-profile-body">
        <div className="ui-stack">
          <Checkbox
            checked={dfs}
            onChange={setDfs}
            disabled={busy}
            label={
              unlocked
                ? "Allow DFS channels (5 GHz radar channels; also lets the device Settings tab pick them; the radio is silent for about a minute while it checks for radar)"
                : "Allow DFS channels (5 GHz radar channels; the radio is silent for about a minute while it checks for radar)"
            }
            help={
              unlocked && noRules
                ? plain
                  ? `DFS is not available on ${noRulesNames} with its country setting.`
                  : `${noRulesNames}: ` +
                    noRules.dfs_note +
                    (noRules.dfs_region === "UNSET" ? " The device reports DFS-UNSET." : "")
                : unlocked && !noRules
                  ? "This switch also decides whether the device Settings tab offers DFS channels. A channel the device reports unavailable is refused there."
                  : undefined
            }
          />
          {unlocked &&
            fixRadios.map((r) => (
              <DfsRulesCard
                key={r.device_id}
                deviceId={r.device_id}
                deviceName={r.device_name}
                country={r.country ?? ""}
                fix={r.dfs_fix ?? ""}
                issueUrl={r.dfs_issue_url}
                onChanged={() => void load()}
                onApplied={(msg, name) =>
                  setRulesOn((p) => ({ msg, names: [...new Set([...p.names, name])] }))
                }
              />
            ))}
          {unlocked && rulesOn.names.length > 0 && (
            <Callout tone="ok">
              {rulesOn.msg.replace(/\.$/, "")} on {rulesOn.names.join(", ")}.{" "}
              {dfs
                ? "Allow DFS channels is on, so DFS channels can be used now."
                : "Tick Allow DFS channels above, then Save options."}
            </Callout>
          )}
          <Checkbox
            checked={win}
            onChange={setWin}
            disabled={busy}
            label="Only change channels in a quiet window (recommended)"
          />
          {win && (
            <div className="ui-stack">
              <div className="channel-quiet-grid">
                <Field label="Window start">
                  <TextInput
                    type="time"
                    ariaLabel="Change window start"
                    value={ws}
                    onChange={setWs}
                    disabled={busy}
                  />
                </Field>
                <Field label="Window end">
                  <TextInput
                    type="time"
                    ariaLabel="Change window end"
                    value={we}
                    onChange={setWe}
                    disabled={busy}
                  />
                </Field>
              </div>
              <small className="muted">
                Time zone: {wtz || "server time"}. Outside the window it only watches, and never
                scans a radio that has devices on it.
              </small>
            </div>
          )}
          <Checkbox
            checked={quiet}
            onChange={setQuiet}
            disabled={busy}
            label="Never scan or change channels during these hours"
          />
          {quiet && (
            <div className="ui-stack">
              <div className="channel-quiet-grid">
                <Field label="Quiet hours start">
                  <TextInput
                    type="time"
                    ariaLabel="Quiet hours start"
                    value={qs}
                    onChange={setQs}
                    disabled={busy}
                  />
                </Field>
                <Field label="Quiet hours end">
                  <TextInput
                    type="time"
                    ariaLabel="Quiet hours end"
                    value={qe}
                    onChange={setQe}
                    disabled={busy}
                  />
                </Field>
              </div>
              <small className="muted">Uses the same time zone as the change window.</small>
            </div>
          )}
        </div>
        <div className="tools">
          {!on && !confirming && (
            <Button
              variant="primary"
              onClick={() => {
                setConfirming(true);
                setAck(false);
              }}
              disabled={busy}
            >
              Turn on auto channel…
            </Button>
          )}
          {on && (
            <>
              <Button
                busy={checkState.checking}
                variant="primary"
                onClick={() => check()}
                disabled={busy || checkState.checking}
              >
                {checkState.checking ? "Checking…" : "Check now (changes nothing)"}
              </Button>
              <Button
                variant="secondary"
                onClick={() => save(true, false)}
                disabled={busy || unchanged}
              >
                Save options
              </Button>
              <Button variant="secondary" onClick={() => save(false, false)} disabled={busy}>
                Turn off
              </Button>
            </>
          )}
        </div>
        {on && (
          <div className="channel-status-line">
            <StatusPill tone="ok">On</StatusPill>
            <small className="muted">
              Last check {st.settings.last_run_at ? shortTime(st.settings.last_run_at) : "not yet"}.
              Turning it off keeps the channels as they are; you can undo any change below.
            </small>
          </div>
        )}
      </div>
      {confirming && !on && (
        <div
          className="roaming-profile-section"
          role="alertdialog"
          aria-label="Confirm auto channel"
        >
          <Callout tone="warn" icon={<AlertTriangle size={14} />}>
            <b>Devices will briefly disconnect.</b> Checking also makes each radio look away from
            its channel for a moment.
          </Callout>
          <Checkbox
            checked={ack}
            onChange={setAck}
            label="I understand devices will briefly disconnect."
          />
          <div className="tools">
            <Button variant="primary" onClick={() => save(true, ack)} disabled={!ack || busy}>
              Turn on auto channel
            </Button>
            <Button variant="secondary" onClick={() => setConfirming(false)} disabled={busy}>
              Cancel
            </Button>
          </div>
        </div>
      )}
      {preview && (
        <div className="roaming-profile-section">
          <b>Check result (nothing was changed)</b>
          {preview.note && (
            <Callout tone="info" icon={<Info size={14} />}>
              {preview.note}
            </Callout>
          )}
          {preview.radios.length === 0 ? (
            <small className="muted">No 5 GHz or 6 GHz radios found.</small>
          ) : (
            <div className="roaming-net-grid roaming-net-grid-flush">
              {preview.radios.map((r) => (
                <RadioRow key={r.device_id + r.radio} r={r} />
              ))}
            </div>
          )}
        </div>
      )}
      {!preview && on && st.radios.length > 0 && (
        <div className="roaming-profile-section">
          <b>Radios</b>
          <div className="roaming-net-grid roaming-net-grid-flush">
            {st.radios.map((r) => (
              <RadioRow
                key={r.device_id + r.radio}
                r={r}
                radar={
                  r.band === "5g"
                    ? st.radar?.filter((ev) => ev.device_id === r.device_id)
                    : undefined
                }
              />
            ))}
          </div>
        </div>
      )}
      {st.changes.length > 0 && (
        <div className="roaming-profile-section">
          <b>Recent changes</b>
          <div className="roaming-net-grid roaming-net-grid-flush">
            {st.changes.map((c) => (
              <article className="roaming-net-card" key={c.id}>
                <div className="roaming-head">
                  <b>{c.device_name}</b>
                  <StatusPill tone={c.status === "applied" ? "ok" : "bad"}>
                    {c.status === "applied"
                      ? "Done"
                      : c.status === "rolled_back"
                        ? "Rolled back"
                        : "Failed"}
                  </StatusPill>
                </div>
                <div className="roaming-metrics">
                  <span className="roaming-metric">
                    <span className="roaming-metric-label">Band</span>
                    <b>{bandLabel[c.band] ?? c.band}</b>
                  </span>
                  <span className="roaming-metric">
                    <span className="roaming-metric-label">Channel</span>
                    <b>
                      {c.from} → {c.to}
                      {c.kind === "revert" ? " (undo)" : ""}
                    </b>
                  </span>
                  <span className="roaming-metric">
                    <span className="roaming-metric-label">When</span>
                    <b>{shortTime(c.created_at)}</b>
                  </span>
                </div>
                {c.reason && <p>{c.reason}</p>}
                {c.status === "applied" && (
                  <small className="muted">
                    Devices on this radio reconnected after the change.
                  </small>
                )}
                {c.status !== "applied" && c.detail && <small className="muted">{c.detail}</small>}
                {c.kind === "auto" && c.status === "applied" && !c.reverted_at && (
                  <div className="roaming-card-foot">
                    <Button
                      variant="secondary"
                      size="sm"
                      icon={<Undo2 size={14} />}
                      onClick={() => revert(c.id)}
                      disabled={busy}
                    >
                      Put back channel {c.from}
                    </Button>
                  </div>
                )}
                {c.reverted_at && (
                  <small className="muted">Put back on {shortTime(c.reverted_at)}.</small>
                )}
              </article>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
