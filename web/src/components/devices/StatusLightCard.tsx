import { useCallback, useEffect, useState } from "react";
import { Lightbulb } from "lucide-react";
import { apiJSON } from "../../api";
import { useFeatureGates } from "../../featureGates";
import { can } from "../../permissions";
import type { LedStateView, LedStatus, LedStyle, MonitoringSettings } from "../../types";
import { Button, Callout, Card, Select, Toggle } from "../ui";

const colorName: Record<string, string> = {
  green: "Green",
  yellow: "Yellow",
  red: "Red",
  blue: "Blue",
  white: "White",
  off: "Off",
};
const patternName: Record<string, string> = {
  steady: "Steady",
  breathe: "Breathing",
  slow: "Slow blink",
  fast: "Fast blink",
};

export function lookText(s: { color: string; pattern: string }, canColor: boolean): string {
  if (s.color === "off") return "Light off";
  const p = patternName[s.pattern] ?? s.pattern;
  return canColor ? `${colorName[s.color] ?? s.color}, ${p.toLowerCase()}` : p;
}

// Status light (docs/dev/design/led-status.md): the device light shows the network state. It is
// opt-in per device. OpenManage sets the light while it runs and writes nothing to flash.
export default function StatusLightCard(props: { deviceId: string; simple: boolean }) {
  const gates = useFeatureGates();
  return gates?.led_status ? <StatusLightBody {...props} /> : null;
}

function StatusLightBody({ deviceId, simple }: { deviceId: string; simple: boolean }) {
  const base = "/api/devices/" + encodeURIComponent(deviceId) + "/led-status";
  const [view, setView] = useState<LedStatus | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");
  const [draft, setDraft] = useState<Record<string, LedStyle> | null>(null);
  const [mon, setMon] = useState<MonitoringSettings | null>(null);
  const canChange = can("put_led_status");
  const canTry = can("try_led_status");

  const load = useCallback(() => {
    apiJSON<LedStatus>(base, "GET", undefined, "Could not load the status light")
      .then((v) => {
        setView(v);
        setError("");
      })
      .catch((e) => setError(e instanceof Error ? e.message : "Could not load the status light"));
  }, [base]);
  useEffect(() => {
    apiJSON<MonitoringSettings>("/api/monitoring/settings", "GET", undefined, "")
      .then(setMon)
      .catch(() => setMon(null));
  }, []);
  async function turnOnChecks() {
    if (!mon) return;
    setBusy(true);
    try {
      setMon(
        await apiJSON<MonitoringSettings>(
          "/api/monitoring/settings",
          "PUT",
          { enabled: true, interval_seconds: mon.interval_seconds },
          "Could not turn on automatic checks",
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not turn on automatic checks");
    } finally {
      setBusy(false);
    }
  }
  useEffect(() => {
    setView(null);
    setDraft(null);
    setNote("");
    load();
  }, [load]);

  async function save(next: {
    enabled: boolean;
    group: string;
    judge: string;
    mapping: Record<string, LedStyle> | null;
  }) {
    setBusy(true);
    setError("");
    setNote("");
    try {
      const r = await apiJSON<{ status: LedStatus; restored: boolean }>(
        base,
        "PUT",
        next,
        "Could not save the status light",
      );
      setView(r.status);
      setDraft(null);
      if (!next.enabled && !r.restored)
        setNote(
          "Some lights could not be restored now. They go back to normal when the device restarts.",
        );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save the status light");
    } finally {
      setBusy(false);
    }
  }

  const mins = mon ? Math.max(1, Math.round(mon.interval_seconds / 60)) : 0;
  const every = mon?.enabled ? ` (every ${mins} minute${mins === 1 ? "" : "s"})` : "";

  async function show(state: string) {
    setBusy(true);
    setError("");
    setNote("");
    try {
      await apiJSON(base + "/try", "POST", { state }, "Could not set the light");
      setNote(
        "Showing it now. The real state comes back at the next automatic check" + every + ".",
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not set the light");
    } finally {
      setBusy(false);
    }
  }

  if (!view) return error ? <Callout tone="warn">{error}</Callout> : null;
  if (!view.available) return null;
  const group = view.groups.find((g) => g.key === view.group) ?? view.groups[0];
  const mapping =
    draft ??
    Object.fromEntries(view.states.map((s) => [s.key, { color: s.color, pattern: s.pattern }]));
  const current = (view.current_state ?? "") as string;

  const rows = view.states.map((s: LedStateView) => {
    const look = mapping[s.key];
    return (
      <li key={s.key} className={"status-light-row" + (current === s.key ? " is-now" : "")}>
        <span className={"status-light-dot status-light-" + look.color} aria-hidden="true" />
        <span className="status-light-text">
          <b>{s.label}</b>
          <small>{s.help}</small>
        </span>
        <span className="status-light-act">
          {!simple && view.enabled && canChange ? (
            <span className="status-light-pick">
              {group.can_color && (
                <Select
                  size="sm"
                  ariaLabel={s.label + " color"}
                  value={look.color}
                  onChange={(color) => setDraft({ ...mapping, [s.key]: { ...look, color } })}
                  options={view.colors.map((c) => ({ value: c, label: colorName[c] ?? c }))}
                />
              )}
              <Select
                size="sm"
                ariaLabel={s.label + " pattern"}
                value={look.pattern}
                onChange={(pattern) => setDraft({ ...mapping, [s.key]: { ...look, pattern } })}
                options={view.patterns.map((p) => ({
                  value: p,
                  label: patternName[p] ?? p,
                  disabled:
                    (p === "breathe" && !group.can_breathe) ||
                    (/slow|fast/.test(p) && !group.can_blink),
                }))}
              />
            </span>
          ) : (
            <span className="status-light-look">{lookText(look, group.can_color)}</span>
          )}
          {view.enabled && canTry && !draft && (
            <Button size="sm" variant="ghost" disabled={busy} onClick={() => show(s.key)}>
              Show
            </Button>
          )}
        </span>
        <small className="status-light-approx">
          {s.approx && !draft ? "Closest look this light can show." : ""}
        </small>
      </li>
    );
  });

  return (
    <Card
      icon={<Lightbulb size={17} />}
      title="Status light"
      subtitle="Show the network state on the device's own light, so you can see it from across the room."
    >
      <Toggle
        label="Use the status light"
        checked={view.enabled}
        disabled={busy || !canChange}
        stateText={view.enabled ? "On" : "Off. The light works as the device normally does."}
        onChange={(enabled) =>
          save({
            enabled,
            group: view.group,
            judge: view.judge,
            mapping: view.custom ? mapping : null,
          })
        }
      />
      {view.enabled && view.other_service && (
        <Callout tone="warn">
          Another program on this device may control its lights: {view.other_service}. It can
          override the status light, so the light may flicker or show its own look.
        </Callout>
      )}
      {view.enabled && mon && !mon.enabled && (
        <Callout tone="warn">
          <span>
            The light is only set during automatic checks, and they are off. Without them it never
            changes and never returns to normal.
          </span>
          {can("update_monitoring_settings") && (
            <Button size="sm" variant="secondary" disabled={busy} onClick={turnOnChecks}>
              Turn on automatic checks
            </Button>
          )}
        </Callout>
      )}
      {view.enabled && (
        <>
          <ul className="status-light-list">{rows}</ul>
          {!group.can_color && (
            <p className="field-help">
              This light has one color, so the states differ by how it blinks.
            </p>
          )}
          {!simple && canChange && (
            <div className="status-light-expert">
              {view.groups.length > 1 && (
                <Select
                  label="Which light"
                  value={view.group}
                  onChange={(g) =>
                    save({ enabled: true, group: g, judge: view.judge, mapping: null })
                  }
                  options={view.groups.map((g) => ({
                    value: g.key,
                    label: g.key + " (" + g.leds.length + ")",
                  }))}
                />
              )}
              <Select
                label="Judge the state by"
                help="Choose the gateway for a device that has no internet by design, such as an isolated IoT access point."
                value={view.judge}
                onChange={(j) =>
                  save({
                    enabled: true,
                    group: view.group,
                    judge: j,
                    mapping: view.custom ? mapping : null,
                  })
                }
                options={[
                  { value: "internet", label: "Gateway and internet" },
                  { value: "gateway", label: "Gateway only" },
                ]}
              />
              <div className="tools">
                <Button
                  variant="primary"
                  disabled={busy || !draft}
                  onClick={() =>
                    save({ enabled: true, group: view.group, judge: view.judge, mapping: draft })
                  }
                >
                  Save looks
                </Button>
                <span className="field-help">
                  Looks take effect at the next automatic check{every}.
                </span>
                {(view.custom || draft) && (
                  <Button
                    variant="secondary"
                    disabled={busy}
                    onClick={() =>
                      save({ enabled: true, group: view.group, judge: view.judge, mapping: null })
                    }
                  >
                    Use the preset
                  </Button>
                )}
              </div>
            </div>
          )}
          <p className="field-help">
            OpenManage sets the light while it runs and writes nothing to the device's flash. If
            OpenManage stops, the light keeps its last look until the device restarts. Turning this
            off puts the light back as it was.
          </p>
        </>
      )}
      {error && <Callout tone="warn">{error}</Callout>}
      {note && <Callout tone="info">{note}</Callout>}
    </Card>
  );
}
