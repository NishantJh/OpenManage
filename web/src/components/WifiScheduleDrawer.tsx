import { useState } from "react";
import { Check, Pause, Play, Plus, Trash2 } from "lucide-react";
import { apiJSON } from "../api";
import type { WifiSchedule, WifiScheduleWindow } from "../types";
import {
  Button,
  Callout,
  Checkbox,
  Drawer,
  Field,
  Select,
  TextInput,
  shortTime,
  useConfirm,
} from "./ui";

const DAYS = [
  { v: 1, l: "Mon" },
  { v: 2, l: "Tue" },
  { v: 3, l: "Wed" },
  { v: 4, l: "Thu" },
  { v: 5, l: "Fri" },
  { v: 6, l: "Sat" },
  { v: 0, l: "Sun" },
];

export default function WifiScheduleDrawer({
  ssid,
  initial,
  onClose,
  onUpdated,
}: {
  ssid: string;
  initial: WifiSchedule | null;
  onClose: () => void;
  onUpdated: (s: WifiSchedule) => void;
}) {
  const [sched, setSched] = useState<WifiSchedule | null>(initial);
  const [enabled, setEnabled] = useState(initial?.enabled ?? false);
  const [windows, setWindows] = useState<WifiScheduleWindow[]>(
    initial?.windows && initial.windows.length > 0
      ? initial.windows
      : [{ days: [1, 2, 3, 4, 5, 6, 0], start: "07:00", end: "22:00" }],
  );
  const [pauseMins, setPauseMins] = useState("60");
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const { confirm, dialog } = useConfirm();

  const pausedActive = Boolean(
    sched?.paused_until && new Date(sched.paused_until).getTime() > Date.now(),
  );
  const base = "/api/wifi/schedules/" + encodeURIComponent(ssid);

  function sync(next: WifiSchedule) {
    setSched(next);
    setEnabled(next.enabled);
    if (next.windows.length > 0) setWindows(next.windows);
    onUpdated(next);
  }

  async function saveAndApply() {
    setBusy("save");
    setError("");
    setNotice("");
    try {
      await apiJSON<WifiSchedule>(
        base,
        "PUT",
        { enabled, windows: enabled ? windows : [] },
        "Could not save schedule",
      );
      const applied = await apiJSON<WifiSchedule>(
        base + "/apply",
        "POST",
        {},
        "Could not apply schedule to APs",
      );
      sync(applied);
      setNotice("Saved and updated AP crontabs.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save schedule");
    } finally {
      setBusy("");
    }
  }

  async function pauseNow() {
    setBusy("pause");
    setError("");
    setNotice("");
    try {
      const next = await apiJSON<WifiSchedule>(
        base + "/pause",
        "POST",
        { duration_minutes: Number(pauseMins) },
        "Could not pause Wi-Fi network",
      );
      sync(next);
      setNotice("Network paused on access points.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not pause Wi-Fi network");
    } finally {
      setBusy("");
    }
  }

  async function resumeNow() {
    setBusy("resume");
    setError("");
    setNotice("");
    try {
      const next = await apiJSON<WifiSchedule>(
        base + "/resume",
        "POST",
        {},
        "Could not resume Wi-Fi network",
      );
      sync(next);
      setNotice("Network resumed on access points.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not resume Wi-Fi network");
    } finally {
      setBusy("");
    }
  }

  async function removeSchedule() {
    if (
      !(await confirm({
        title: `Remove on-times for ${ssid}?`,
        body: `This deletes the saved schedule for ${ssid}, removes its cron entries from access points, and re-enables ${ssid} if currently paused.`,
        confirmLabel: "Remove schedule",
        danger: true,
      }))
    ) {
      return;
    }
    setBusy("delete");
    setError("");
    setNotice("");
    try {
      const next = await apiJSON<WifiSchedule>(
        base,
        "DELETE",
        undefined,
        "Could not remove schedule",
      );
      sync(next);
      setNotice("Schedule removed from access points.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not remove schedule");
    } finally {
      setBusy("");
    }
  }

  function toggleDay(idx: number, day: number) {
    setWindows((prev) =>
      prev.map((w, i) => {
        if (i !== idx) return w;
        const has = w.days.includes(day);
        return { ...w, days: has ? w.days.filter((d) => d !== day) : [...w.days, day] };
      }),
    );
  }

  return (
    <Drawer
      title={"On-times for " + ssid}
      onClose={onClose}
      footer={
        <div className="tools">
          {sched && (sched.enabled || sched.windows.length > 0 || pausedActive) && (
            <Button
              variant="danger"
              disabled={busy !== ""}
              icon={<Trash2 size={14} />}
              onClick={() => removeSchedule()}
            >
              Remove
            </Button>
          )}
          <Button
            busy={busy === "save"}
            variant="primary"
            disabled={busy !== ""}
            onClick={() => saveAndApply()}
          >
            {busy === "save" ? "Saving & applying…" : "Save & apply to APs"}
          </Button>
        </div>
      }
    >
      <div className="ui-stack">
        {dialog}
        {error && <Callout tone="error">{error}</Callout>}
        {notice && <Callout tone="ok">{notice}</Callout>}
        {sched?.clock_warning && <Callout tone="warn">{sched.clock_warning}</Callout>}
        {sched?.warnings && sched.warnings.length > 0 && (
          <Callout tone="warn">{sched.warnings.join(" ")}</Callout>
        )}

        <Checkbox
          checked={enabled}
          onChange={setEnabled}
          disabled={busy !== ""}
          label="Turn this Wi-Fi network on and off on a schedule"
          help="Devices on this network lose Wi-Fi at the off time. Runs directly in device cron so it keeps working if OpenManage is offline."
        />

        {enabled && (
          <div className="ui-stack">
            {windows.map((w, idx) => (
              <div key={idx} className="ui-stack">
                <div className="tools">
                  {DAYS.map((d) => {
                    const active = w.days.includes(d.v);
                    return (
                      <Button
                        key={d.v}
                        size="sm"
                        variant="secondary"
                        ariaPressed={active}
                        icon={active ? <Check size={12} /> : undefined}
                        disabled={busy !== ""}
                        onClick={() => toggleDay(idx, d.v)}
                      >
                        {d.l}
                      </Button>
                    );
                  })}
                </div>
                <div className="ui-controls-row">
                  <Field label="Turn on (HH:MM)">
                    <TextInput
                      type="time"
                      value={w.start}
                      disabled={busy !== ""}
                      onChange={(v) =>
                        setWindows((prev) =>
                          prev.map((x, i) => (i === idx ? { ...x, start: v } : x)),
                        )
                      }
                    />
                  </Field>
                  <Field label="Turn off (HH:MM)">
                    <TextInput
                      type="time"
                      value={w.end}
                      disabled={busy !== ""}
                      onChange={(v) =>
                        setWindows((prev) => prev.map((x, i) => (i === idx ? { ...x, end: v } : x)))
                      }
                    />
                  </Field>
                  {windows.length > 1 && (
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={busy !== ""}
                      onClick={() => setWindows((prev) => prev.filter((_, i) => i !== idx))}
                    >
                      Remove
                    </Button>
                  )}
                </div>
              </div>
            ))}
            {windows.length < 7 && (
              <Button
                size="sm"
                variant="secondary"
                icon={<Plus size={14} />}
                disabled={busy !== ""}
                onClick={() =>
                  setWindows((prev) => [...prev, { days: [6, 0], start: "09:00", end: "22:00" }])
                }
              >
                Add time window
              </Button>
            )}
          </div>
        )}

        <hr />
        <div className="ui-stack">
          <b>Pause {ssid} now</b>
          {pausedActive && sched?.paused_until ? (
            <div className="tools">
              <Callout tone="warn">
                Paused until {shortTime(sched.paused_until)}. Connected clients will reconnect when
                resumed.
              </Callout>
              <Button
                busy={busy === "resume"}
                variant="secondary"
                icon={<Play size={14} />}
                disabled={busy !== ""}
                onClick={() => resumeNow()}
              >
                {busy === "resume" ? "Resuming…" : "Resume now"}
              </Button>
            </div>
          ) : (
            <div className="ui-controls-row">
              <Field label="Pause for">
                <Select
                  ariaLabel="Pause duration"
                  value={pauseMins}
                  disabled={busy !== ""}
                  onChange={setPauseMins}
                  options={[
                    { value: "30", label: "30 minutes" },
                    { value: "60", label: "1 hour" },
                    { value: "120", label: "2 hours" },
                    { value: "240", label: "4 hours" },
                    { value: "720", label: "12 hours" },
                  ]}
                />
              </Field>
              <Button
                busy={busy === "pause"}
                variant="secondary"
                icon={<Pause size={14} />}
                disabled={busy !== ""}
                onClick={() => pauseNow()}
              >
                {busy === "pause" ? "Pausing…" : "Pause now"}
              </Button>
            </div>
          )}
        </div>

        {sched && sched.devices.length > 0 && (
          <div className="ui-stack">
            <b>Access point status</b>
            {sched.devices.map((d) => (
              <small key={d.device_id} className="muted">
                {d.device_name}: {d.status} ({d.detail})
              </small>
            ))}
          </div>
        )}
      </div>
    </Drawer>
  );
}
